// Package rvz reads RVZ disc images, Dolphin's compressed format for GameCube and Wii discs (docs/WiaAndRvz.md in
// Dolphin's source). An image opens as an io.ReaderAt of the ISO it holds, byte for byte the ISO Dolphin would
// convert it to: Wii partitions, stored decrypted and without their hashes, are hashed and encrypted again with the
// partition's key, which the image carries. Zstandard and uncompressed images are read; the other methods RVZ
// allows (bzip2, LZMA, LZMA2) give ErrCompression. It knows nothing of armcade.
package rvz

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var (
	// ErrFormat is returned when the data is not an RVZ image armcade can read.
	ErrFormat = errors.New("rvz: not a readable RVZ image")
	// ErrCompression is returned for an RVZ image compressed with a method armcade does not read.
	ErrCompression = errors.New("rvz: compression method not supported")
)

const (
	fileHeadSize = 0x48
	discSize     = 0xDC // wia_disc_t up to and including compr_data
	partSize     = 0x30 // wia_part_t
	rawSize      = 0x18 // wia_raw_data_t
	groupSize    = 0x0C // rvz_group_t

	compressionNone = 0
	compressionZstd = 5

	sectorSize = 0x8000 // a Wii block with its hashes; the unit of disc offsets
	blockData  = 0x7C00 // a Wii block without its hashes
	blockHash  = 0x400  // the hashes heading a Wii block
	groupBlock = 64     // blocks hashed together (H2)
	groupTotal = groupBlock * sectorSize
	groupData  = groupBlock * blockData

	maxGroups     = 1 << 24
	maxExceptions = 52 * 64 * 22 // bytes of one exception list at most: every hash and padding, 22 bytes each
)

// Image is an open RVZ image. It is not safe for concurrent use.
type Image struct {
	r           io.ReaderAt
	size        int64 // of the ISO it holds
	chunk       uint64
	compression uint32
	head        [0x80]byte
	parts       []partition
	raws        []raw
	groups      []group

	last    int // the group decoded in data and exceptions, -1 for none
	data    []byte
	excepts []byte

	sealed      []byte // the last Wii hash group, encrypted
	sealedPart  int    // its partition, -1 for none
	sealedGroup uint64 // its index in the partition's data
}

type partition struct {
	key [16]byte
	pd  [2]partData
}

type partData struct{ first, sectors, group, groups uint32 }

type raw struct {
	offset, size  uint64
	group, groups uint32
}

type group struct {
	offset     int64
	size       uint32
	compressed bool
	packed     uint32
}

// Open reads the headers and tables of the RVZ image in r.
func Open(r io.ReaderAt) (*Image, error) {
	head := make([]byte, fileHeadSize+discSize)
	if err := readFull(r, head, 0); err != nil {
		return nil, err
	}
	if string(head[:4]) != "RVZ\x01" {
		return nil, ErrFormat
	}
	be := binary.BigEndian
	disc := head[fileHeadSize:]
	im := &Image{r: r, size: int64(be.Uint64(head[0x24:])), compression: be.Uint32(disc[0x04:]),
		chunk: uint64(be.Uint32(disc[0x0C:])), last: -1, sealedPart: -1}
	copy(im.head[:], disc[0x10:0x90])
	if im.compression != compressionNone && im.compression != compressionZstd {
		if im.compression > compressionZstd {
			return nil, ErrFormat
		}
		return nil, fmt.Errorf("%w: method %d", ErrCompression, im.compression)
	}
	if im.size <= 0 || !validChunk(im.chunk) {
		return nil, ErrFormat
	}

	nPart, partStride := be.Uint32(disc[0x90:]), be.Uint32(disc[0x94:])
	if nPart > 64 || (nPart > 0 && partStride == 0) || partStride > 0x1000 {
		return nil, ErrFormat
	}
	parts := make([]byte, nPart*partStride)
	if err := readFull(r, parts, int64(be.Uint64(disc[0x98:]))); err != nil {
		return nil, err
	}
	for i := range nPart {
		e := make([]byte, partSize)
		copy(e, parts[i*partStride:(i+1)*partStride])
		p := partition{}
		copy(p.key[:], e)
		for j := range 2 {
			d := e[16+16*j:]
			p.pd[j] = partData{be.Uint32(d), be.Uint32(d[4:]), be.Uint32(d[8:]), be.Uint32(d[12:])}
		}
		im.parts = append(im.parts, p)
	}

	nRaw, nGroups := be.Uint32(disc[0xB4:]), be.Uint32(disc[0xC4:])
	if nRaw > maxGroups || nGroups > maxGroups {
		return nil, ErrFormat
	}
	raws, err := im.table(int64(be.Uint64(disc[0xB8:])), be.Uint32(disc[0xC0:]), int(nRaw)*rawSize)
	if err != nil {
		return nil, err
	}
	for i := range int(nRaw) {
		e := raws[i*rawSize:]
		im.raws = append(im.raws, raw{be.Uint64(e), be.Uint64(e[8:]), be.Uint32(e[16:]), be.Uint32(e[20:])})
	}
	groups, err := im.table(int64(be.Uint64(disc[0xC8:])), be.Uint32(disc[0xD0:]), int(nGroups)*groupSize)
	if err != nil {
		return nil, err
	}
	for i := range int(nGroups) {
		e := groups[i*groupSize:]
		size := be.Uint32(e[4:])
		im.groups = append(im.groups, group{offset: int64(be.Uint32(e)) << 2, size: size & 0x7FFFFFFF,
			compressed: size&0x80000000 != 0, packed: be.Uint32(e[8:])})
	}
	return im, nil
}

