package run

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Supervise starts a mounted build (catalog.RunTypeMounted) and exits with its status once it is done; it returns only
// when the build cannot start. See supervise.
func Supervise(argv0 string, argv, envv []string) error {
	code, err := supervise(argv0, argv, envv)
	if err != nil {
		return err
	}
	os.Exit(code)
	return nil
}

// supervise runs the AppImage at argv0 and waits for it, returning its exit code. An AppImage's runtime serves its
// files from a FUSE process that Steam's "Exit game" signals with the emulator (SIGINT, then SIGTERM a second later):
// it would unmount under an emulator still exiting, which then aborts (DuckStation dumped core on every exit). So the
// AppImage starts with both signals ignored, which the FUSE process keeps while the emulator installs its own
// handlers and exits as asked; the FUSE process then ignores its runtime's SIGTERM too, and is told to unmount with
// SIGHUP. Validated on the Odin with DuckStation 20261126.0140.
func supervise(argv0 string, argv, envv []string) (int, error) {
	signal.Ignore(syscall.SIGINT, syscall.SIGTERM) // inherited by the AppImage, and keeps armcade waiting for it
	defer signal.Reset(syscall.SIGINT, syscall.SIGTERM)
	cmd := exec.Command(argv0, argv[1:]...)
	cmd.Args, cmd.Env = argv, append(slices.Clone(envv), supervisorEnv())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	err := cmd.Wait()
	hangUp(argv0)
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal()), nil // as a shell reports it
		}
		return exit.ExitCode(), nil
	}
	return 0, err
}

// hangUp sends SIGHUP to every process this armcade started that still runs the file at exe: what its AppImage left
// behind. Another run of the same AppImage keeps its own.
func hangUp(exe string) {
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved // /proc names the real path
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		if running, err := os.Readlink(filepath.Join("/proc", e.Name(), "exe")); err != nil || running != exe {
			continue
		}
		environ, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "environ"))
		if slices.Contains(strings.Split(string(environ), "\x00"), supervisorEnv()) {
			_ = syscall.Kill(pid, syscall.SIGHUP)
		}
	}
}

// supervisorEnv is the variable marking the processes this armcade started: an AppImage's FUSE process inherits it.
func supervisorEnv() string { return "ARMCADE_SUPERVISOR=" + strconv.Itoa(os.Getpid()) }
