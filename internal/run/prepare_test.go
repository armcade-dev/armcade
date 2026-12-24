package run

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/emulators/emulatorstest"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/proc"
	"github.com/armcade-dev/armcade/internal/proc/proctest"
	"github.com/armcade-dev/armcade/internal/systems"
)

const wonderID = "010015100B514000"

// preparing is a game Banana Native describes the preparation of, with a fake launcher as the build's AppRun, and
// an executor that runs it in a plain process group.
type preparing struct {
	t        *testing.T
	home     emulators.Home
	exe      string
	game     systems.File
	groups   *proctest.Groups
	executor Executor
	group    proc.Group
	steps    []emulators.PrepareProgress
}

func newPreparing(t *testing.T, body string) *preparing {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the launcher is a Linux AppImage's")
	}
	root := t.TempDir()
	user := filepath.Join(root, "home")
	p := &preparing{t: t, exe: filepath.Join(root, "app", "AppRun"), groups: &proctest.Groups{},
		home: emulators.Home{User: user, Data: filepath.Join(user, ".local", "share"), Config: filepath.Join(user, ".config")},
		game: systems.File{Path: filepath.Join(root, "Wonder ["+wonderID+"][v0].nup"), System: systems.SwitchID,
			Format: systems.FormatNUP, Identity: "switch:" + wonderID},
		group: proc.Group{Name: "armcade-prepare-test", Description: "a test"}}
	p.executor = Executor{Start: p.groups.Start, Stop: p.groups.Stop, Active: p.groups.Active,
		Running: func(func(string) bool) bool { return false }}
	p.write(p.game.Path, "nup", 0o600)
	p.write(p.exe, emulatorstest.BananaLauncher(body), 0o700)
	p.write(filepath.Join(root, "app", "usr", "bin", "nxhost_"+wonderID), "", 0o700)
	if err := os.MkdirAll(p.home.User, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.groups.Stop(p.group.Name) })
	return p
}

func (p *preparing) write(path, content string, mode os.FileMode) {
	p.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		p.t.Fatal(err)
	}
}

// prepare prepares the game, calling on (when not nil) with every progress reported.
func (p *preparing) prepare(ctx context.Context, on func(emulators.PrepareProgress)) *errs.Error {
	p.t.Helper()
	described, err := emulators.BananaNative{}.Preparation(emulators.PrepareRequest{Executable: p.exe, Game: p.game,
		Home: p.home, Environ: []string{"PATH=" + os.Getenv("PATH"), "DISPLAY=:0", "WAYLAND_DISPLAY=wayland-0", "HOME=/elsewhere"}})
	if err != nil {
		p.t.Fatal(err)
	}
	err = p.executor.Prepare(ctx, p.group, described, func(at emulators.PrepareProgress) {
		p.steps = append(p.steps, at)
		if on != nil {
			on(at)
		}
	})
	if err == nil {
		return nil
	}
	coded, ok := errors.AsType[*errs.Error](err)
	if !ok {
		p.t.Fatalf("not a coded error: %v", err)
	}
	return coded
}

// cancelAt prepares the game, cancelling once step is reported.
func (p *preparing) cancelAt(step emulators.PrepareStep) *errs.Error {
	p.t.Helper()
	ctx, cancel := context.WithCancel(p.t.Context())
	defer cancel()
	return p.prepare(ctx, func(at emulators.PrepareProgress) {
		if at.Step == step {
			cancel()
		}
	})
}

func (p *preparing) packDir() string {
	return filepath.Join(p.home.User, "Games", "BananaNative", "packs", wonderID)
}

// files are the ones the game's preparation makes.
func (p *preparing) files() emulators.PrepareFiles {
	return emulators.PrepareFiles{Final: p.packDir(),
		Stages: filepath.Join(filepath.Dir(p.packDir()), "."+wonderID+"-prepare-")}
}

// stage is a stage of the launcher's, made with its lock file as the launcher leaves it.
func (p *preparing) stage() string {
	p.t.Helper()
	dir := p.files().Stages + "a1b2c3"
	if _, err := os.Stat(dir); err != nil {
		p.write(filepath.Join(dir, "lock"), "", 0o600)
	}
	return dir
}

func (p *preparing) logFile() string {
	return filepath.Join(p.home.Data, "banananative", "packer", "prepare-"+wonderID+".log")
}

func (p *preparing) launched() bool {
	_, err := os.Stat(filepath.Join(p.home.User, "started"))
	return err == nil
}

