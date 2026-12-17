package rahash

import (
	"archive/zip"
	"errors"
	"io"
)

// zipEntry reads a zip entry forwards, inflating only as far as it is asked to.
type zipEntry struct {
	f    *zip.File
	rc   io.ReadCloser // the entry opened, nil before the first read
	pos  int64         // offset of rc's next byte
	size int64
}

// ZipEntry is f as an io.ReaderAt and its size. It reads the entry forwards through f.Open, skipping what lies
// between reads, and reopens it for a read behind the current position: a ROM's reads are nearly all forwards, so a
// large entry is never inflated whole to hash it. Not safe for concurrent use.
func ZipEntry(f *zip.File) (io.ReaderAt, int64) {
	size := int64(f.UncompressedSize64)
	return &zipEntry{f: f, size: size}, size
}

func (z *zipEntry) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, io.ErrUnexpectedEOF
	}
	if off >= z.size {
		return 0, io.EOF
	}
	if z.rc == nil || off < z.pos {
		if z.rc != nil {
			_ = z.rc.Close() // read only
			z.rc = nil
		}
		rc, err := z.f.Open()
		if err != nil {
			return 0, err
		}
		z.rc, z.pos = rc, 0
	}
	if skip := off - z.pos; skip > 0 {
		n, err := io.CopyN(io.Discard, z.rc, skip)
		z.pos += n
		if err != nil {
			return 0, z.fail(err)
		}
	}
	n, err := io.ReadFull(z.rc, p)
	z.pos += int64(n)
	if err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return n, io.EOF // the entry ends inside p
		}
		return n, z.fail(err)
	}
	return n, nil
}

// fail drops the stream after an error, so the next read reopens the entry instead of continuing a broken one.
func (z *zipEntry) fail(err error) error {
	_ = z.rc.Close() // read only
	z.rc = nil
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF // the entry is shorter than its header says
	}
	return err
}
