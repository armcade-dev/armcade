//go:build !linux

package proc

// Lock fails with ErrUnavailable: files are locked on Linux only.
func Lock(string) (*FileLock, error) { return nil, ErrUnavailable }

// Locked reports no lock, as none can be taken.
func Locked(string) (bool, error) { return false, nil }
