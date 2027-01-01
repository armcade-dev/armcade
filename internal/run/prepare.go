package run

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/proc"
)

// Executor executes the preparation of a game that an emulator's adapter describes (emulators.GamePreparer): it
// holds what that depends on, so tests can replace the operating system's part.
type Executor struct {
	Start   func(proc.Group, *exec.Cmd) error // proc.Start
	Stop    func(name string) error           // proc.Stop
	Active  func(name string) (bool, error)   // proc.Active
	Running func(match func(exe string) bool) bool
	// Commands tells whether another process's command line matches (proc.Commands); nil finds none.
	Commands func(match func(args []string) bool) bool
	// Free returns the bytes free on the file system of a folder, there or not; nil skips the check for room.
	Free func(dir string) (uint64, error)
}

// ErrStillRunning: a preparation's group could not be stopped, so what it started may go on, writing its files.
var ErrStillRunning = errors.New("the preparation could not be stopped")

// NewExecutor returns the executor of this process: groups and processes as the operating system has them.
func NewExecutor(free func(dir string) (uint64, error)) Executor {
	return Executor{Start: proc.Start, Stop: proc.Stop, Active: proc.Active, Running: proc.Running,
		Commands: proc.Commands, Free: free}
}

// prepareLogEvery is how often a preparation's log is read for its progress.
const prepareLogEvery = 250 * time.Millisecond

// Prepare executes p in group, reporting its progress: each step and fraction once, and never a step before the
// one reported. It returns p.Result's error; when ctx is done it stops the group and returns cancelled. Whatever
// way it ends, nothing of the group is left running, and unless the game is prepared, nothing half made
// (Tidy).
//
// The group is why: an emulator's tool starts programs that leave its session and outlive it, and would go on for
// minutes holding the memory. Stopping the group on every way out reaches them all, and closes what they inherited.
func (x Executor) Prepare(ctx context.Context, group proc.Group, p emulators.Preparation,
	report func(emulators.PrepareProgress)) error {
	if p.Conflicts != nil && x.Running(p.Conflicts) {
		return gameRunning(p)
	}
	// The caller holds the lock and ended what an armcade left: a run of the tool now is one started outside
	// armcade. Its files have the same names: nothing is started, read or removed beside it.
	if x.rival(p) {
		return prepareBusy(p)
	}
	if x.Free != nil {
		free, err := x.Free(p.Final)
		if err != nil {
			return err
		}
		if free < uint64(p.Room) {
			return errs.New(errs.CodeDiskLow, errs.Params{"path": p.Home, "free": free, "needed": p.Room},
				fmt.Sprintf("%d MB free in %s, preparing a game needs %d MB", free>>20, p.Home, p.Room>>20))
		}
	}
	if ctx.Err() != nil {
		return cancelled()
	}
	// A log there now is an earlier run's, or one being written by a tool started outside armcade: it is left as
	// it is, and is this run's only once it changes.
	log := logTail{path: p.Log}
	log.before, _ = os.Stat(p.Log)
	// Pipes of our own, not exec's: Wait must return when the tool ends, whoever still holds them.
	outR, outW, err := os.Pipe()
	if err != nil {
		return err
	}
	defer func() { _ = outR.Close() }()
	errR, errW, err := os.Pipe()
	if err != nil {
		_ = outW.Close()
		return err
	}
	defer func() { _ = errR.Close() }()
	// The context reaches the tool while it starts too: a start that never ends would outlive a cancel.
	cmd := exec.CommandContext(ctx, p.Args[0], p.Args[1:]...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) } // as stopping its group does
	cmd.Env, cmd.Stdout, cmd.Stderr = p.Env, outW, errW
	err = x.Start(group, cmd)
	_, _ = outW.Close(), errW.Close()
	switch {
	case err != nil && ctx.Err() != nil: // cancelled while it started: whatever came of it goes
		if err := x.Stop(group.Name); err != nil {
			return fmt.Errorf("%w: %w", ErrStillRunning, err)
		}
		x.tidy(p)
		return cancelled()
	case errors.Is(err, proc.ErrRunning): // started since the caller looked
		return prepareBusy(p)
	case errors.Is(err, proc.ErrUnavailable):
		return errs.New(errs.CodeExecFailed, errs.Params{"errno": 0},
			"cannot start "+p.Name+" in a group of its own, which preparing a game needs: "+err.Error())
	case err != nil:
		return errs.New(errs.CodeExecFailed, errs.Params{"errno": errno(err)}, "cannot start "+p.Name+": "+err.Error())
	}
	printed, outDone := make(chan struct{}, 1), make(chan struct{})
	go func() { // what it prints is not read, only that it does
		defer close(outDone)
		lines := bufio.NewReader(outR)
		for {
			if _, err := lines.ReadString('\n'); err != nil {
				return
			}
			select {
			case printed <- struct{}{}:
			default:
			}
		}
	}()
	var stderr lastBytes
	errDone := make(chan struct{})
	go func() {
		defer close(errDone)
		_, _ = io.Copy(&stderr, errR)
	}()
	var ended error // how the tool ended, once exited is closed
	exited := make(chan struct{})
	go func() {
		ended = cmd.Wait()
		close(exited)
	}()
	follow := following{p: p, log: log, line: p.Progress(), report: report}
	tick := time.NewTicker(prepareLogEvery)
	defer tick.Stop()
	stopped := false // by a cancel
	for running := true; running; {
		select {
		case <-ctx.Done():
			stopped, running = true, false
		case <-printed:
			follow.printed()
		case <-tick.C:
			follow.read()
		case <-exited:
			running = false
		}
	}
	// Every way out: nothing of the group goes on, so the pipes end by themselves.
	if err := x.Stop(group.Name); err != nil {
		_, _ = outR.Close(), errR.Close() // what could not be stopped may hold them for good
		<-outDone
		<-errDone
		return fmt.Errorf("%w: %w", ErrStillRunning, err) // nor is the tool waited for: it may never end
	}
	<-exited
	<-outDone
	<-errDone
	// A tool that ended well by itself as the cancel came did its work: that is not undone, and is told as it is.
	// How it ended is asked of the process: Wait says "cancelled" of one that had ended and was not yet waited for.
	if cmd.ProcessState != nil && cmd.ProcessState.Success() {
		ended = nil
	}
	if ended != nil && (stopped || ctx.Err() != nil) { // the signal that cancels may reach the tool first
		x.tidy(p)
		return cancelled()
	}
	select {
	case <-printed:
		follow.printed()
	default:
		follow.read()
	}
	outcome := emulators.PrepareOutcome{Exit: ended, Logged: follow.logged, Printed: follow.unlogged,
		Stderr: stderr.String()}
	// What the tool refuses is checked again, as it may have come up since.
	if ended != nil && !outcome.Logged && p.Conflicts != nil && x.Running(p.Conflicts) {
		return gameRunning(p)
	}
	failure := p.Result(outcome)
	if failure != nil && stopped { // it ended well as it was stopped, without its work done
		x.tidy(p)
		return cancelled()
	}
	if failure != nil {
		// A tool that refused beside another's work made nothing: the files of that name are the other's.
		if failure.Code != errs.CodePrepareBusy {
			x.tidy(p)
		}
		return failure
	}
	return nil
}

