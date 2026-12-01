// Package cso reads CSO disc images (CISO, the compressed ISO of PSP and PS2 dumps): fixed-size blocks, each
// deflated or stored, behind an index. An image opens as an io.ReaderAt of the ISO it holds, so a file system
// reader (package iso9660) works on it as on a plain ISO. It knows nothing of armcade.
package cso

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// ErrFormat is returned when the data is not a CSO image armcade can read.
var ErrFormat = errors.New("cso: not a readable CSO image")

const (
	headerSize = 0x18
	maxBlock   = 1 << 20 // block sizes seen are 2 KiB to 16 KiB
	maxBlocks  = 1 << 23 // a dual-layer DVD in 2 KiB blocks
	notStored  = 1 << 31 // index bit: the block is stored, not deflated (version 1)
	indexMask  = ^uint32(notStored)
)

// Image is an open CSO image. It is not safe for concurrent use.
type Image struct {
	r         io.ReaderAt
	size      int64 // of the ISO it holds
	blockSize int64
	align     uint
	version   byte
	index     []uint32
	block     []byte
	blockNum  int64 // the block in block, -1 for none
}

// Open reads the header and index of the CSO in r.
func Open(r io.ReaderAt) (*Image, error) {
	h := make([]byte, headerSize)
	if _, err := r.ReadAt(h, 0); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrFormat
		}
		return nil, err
	}
	if string(h[:4]) != "CISO" {
		return nil, ErrFormat
	}
	size := int64(binary.LittleEndian.Uint64(h[8:]))
	blockSize := int64(binary.LittleEndian.Uint32(h[16:]))
	version, align := h[20], uint(h[21])
	if blockSize < 2048 || blockSize > maxBlock || blockSize&(blockSize-1) != 0 || size <= 0 || version > 2 ||
		align > 16 {
		return nil, ErrFormat
	}
	blocks := (size + blockSize - 1) / blockSize
	if blocks > maxBlocks {
		return nil, ErrFormat
	}
	raw := make([]byte, (blocks+1)*4)
	if _, err := r.ReadAt(raw, headerSize); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrFormat
		}
		return nil, err
	}
	index := make([]uint32, blocks+1)
	for i := range index {
		index[i] = binary.LittleEndian.Uint32(raw[i*4:])
	}
	return &Image{r: r, size: size, blockSize: blockSize, align: align, version: version, index: index,
		block: make([]byte, blockSize), blockNum: -1}, nil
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
		if err := im.load(at / im.blockSize); err != nil {
			return n, err
		}
		within := at % im.blockSize
		end := min(im.blockSize, im.size-(at-within))
		n += copy(p[n:], im.block[within:end])
	}
	return n, nil
}

// load reads block into the buffer, unless it is there.
func (im *Image) load(block int64) error {
	if block == im.blockNum {
		return nil
	}
	im.blockNum = -1
	start := int64(im.index[block]&indexMask) << im.align
	end := int64(im.index[block+1]&indexMask) << im.align
	if end < start || end-start > 2*im.blockSize {
		return ErrFormat
	}
	data := make([]byte, end-start)
	last := block == int64(len(im.index))-2 // the file may end before its last block is padded
	if _, err := im.r.ReadAt(data, start); err != nil && (!errors.Is(err, io.EOF) || !last) {
		return err
	}
	stored := im.index[block]&notStored != 0
	if im.version >= 2 { // version 2 stores a block whenever deflating would not make it smaller; the bit means more
		stored = int64(len(data)) >= im.blockSize
	}
	if stored {
		clear(im.block)
		copy(im.block, data)
	} else if err := inflate(im.block, data); err != nil {
		return fmt.Errorf("cso: block %d: %w", block, err)
	}
	im.blockNum = block
	return nil
}

// inflate fills out with the raw deflate stream in data (no zlib header).
func inflate(out, data []byte) error {
	z := flate.NewReader(bytes.NewReader(data))
	defer func() { _ = z.Close() }() // a reader over memory
	clear(out)
	if _, err := io.ReadFull(z, out); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return err
	}
	return nil
}
