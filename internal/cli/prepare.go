package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/proc"
	"github.com/armcade-dev/armcade/internal/run"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

// prepareOutput is a game prepared: what runs it and where its pack is.
type prepareOutput struct {
	Path     string `json:"path"`
	Emulator string `json:"emulator"`
	Pack     string `json:"pack"`
}

func (o prepareOutput) String() string {
	return fmt.Sprintf("prepared %s for %s: %s", o.Path, o.Emulator, o.Pack)
}

// newGamesPrepareCmd is the job that prepares a game for the emulator that runs it, installing the emulator when
// it is missing, as run does: the emulator's adapter describes the work (emulators.GamePreparer) and run.Executor
// executes it.
func newGamesPrepareCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "prepare <path>",
		Short: "Prepare a game its emulator runs only once prepared (Banana Native): once, it takes minutes",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			game, err := gameToChoose(env, args[0])
			if err != nil {
				return err
			}
			builds, err := env.builds(ctx)
			if err != nil {
				return err
			}
			chosen, err := env.choices(builds)
			if err != nil {
				return err
			}
			pick, ok, err := chosen.Pick(game)
			if err != nil {
				return err
			}
			if !ok {
				return check.NoRunner(game, env.Arch)
			}
			b := pick.Build
			preparer, ok := b.Emulator.(emulators.GamePreparer)
			if !ok {
				return errs.New(errs.CodePrepareUnsupported, errs.Params{"path": game.Path, "emulator": b.ID},
					b.Name+" runs games as they are, there is nothing to prepare: "+game.Path)
			}
			lock, err := lockPrepare(env.prepareLock(b))
			if err != nil {
				return ofEmulator(err, b)
			}
			defer lock.Unlock()
			group := proc.Group{Name: prepareGroup(b), Description: game.Path, Grace: prepareGrace}
			executor := env.Executor
			executor.Free = func(dir string) (uint64, error) { return env.FreeSpace(existing(dir)) }
			// The lock is ours, so no armcade prepares: what still runs in the group, or lies half made, is of one
			// that died. Where that cannot be told, nothing is started beside what may run.
			if err := executor.Reclaim(group.Name, lock.leftover(), preparer.Rival); err != nil {
				return ofEmulator(groupFailure(err), b)
			}
			if err := lock.note(emulators.PrepareFiles{}); err != nil {
				return err
			}
			exe, err := installedExecutable(ctx, env, b)
			if err != nil {
				return err
			}
			home := env.homeOf(b)
			steps := map[emulators.PrepareStep]*progress{}
			report := func(p emulators.PrepareProgress) {
				at, ok := steps[p.Step]
				if !ok {
					total := int64(prepareUnits)
					if p.Step == emulators.PrepareStepTools {
						total = 0 // no telling how far it is
					}
					at = newProgress(env, string(p.Step), game.Path, "preparing "+game.Title+": "+string(p.Step), total)
					steps[p.Step] = at
				}
				at.at(int64(p.Fraction * prepareUnits))
			}
			p, err := preparer.Preparation(emulators.PrepareRequest{Executable: exe, Game: game, Home: home,
				Environ: os.Environ(), Extras: func() ([]systems.File, error) { return extraFiles(env, game, builds) }})
			if err != nil {
				return ofEmulator(err, b)
			}
			if err := lock.note(p.PrepareFiles); err != nil {
				return err
			}
			err = executor.Prepare(ctx, group, p, report)
			if !errors.Is(err, run.ErrStillRunning) {
				_ = lock.note(emulators.PrepareFiles{}) // nothing runs and nothing is half made
			}
			if errors.Is(err, run.ErrStillRunning) {
				err = groupFailure(err)
			}
			if err != nil {
				return ofEmulator(err, b)
			}
			return env.Print(prepareOutput{game.Path, b.ID, preparer.Prepared(home, game)})
		},
	}
}

// groupFailure is the error of a preparation's group that could not be asked about or stopped: exec_failed with
// no errno, as nothing was executed. What it started may still run, so nothing is started beside it.
func groupFailure(err error) error {
	if errs.CodeOf(err) != "" {
		return err
	}
	what := "cannot stop what an earlier preparation left running: "
	if errors.Is(err, proc.ErrUnavailable) {
		what = "cannot tell what runs in groups, which preparing a game needs: "
	}
	return errs.New(errs.CodeExecFailed, errs.Params{"errno": 0}, what+err.Error())
}

// prepareUnits is what a step's fraction is counted in, for progress, which reports whole percents.
const prepareUnits = 10000

// ofEmulator gives a coded error of b's adapter b as its emulator param, as check does a game's problems; a cancel
// has none.
func ofEmulator(err error, b emulators.Build) error {
	coded, ok := errors.AsType[*errs.Error](err)
	if !ok || coded.Code == errs.CodeCancelled {
		return err
	}
	if coded.Params == nil {
		coded.Params = errs.Params{}
	}
	coded.Params["emulator"] = b.ID
	return coded
}