// Reclaim ends what a preparation left behind when the armcade executing it died: the group it ran in, still
// going with nobody waiting for it, and the files it had half made (left, as that armcade noted them; the zero
// value for none). The caller holds the lock that says no armcade prepares now.
//
// It fails, tidying nothing, when the group cannot be asked about (proc.ErrUnavailable) or stopped: files are
// never removed under what may still write them.
//
// Nor under a rival, a run of the tool started outside armcade since (emulators.GamePreparer.Rival): the files of
// those names are then its own, and it is prepare_busy.
func (x Executor) Reclaim(group string, left emulators.PrepareFiles, rival func(args []string) bool) error {
	active, err := x.Active(group)
	if err != nil {
		return err
	}
	if active {
		if err := x.Stop(group); err != nil {
			return err
		}
	}
	if rival != nil && x.Commands != nil && x.Commands(rival) {
		return errs.New(errs.CodePrepareBusy, nil, "a game is being prepared outside armcade")
	}
	Tidy(left)
	return nil
}

// Tidy leaves the files of a preparation that did not finish as they were before it: a pack its tool had moved away
// to replace, stopped before the new one was in, is put back, and its stages are removed. A stage whose old pack
// was replaced already is left whole: it may hold files of the user's, which the tool takes out at the game's next
// preparation. Best effort: that one clears whatever is left here.
func Tidy(f emulators.PrepareFiles) {
	for _, stage := range f.StageDirs() {
		tidyStage(stage, f.Final)
	}
}

// tidyStage is Tidy for one stage: nothing is done to one in use, or to a folder that holds anything a stage does
// not. One with a disk mounted in it, which went there with the old pack, is not removed: the disk would be emptied.
func tidyStage(stage, final string) {
	entries, err := os.ReadDir(stage)
	if err != nil || slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
		return !slices.Contains([]string{"lock", "pack", "old", "done"}, e.Name())
	}) {
		return
	}
	lock, err := os.Open(filepath.Join(stage, "lock"))
	if err != nil { // no telling whether it is in use
		return
	}
	defer func() { _ = lock.Close() }() // read only
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return
	}
	old := filepath.Join(stage, "old")
	if _, err := os.Lstat(final); errors.Is(err, fs.ErrNotExist) {
		_ = os.Rename(old, final) // none there: nothing to put back
	}
	if _, err := os.Lstat(old); errors.Is(err, fs.ErrNotExist) && !paths.HoldsMount(stage) {
		_ = os.RemoveAll(stage)
	}
}

