package systems

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
)

// cartridge is a console whose games are ROM dumps, plain or archived: recognised by the first bytes of the ROM, or by
// the extension alone when its ROMs carry nothing to check. No title is read: the ones in headers are truncated
// and uppercase, so the file name gives a better one.
type cartridge struct {
	id         ID
	extensions []string
	header     int64 // the bytes from the start of a ROM that match reads; 0 when it reads none
	// match says whether rom, the first header bytes (fewer in a shorter file) of a file of size bytes whose
	// lowercase extension is ext, is a game of this console, and the code its identity is made of when it carries
	// one. nil takes every file of the console's extensions.
	match func(rom []byte, size int64, ext string) (code string, ok bool)
}

func (c cartridge) ID() ID               { return c.id }
func (c cartridge) Extensions() []string { return c.extensions }
func (c cartridge) ArchiveHeader() int64 { return c.header }

// Match reads only the header. An empty file is no game; one that is not this console's is not a match, not an
// error.
func (c cartridge) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	if size <= 0 {
		return File{}, false, nil
	}
	f := File{Path: path, System: c.id, Kind: KindGame}
	if c.match == nil {
		return f, true, nil
	}
	rom := make([]byte, min(c.header, size))
	n, err := r.ReadAt(rom, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return File{}, false, err
	}
	code, ok := c.match(rom[:n], size, strings.ToLower(filepath.Ext(path)))
	if !ok {
		return File{}, false, nil
	}
	if code != "" {
		f.Identity = identity(c.id, code)
	}
	return f, true, nil
}

// field returns the n bytes of rom at off as text, or "" when rom is shorter.
func field(rom []byte, off, n int) string {
	if len(rom) < off+n {
		return ""
	}
	return string(rom[off : off+n])
}
