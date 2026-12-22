//go:build !linux

package proc

import "os/exec"

// Start fails with ErrUnavailable: groups are made on Linux only.
func Start(Group, *exec.Cmd) error { return ErrUnavailable }

// Active reports no group, as none can be started.
func Active(string) (bool, error) { return false, nil }

// Stop has nothing to stop.
func Stop(string) error { return nil }

// Running finds no process: there is no way here to tell what the others run.
func Running(func(exe string) bool) bool { return false }

// Commands finds no process either.
func Commands(func(args []string) bool) bool { return false }

// HangUp reaches no process, as Running finds none.
func HangUp(string, string) {}