// wantCode fails unless err has code, and the launcher ran or not as launched says.
func (p *preparing) wantCode(err *errs.Error, code errs.Code, launched bool) {
	p.t.Helper()
	if err == nil || err.Code != code {
		p.t.Fatalf("got %+v, want %s", err, code)
	}
	if p.launched() != launched {
		p.t.Errorf("the launcher ran: %v, want %v", p.launched(), launched)
	}
}

// wantNothingLeft fails when something of the group still runs, or the pack being written is still there.
func (p *preparing) wantNothingLeft() {
	p.t.Helper()
	if active, err := p.executor.Active(p.group.Name); err != nil || active {
		p.t.Errorf("the group still runs: %v, %v", active, err)
	}
	if left, _ := filepath.Glob(p.files().Stages + "*"); len(left) != 0 {
		p.t.Errorf("%v still there", left)
	}
}

// fifo makes a named pipe in the home: what a fake launcher waits on, instead of time.
func (p *preparing) fifo(name string) string {
	p.t.Helper()
	path := filepath.Join(p.home.User, name)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		p.t.Fatal(err)
	}
	return path
}

// open lets a launcher waiting on the pipe gate go on, once.
func open(t *testing.T, gate string) func() {
	t.Helper()
	opened := false
	return func() {
		if opened {
			return
		}
		opened = true
		// It waits for the launcher to read, but not for one that is gone: that would be for ever.
		for {
			w, err := os.OpenFile(gate, os.O_WRONLY|syscall.O_NONBLOCK, 0)
			if errors.Is(err, syscall.ENXIO) { // no reader yet
				runtime.Gosched()
				if t.Context().Err() != nil {
					return
				}
				continue
			}
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = w.WriteString("\n")
			_ = w.Close()
			return
		}
	}
}

func step(s emulators.PrepareStep, fraction float64) emulators.PrepareProgress {
	return emulators.PrepareProgress{Step: s, Fraction: fraction}
}

const (
	packBody = emulatorstest.BananaPacked
	// packing is a launcher's packer at work, as far as its log tells: it writes a pack and stays. The real one
	// runs in a session of its own (TestACancelledPrepareStopsWhatLeftTheLaunchersSession).
	packing = emulatorstest.BananaStage + `(echo 'progress 1 10 translate' > "$LOGF"; read _ < "$HOME/never") &
`
)

// The launcher's first-use setup prints its steps before the packer starts; the test lets it go on only once that
// was reported, so the order does not hang on who reads first.
func TestPreparingReportsItsStepsInOrder(t *testing.T) {
	p := newPreparing(t, `echo "Downloading the source..."
read _ < "$HOME/gate"
printf 'stage: reading the game\nprogress 0 1000 code\n  main: rewriting main\nprogress 1000 1000 code\nprogress 1 4 translate\nprogress 4 4 translate\n' > "$LOGF"
`+packBody)
	next := open(t, p.fifo("gate"))
	err := p.prepare(t.Context(), func(at emulators.PrepareProgress) {
		if at.Step == emulators.PrepareStepTools {
			next()
		}
	})
	if err != nil {
		t.Fatalf("got %+v", err)
	}
	want := []emulators.PrepareProgress{step(emulators.PrepareStepTools, 0), step(emulators.PrepareStepCode, 0), step(emulators.PrepareStepCode, 1),
		step(emulators.PrepareStepShaders, 0.25), step(emulators.PrepareStepShaders, 1)}
	if !slices.Equal(p.steps, want) {
		t.Errorf("got %v, want %v", p.steps, want)
	}
}

// The released packer's log, in short: its last line is of a step that is over, and a count told twice is one.
func TestPreparingTellsFindingTheShadersFromTranslatingThem(t *testing.T) {
	p := newPreparing(t, `printf '%s\n' '  main: rewriting main' '  main: done' 'stage: checking the shader library' \
  'stage: looking for archives among 4 files' 'progress: 3/4' 'stage: reading every file of the game (4)' \
  'progress: 1/4' 'progress: 1/4' 'progress: 4/4' 'stage: sorting the shaders found' 'progress 0 8 translate' \
  'progress 8 8 translate' 'stage: checking the shader library (8 shaders)' > "$LOGF"
`+packBody)
	if err := p.prepare(t.Context(), nil); err != nil {
		t.Fatalf("got %+v", err)
	}
	want := []emulators.PrepareProgress{step(emulators.PrepareStepCode, 0), step(emulators.PrepareStepExtract, 0),
		step(emulators.PrepareStepExtract, 0.25), step(emulators.PrepareStepExtract, 1), step(emulators.PrepareStepShaders, 0),
		step(emulators.PrepareStepShaders, 1)}
	if !slices.Equal(p.steps, want) {
		t.Errorf("got %v, want %v", p.steps, want)
	}
}

