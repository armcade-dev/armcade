package systemstest

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"slices"
)

// CSO returns img as a version 1 CSO of 2 KiB blocks: blocks of zeros deflated, the others stored, as tools do
// for blocks that would not shrink.
func CSO(img []byte) []byte {
	const block = 2048
	blocks := (len(img) + block - 1) / block
	h := make([]byte, 0x18)
	copy(h, "CISO")
	binary.LittleEndian.PutUint32(h[4:], 0x18)
	binary.LittleEndian.PutUint64(h[8:], uint64(len(img)))
	binary.LittleEndian.PutUint32(h[16:], block)
	h[20] = 1
	index := make([]byte, 4*(blocks+1))
	var data []byte
	at := len(h) + len(index)
	for i := range blocks {
		b := make([]byte, block)
		copy(b, img[i*block:])
		pos := uint32(at + len(data))
		if bytes.Count(b, []byte{0}) == block {
			var z bytes.Buffer
			w, _ := flate.NewWriter(&z, flate.BestCompression)
			_, _ = w.Write(b)
			_ = w.Close()
			data = append(data, z.Bytes()...)
		} else {
			pos |= 1 << 31
			data = append(data, b...)
		}
		binary.LittleEndian.PutUint32(index[i*4:], pos)
	}
	binary.LittleEndian.PutUint32(index[blocks*4:], uint32(at+len(data)))
	return slices.Concat(h, index, data)
}
