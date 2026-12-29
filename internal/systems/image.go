package systems

import (
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/chd"
	"github.com/armcade-dev/armcade/internal/cso"
	"github.com/armcade-dev/armcade/internal/cue"
	"github.com/armcade-dev/armcade/internal/iso9660"
	"github.com/armcade-dev/armcade/internal/xdvdfs"
)

// matchImage calls match with the disc the image at path holds, whatever its container (told by the extension: a
// BIN/CUE, a CHD, a CSO or, any other, the plain disc r is). An image that is not what its extension says is no match.
func matchImage(r io.ReaderAt, path string, match func(disc io.ReaderAt, path string) (File, bool, error)) (
	File, bool, error) {
	var err error
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cue":
		var d *cue.Disc
		if d, err = cue.Open(path); err == nil {
			defer d.Close()
			r = d
		}
	case ".chd":
		var d *chd.Disc
		if d, err = chd.Open(path); err == nil {
			defer d.Close()
			r = d
		}
	case ".cso":
		r, err = cso.Open(r)
	}
	if errors.Is(err, cue.ErrFormat) || errors.Is(err, chd.ErrFormat) || errors.Is(err, cso.ErrFormat) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	return match(r, path)
}

// sheetTracks returns the parts of the image at path that a BIN/CUE's sheet names: its track files (cue.Files).
// Nil for any other image.
func sheetTracks(path string) ([]string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".cue") {
		return nil, nil
	}
	return cue.Files(path)
}

// discStart reads the first n bytes of disc; ok is false when it is shorter.
func discStart(disc io.ReaderAt, n int) (start []byte, ok bool, err error) {
	start = make([]byte, n)
	if _, err := disc.ReadAt(start, 0); errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	return start, true, nil
}

// readSmall reads the file name of a disc whole; ok is false when the disc holds no such file, it is over limit bytes
// (the files read here are small, so a big one is not what is wanted) or the disc is damaged.
func readSmall(disc fs.FS, name string, limit int64) (data []byte, ok bool, err error) {
	f, err := disc.Open(name)
	if err != nil {
		return nil, false, readError(err)
	}
	defer func() { _ = f.Close() }() // read only
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, false, err
	}
	data, err = io.ReadAll(f)
	return data, err == nil, readError(err)
}

// randomFile is a file read in parts, anywhere in it.
type randomFile interface {
	fs.File
	io.ReaderAt
}

// openFile opens the file name of a disc; ok is false when the disc holds no such file, it is a directory or the
// disc is damaged.
func openFile(disc fs.FS, name string) (f randomFile, ok bool, err error) {
	opened, err := disc.Open(name)
	if err != nil {
		return nil, false, readError(err)
	}
	f, ok = opened.(randomFile)
	if !ok { // a directory
		_ = opened.Close()
	}
	return f, ok, nil
}

// readError returns err when it is a failure to read the disc, nil when it says the disc lacks the file or is damaged.
func readError(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, iso9660.ErrFormat) ||
		errors.Is(err, xdvdfs.ErrFormat) {
		return nil
	}
	return err
}