func TestAPreparedGameHasNoProblemLeft(t *testing.T) {
	p := newPreparing(t, `echo 'progress 1 1 translate' > "$LOGF"
`+packBody)
	if err := p.prepare(t.Context(), nil); err != nil {
		t.Fatalf("got %+v", err)
	}
	problems, err := emulators.BananaNative{}.GameProblems(t.Context(), p.game, p.home, p.exe)
	if err != nil || len(problems) != 0 {
		t.Errorf("got %v, %v; want no problem", problems, err)
	}
}

// What the launcher leaves running once it is done is stopped too: nothing goes on behind a prepared game.
func TestAPreparedGameLeavesNothingRunning(t *testing.T) {
	p := newPreparing(t, `echo 'progress 1 1 translate' > "$LOGF"
(read _ < "$HOME/never") &
`+packBody)
	p.fifo("never")
	if err := p.prepare(t.Context(), nil); err != nil {
		t.Fatalf("got %+v", err)
	}
	p.wantNothingLeft()
	if !slices.Contains(p.groups.Stopped(), p.group.Name) {
		t.Error("the group was not stopped")
	}
}

// A log of an earlier prepare is there until the packer starts: none of it is this run's progress.
func TestAnEarlierLogIsNotThisRunsProgress(t *testing.T) {
	p := newPreparing(t, `echo 'progress 1 2 translate' > "$LOGF"
`+packBody)
	p.write(p.logFile(), "progress 9 10 translate\n", 0o600)
	if err := p.prepare(t.Context(), nil); err != nil {
		t.Fatalf("got %+v", err)
	}
	want := []emulators.PrepareProgress{step(emulators.PrepareStepCode, 0), step(emulators.PrepareStepShaders, 0.5)}
	if !slices.Equal(p.steps, want) {
		t.Errorf("got %v, want %v", p.steps, want)
	}
}

func TestAFailedPrepareSaysWhereItsLogIsAndItsLastLines(t *testing.T) {
	p := newPreparing(t, emulatorstest.BananaStage+`printf 'stage: reading the game\nprogress 1 4 translate\nTraceback\nbad module main\n' > "$LOGF"
echo "Preparing failed." >&2
exit 1
`)
	err := p.prepare(t.Context(), nil)
	p.wantCode(err, errs.CodePrepareFailed, true)
	if err.Params["log"] != p.logFile() || err.Params["path"] != p.game.Path {
		t.Errorf("params %v, want log %s and the game's path", err.Params, p.logFile())
	}
	if !strings.Contains(err.Message, "bad module main") || strings.Contains(err.Message, "progress") {
		t.Errorf("message %q, want the log's last lines without its progress", err.Message)
	}
	p.wantNothingLeft()
}

// What the launcher refuses before its packer starts has no log, and an earlier run's is not this one's: its own
// words are the detail.
func TestAPrepareTheLauncherRefusesCarriesItsWords(t *testing.T) {
	p := newPreparing(t, `echo "spirv-val (SPIRV-Tools) is missing" >&2
exit 1
`)
	p.write(p.logFile(), "an earlier run\n", 0o600)
	err := p.prepare(t.Context(), nil)
	p.wantCode(err, errs.CodePrepareFailed, true)
	if _, ok := err.Params["log"]; ok || !strings.Contains(err.Message, "spirv-val (SPIRV-Tools) is missing") {
		t.Errorf("got %+v, want the launcher's words and no log", err)
	}
}

func TestAFirstUseDownloadThatFailsIsADownloadFailure(t *testing.T) {
	p := newPreparing(t, `echo "Downloading the source..."
echo "curl: (6) Could not resolve host" > "$PE/download.err"
echo "Could not download this version's source." >&2
exit 1
`)
	p.wantCode(p.prepare(t.Context(), nil), errs.CodeDownloadFailed, true)
}

// A launcher the system stopped (short of memory, it stops the whole group) was not cancelled: it failed.
func TestALauncherStoppedByASignalNobodyAskedForFailed(t *testing.T) {
	p := newPreparing(t, `echo 'progress 1 4 translate' > "$LOGF"
kill -TERM $$
`)
	p.wantCode(p.prepare(t.Context(), nil), errs.CodePrepareFailed, true)
}

