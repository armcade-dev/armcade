package rvz

import (
	"encoding/binary"
	"fmt"
)

// RVZ packing: the pseudorandom padding of GameCube and Wii discs is stored as the 68-byte seed that generates it.

const (
	lfgK     = 521
	lfgJ     = 32
	lfgSeed  = 17
	lfgBytes = lfgK * 4
)

// lfg is the lagged Fibonacci generator of disc padding. Its words are kept as they are output: shifted (by 18, not
// 16, in their third byte) and read big-endian.
type lfg struct {
	buf [lfgK]uint32
	pos int // the next byte to output
}

func (l *lfg) seed(seed []byte) {
	for i := range lfgSeed {
		l.buf[i] = binary.BigEndian.Uint32(seed[i*4:])
	}
	for i := lfgSeed; i < lfgK; i++ {
		l.buf[i] = l.buf[i-17]<<23 ^ l.buf[i-16]>>9 ^ l.buf[i-1]
	}
	for i, x := range l.buf {
		l.buf[i] = x&0xFF00FFFF | x>>2&0x00FF0000
	}
	for range 4 {
		l.forward()
	}
	l.pos = 0
}

func (l *lfg) forward() {
	for i := range lfgJ {
		l.buf[i] ^= l.buf[i+lfgK-lfgJ]
	}
	for i := lfgJ; i < lfgK; i++ {
		l.buf[i] ^= l.buf[i-lfgJ]
	}
}

// skip advances n bytes.
func (l *lfg) skip(n int) {
	l.pos += n
	for l.pos >= lfgBytes {
		l.forward()
		l.pos -= lfgBytes
	}
}

// fill writes the next len(out) bytes.
func (l *lfg) fill(out []byte) {
	for i := range out {
		out[i] = byte(l.buf[l.pos/4] >> (24 - 8*(l.pos%4)))
		l.skip(1)
	}
}

// unpack decodes RVZ-packed data into out: runs of stored bytes, and runs of padding given by their seed, generated
// from offset (the data's offset in its stretch of disc), which padding is aligned to 32 KiB of.
func unpack(out, packed []byte, offset uint64) error {
	var l lfg
	n := 0
	for n < len(out) {
		if len(packed) < 4 {
			return fmt.Errorf("%w: packed data ends early", ErrFormat)
		}
		size := binary.BigEndian.Uint32(packed)
		packed = packed[4:]
		run := int(min(uint64(size&0x7FFFFFFF), uint64(len(out)-n)))
		if size&0x80000000 != 0 {
			if len(packed) < lfgSeed*4 {
				return fmt.Errorf("%w: packed seed ends early", ErrFormat)
			}
			l.seed(packed[:lfgSeed*4])
			packed = packed[lfgSeed*4:]
			l.skip(int(offset % sectorSize))
			l.fill(out[n : n+run])
		} else {
			if len(packed) < run {
				return fmt.Errorf("%w: packed data ends early", ErrFormat)
			}
			copy(out[n:], packed[:run])
			packed = packed[run:]
		}
		n += run
		offset += uint64(run)
	}
	return nil
}
