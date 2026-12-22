package proc_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/armcade-dev/armcade/internal/proc"
	"github.com/armcade-dev/armcade/internal/proc/proctest"
)

// testGroup returns a group of this test alone, which skips where groups cannot be made.
func testGroup(t *testing.T) proc.Group {
	t.Helper()
	g := proctest.Group(t)
	g.Description = "armcade's tests: 100% of ${HOME} " + t.Name() // nothing in it is expanded
	return g
}

// never is a pipe nobody writes to: what a test's program waits on to stay.
func never(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "never")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The program starts another in a session of its own, which says through an extra file that it runs and then holds
// it open: the file ends only once that process did.
func TestStoppingAGroupEndsWhatDetachedFromItsProgram(t *testing.T) {
	g := testGroup(t)
	alive, held, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = alive.Close() }()
	cmd := exec.Command("sh", "-c", `setsid sh -c 'echo detached >&3; read _ < "$0"' "$0" & read _ < "$0"`, never(t))
	cmd.ExtraFiles = []*os.File{held}
	err = proc.Start(g, cmd)
	_ = held.Close()
	if err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(alive)
	if line, err := lines.ReadString('\n'); err != nil || line != "detached\n" {
		t.Fatalf("got %q, %v; want the detached process's word", line, err)
	}
	if err := proc.Stop(g.Name); err != nil {
		t.Fatal(err)
	}
	if active, err := proc.Active(g.Name); err != nil || active {
		t.Errorf("after Stop the group is active: %v, %v", active, err)
	}
	if rest, err := io.ReadAll(lines); err != nil || len(rest) != 0 { // returns once no process holds the file
		t.Errorf("got %q, %v; want the end of the file", rest, err)
	}
	exit, ok := errors.AsType[*exec.ExitError](cmd.Wait())
	if status, _ := exit.Sys().(syscall.WaitStatus); !ok || !status.Signaled() {
		t.Errorf("the program ended with %v, want it stopped by a signal", exit)
	}
}

func TestAGroupIsActiveWhileItsProgramRuns(t *testing.T) {
	g := testGroup(t)
	cmd := exec.Command("sh", "-c", `read _ < "$0"`, never(t))
	if err := proc.Start(g, cmd); err != nil {
		t.Fatal(err)
	}
	if active, err := proc.Active(g.Name); err != nil || !active {
		t.Errorf("active: %v, %v; want true", active, err)
	}
	if err := proc.Stop(g.Name); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if active, err := proc.Active(g.Name); err != nil || active {
		t.Errorf("active after Stop: %v, %v; want false", active, err)
	}
}

func TestASecondGroupOfARunningNameIsRefused(t *testing.T) {
	g := testGroup(t)
	first := exec.Command("sh", "-c", `read _ < "$0"`, never(t))
	if err := proc.Start(g, first); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = proc.Stop(g.Name), first.Wait() }()
	var stderr bytes.Buffer
	second := exec.Command("sh", "-c", "echo ran")
	second.Stderr = &stderr
	if err := proc.Start(g, second); !errors.Is(err, proc.ErrRunning) {
		t.Errorf("got %v, want proc.ErrRunning", err)
	}
	if stderr.Len() != 0 {
		t.Errorf("the caller's standard error got %q, which is not the program's", stderr.String())
	}
}

// systemd-run fails with status 1, as a program may: the first is a failed Start, the second a started program.
func TestAProgramsOwnFailureIsNotAFailureToStartIt(t *testing.T) {
	g := testGroup(t)
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("sh", "-c", `echo out; echo err >&2; echo "${XDG_RUNTIME_DIR-unset} $1"; exit 1`, "sh", "an argument")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")} // no XDG_RUNTIME_DIR: found for systemd, not given to the program
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := proc.Start(g, cmd); err != nil {
		t.Fatal(err)
	}
	exit, ok := errors.AsType[*exec.ExitError](cmd.Wait())
	if !ok || exit.ExitCode() != 1 {
		t.Errorf("the program ended with %v, want status 1", exit)
	}
	if stdout.String() != "out\nunset an argument\n" || stderr.String() != "err\n" {
		t.Errorf("got output %q and errors %q, want the program's alone", stdout.String(), stderr.String())
	}
}

func TestStartSaysWhyNoGroupCanBeMade(t *testing.T) {
	g := testGroup(t)
	var stderr bytes.Buffer
	cmd := exec.Command("sh", "-c", "echo ran")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "XDG_RUNTIME_DIR=" + t.TempDir()} // no systemd there
	cmd.Stderr = &stderr
	err := proc.Start(g, cmd)
	if !errors.Is(err, proc.ErrUnavailable) || strings.TrimSpace(strings.TrimPrefix(err.Error(), proc.ErrUnavailable.Error()+":")) == "" {
		t.Errorf("got %v, want proc.ErrUnavailable with systemd's reason", err)
	}
	if stderr.Len() != 0 {
		t.Errorf("the caller's standard error got %q, which is not the program's", stderr.String())
	}
}

func TestStoppingAGroupThatIsNotThereIsFine(t *testing.T) {
	g := testGroup(t)
	if err := proc.Stop(g.Name); err != nil {
		t.Errorf("got %v", err)
	}
}

func TestRunningFindsAProcessByTheFileItRuns(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip(err)
	}
	shell, err := os.ReadFile(sh)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "program") // a file only this test runs
	if err := os.WriteFile(exe, shell, 0o700); err != nil {
		t.Fatal(err)
	}
	is := func(running string) bool { return running == exe }
	if proc.Running(is) {
		t.Fatal("found before it started")
	}
	cmd := exec.Command(exe, "-c", "read _")
	stdin, err := cmd.StdinPipe() // what it waits on
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if !proc.Running(is) {
		t.Error("not found while it runs")
	}
	_ = stdin.Close()
	_ = cmd.Wait()
	if proc.Running(is) {
		t.Error("found once it ended")
	}
}

// A game's path, which describes its group, may be no valid text: the group is made all the same.
func TestAGroupsDescriptionNeedNotBeValidText(t *testing.T) {
	g := testGroup(t)
	g.Description = "/roms/Pok\xe9mon.nup"
	cmd := exec.Command("true")
	if err := proc.Start(g, cmd); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Errorf("the program ended with %v", err)
	}
}

func TestCommandsTellsAProgramByItsArguments(t *testing.T) {
	mark := "armcade-test-" + filepath.Base(t.TempDir())
	cmd := exec.Command("sh", "-c", `read _ < "$0"`, never(t), "scripts/"+mark+".py")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = stdin.Close(); _ = cmd.Wait() })
	with := func(text string) func([]string) bool {
		return func(args []string) bool {
			return slices.ContainsFunc(args, func(arg string) bool { return strings.Contains(arg, text) })
		}
	}
	if !proc.Commands(with("scripts/" + mark + ".py")) {
		t.Error("a running program's argument was not found")
	}
	if proc.Commands(with(mark + "-not-there")) {
		t.Error("found an argument no program has")
	}
}