// The group's name is taken while what an armcade started in it runs.
func TestNoGameIsPreparedWhileAnotherIs(t *testing.T) {
	p := newPreparing(t, packBody)
	other := exec.Command("sh", "-c", `read _ < "$0"`, p.fifo("never"))
	if err := p.groups.Start(p.group, other); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = p.groups.Stop(p.group.Name), other.Wait() })
	p.wantCode(p.prepare(t.Context(), nil), errs.CodePrepareBusy, false)
}

func TestNoGameIsPreparedWhileAGameOfTheEmulatorRuns(t *testing.T) {
	p := newPreparing(t, packBody)
	p.executor.Running = func(match func(string) bool) bool { return match("/emus/banana/usr/bin/nxhost_0100000000010000") }
	err := p.prepare(t.Context(), nil)
	p.wantCode(err, errs.CodeGameRunning, false)
	if !strings.Contains(err.Message, "Banana Native") {
		t.Errorf("message %q, want the emulator named", err.Message)
	}
}

// The launcher refuses beside a game too, with words of its own: a game started since armcade looked is told.
func TestAGameStartedMeanwhileIsWhyTheLauncherRefused(t *testing.T) {
	p := newPreparing(t, `echo "A game is running." >&2
exit 1
`)
	asked := 0
	p.executor.Running = func(func(string) bool) bool { asked++; return asked > 1 }
	p.wantCode(p.prepare(t.Context(), nil), errs.CodeGameRunning, true)
}

func TestNoGameIsPreparedWithoutRoomForIt(t *testing.T) {
	p := newPreparing(t, packBody)
	p.executor.Free = func(string) (uint64, error) { return 1 << 30, nil }
	err := p.prepare(t.Context(), nil)
	p.wantCode(err, errs.CodeDiskLow, false)
	if err.Params["path"] != p.home.User || err.Params["free"] != uint64(1<<30) || err.Params["needed"] != int64(8<<30) {
		t.Errorf("params %v, want the home, what is free and what is needed", err.Params)
	}
}

func TestNoGameIsPreparedWhereProgramsCannotBeKeptTogether(t *testing.T) {
	p := newPreparing(t, packBody)
	p.executor.Start = func(proc.Group, *exec.Cmd) error { return proc.ErrUnavailable }
	err := p.prepare(t.Context(), nil)
	p.wantCode(err, errs.CodeExecFailed, false)
}

func TestACancelledPrepareLeavesNothingRunningOrHalfMade(t *testing.T) {
	p := newPreparing(t, packing+"wait\n")
	p.fifo("never")
	p.write(filepath.Join(p.packDir(), "pack.tsv"), "title_id\t"+wonderID+"\nname\tthe pack there was\n", 0o600)
	p.wantCode(p.cancelAt(emulators.PrepareStepShaders), errs.CodeCancelled, true)
	p.wantNothingLeft()
	if data, _ := os.ReadFile(filepath.Join(p.packDir(), "pack.tsv")); !strings.Contains(string(data), "the pack there was") {
		t.Errorf("the game's previous pack is gone: %q", data)
	}
}

// The launcher moves the pack there was aside, then the new one in: stopped between the two, the game would be
// left with none.
func TestAPrepareStoppedWhileItReplacesThePackKeepsTheOneThereWas(t *testing.T) {
	p := newPreparing(t, emulatorstest.BananaStage+`mv "$OUT" "$ST/old"
echo 'progress 10 10 translate' > "$LOGF"
read _ < "$HOME/never"
`)
	p.fifo("never")
	p.write(filepath.Join(p.packDir(), "pack.tsv"), "title_id\t"+wonderID+"\nname\tthe pack there was\n", 0o600)
	p.wantCode(p.cancelAt(emulators.PrepareStepShaders), errs.CodeCancelled, true)
	p.wantNothingLeft()
	if data, _ := os.ReadFile(filepath.Join(p.packDir(), "pack.tsv")); !strings.Contains(string(data), "the pack there was") {
		t.Errorf("the game's previous pack is gone: %q", data)
	}
}

