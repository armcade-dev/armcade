package proc

import (
	"io"
	"os"
)

// FileLock is the lock of a file, held by this process alone until Unlock, or until the process ends, however it
// does: it says a process is alive. Its holder may leave a note in the file, which outlives it, for the next.
type FileLock struct{ f *os.File }

// maxNote is the most of a note that is read.
const maxNote = 1 << 20

// Unlock gives the lock back; what is noted in its file stays.
func (l *FileLock) Unlock() { _ = l.f.Close() } // closing unlocks

// Note returns what the file holds: what the last holder to write a note left.
func (l *FileLock) Note() ([]byte, error) { return io.ReadAll(io.NewSectionReader(l.f, 0, maxNote)) }

// SetNote makes note what the file holds.
func (l *FileLock) SetNote(note []byte) error {
	if err := l.f.Truncate(0); err != nil {
		return err
	}
	_, err := l.f.WriteAt(note, 0)
	return err
}
