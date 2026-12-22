// Package proctest is for tests of what runs programs in proc's groups: real groups where the machine makes them
// (Group), and a stand-in where it need not (Groups).
package proctest

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/proc"
)

// GroupsEnv, set to 1, makes the tests of real groups fail where the machine has no user service manager, instead
// of skipping: for a CI that is meant to have one.
const GroupsEnv = "ARMCADE_TEST_GROUPS"

var groupSeq atomic.Int64

// Group returns a real group no other test or run of the tests uses, stopped when the test ends. It skips the test
// where groups cannot be made.
func Group(t *testing.T) proc.Group {
	t.Helper()
	g := proc.Group{Name: "armcade-test-" + strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(groupSeq.Add(1), 10),
		Description: "armcade's tests: " + t.Name(), Grace: 5 * time.Second}
	if _, err := proc.Active(g.Name); err != nil || runtime.GOOS != "linux" {
		if os.Getenv(GroupsEnv) == "1" {
			t.Fatalf("no groups here, and %s=1: %v", GroupsEnv, err)
		}
		t.Skipf("no groups here (%s=1 fails instead): %v", GroupsEnv, err)
	}
	t.Cleanup(func() {
		if err := proc.Stop(g.Name); err != nil {
			t.Error(err)
		}
	})
	return g
}

// Groups stands in for proc's groups on any machine: its Start, Stop and Active are proc's, a group being a plain
// process group, which holds what does not leave it (a test's program must start no session).
type Groups struct {
	mu      sync.Mutex
	running map[string]group
	stopped []string
}

// group is a started group: the pid its process group is named by, and a pipe every process of it holds the other
// end of, so that it ends once none runs.
type group struct {
	pid   int
	alive *os.File
}

// Start starts cmd as the leader of a process group of its own.
func (g *Groups) Start(as proc.Group, cmd *exec.Cmd) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if started, ok := g.running[as.Name]; ok && !ended(started) {
		return proc.ErrRunning
	}
	alive, held, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.ExtraFiles = append(slices.Clone(cmd.ExtraFiles), held)
	err = cmd.Start()
	_ = held.Close()
	if err != nil {
		_ = alive.Close()
		return err
	}
	if g.running == nil {
		g.running = map[string]group{}
	}
	g.running[as.Name] = group{cmd.Process.Pid, alive}
	return nil
}

// ended reports whether no process of the group runs, without waiting.
func ended(of group) bool {
	_ = of.alive.SetReadDeadline(time.Now())
	_, err := of.alive.Read(make([]byte, 1))
	return errors.Is(err, io.EOF)
}

// Stop kills the group's processes and returns once none runs.
func (g *Groups) Stop(name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stopped = append(g.stopped, name)
	started, ok := g.running[name]
	if !ok {
		return nil
	}
	delete(g.running, name)
	defer func() { _ = started.alive.Close() }()
	if ended(started) {
		return nil
	}
	_ = syscall.Kill(-started.pid, syscall.SIGKILL)
	_ = started.alive.SetReadDeadline(time.Time{})
	_, err := io.Copy(io.Discard, started.alive) // ends once no process holds it
	return err
}

// Active reports whether a process of the group named name runs.
func (g *Groups) Active(name string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	started, ok := g.running[name]
	return ok && !ended(started), nil
}

// Stopped returns the names Stop was called with, in order.
func (g *Groups) Stopped() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.stopped)
}
