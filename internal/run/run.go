// Package run starts a game: it checks what the game needs, installs its emulator when missing, builds the
// emulator command and replaces the process with the emulator.
package run

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Variables a caller injects that must not reach the emulator (Steam adds its overlay and runtime).
var dropped = []string{"LD_PRELOAD", "LD_LIBRARY_PATH"}

// Runner holds what a run depends on, so tests can replace exec, the emulators and the environment.
type Runner struct {
	Systems []systems.System
	Pick    func(game systems.File) (choices.Pick, bool, error) // what runs the game (package choices)
	// PickSystem is what runs games of a system with no choice of their own: what boots its BIOS.
	PickSystem func(system systems.ID) (choices.Pick, bool, error)
	Check      func(emulators.Build) ([]*errs.Error, error) // what stops it from running (package check)
	// Install installs a missing emulator, or version of it ("" for its latest); nil reports it instead.
	Install func(b emulators.Build, version string) error
	// Prepare writes the config the emulator needs to run the game unattended (emulators.Preparer); nil skips it.
	Prepare func(emulators.Build) error
	Store   emulators.Store
	Environ []string
	Exec    func(argv0 string, argv, envv []string) error // syscall.Exec in production
	Now     func() time.Time
	Logs    string // directory of last-run.json
}

// New returns the runner of this process: the systems games are recognised with (with the installed keys), the
// emulators chosen for them, the real environment and exec.
func New(among []systems.System, store emulators.Store, chosen choices.Store,
	check func(emulators.Build) ([]*errs.Error, error), install func(emulators.Build, string) error,
	home emulators.Home, logs string) Runner {
	return Runner{
		Prepare: func(b emulators.Build) error {
			if p, ok := b.Emulator.(emulators.Preparer); ok {
				return p.Prepare(home)
			}
			return nil
		},
		Systems:    among,
		Pick:       chosen.PickFor(),
		PickSystem: chosen.SystemPick,
		Check:      check,
		Install:    install,
		Store:      store,
		Environ:    os.Environ(),
		Exec:       syscall.Exec,
		Now:        time.Now,
		Logs:       logs,
	}
}

// Plan is a checked, ready to exec run.
type Plan struct {
	Game     systems.File
	Build    emulators.Build
	Emulator string
	Version  string // the emulator version run
	Args     []string
	Env      []string // full environment
}

// Result is the outcome of the last run, read by the plugin after the game stops.
type Result struct {
	Path            string      `json:"path"`
	Emulator        string      `json:"emulator,omitempty"`
	EmulatorVersion string      `json:"emulator_version,omitempty"`
	At              time.Time   `json:"at"`
	Status          string      `json:"status"` // started (handed to the emulator) or failed
	Error           *errs.Error `json:"error,omitempty"`
}

// Run statuses.
const (
	Started = "started"
	Failed  = "failed"
)

// Plan checks everything the game at path (absolute) needs and builds its command. A missing emulator is
// installed, but only once nothing else stops the game: no download for a game that cannot run anyway.
func (r Runner) Plan(path string) (Plan, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return Plan{}, errs.New(errs.GameMissing, errs.Params{"path": path}, "game file not found: "+path)
	}
	game, err := systems.Recognise(r.Systems, path)
	if err != nil {
		return Plan{}, err
	}
	if game.Kind != systems.KindGame {
		return Plan{}, errs.New(errs.NotAGame, errs.Params{"path": path, "kind": game.Kind},
			"not a playable game but "+string(game.Kind)+": "+path)
	}
	pick, ok, err := r.Pick(game)
	if err != nil {
		return Plan{}, err
	}
	return r.plan(game, pick, ok, pick.Build.Emulator.Command)
}

// PlanBIOS checks everything booting system's BIOS needs, with the emulator that runs its games, and builds its
// command: the console's own menu, where its settings (a PS2's language) are changed.
func (r Runner) PlanBIOS(system systems.ID) (Plan, error) {
	pick, ok, err := r.PickSystem(system)
	if err != nil {
		return Plan{}, err
	}
	booter, boots := pick.Build.Emulator.(emulators.BIOSBooter)
	if ok && !boots {
		return Plan{}, errs.New(errs.EmulatorUnsupported, errs.Params{"system": system, "emulator": pick.Build.ID},
			pick.Build.Name+" cannot boot the "+string(system)+" BIOS")
	}
	var command func(emulators.LaunchRequest) emulators.Command
	if boots {
		command = booter.BIOSCommand
	}
	return r.plan(systems.File{System: system}, pick, ok, command)
}