// A launcher that dies leaves its packer behind: it is stopped too, and its half-made pack removed.
func TestALauncherThatDiesLeavesNoPackerBehind(t *testing.T) {
	p := newPreparing(t, packing+`read _ < "$HOME/gate"
exit 1
`)
	p.fifo("never")
	next := open(t, p.fifo("gate"))
	err := p.prepare(t.Context(), func(at emulators.PrepareProgress) {
		if at.Step == emulators.PrepareStepShaders {
			next()
		}
	})
	p.wantCode(err, errs.CodePrepareFailed, true)
	p.wantNothingLeft()
}

// The first-use setup runs before any packer: what it started goes with a launcher that dies then, too.
func TestALauncherThatDiesSettingUpLeavesNothingBehind(t *testing.T) {
	p := newPreparing(t, `(read _ < "$HOME/never") &
echo "Setting up Python and .NET (several minutes)..."
read _ < "$HOME/gate"
echo "Getting the pack tools failed." >&2
exit 1
`)
	p.fifo("never")
	next := open(t, p.fifo("gate"))
	err := p.prepare(t.Context(), func(at emulators.PrepareProgress) {
		if at.Step == emulators.PrepareStepTools {
			next()
		}
	})
	p.wantCode(err, errs.CodePrepareFailed, true)
	p.wantNothingLeft()
}

// An armcade that died left its launcher going, and a pack half made: the next one to prepare ends both.
func TestWhatADeadArmcadeLeftIsReclaimed(t *testing.T) {
	p := newPreparing(t, packBody)
	orphan := exec.Command("sh", "-c", `read _ < "$0"`, p.fifo("never"))
	if err := p.groups.Start(p.group, orphan); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = orphan.Wait() })
	pack := p.packDir()
	left := p.files()
	p.write(filepath.Join(p.stage(), "pack", "shaders.bin"), "half", 0o600)
	p.write(filepath.Join(p.stage(), "old", "pack.tsv"), "the pack there was\n", 0o600)
	if err := p.executor.Reclaim(p.group.Name, left, nil); err != nil {
		t.Fatal(err)
	}
	p.wantNothingLeft()
	if data, _ := os.ReadFile(filepath.Join(pack, "pack.tsv")); string(data) != "the pack there was\n" {
		t.Errorf("the pack set aside is not back: %q", data)
	}
	if err := p.prepare(t.Context(), nil); err != nil {
		t.Errorf("preparing after it: %+v", err)
	}
}

// With nothing left behind there is nothing to reclaim, and a pack in place is not touched.
func TestReclaimingLeavesAFinishedPackAlone(t *testing.T) {
	p := newPreparing(t, packBody)
	pack := p.packDir()
	p.write(filepath.Join(pack, "pack.tsv"), "the new pack\n", 0o600)
	if err := p.executor.Reclaim(p.group.Name, p.files(), nil); err != nil {
		t.Fatal(err)
	}
	if err := p.executor.Reclaim(p.group.Name, emulators.PrepareFiles{}, nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(pack, "pack.tsv")); string(data) != "the new pack\n" {
		t.Errorf("the pack changed: %q", data)
	}
}

// The real launcher starts its packer with setsid, and the packer each of its rewriters in a session of its own,
// where stopping the launcher's process group reaches neither: a real group holds them all. The rewriter says it
// runs before the packer's log tells the step the test cancels at.
func TestACancelledPrepareStopsWhatLeftTheLaunchersSession(t *testing.T) {
	p := newPreparing(t, `setsid sh -c "mkdir -p '$ST/pack'; : > '$ST/lock'; setsid sh -c 'echo \$\$ > \"$HOME/rewriter.pid\"; read _ < \"$HOME/never\"' & while [ ! -s '$HOME/rewriter.pid' ]; do :; done; echo 'progress 1 10 translate' > '$LOGF'; read _ < '$HOME/never'" "$f" &
wait
`)
	p.group = proctest.Group(t)
	// The tests of supervise leave SIGTERM ignored in this process, and so in what it starts: killed, then.
	p.group.Grace = 50 * time.Millisecond
	p.executor = NewExecutor(nil)
	p.executor.Running = func(func(string) bool) bool { return false } // whatever runs on this machine
	p.executor.Commands = nil
	p.fifo("never")
	p.wantCode(p.cancelAt(emulators.PrepareStepShaders), errs.CodeCancelled, true)
	p.wantNothingLeft()
	if _, err := os.Stat(filepath.Join(p.home.User, "rewriter.pid")); err != nil {
		t.Errorf("the rewriter never ran: %v", err)
	}
}

