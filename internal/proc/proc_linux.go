package proc

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// others calls each with every other process the user can read: its pid and the file it runs.
func others(each func(pid int, exe string)) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		// a process that ended, or is another user's, has no readable link
		if exe, err := os.Readlink(filepath.Join("/proc", e.Name(), "exe")); err == nil {
			each(pid, exe)
		}
	}
}

// Running reports whether another live process's executable file satisfies match.
func Running(match func(exe string) bool) bool {
	found := false
	others(func(_ int, exe string) { found = found || match(exe) })
	return found
}

// HangUp sends SIGHUP to every other process that runs the file at exe with variable ("KEY=value") in its
// environment.
func HangUp(exe, variable string) {
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved // /proc names the real path
	}
	others(func(pid int, running string) {
		if running != exe {
			return
		}
		environ, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "environ"))
		if slices.Contains(strings.Split(string(environ), "\x00"), variable) {
			_ = syscall.Kill(pid, syscall.SIGHUP)
		}
	})
}