// plan checks what game needs to run with pick (ok: there is one) and builds its emulator's command.
func (r Runner) plan(game systems.File, pick choices.Pick, ok bool,
	command func(emulators.LaunchRequest) emulators.Command) (Plan, error) {
	if !ok {
		return Plan{}, errs.New(errs.EmulatorUnsupported, errs.Params{"system": game.System, "arch": r.Store.Arch},
			"no emulator runs "+string(game.System)+" games on "+string(r.Store.Arch))
	}
	build := pick.Build
	problems, err := r.Check(build)
	if err != nil {
		return Plan{}, err
	}
	blocking := slices.DeleteFunc(slices.Clone(problems), func(p *errs.Error) bool {
		return p.Code == errs.EmulatorMissing && r.Install != nil
	})
	if len(blocking) > 0 {
		return Plan{}, blocking[0]
	}
	exe, version, err := r.executable(pick)
	if errs.CodeOf(err) == errs.EmulatorMissing && r.Install != nil {
		if err := r.Install(build, pick.Version); err != nil {
			return Plan{}, err
		}
		exe, version, err = r.executable(pick)
	}
	if err != nil {
		return Plan{}, err
	}
	cmd := command(emulators.LaunchRequest{Executable: exe, Game: game.Path, Arch: r.Store.Arch})
	return Plan{Game: game, Build: build, Emulator: build.ID, Version: version, Args: cmd.Args,
		Env: environment(r.Environ, cmd.Env)}, nil
}

// executable returns the AppImage of the picked version, the current one when none is picked, and that version.
func (r Runner) executable(p choices.Pick) (exe, version string, err error) {
	if p.Version == "" {
		inst, ok, err := r.Store.Installed(p.Build.ID)
		if err != nil || !ok {
			_, err = r.Store.CurrentExecutable(p.Build) // emulator_missing
			return "", "", err
		}
		return r.Store.Executable(p.Build.ID, inst.Current), inst.Current, nil
	}
	exe = r.Store.Executable(p.Build.ID, p.Version)
	if _, err := os.Stat(exe); err != nil {
		return "", "", errs.New(errs.EmulatorMissing, errs.Params{"emulator": p.Build.ID, "version": p.Version},
			p.Build.Name+" "+p.Version+" is not installed")
	}
	return exe, p.Version, nil
}

// Run plans the game and execs its emulator. It returns only on failure; the result is recorded either way.
func (r Runner) Run(path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	plan, err := r.Plan(path)
	if err != nil {
		return r.fail(Result{Path: path}, err)
	}
	return r.start(plan, path)
}

// RunBIOS plans booting system's BIOS and execs its emulator, as Run does a game; the result's path is
// "bios:<system>".
func (r Runner) RunBIOS(system systems.ID) error {
	path := "bios:" + string(system)
	plan, err := r.PlanBIOS(system)
	if err != nil {
		return r.fail(Result{Path: path}, err)
	}
	return r.start(plan, path)
}

// start prepares the emulator's config, records the run and execs it.
func (r Runner) start(plan Plan, path string) error {
	result := Result{Path: path, Emulator: plan.Emulator, EmulatorVersion: plan.Version, At: r.Now().UTC(),
		Status: Started}
	if r.Prepare != nil {
		if err := r.Prepare(plan.Build); err != nil {
			return r.fail(result, err)
		}
	}
	_ = r.record(result) // a diagnostic: a full disk or a read-only log folder must not stop the game
	if err := r.Exec(plan.Args[0], plan.Args, plan.Env); err != nil {
		return r.fail(result, errs.New(errs.ExecFailed, errs.Params{"emulator": plan.Emulator, "errno": errno(err)},
			"cannot start "+plan.Emulator+": "+err.Error()))
	}
	return nil // unreachable after a successful exec
}

// errno returns the system error number behind err, or 0 when there is none.
func errno(err error) int {
	if e, ok := errors.AsType[syscall.Errno](err); ok {
		return int(e)
	}
	return 0
}

// Last returns the result of the last run.
func (r Runner) Last() (Result, bool, error) {
	var res Result
	found, err := state.Read(r.lastFile(), &res)
	return res, found, err
}

func (r Runner) fail(res Result, err error) error {
	coded, ok := errors.AsType[*errs.Error](err)
	if !ok {
		coded = errs.New(errs.Internal, nil, err.Error())
	}
	res.Status, res.Error, res.At = Failed, coded, r.Now().UTC()
	return errors.Join(err, r.record(res))
}

func (r Runner) record(res Result) error {
	return state.Write(r.lastFile(), res, 0o600)
}

func (r Runner) lastFile() string { return filepath.Join(r.Logs, "last-run.json") }

// environment returns environ without the dropped variables and the ones extra overrides, followed by extra.
func environment(environ, extra []string) []string {
	skip := slices.Clone(dropped)
	for _, kv := range extra {
		key, _, _ := strings.Cut(kv, "=")
		skip = append(skip, key)
	}
	env := slices.DeleteFunc(slices.Clone(environ), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return slices.Contains(skip, key)
	})
	return append(env, extra...)
}
