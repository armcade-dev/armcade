// Package imagefs is what the file systems of disc images share: an fs.FS over an io.ReaderAt, given how the format
// lists a directory. It knows nothing of armcade.
//
// Names are matched without case, as consoles do. Files are io.ReaderAt and io.Seeker too; one the image ends before
// reads as io.ErrUnexpectedEOF. Sizes are the image's word: check Stat before reading a whole file of an untrusted one.
package imagefs

import (
	"errors"
	"io"
	"io/fs"
	"slices"
	"strings"
	"time"
	"unicode"
)

// maxDepth bounds a path, as a damaged image's directories may nest without end. A directory holding itself or one
// above it is left out besides; a walk of an untrusted image still needs a limit of its own, as its directories may
// share their data.
const maxDepth = 16

var errTooDeep = errors.New("directories nested too deep")

// Entry is a file or directory of an image: where its data is, in bytes.
type Entry struct {
	Name         string
	Offset, Size int64
	Dir          bool
}

// FS is the file system of the image R.
type FS struct {
	R    io.ReaderAt
	Root Entry
	// List returns the entries of a directory, in a new slice. With an error, those read before it.
	List func(dir Entry) ([]Entry, error)
}

// Open opens the file or directory at name, a path as fs.ValidPath wants it.
func (f *FS) Open(name string) (fs.File, error) {
	e, above, err := f.find(name)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	if !e.Dir {
		return &file{io.NewSectionReader(whole{f.R}, e.Offset, e.Size), info{e}}, nil
	}
	d := &dir{info: info{e}, path: name, err: errTooDeep}
	if len(above) < maxDepth {
		var entries []Entry
		entries, d.err = f.list(e, above)
		d.entries = listed(entries)
	}
	return d, nil
}

// find returns the entry at name, and where the directories above it are.
func (f *FS) find(name string) (e Entry, above []int64, err error) {
	if !fs.ValidPath(name) {
		return Entry{}, nil, fs.ErrInvalid
	}
	cur := f.Root
	cur.Name = "."
	if name == "." {
		return cur, nil, nil
	}
	parts := strings.Split(name, "/")
	if len(parts) > maxDepth {
		return Entry{}, nil, errTooDeep
	}
	for _, part := range parts {
		if !cur.Dir {
			return Entry{}, nil, fs.ErrNotExist
		}
		entries, err := f.list(cur, above)
		i := slices.IndexFunc(entries, func(e Entry) bool { return strings.EqualFold(e.Name, part) })
		if i < 0 {
			if err != nil {
				return Entry{}, nil, err
			}
			return Entry{}, nil, fs.ErrNotExist
		}
		above = append(above, cur.Offset)
		cur = entries[i]
	}
	return cur, above, nil
}

// list returns the entries of dir but the directories that are dir itself or one above it, by where their data is.
func (f *FS) list(dir Entry, above []int64) ([]Entry, error) {
	entries, err := f.List(dir)
	return slices.DeleteFunc(entries, func(e Entry) bool {
		return e.Dir && e.Size > 0 && (e.Offset == dir.Offset || slices.Contains(above, e.Offset))
	}), err
}

// listed returns the entries Open can reach by their name: not those whose name is no path element, nor a second one
// of the same name.
func listed(entries []Entry) []fs.DirEntry {
	seen := make(map[string]bool, len(entries))
	list := make([]fs.DirEntry, 0, len(entries))
	for _, e := range entries {
		key := fold(e.Name)
		if e.Name == "." || !fs.ValidPath(e.Name) || strings.Contains(e.Name, "/") || seen[key] {
			continue
		}
		seen[key] = true
		list = append(list, fs.FileInfoToDirEntry(info{e}))
	}
	return list
}

// fold returns the same string for the names strings.EqualFold finds equal.
func fold(name string) string {
	return strings.Map(func(r rune) rune {
		least := r
		for o := unicode.SimpleFold(r); o != r; o = unicode.SimpleFold(o) {
			least = min(least, o)
		}
		return least
	}, name)
}

// whole reads R knowing the data asked for should be there: the image ending first is not the end of a file.
type whole struct{ r io.ReaderAt }

func (w whole) ReadAt(p []byte, off int64) (int, error) {
	n, err := w.r.ReadAt(p, off)
	if n == len(p) {
		return n, nil
	}
	if errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

type file struct {
	*io.SectionReader
	info info
}

func (f *file) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *file) Close() error               { return nil }

type dir struct {
	info    info
	path    string
	entries []fs.DirEntry // left to read
	err     error         // what stopped the listing, given after entries
}

func (d *dir) Stat() (fs.FileInfo, error) { return d.info, nil }
func (d *dir) Close() error               { return nil }

func (d *dir) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.path, Err: errors.New("is a directory")}
}

// ReadDir is fs.ReadDirFile's.
func (d *dir) ReadDir(n int) ([]fs.DirEntry, error) {
	if n <= 0 || n > len(d.entries) {
		if n > 0 && len(d.entries) == 0 && d.err == nil {
			return nil, io.EOF
		}
		n = len(d.entries)
	}
	read := d.entries[:n:n]
	d.entries = d.entries[n:]
	if len(d.entries) == 0 && d.err != nil {
		return read, &fs.PathError{Op: "readdir", Path: d.path, Err: d.err}
	}
	return read, nil
}

// info is an entry's fs.FileInfo. Images are read-only, and their dates are not read.
type info struct{ e Entry }

func (i info) Name() string       { return i.e.Name }
func (i info) Size() int64        { return i.e.Size }
func (i info) ModTime() time.Time { return time.Time{} }
func (i info) IsDir() bool        { return i.e.Dir }
func (i info) Sys() any           { return nil }

func (i info) Mode() fs.FileMode {
	if i.e.Dir {
		return fs.ModeDir | 0o555
	}
	return 0o444
}
