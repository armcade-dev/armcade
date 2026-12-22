package proc

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// A group is a scope of the user's systemd: a control group, which a process cannot leave by starting a session or
// losing its parent, and which systemd stops as one. systemd is asked through its own commands.

var groupName = regexp.MustCompile(`^[a-z0-9-]+$`)

// maxExtraFiles is how many ExtraFiles a command started in a group may bring: the shell that starts it names a
// file descriptor with one digit, and three are taken after them.
const maxExtraFiles = 4

// Start starts cmd (its Path, Args but for the first, Env, Dir, Stdin, Stdout, Stderr and ExtraFiles honoured) in a
// new group g, and returns once the group exists and cmd runs in it; the caller Waits on cmd as usual, for the
// program's own status. A program that cannot be executed ends as a shell says it: 126 or 127.
func Start(g Group, cmd *exec.Cmd) error {
	if !groupName.MatchString(g.Name) {
		return fmt.Errorf("group name %q: want [a-z0-9-]", g.Name)
	}
	if cmd.Err != nil {
		return cmd.Err
	}
	if len(cmd.ExtraFiles) > maxExtraFiles {
		return fmt.Errorf("a program in a group takes %d extra files at most", maxExtraFiles)
	}
	systemdRun, err := exec.LookPath("systemd-run")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	// systemd-run moves itself into the scope and becomes the program, which so stays cmd's process. It fails with
	// a status the program may end with too, so the program is started by a shell that first says, through a pipe,
	// that the scope is there. Until then standard error is another pipe, for systemd-run's reason; the caller's
	// is kept aside and given back to the program.
	okR, okW, err := os.Pipe()
	if err != nil {
		return err
	}
	defer func() { _ = okR.Close() }()
	whyR, whyW, err := os.Pipe()
	if err != nil {
		_ = okW.Close()
		return err
	}
	defer func() { _ = whyR.Close() }()
	ok, why := strconv.Itoa(3+len(cmd.ExtraFiles)), strconv.Itoa(4+len(cmd.ExtraFiles))
	kept := strconv.Itoa(5 + len(cmd.ExtraFiles))
	env, defaulted := withRuntimeDir(cmd.Env)
	inside := "echo ok >&" + ok + "; exec " + ok + ">&- 2>&" + kept + " " + kept + ">&-; "
	if defaulted {
		inside += "unset XDG_RUNTIME_DIR; " // only systemd-run needed it
	}
	args := []string{"sh", "-c", "exec " + kept + ">&2 2>&" + why + " " + why + ">&-; exec \"$@\"", "sh",
		systemdRun, "--user", "--scope", "--collect", "--quiet",
		"--expand-environment=no", // the program's arguments as they are (systemd 254 on; 262 expands them without)
		"--unit=" + g.Name}
	if g.Description != "" {
		// systemd expands nothing in it (checked: 259, 262), and takes no text that is not UTF-8, as a path may be
		args = append(args, "--description="+strings.ToValidUTF8(g.Description, "?"))
	}
	if g.Grace > 0 {
		args = append(args, "--property=TimeoutStopSec="+strconv.FormatInt(max(g.Grace.Milliseconds(), 1), 10)+"ms")
	}
	args = append(args, "--", shell, "-c", inside+`exec "$@"`, "sh", cmd.Path)
	cmd.Args = append(args, cmd.Args[min(1, len(cmd.Args)):]...)
	cmd.Path, cmd.Env = shell, env
	cmd.ExtraFiles = append(slices.Clone(cmd.ExtraFiles), okW, whyW)
	err = cmd.Start()
	_, _ = okW.Close(), whyW.Close()
	if err != nil {
		return err
	}
	said, _ := io.ReadAll(okR) // ends when the shell in the scope closed it, or systemd-run ended without one
	if string(said) == "ok\n" {
		return nil
	}
	reason, _ := io.ReadAll(whyR)
	_ = cmd.Wait()
	if active, err := Active(g.Name); err == nil && active {
		return fmt.Errorf("%w: %s", ErrRunning, g.Name)
	}
	return fmt.Errorf("%w: %s", ErrUnavailable, strings.TrimSpace(string(reason)))
}

const shell = "/bin/sh"

// withRuntimeDir returns env (nil: this process's) with XDG_RUNTIME_DIR, where the user's systemd is found, at its
// usual place when it has none, and whether it was added.
func withRuntimeDir(env []string) ([]string, bool) {
	if env == nil {
		env = os.Environ()
	}
	for _, kv := range env {
		if dir, ok := strings.CutPrefix(kv, "XDG_RUNTIME_DIR="); ok && dir != "" {
			return env, false
		}
	}
	return append(slices.Clone(env), "XDG_RUNTIME_DIR=/run/user/"+strconv.Itoa(os.Getuid())), true
}

// systemctl runs the user's systemctl, returning what it printed and its error.
func systemctl(args ...string) (stdout, stderr string, err error) {
	cmd := exec.Command("systemctl", append([]string{"--user"}, args...)...)
	cmd.Env, _ = withRuntimeDir(nil)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return strings.TrimSpace(out.String()), strings.TrimSpace(errOut.String()), err
}

// Active reports whether any process of the group named name still runs.
func Active(name string) (bool, error) {
	state, why, err := systemctl("is-active", name+".scope")
	switch state { // is-active's status is not 0 for most of them
	case "active", "activating", "deactivating", "reloading", "refreshing":
		return true, nil
	case "inactive", "failed":
		return false, nil
	}
	return false, fmt.Errorf("%w: %s", ErrUnavailable, strings.Join([]string{state, why, fmt.Sprint(err)}, " "))
}

// notLoaded is systemctl's status for a unit systemd does not have.
const notLoaded = 5

// Stop ends every process of the group named name and returns once none runs: they are asked to end, and killed
// after the group's Grace. A group that is not there is stopped.
func Stop(name string) error {
	_, why, err := systemctl("stop", name+".scope")
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == notLoaded {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot stop the group %s: %s (%w)", name, why, err)
	}
	return nil
}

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

// Commands reports whether another live process's command line, argument by argument, satisfies match: what tells
// apart the programs an interpreter runs, which all run the same file.
func Commands(match func(args []string) bool) bool {
	found := false
	others(func(pid int, _ string) {
		if found {
			return
		}
		line, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
		if err != nil || len(line) == 0 {
			return
		}
		found = match(strings.Split(strings.TrimSuffix(string(line), "\x00"), "\x00"))
	})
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
