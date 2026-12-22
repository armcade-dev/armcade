package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/proc"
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
			defer lock.unlock()
			group := proc.Group{Name: "armcade-prepare-" + b.Emulator.ID(), Description: game.Path, Grace: prepareGrace}
			executor := env.Executor
			executor.Free = func(dir string) (uint64, error) { return env.FreeSpace(existing(dir)) }
			// The lock is ours, so no armcade prepares: what still runs in the group, or lies half made, is of one
			// that died.
			if err := executor.Reclaim(group.Name, lock.left()); err != nil {
				return err
			}
			defer func() { _ = lock.note(emulators.PrepareFiles{}) }() // tidied: Reclaim did, and Prepare does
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
				Environ: os.Environ()})
			if err != nil {
				return ofEmulator(err, b)
			}
			if err := lock.note(p.PrepareFiles); err != nil {
				return err
			}
			if err := executor.Prepare(ctx, group, p, report); err != nil {
				return ofEmulator(err, b)
			}
			return env.Print(prepareOutput{game.Path, b.ID, preparer.Prepared(home, game)})
		},
	}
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
// game of it meanwhile (run), as both would not fit in memory. The lock is the kernel's (flock), so it goes with
// the process, however it ends: it says an armcade is preparing. What that armcade started is another matter: it
// runs in a group (proc.Group), which outlives an armcade that dies and is stopped by the next to take the lock.
func (e *Env) prepareLock(b emulators.Build) string {
	return filepath.Join(e.Dirs.Data, "prepare-"+b.Emulator.ID()+".lock")
}

// heldLock is a prepare's lock, held. Its file holds the files the prepare makes (emulators.PrepareFiles, as JSON)
// while it runs, for the next holder to tidy up when this one dies.
type heldLock struct{ f *os.File }

// lockPrepare takes the lock at path, or fails with prepare_busy when a prepare holds it.
func lockPrepare(path string) (*heldLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) // close-on-exec: what the prepare starts never holds it
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errs.New(errs.CodePrepareBusy, nil, "a game is already being prepared")
		}
		return nil, &os.PathError{Op: "flock", Path: path, Err: err}
	}
	return &heldLock{f}, nil
}

// unlock gives the lock back, with what is noted in it.
func (l *heldLock) unlock() { _ = l.f.Close() } // closing unlocks

// left returns the files the last holder noted and never cleared, as it died; the zero value for none.
func (l *heldLock) left() emulators.PrepareFiles {
	var files emulators.PrepareFiles
	if data, err := io.ReadAll(io.NewSectionReader(l.f, 0, 1<<20)); err == nil {
		_ = json.Unmarshal(data, &files) // not what a holder writes: nothing noted
	}
	return files
}

// note writes the files this holder's prepare makes.
func (l *heldLock) note(files emulators.PrepareFiles) error {
	data, err := json.Marshal(files)
	if err != nil {
		return err
	}
	if err := l.f.Truncate(0); err != nil {
		return err
	}
	_, err = l.f.WriteAt(data, 0)
	return err
}

// preparing reports whether a prepare holds the lock at path.
func preparing(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	lock, err := lockPrepare(path)
	if err != nil {
		return errs.CodeOf(err) == errs.CodePrepareBusy
	}
	lock.unlock()
	return false
}