// validChunk tells a chunk size RVZ allows: a power of two from 32 KiB to 2 MiB, or a multiple of 2 MiB.
func validChunk(c uint64) bool {
	if c >= sectorSize && c <= groupTotal {
		return c&(c-1) == 0
	}
	return c%groupTotal == 0 && c <= 1<<30
}

// table reads a table stored with the image's compression: size bytes once decompressed.
func (im *Image) table(offset int64, stored uint32, size int) ([]byte, error) {
	if stored > 1<<28 {
		return nil, ErrFormat
	}
	data := make([]byte, stored)
	if err := readFull(im.r, data, offset); err != nil {
		return nil, err
	}
	if im.compression == compressionZstd {
		var err error
		if data, err = unzstd(data, size); err != nil {
			return nil, err
		}
	}
	if len(data) < size {
		return nil, ErrFormat
	}
	return data[:size], nil
}

// Size is the size of the ISO the image holds.
func (im *Image) Size() int64 { return im.size }

// ReadAt reads the ISO the image holds.
func (im *Image) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ErrFormat
	}
	n := 0
	for n < len(p) {
		at := off + int64(n)
		if at >= im.size {
			return n, io.EOF
		}
		got, err := im.readSome(p[n:min(len(p), n+int(im.size-at))], uint64(at))
		n += got
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// readSome reads from at to the end of p or of the stretch of the disc holding at, whichever comes first.
func (im *Image) readSome(p []byte, at uint64) (int, error) {
	if at < uint64(len(im.head)) {
		return copy(p, im.head[at:]), nil
	}
	for i, part := range im.parts {
		for _, pd := range part.pd {
			start, end := uint64(pd.first)*sectorSize, uint64(pd.first+pd.sectors)*sectorSize
			if pd.sectors > 0 && at >= start && at < end {
				return im.readWii(p[:min(uint64(len(p)), end-at)], at, i)
			}
		}
	}
	for _, r := range im.raws {
		if r.size > 0 && at >= r.offset && at < r.offset+r.size {
			return im.readRaw(p[:min(uint64(len(p)), r.offset+r.size-at)], at, r)
		}
	}
	return 0, fmt.Errorf("%w: no data at offset %#x", ErrFormat, at)
}

// readRaw reads disc data stored as is. A stretch starts on the 32 KiB boundary before its offset: the first one
// is said to start at 0x80 but holds the disc from 0.
func (im *Image) readRaw(p []byte, at uint64, r raw) (int, error) {
	start := r.offset - r.offset%sectorSize
	size := r.offset + r.size - start
	i := (at - start) / im.chunk
	if i >= uint64(r.groups) {
		return 0, ErrFormat
	}
	inData := i * im.chunk
	data, _, err := im.decode(int(r.group)+int(i), min(im.chunk, size-inData), 0, inData)
	if err != nil {
		return 0, err
	}
	return copy(p, data[at-start-inData:]), nil
}

// decode returns group index's data (length bytes) and its hash exception lists (lists of them), unpacking RVZ's
// packed padding as generated from offset, the group's offset in its stretch of data.
func (im *Image) decode(index int, length uint64, lists int, offset uint64) ([]byte, []byte, error) {
	if index == im.last {
		return im.data, im.excepts, nil
	}
	if index >= len(im.groups) {
		return nil, nil, ErrFormat
	}
	g := im.groups[index]
	im.last = -1
	if g.size == 0 { // all zeroes, and no exceptions
		im.data, im.excepts = make([]byte, length), emptyLists(lists)
		im.last = index
		return im.data, im.excepts, nil
	}
	stored := make([]byte, g.size)
	if err := readFull(im.r, stored, g.offset); err != nil {
		return nil, nil, err
	}
	var rest []byte
	if g.compressed && im.compression == compressionZstd {
		expected := int(length)
		if g.packed != 0 {
			expected = int(g.packed)
		}
		out, err := unzstd(stored, expected+lists*maxExceptions)
		if err != nil {
			return nil, nil, fmt.Errorf("rvz: group %d: %w", index, err)
		}
		n, err := listsSize(out, lists, false)
		if err != nil {
			return nil, nil, err
		}
		im.excepts, rest = out[:n], out[n:]
	} else {
		n, err := listsSize(stored, lists, true)
		if err != nil {
			return nil, nil, err
		}
		im.excepts, rest = stored[:n], stored[n:]
	}
	data := make([]byte, length)
	if g.packed != 0 {
		if uint32(len(rest)) < g.packed {
			return nil, nil, ErrFormat
		}
		if err := unpack(data, rest[:g.packed], offset); err != nil {
			return nil, nil, fmt.Errorf("rvz: group %d: %w", index, err)
		}
	} else {
		if uint64(len(rest)) < length {
			return nil, nil, ErrFormat
		}
		copy(data, rest)
	}
	im.data, im.last = data, index
	return im.data, im.excepts, nil
}

// emptyLists is lists exception lists holding no exception.
func emptyLists(lists int) []byte { return make([]byte, 2*lists) }

// listsSize is the size of the lists exception lists at the start of data; aligned, when they are stored
// uncompressed, to the 4 bytes the data after them starts at.
func listsSize(data []byte, lists int, aligned bool) (int, error) {
	n := 0
	for range lists {
		if n+2 > len(data) {
			return 0, ErrFormat
		}
		n += 2 + int(binary.BigEndian.Uint16(data[n:]))*22
	}
	if aligned && lists > 0 {
		n = (n + 3) &^ 3
	}
	if n > len(data) {
		return 0, ErrFormat
	}
	return n, nil
}

func readFull(r io.ReaderAt, p []byte, off int64) error {
	if _, err := r.ReadAt(p, off); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return ErrFormat
		}
		return err
	}
	return nil
}
