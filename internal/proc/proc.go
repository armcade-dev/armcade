// Package proc runs programs in groups the operating system tracks: whatever a program starts, however it
// detaches, stays in its group until it ends, and a group stops as one. All that differs per operating system about
// running programs lives here; the package knows nothing of what the programs are.
package proc

import (
	"errors"
	"time"
)

// Group names a group: unique among running ones, of [a-z0-9-]. Starting a second with a running one's name fails.
type Group struct {
	Name        string // "armcade-prepare-banana-native"
	Description string // free text for whoever lists processes; never parsed
	// Grace is how long the group's processes are given to end, once asked to by Stop, before they are killed; 0 for
	// the system's own.
	Grace time.Duration
}

var (
	// ErrUnavailable: this machine cannot make groups (it has no user service manager, or it does not answer).
	ErrUnavailable = errors.New("cannot run programs in groups here")
	// ErrRunning: a group of that name runs.
	ErrRunning = errors.New("a group of that name is running")
	// ErrLocked: another holds the file's lock.
	ErrLocked = errors.New("the file is locked")
)
