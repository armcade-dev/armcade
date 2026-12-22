package systems

import (
	"errors"
	"io"
	"io/fs"

	"github.com/armcade-dev/armcade/internal/iso9660"
)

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

// readError returns err when it is a failure to read the disc, nil when it says the disc lacks the file or is damaged.
func readError(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, iso9660.ErrFormat) {
		return nil
	}
	return err
}