// installedExecutable returns what runs b, installing its latest release first when armcade has none.
func installedExecutable(ctx context.Context, env *Env, b emulators.Build) (string, error) {
	installed := env.installations()
	executable := func() (string, error) {
		if err := installed.Ready(b); err != nil {
			return "", err
		}
		return installed.CurrentExecutable(b)
	}
	exe, err := executable()
	if errs.CodeOf(err) != errs.CodeEmulatorMissing || !b.Managed() {
		return exe, err
	}
	if _, err := installRelease(ctx, env, b, ""); err != nil {
		return "", err
	}
	return executable()
}

// prepareGrace is how long what a prepare started is given to end, once stopped, before it is killed.
const prepareGrace = 5 * time.Second

// prepareLock is the file a prepare of a game for b's emulator holds locked while it runs: one at a time, and no
// game of it meanwhile (run), as both would not fit in memory. The lock is the kernel's (proc.Lock), so it goes with
// the process, however it ends: it says an armcade is preparing. What that armcade started is another matter: it
// runs in a group (proc.Group), which outlives an armcade that dies and is stopped by the next to take the lock.
func (e *Env) prepareLock(b emulators.Build) string {
	return filepath.Join(e.Dirs.Data, "prepare-"+b.Emulator.ID()+".lock")
}

// heldLock is a prepare's lock, held. Its file holds the files the prepare makes (emulators.PrepareFiles, as JSON)
// while it runs, for the next holder to tidy up when this one dies.
type heldLock struct{ *proc.FileLock }

// lockPrepare takes the lock at path, or fails with prepare_busy when a prepare holds it.
func lockPrepare(path string) (heldLock, error) {
	lock, err := proc.Lock(path)
	if errors.Is(err, proc.ErrLocked) {
		return heldLock{}, errs.New(errs.CodePrepareBusy, nil, "a game is already being prepared")
	}
	return heldLock{lock}, err
}

// leftover returns the files the last holder noted and never cleared, as it died; the zero value for none.
func (l heldLock) leftover() emulators.PrepareFiles {
	data, _ := l.Note()
	return prepareFiles(data)
}

// prepareFiles reads a lock's note; what no holder writes is none.
func prepareFiles(note []byte) emulators.PrepareFiles {
	var files emulators.PrepareFiles
	_ = json.Unmarshal(note, &files)
	return files
}

// note writes the files this holder's prepare makes; the zero value for none.
func (l heldLock) note(files emulators.PrepareFiles) error {
	data, err := json.Marshal(files)
	if err != nil {
		return err
	}
	return l.SetNote(data)
}

// prepareGroup names the group a prepare of a game for b's emulator executes in.
func prepareGroup(b emulators.Build) string { return "armcade-prepare-" + b.Emulator.ID() }

// preparing reports whether a game is being prepared for b's emulator: an armcade holds the lock, which is asked
// for and not taken, so that a launch makes no prepare starting at that instant fail. With the lock free but files
// still noted in it, the armcade that prepared died: what it started may still run, beside the game about to
// start, so it is ended first, as the next prepare would (run.Executor.Reclaim), with the lock held meanwhile: a
// prepare then finds it busy, and so it is. A prepare that ended leaves nothing noted, so a launch after one asks
// for no group.
func (e *Env) preparing(b emulators.Build) (bool, error) {
	path := e.prepareLock(b)
	if held, err := proc.Locked(path); err != nil || held {
		return held, err
	}
	if note, err := os.ReadFile(path); err != nil || prepareFiles(note) == (emulators.PrepareFiles{}) {
		return false, nil // no lock was ever taken, or its last holder left nothing
	}
	lock, err := lockPrepare(path)
	if err != nil { // a prepare took it since, or another launch tidies up
		return errs.CodeOf(err) == errs.CodePrepareBusy, ignoreBusy(err)
	}
	defer lock.Unlock()
	left := lock.leftover()
	if left == (emulators.PrepareFiles{}) {
		return false, nil // tidied since
	}
	var rival func([]string) bool
	if preparer, ok := b.Emulator.(emulators.GamePreparer); ok {
		rival = preparer.Rival
	}
	err = e.Executor.Reclaim(prepareGroup(b), left, rival)
	if errors.Is(err, proc.ErrUnavailable) {
		return false, nil // no telling what runs: nothing is tidied, and the next asks again
	}
	if errs.CodeOf(err) == errs.CodePrepareBusy {
		return true, nil // one started outside armcade: its files stay, and the note for when it ends
	}
	if err != nil {
		return false, ofEmulator(groupFailure(err), b)
	}
	return false, lock.note(emulators.PrepareFiles{})
}

// ignoreBusy returns err unless it is prepare_busy.
func ignoreBusy(err error) error {
	if errs.CodeOf(err) == errs.CodePrepareBusy {
		return nil
	}
	return err
}
