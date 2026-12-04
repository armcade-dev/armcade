package run

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeAppImage copies sh into a folder of the test, so it is the only one running from that file, as an AppImage
// and its FUSE process are. Not a coreutils program: a multi-call build (uutils) refuses to run under another name.
func fakeAppImage(t *testing.T) string {
	t.Helper()
	src, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not found")
	}
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	// A linked folder, as ~ is on ArmadaOS (/home -> /var/home): /proc names the real path.
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	out, err := os.OpenFile(filepath.Join(real, "fake.AppImage"), os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(link, "fake.AppImage")
}

// Steam's "Exit game" signals every process of the game: the AppImage's FUSE process must not unmount on it.
func TestSuperviseStartsTheAppImageIgnoringSteamsExitSignals(t *testing.T) {
	app := fakeAppImage(t)
	out := filepath.Join(t.TempDir(), "status")
	code, err := supervise(app, []string{app, "-c", "grep SigIgn /proc/$$/status > " + out}, os.Environ())
	if err != nil || code != 0 {
		t.Fatalf("code %d, err %v", code, err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	mask, err := strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(string(data), "SigIgn:")), 16, 64)
	if err != nil {
		t.Fatal(err)
	}
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} { // Steam sends one, then the other
		if mask&(1<<(uint(sig)-1)) == 0 {
			t.Errorf("SigIgn %#x: %v is not ignored", mask, sig)
		}
	}
}

// With SIGTERM ignored the FUSE process outlives the emulator: SIGHUP makes it unmount and exit. Only the one this
// run started: the same AppImage may be running another game.
func TestSuperviseHangsUpWhatItsAppImageLeftRunning(t *testing.T) {
	app := fakeAppImage(t)
	start := func(env ...string) (*exec.Cmd, chan error) {
		cmd := exec.Command(app, "-c", "read _") // waits on its input, which stays open
		cmd.Env = env
		if _, err := cmd.StdinPipe(); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		return cmd, exited
	}
	fuse, fuseExited := start(supervisorEnv()) // as its FUSE process inherits it
	_, otherExited := start("ARMCADE_SUPERVISOR=1")

	code, err := supervise(app, []string{app, "-c", ":"}, os.Environ())
	if err != nil || code != 0 {
		t.Fatalf("code %d, err %v", code, err)
	}
	select {
	case err := <-fuseExited:
		if status, ok := fuse.ProcessState.Sys().(syscall.WaitStatus); !ok || status.Signal() != syscall.SIGHUP {
			t.Errorf("ended with %v, want SIGHUP", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("still running: not hung up")
	}
	select {
	case err := <-otherExited:
		t.Errorf("another run's process ended: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestSuperviseGivesTheExitCode(t *testing.T) {
	app := fakeAppImage(t)
	if code, err := supervise(app, []string{app, "-c", "exit 3"}, os.Environ()); err != nil || code != 3 {
		t.Errorf("code %d, err %v; want 3", code, err)
	}
}

func TestSuperviseFailsWhenItCannotStart(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.AppImage")
	if _, err := supervise(missing, []string{missing}, nil); errno(err) != int(syscall.ENOENT) {
		t.Errorf("got %v, want ENOENT", err)
	}
}
