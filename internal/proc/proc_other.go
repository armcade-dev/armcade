//go:build !linux

package proc

// Running finds no process: there is no way here to tell what the others run.
func Running(func(exe string) bool) bool { return false }

// HangUp reaches no process, as Running finds none.
func HangUp(string, string) {}
