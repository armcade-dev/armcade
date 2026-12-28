package rahash

import (
	"errors"
	"io"
)

// entry reads a compressed file forwards, decompressing only as far as it is asked to.
type entry struct {
	open func() (io.ReadCloser, error)
	rc   io.ReadCloser // the file opened, nil before the first read
	pos  int64         // offset of rc's next byte
	size int64
}

// Entry is an archive's file of size bytes, which open reads from its start, as an io.ReaderAt. It reads forwards,
// skipping what lies between reads, and opens the file again for a read behind the current position: a ROM's reads are
// nearly all forwards, so a large one is never decompressed whole to hash it. Not safe for concurrent use.
func Entry(open func() (io.ReadCloser, error), size int64) io.ReaderAt {
	return &entry{open: open, size: size}
}

func (e *entry) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, io.ErrUnexpectedEOF
	}
	if off >= e.size {
		return 0, io.EOF
	}
	if e.rc == nil || off < e.pos {
		if e.rc != nil {
			_ = e.rc.Close() // read only
			e.rc = nil
		}
		rc, err := e.open()
		if err != nil {
			return 0, err
		}
		e.rc, e.pos = rc, 0
	}
	if skip := off - e.pos; skip > 0 {
		n, err := io.CopyN(io.Discard, e.rc, skip)
		e.pos += n
		if err != nil {
			return 0, e.fail(err)
		}
	}
	n, err := io.ReadFull(e.rc, p)
	e.pos += int64(n)
	if err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return n, io.EOF // the file ends inside p
		}
		return n, e.fail(err)
	}
	if e.pos == e.size {
		// The checksum is told by the read after the last byte, or along with it, where ReadFull drops it.
		if _, err := io.ReadFull(e.rc, make([]byte, 1)); err != nil && !errors.Is(err, io.EOF) {
			return n, e.fail(err)
		}
	}
	return n, nil
}

// fail drops the stream after an error, so the next read reopens the file instead of continuing a broken one.
func (e *entry) fail(err error) error {
	_ = e.rc.Close() // read only
	e.rc = nil
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF // the file is shorter than its header says
	}
	return err
}