// Where no group can be asked about, what a dead armcade left may still run: nothing of it is removed.
func TestNothingIsTidiedUnderWhatMayStillRun(t *testing.T) {
	p := newPreparing(t, packBody)
	left := p.files()
	p.write(filepath.Join(p.stage(), "pack", "shaders.bin"), "half", 0o600)
	p.executor.Active = func(string) (bool, error) { return false, proc.ErrUnavailable }
	if err := p.executor.Reclaim(p.group.Name, left, nil); !errors.Is(err, proc.ErrUnavailable) {
		t.Errorf("got %v, want proc.ErrUnavailable", err)
	}
	p.executor.Active = func(string) (bool, error) { return true, nil }
	p.executor.Stop = func(string) error { return errors.New("it does not stop") }
	if err := p.executor.Reclaim(p.group.Name, left, nil); err == nil {
		t.Error("a group that does not stop: got no error")
	}
	if _, err := os.Stat(filepath.Join(p.stage(), "pack", "shaders.bin")); err != nil {
		t.Errorf("what was being written is gone: %v", err)
	}
}

// A preparation whose group does not stop says so, for its caller to keep what it noted of it.
func TestAPreparationThatDoesNotStopIsToldApart(t *testing.T) {
	p := newPreparing(t, packBody)
	stop := p.executor.Stop
	p.executor.Stop = func(string) error { return errors.New("it does not stop") }
	t.Cleanup(func() { _ = stop(p.group.Name) })
	described, err := emulators.BananaNative{}.Preparation(emulators.PrepareRequest{Executable: p.exe, Game: p.game,
		Home: p.home, Environ: []string{"PATH=" + os.Getenv("PATH")}})
	if err != nil {
		t.Fatal(err)
	}
	err = p.executor.Prepare(t.Context(), p.group, described, func(emulators.PrepareProgress) {})
	if !errors.Is(err, ErrStillRunning) {
		t.Errorf("got %v, want ErrStillRunning", err)
	}
}

// A cancel while the tool is still being started ends the start, and is a cancel like any other.
func TestAPrepareCancelledWhileItStartsIsCancelled(t *testing.T) {
	p := newPreparing(t, packBody)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p.executor.Start = func(_ proc.Group, cmd *exec.Cmd) error {
		cancel()
		return fmt.Errorf("%w: the start was ended", proc.ErrUnavailable)
	}
	p.wantCode(p.prepare(ctx, nil), errs.CodeCancelled, false)
	p.wantNothingLeft()
}

// A packer started outside armcade, from the AppImage's own picker, writes the same files: the launcher refuses
// beside it, and nothing of its work is touched.
func TestAPrepareRefusedBesideAnotherPackerLeavesItsWorkAlone(t *testing.T) {
	p := newPreparing(t, `echo "A game is already being prepared." >&2
exit 1
`)
	p.write(filepath.Join(p.stage(), "pack", "shaders.bin"), "the other packer's", 0o600)
	p.write(p.logFile(), "progress 1 4 translate\n", 0o600)
	err := p.prepare(t.Context(), nil)
	p.wantCode(err, errs.CodePrepareBusy, true)
	if _, err := os.Stat(filepath.Join(p.stage(), "pack", "shaders.bin")); err != nil {
		t.Errorf("the other packer's output is gone: %v", err)
	}
	if data, _ := os.ReadFile(p.logFile()); string(data) != "progress 1 4 translate\n" {
		t.Errorf("the other packer's log is now %q", data)
	}
	if len(p.steps) != 0 {
		t.Errorf("got progress %v from a log that is not this run's", p.steps)
	}
}

// A packer already running was started outside armcade (the caller ended armcade's own): nothing is started
// beside it, and its files, of the same names, are left as they are.
func TestNothingIsPreparedBesideAPackerArmcadeDidNotStart(t *testing.T) {
	p := newPreparing(t, packBody)
	p.executor.Commands = func(match func([]string) bool) bool {
		return match([]string{"python3", "/tmp/.mount_x/usr/share/banananative/src/scripts/pack_android.py", "a.nup"})
	}
	p.write(filepath.Join(p.stage(), "pack", "shaders.bin"), "the other packer's", 0o600)
	p.write(p.logFile(), "progress 1 4 translate\n", 0o600)
	p.wantCode(p.prepare(t.Context(), nil), errs.CodePrepareBusy, false)
	if _, err := os.Stat(filepath.Join(p.stage(), "pack", "shaders.bin")); err != nil {
		t.Errorf("the other packer's output is gone: %v", err)
	}
	if len(p.steps) != 0 {
		t.Errorf("got progress %v", p.steps)
	}
}

