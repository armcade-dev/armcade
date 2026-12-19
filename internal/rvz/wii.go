package rvz

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha1" //nolint:gosec // the Wii's own disc hashes, rebuilt as the console checks them
	"encoding/binary"
	"fmt"
)

// A Wii partition's data is stored decrypted, 0x7C00 bytes for each 0x8000-byte block of the disc, without the 0x400
// bytes of hashes heading each block. The disc is rebuilt 64 blocks at a time (2 MiB): each block's 31 H0 hashes,
// each eight blocks' H1 hashes, the 64 blocks' H2 hashes, then the stored exceptions to them; each block's hashes
// are encrypted with the partition's key from a zero IV, and its data from bytes 0x3D0-0x3DF of them.

// Offsets in a block's hashes.
const (
	h1At = 0x280
	h2At = 0x340
	ivAt = 0x3D0
)

// readWii reads disc data of partition index, which at lies in.
func (im *Image) readWii(p []byte, at uint64, index int) (int, error) {
	part := im.parts[index]
	start := uint64(part.pd[0].first) * sectorSize
	g := (at - start) / groupTotal
	if im.sealedPart != index || im.sealedGroup != g || im.sealed == nil {
		if err := im.seal(index, g); err != nil {
			return 0, err
		}
	}
	return copy(p, im.sealed[at-start-g*groupTotal:]), nil
}

// seal rebuilds hash group g of partition index, encrypted, into im.sealed.
func (im *Image) seal(index int, g uint64) error {
	im.sealedPart = -1
	part := im.parts[index]
	total := uint64(part.pd[0].sectors) * blockData
	if part.pd[1].sectors > 0 {
		total = uint64(part.pd[1].first-part.pd[0].first+part.pd[1].sectors) * blockData
	}
	data := make([]byte, groupData)
	hashes := make([]byte, groupBlock*blockHash)
	var excepts []exception
	for b := range uint64(groupBlock) {
		at := g*groupData + b*blockData
		if at+blockData > total {
			continue // past the partition's end: zeroes
		}
		got, err := im.readDecrypted(data[b*blockData:(b+1)*blockData], at, part, &excepts)
		if err != nil {
			return err
		}
		if got != blockData {
			return fmt.Errorf("%w: partition %d ends inside a block", ErrFormat, index)
		}
	}
	hashGroup(hashes, data)
	for _, e := range excepts {
		block, in := int(e.offset)/blockHash, int(e.offset)%blockHash
		if block >= groupBlock || in+sha1.Size > blockHash {
			return fmt.Errorf("%w: hash exception at %#x", ErrFormat, e.offset)
		}
		copy(hashes[block*blockHash+in:], e.hash[:])
	}
	c, err := aes.NewCipher(part.key[:])
	if err != nil {
		return err
	}
	if im.sealed == nil {
		im.sealed = make([]byte, groupTotal)
	}
	zero := make([]byte, aes.BlockSize)
	for b := range groupBlock {
		out := im.sealed[b*sectorSize : (b+1)*sectorSize]
		cipher.NewCBCEncrypter(c, zero).CryptBlocks(out[:blockHash], hashes[b*blockHash:(b+1)*blockHash])
		cipher.NewCBCEncrypter(c, out[ivAt:ivAt+aes.BlockSize]).
			CryptBlocks(out[blockHash:], data[b*blockData:(b+1)*blockData])
	}
	im.sealedPart, im.sealedGroup = index, g
	return nil
}

// hashGroup writes the hashes of 64 blocks of data, 0x400 bytes for each.
func hashGroup(hashes, data []byte) {
	for b := range groupBlock {
		h := hashes[b*blockHash:]
		for j := range 31 {
			sum := sha1.Sum(data[b*blockData+j*0x400 : b*blockData+(j+1)*0x400])
			copy(h[j*sha1.Size:], sum[:])
		}
	}
	for s := range groupBlock / 8 { // H1: each block's H0, in each block of its eight
		var h1 [8 * sha1.Size]byte
		for i := range 8 {
			b := s*8 + i
			sum := sha1.Sum(hashes[b*blockHash : b*blockHash+31*sha1.Size])
			copy(h1[i*sha1.Size:], sum[:])
		}
		for i := range 8 {
			copy(hashes[(s*8+i)*blockHash+h1At:], h1[:])
		}
	}
	var h2 [8 * sha1.Size]byte // H2: each eight blocks' H1, in every block
	for s := range groupBlock / 8 {
		sum := sha1.Sum(hashes[s*8*blockHash+h1At : s*8*blockHash+h1At+8*sha1.Size])
		copy(h2[s*sha1.Size:], sum[:])
	}
	for b := range groupBlock {
		copy(hashes[b*blockHash+h2At:], h2[:])
	}
}

// exception replaces 20 bytes of a hash group's hashes, at offset among them.
type exception struct {
	offset uint16
	hash   [sha1.Size]byte
}

// readDecrypted reads the partition's decrypted data at at, from the chunk holding it, and adds the chunk's hash
// exceptions to excepts the first time it is read for the group.
func (im *Image) readDecrypted(p []byte, at uint64, part partition, excepts *[]exception) (int, error) {
	chunk := im.chunk * blockData / sectorSize
	for _, pd := range part.pd {
		start := uint64(pd.first-part.pd[0].first) * blockData
		size := uint64(pd.sectors) * blockData
		if pd.sectors == 0 || at < start || at >= start+size {
			continue
		}
		i := (at - start) / chunk
		if i >= uint64(pd.groups) {
			return 0, ErrFormat
		}
		inData := i * chunk
		lists := max(1, int(chunk/groupData))
		first := im.last != int(pd.group)+int(i)
		data, listed, err := im.decode(int(pd.group)+int(i), min(chunk, size-inData), lists, inData)
		if err != nil {
			return 0, err
		}
		within := at - start - inData
		if first || within%groupData == 0 {
			extra := uint16(inData % groupData / blockData * blockHash)
			if err := readExceptions(excepts, listed, int(within/groupData), extra); err != nil {
				return 0, err
			}
		}
		return copy(p, data[within:]), nil
	}
	return 0, fmt.Errorf("%w: no partition data at %#x", ErrFormat, at)
}

// readExceptions adds list index of the exception lists in data, its offsets moved by extra.
func readExceptions(excepts *[]exception, data []byte, index int, extra uint16) error {
	n := 0
	for range index {
		if n+2 > len(data) {
			return ErrFormat
		}
		n += 2 + int(binary.BigEndian.Uint16(data[n:]))*22
	}
	if n+2 > len(data) {
		return ErrFormat
	}
	count := int(binary.BigEndian.Uint16(data[n:]))
	n += 2
	if n+count*22 > len(data) {
		return ErrFormat
	}
	for range count {
		e := exception{offset: binary.BigEndian.Uint16(data[n:]) + extra}
		copy(e.hash[:], data[n+2:n+22])
		*excepts = append(*excepts, e)
		n += 22
	}
	return nil
}
