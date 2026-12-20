// Package gcdisc reads the header of a GameCube or Wii disc from a dump in any format Dolphin reads: plain (ISO,
// GCM, NKit), RVZ and WIA (which keep a copy of the header), GCZ, WBFS and CISO. It reads only the header, never
// the disc, and knows nothing of armcade. The format is told by its signature, not the file name.
package gcdisc

import (
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"regexp"
)

// ErrFormat is returned when the data is not a GameCube or Wii disc in a known format.
var ErrFormat = errors.New("gcdisc: not a GameCube or Wii disc")

// Console is the console a disc is for.
type Console int

// The consoles, told apart by the disc header's magic word.
const (
	GameCube Console = iota + 1
	Wii
)

// Header is what armcade reads of a disc header.
type Header struct {
	Console Console
	GameID  string // 6 characters, game code and maker ("GALE01"); "" when the header holds none
	Disc    int    // the disc's number in its game, from 1: every disc of a game has its game ID
}

// The disc header: the game ID at 0, the disc number (from 0) at 6, a magic word at 0x18 (Wii) or 0x1C (GameCube).
const (
	headerSize    = 0x80
	discAt        = 6
	wiiMagicAt    = 0x18
	wiiMagic      = 0x5D1C9EA3
	gameCubeAt    = 0x1C
	gameCubeMagic = 0xC2339F3D
)

var gameID = regexp.MustCompile(`^[0-9A-Z]{6}$`)

// Read returns the header of the disc dumped in r.
func Read(r io.ReaderAt, size int64) (Header, error) {
	raw, err := rawHeader(r, size)
	if err != nil {
		return Header{}, err
	}
	var h Header
	switch {
	case binary.BigEndian.Uint32(raw[wiiMagicAt:]) == wiiMagic:
		h.Console = Wii
	case binary.BigEndian.Uint32(raw[gameCubeAt:]) == gameCubeMagic:
		h.Console = GameCube
	default:
		return Header{}, ErrFormat
	}
	if id := string(raw[:6]); gameID.MatchString(id) {
		h.GameID = id
	}
	h.Disc = int(raw[discAt]) + 1
	return h, nil
}

// rawHeader finds the disc header in the dump's format.
func rawHeader(r io.ReaderAt, size int64) ([]byte, error) {
	sig := make([]byte, 12)
	if err := readAt(r, sig, 0); err != nil {
		return nil, err
	}
	switch {
	case string(sig[:4]) == "WIA\x01" || string(sig[:4]) == "RVZ\x01":
		return headerAt(r, 0x48+0x10) // header 1 (0x48 bytes), then header 2: four u32 before the disc header
	case string(sig[:4]) == "CISO":
		return headerAt(r, 0x8000) // the block map, then the disc
	case string(sig[:4]) == "WBFS":
		return headerAt(r, 1<<min(sig[8], 31)) // the first hard disk sector holds the WBFS header; the disc follows
	case binary.LittleEndian.Uint32(sig) == 0xB10BC001:
		return gczHeader(r, size)
	}
	return headerAt(r, 0)
}

func headerAt(r io.ReaderAt, off int64) ([]byte, error) {
	h := make([]byte, headerSize)
	return h, readAt(r, h, off)
}

// gczHeader reads the disc header from the first block of a GCZ: a 32-byte header (magic, sub type, compressed
// size, disc size, block size, block count), a u64 offset per block (top bit set when stored uncompressed), a u32
// hash per block, then the blocks, zlib-compressed.
func gczHeader(r io.ReaderAt, size int64) ([]byte, error) {
	head := make([]byte, 40) // the header and the first block's offset
	if err := readAt(r, head, 0); err != nil {
		return nil, err
	}
	const uncompressed = 1 << 63
	blocks := int64(binary.LittleEndian.Uint32(head[28:]))
	first := binary.LittleEndian.Uint64(head[32:])
	data, offset := 32+blocks*12, first&^uncompressed
	if blocks == 0 || data > size || offset > uint64(size-data) {
		return nil, ErrFormat
	}
	start := data + int64(offset)
	if first&uncompressed != 0 {
		return headerAt(r, start)
	}
	src := &ioErrors{r: io.NewSectionReader(r, start, size-start)}
	h := make([]byte, headerSize)
	z, err := zlib.NewReader(src)
	if err == nil {
		_, err = io.ReadFull(z, h)
	}
	switch {
	case src.err != nil:
		return nil, src.err // the disk failed
	case err != nil:
		return nil, ErrFormat // the data is not zlib
	}
	return h, nil
}

// ioErrors keeps the reader's own failures apart from what zlib makes of the data.
type ioErrors struct {
	r   io.Reader
	err error
}

func (e *ioErrors) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		e.err = err
	}
	return n, err
}

// readAt fills buf from r at off. A short read means the data is not what was expected (ErrFormat); any other
// failure is an I/O error.
func readAt(r io.ReaderAt, buf []byte, off int64) error {
	if off < 0 {
		return ErrFormat
	}
	_, err := r.ReadAt(buf, off)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return ErrFormat
	}
	return err
}
