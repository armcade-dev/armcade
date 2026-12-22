package proc

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// Open file description locks (fcntl(2), F_OFD_GETLK and F_OFD_SETLK, which syscall does not name; the same
// numbers on every architecture). Like flock's, a lock belongs to the open file and not to the process's number,
// so it ends when the file is closed, however the process ends, and nothing a process starts holds it (the file
// is close-on-exec). Unlike flock's, one can be asked for without being taken.
const (
	ofdGetLock = 36
	ofdSetLock = 37
)

// whole is a lock of kind on a whole file.
func whole(kind int16) *syscall.Flock_t { return &syscall.Flock_t{Type: kind, Whence: io.SeekStart} }

// Lock takes the lock on the file at path, made when missing, or fails with ErrLocked when another holds it.
func Lock(path string) (*FileLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.FcntlFlock(f.Fd(), ofdSetLock, whole(syscall.F_WRLCK)); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EACCES) {
			return nil, ErrLocked
		}
		return nil, &os.PathError{Op: "lock", Path: path, Err: err}
	}
	return &FileLock{f}, nil
}

// Locked reports whether the file at path is locked, without taking its lock: asking never makes another's Lock
// fail. A file that is not there is not locked.
func Locked(path string) (bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	lock := whole(syscall.F_WRLCK)
	if err := syscall.FcntlFlock(f.Fd(), ofdGetLock, lock); err != nil {
		return false, &os.PathError{Op: "lock", Path: path, Err: err}
	}
	return lock.Type != syscall.F_UNLCK, nil
}