// One that starts as armcade's launcher does: a cancel then removes nothing of it either.
func TestACancelRemovesNothingOfAPackerThatStartedSince(t *testing.T) {
	p := newPreparing(t, `echo "Downloading the source..."
read _ < "$HOME/never"
`)
	p.fifo("never")
	asked := 0
	p.executor.Commands = func(func([]string) bool) bool { asked++; return asked > 1 }
	p.write(filepath.Join(p.stage(), "pack", "shaders.bin"), "the other packer's", 0o600)
	p.wantCode(p.cancelAt(emulators.PrepareStepTools), errs.CodeCancelled, true)
	if _, err := os.Stat(filepath.Join(p.stage(), "pack", "shaders.bin")); err != nil {
		t.Errorf("the other packer's output is gone: %v", err)
	}
}

// A tool that ends well as the cancel reaches it prepared the game: that is what is told.
func TestAToolThatEndsWellAsItIsCancelledPreparedTheGame(t *testing.T) {
	// A shell cannot trap a signal it was started ignoring, and a test before this one may have left it ignored
	// in this process (Supervise): taking it here is what gives it back to what is started.
	taken := make(chan os.Signal, 1)
	signal.Notify(taken, syscall.SIGTERM)
	defer signal.Stop(taken)
	p := newPreparing(t, `trap 'exec 3>"$HOME/gone"; exit 0' TERM
`+packBody+`echo "Downloading the source..."
read _ < "$HOME/never" &
wait $! # a shell runs a trap while it waits for a program, not while it opens a pipe
`)
	p.fifo("never")
	// The group is stopped once the tool ended by itself: the pipe it opens as it goes is closed by its end.
	gone, stop := p.fifo("gone"), p.executor.Stop
	p.executor.Stop = func(name string) error {
		_, _ = os.ReadFile(gone)
		return stop(name)
	}
	if err := p.cancelAt(emulators.PrepareStepTools); err != nil {
		t.Fatalf("got %+v, want the game prepared", err)
	}
	if _, err := os.Stat(filepath.Join(p.packDir(), "pack.tsv")); err != nil {
		t.Errorf("the pack is gone: %v", err)
	}
}

// What a dead armcade noted may since be the files of a packer started outside armcade: they are its own.
func TestNothingIsTidiedUnderAPackerArmcadeDidNotStart(t *testing.T) {
	p := newPreparing(t, packBody)
	left := p.files()
	p.write(filepath.Join(p.stage(), "pack", "shaders.bin"), "the other packer's", 0o600)
	packing := true
	p.executor.Commands = func(match func([]string) bool) bool {
		return packing && match([]string{"python3", "/x/scripts/pack_android.py"})
	}
	rival := emulators.BananaNative{}.Rival
	if err := p.executor.Reclaim(p.group.Name, left, rival); errs.CodeOf(err) != errs.CodePrepareBusy {
		t.Errorf("got %v, want prepare_busy", err)
	}
	if _, err := os.Stat(filepath.Join(p.stage(), "pack", "shaders.bin")); err != nil {
		t.Fatalf("the other packer's output is gone: %v", err)
	}
	packing = false
	if err := p.executor.Reclaim(p.group.Name, left, rival); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.files().Stages + "a1b2c3"); err == nil {
		t.Error("with no packer left, what was half made is still there")
	}
}

// A tool that ends well as it is stopped, its work not done, was cancelled: that is no failure of its own.
func TestAToolStoppedBeforeItsWorkIsDoneWasCancelled(t *testing.T) {
	taken := make(chan os.Signal, 1) // see TestAToolThatEndsWellAsItIsCancelledPreparedTheGame
	signal.Notify(taken, syscall.SIGTERM)
	defer signal.Stop(taken)
	p := newPreparing(t, `trap 'exec 3>"$HOME/gone"; exit 0' TERM
mkdir -p "$ST/pack"; : > "$ST/lock"
echo "Downloading the source..."
read _ < "$HOME/never" &
wait $!
`)
	p.fifo("never")
	gone, stop := p.fifo("gone"), p.executor.Stop
	p.executor.Stop = func(name string) error {
		_, _ = os.ReadFile(gone)
		return stop(name)
	}
	p.wantCode(p.cancelAt(emulators.PrepareStepTools), errs.CodeCancelled, true)
	p.wantNothingLeft()
}