// StageInUse reports whether path is a stage (emulators.PrepareFiles) whose lock is held: a prepare writes in it.
func StageInUse(path string) bool {
	lock, err := os.Open(filepath.Join(path, "lock"))
	if err != nil {
		return false
	}
	defer func() { _ = lock.Close() }() // read only; it lets the lock go too
	return syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil
}

// rival reports whether a run of p's tool that armcade did not start is going. The group is stopped, or not yet
// started, when it is asked: none of what it finds is this preparation's.
func (x Executor) rival(p emulators.Preparation) bool {
	return p.Rival != nil && x.Commands != nil && x.Commands(p.Rival)
}

// tidy is Tidy for a preparation whose group is stopped, unless a rival runs: the files are then its own.
func (x Executor) tidy(p emulators.Preparation) {
	if !x.rival(p) {
		Tidy(p.PrepareFiles)
	}
}

func prepareBusy(p emulators.Preparation) *errs.Error {
	return errs.New(errs.CodePrepareBusy, nil, "a game is already being prepared for "+p.Name)
}

func cancelled() *errs.Error { return errs.New(errs.CodeCancelled, nil, "cancelled") }

func gameRunning(p emulators.Preparation) *errs.Error {
	return errs.New(errs.CodeGameRunning, nil, "a "+p.Name+" game is running: close it first, preparing needs the memory")
}

// following turns what a preparation's tool writes into the progress reported.
type following struct {
	p      emulators.Preparation
	log    logTail
	line   func(string) (emulators.PrepareProgress, bool)
	report func(emulators.PrepareProgress)
	last   emulators.PrepareProgress
	// logged: the tool wrote its log. unlogged: it printed before that.
	logged, unlogged bool
}

// printed takes note that the tool printed a line: before its log starts, that is a step of its own.
func (f *following) printed() {
	if f.read(); !f.logged && f.p.Unlogged != "" {
		f.unlogged = true
		f.progress(emulators.PrepareProgress{Step: f.p.Unlogged})
	}
}

// read reports what the log says since the last time.
func (f *following) read() {
	lines, there := f.log.next()
	if there && !f.logged {
		f.logged = true
		f.progress(emulators.PrepareProgress{Step: f.p.Logged})
	}
	for _, line := range lines {
		if at, ok := f.line(line); ok {
			f.progress(at)
		}
	}
}

// progress reports a step and its fraction, once each, and never a step before the one reported.
func (f *following) progress(at emulators.PrepareProgress) {
	if at == f.last || at.Step.Before(f.last.Step) {
		return
	}
	f.last = at
	if f.report != nil {
		f.report(at)
	}
}

// lastBytes keeps the end of what is written to it: a tool's messages are short, its output may not be.
type lastBytes struct{ data []byte }

const lastBytesSize = 4 << 10

func (l *lastBytes) Write(b []byte) (int, error) {
	l.data = append(l.data, b...)
	if len(l.data) > lastBytesSize {
		l.data = l.data[len(l.data)-lastBytesSize:]
	}
	return len(b), nil
}

func (l *lastBytes) String() string { return string(l.data) }

// logTail reads a log another process writes, as it grows. It only reads.
type logTail struct {
	path   string
	before fs.FileInfo // the log as it was before the tool started, nil for none: as long as it is that, it is not there
	offset int64
	rest   string // a last line still without its end
}

// next returns the whole lines written since the last call, and whether the file is there. A line written over itself
// (a count that ends in a carriage return) is one each time.
func (t *logTail) next() (lines []string, there bool) {
	f, err := os.Open(t.path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }() // read only
	info, err := f.Stat()
	if err != nil {
		return nil, true
	}
	if t.before != nil {
		if info.Size() == t.before.Size() && info.ModTime().Equal(t.before.ModTime()) {
			return nil, false
		}
		t.before = nil
	}
	if info.Size() < t.offset { // the writer started it over
		t.offset, t.rest = 0, ""
	}
	data, err := io.ReadAll(io.NewSectionReader(f, t.offset, info.Size()-t.offset))
	if err != nil {
		return nil, true
	}
	t.offset += int64(len(data))
	text := t.rest + string(data)
	end := strings.LastIndexAny(text, "\r\n") + 1
	t.rest = text[end:]
	if end == 0 {
		return nil, true
	}
	return strings.FieldsFunc(text[:end], func(r rune) bool { return r == '\r' || r == '\n' }), true
}