func TestTheExecutorOfThisProcessLooksForRivals(t *testing.T) {
	if NewExecutor(nil).Commands == nil {
		t.Error("no way to find a packer started outside armcade")
	}
}

// The launcher finishes a swap cut short after the new pack went in (it has yet to take the user's own files out of
// the old one), at the game's next prepare: the old pack is not armcade's to delete.
func TestAnOldPackThatWasReplacedIsLeftToTheLauncher(t *testing.T) {
	p := newPreparing(t, packBody)
	p.write(filepath.Join(p.packDir(), "pack.tsv"), "the new pack\n", 0o600)
	mine := filepath.Join(p.stage(), "old", "mine.txt")
	p.write(mine, "the user's", 0o600)
	Tidy(p.files())
	if _, err := os.Stat(mine); err != nil {
		t.Errorf("the old pack is gone: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(p.packDir(), "pack.tsv")); string(data) != "the new pack\n" {
		t.Errorf("the new pack is now %q", data)
	}
}

// What the old pack leaves once nothing in it is needed is deleted.
func TestAFinishedStageIsRemoved(t *testing.T) {
	p := newPreparing(t, packBody)
	p.write(filepath.Join(p.packDir(), "pack.tsv"), "the new pack\n", 0o600)
	p.write(filepath.Join(p.stage(), "done", "pack.tsv"), "the old pack\n", 0o600)
	Tidy(p.files())
	p.wantNothingLeft()
}

// A prepare holds its stage's lock for as long as it runs, before its packer starts and after it ended too.
func TestAStageInUseIsLeftAlone(t *testing.T) {
	p := newPreparing(t, packBody)
	half := filepath.Join(p.stage(), "pack", "shaders.bin")
	p.write(half, "half", 0o600)
	lock, err := os.Open(filepath.Join(p.stage(), "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	Tidy(p.files())
	if _, err := os.Stat(half); err != nil {
		t.Errorf("a stage in use was touched: %v", err)
	}
}

// A disk mounted in the old pack went into the stage with it: removing the stage would delete what is on the disk.
// Mounting takes a namespace of its own, so the test runs itself again in one.
func TestAStageWithADiskMountedInItIsLeftAlone(t *testing.T) {
	const inside = "ARMCADE_TEST_IN_NAMESPACE"
	if os.Getenv(inside) == "" {
		if out, err := exec.Command("unshare", "-rm", "true").CombinedOutput(); err != nil {
			t.Skipf("no namespace to mount in: %v %s", err, out)
		}
		again := exec.Command("unshare", "-rm", os.Args[0], "-test.run", "^"+t.Name()+"$")
		again.Env = append(os.Environ(), inside+"=1")
		if out, err := again.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	p := newPreparing(t, packBody)
	p.write(filepath.Join(p.packDir(), "pack.tsv"), "the new pack\n", 0o600)
	disk := filepath.Join(p.stage(), "done", "my disk") // a space, which mountinfo escapes
	if err := os.MkdirAll(disk, 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("mount", "-t", "tmpfs", "none", disk).CombinedOutput(); err != nil {
		t.Fatalf("mount: %v %s", err, out)
	}
	defer func() { _ = exec.Command("umount", disk).Run() }()
	p.write(filepath.Join(disk, "save.bin"), "the user's", 0o600)
	link := filepath.Join(t.TempDir(), "packs") // as /home is of /var/home: mounts are told by their real path
	if err := os.Symlink(filepath.Dir(p.packDir()), link); err != nil {
		t.Fatal(err)
	}
	Tidy(emulators.PrepareFiles{Final: filepath.Join(link, wonderID),
		Stages: filepath.Join(link, "."+wonderID+"-prepare-")})
	if _, err := os.Stat(filepath.Join(disk, "save.bin")); err != nil {
		t.Errorf("what was on the disk is gone: %v", err)
	}
}

// Only a folder that holds what a stage does is one: anything else of that name is the user's.
func TestAFolderThatIsNoStageIsLeftAlone(t *testing.T) {
	p := newPreparing(t, packBody)
	other := filepath.Join(p.stage(), "notes.txt")
	p.write(other, "the user's", 0o600)
	unlocked := filepath.Join(p.files().Stages+"d4e5f6", "pack", "shaders.bin") // no lock: no telling whether it is in use
	p.write(unlocked, "half", 0o600)
	Tidy(p.files())
	for _, path := range []string{other, unlocked} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("removed: %v", err)
		}
	}
}
