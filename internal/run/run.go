// Package run starts a game: it checks what the game needs, installs its emulator when missing, builds the
// emulator command and replaces the process with the emulator (or, for a build that runs from its AppImage, stays
// as its parent: see supervise). It also executes the preparation of a game whose emulator needs one (Executor).
package run

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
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
	// Check is what stops a build, with the core it loads ("" for none), from booting a BIOS (check.Checker.Pick).
	Check func(b emulators.Build, core string) ([]*errs.Error, error)
	// CheckGame is everything that stops a game from running with a build and its core (check.Checker.Game). It is
	// asked again once a run installed something, so each call must read the device anew.
	CheckGame func(b emulators.Build, core string, game systems.File) ([]*errs.Error, error)
	// Install installs a missing emulator (its latest release); nil reports it instead.
	Install func(b emulators.Build) error
	// InstallCore installs what b's frontend lacks to load core, each only when missing: its resources, the core
	// (its newest build). nil reports a missing core instead.
	InstallCore func(b emulators.Build, core string) error
	// Prepare writes the config the emulator needs to run the game unattended (emulators.Preparer); nil skips it.
	Prepare   func(emulators.Build) error
	Emulators emulators.Installations
	// HomeOf is where a build keeps its files, for its commands.
	HomeOf  func(emulators.Build) emulators.Home
	Arch    platform.Arch // the device's
	Environ []string
	Exec    func(argv0 string, argv, envv []string) error // syscall.Exec in production
	// Supervise starts a mounted build instead of Exec, staying until it is done (Supervise in production).
	Supervise func(argv0 string, argv, envv []string) error
	Now       func() time.Time
	Logs      string // directory of last-run.json
	// UIScale is the scale an emulator opened on its own interface draws it at (device.Info.UIScale); 0 for none.
	UIScale float64
	// GameDirs are the library's folders an emulator opened on its own interface lists games from
	// (emulators.GameDirs); those missing are skipped.
	GameDirs []string
}

// New returns the runner of this process: the systems games are recognised with (with the installed keys), the
// emulators chosen for them, the real environment and exec. check and checkGame are Runner's Check and CheckGame.
func New(among []systems.System, store emulators.Store, homeOf func(emulators.Build) emulators.Home,
	chosen choices.Store, check func(emulators.Build, string) ([]*errs.Error, error),
	checkGame func(emulators.Build, string, systems.File) ([]*errs.Error, error), install func(emulators.Build) error,
	installCore func(emulators.Build, string) error, prepare func(emulators.Build) error, logs string) Runner {
	return Runner{
		Prepare:     prepare,
		Systems:     among,
		Pick:        chosen.Pick,
		PickSystem:  chosen.SystemPick,
		Check:       check,
		CheckGame:   checkGame,
		Install:     install,
		InstallCore: installCore,
		Emulators:   emulators.NewInstallations(store),
		HomeOf:      homeOf,
		Arch:        store.Arch,
		Environ:     os.Environ(),
		Exec:        syscall.Exec,
		Supervise:   Supervise,
		Now:         time.Now,
		Logs:        logs,
	}
}

// Plan is a checked, ready to exec run.
type Plan struct {
	Game     systems.File
	Build    emulators.Build
	Emulator string
	Args     []string
	Env      []string // full environment
}

// Result is the outcome of the last run, read by the plugin after the game stops.
type Result struct {
	Path     string      `json:"path"`
	Emulator string      `json:"emulator,omitempty"`
	At       time.Time   `json:"at"`
	Status   Status      `json:"status"`
	Error    *errs.Error `json:"error,omitempty"`
}

// Status is how a run ended up.
type Status string

// The statuses of a run.
const (
	StatusStarted Status = "started" // handed to the emulator
	StatusFailed  Status = "failed"
)

// Plan checks everything the game at path (absolute) needs and builds its command. A missing emulator, or a
// frontend's core, is installed, but only once nothing else stops the game: no download for a game that cannot run
// anyway. What only the installed build tells (whether it runs this game) is checked once it is there.
func (r Runner) Plan(path string) (Plan, error) {
	game, err := systems.Resolve(r.Systems, path)
	if err != nil {
		if errs.CodeOf(err) == errs.CodeGameMissing && systems.IsSet(path) {
			_ = systems.DropSet(path) // the playlist of discs that are a set no more: best effort
		}
		return Plan{}, err
	}
	if game.Kind != systems.KindGame {
		return Plan{}, errs.New(errs.CodeNotAGame, errs.Params{"path": path, "kind": game.Kind},
			"not a playable game but "+string(game.Kind)+": "+path)
	}
	pick, ok, err := r.Pick(game)
	if err != nil {
		return Plan{}, err
	}
	var command func(emulators.LaunchRequest) emulators.Command
	if ok { // with no emulator, plan says so
		command = pick.Build.Emulator.Command
	}
	return r.plan(game, pick, ok, command, func() ([]*errs.Error, error) {
		return r.CheckGame(pick.Build, pick.Core, game)
	})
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
		return Plan{}, errs.New(errs.CodeEmulatorUnsupported, errs.Params{"system": system, "emulator": pick.Build.ID},
			pick.Build.Name+" cannot boot the "+string(system)+" BIOS")
	}
	var command func(emulators.LaunchRequest) emulators.Command
	if boots {
		command = booter.BIOSCommand
	}
	return r.plan(systems.File{System: system}, pick, ok, command, func() ([]*errs.Error, error) {
		return r.Check(pick.Build, pick.Core)
	})
}

// plan checks what game needs to run with pick (ok: there is one), asking problems for what stops it, and builds
// its emulator's command.
func (r Runner) plan(game systems.File, pick choices.Pick, ok bool,
	command func(emulators.LaunchRequest) emulators.Command, problems func() ([]*errs.Error, error)) (Plan, error) {
	if !ok {
		return Plan{}, check.NoRunner(game, r.Arch)
	}
	build := pick.Build
	found, err := problems()
	if err != nil {
		return Plan{}, err
	}
	installable := func(p *errs.Error) bool { // what a run installs itself
		return (p.Code == errs.CodeEmulatorMissing && r.Install != nil) ||
			(p.Code == errs.CodeCoreMissing && r.InstallCore != nil)
	}
	if i := slices.IndexFunc(found, func(p *errs.Error) bool { return !installable(p) }); i >= 0 {
		return Plan{}, found[i]
	}
	exe, err := r.installed(build)
	if err != nil {
		return Plan{}, err
	}
	core, err := r.core(build, pick.Core)
	if err != nil {
		return Plan{}, err
	}
	if len(found) > 0 { // something was installed: what could not be told without it is checked now
		if found, err = problems(); err != nil {
			return Plan{}, err
		}
		if len(found) > 0 {
			return Plan{}, found[0]
		}
	}
	launched := game.Path
	switch {
	case len(game.Discs) == 0:
	case noPlaylists(build, pick.Core): // its first disc alone: the core would load nothing
		launched = game.Discs[0].Path
	default: // a disc set: its playlist, which the emulator is given, is written now
		if err := systems.WriteSet(game); err != nil {
			return Plan{}, err
		}
	}
	cmd := command(emulators.LaunchRequest{Executable: exe, Game: launched, Identity: game.Identity, Arch: r.Arch,
		Core: core, Marker: game.Marker, Home: r.HomeOf(build)})
	cmd = build.Wrap(cmd, gameFolder(game)...)
	return Plan{Game: game, Build: build, Emulator: build.ID, Args: cmd.Args, Env: environment(r.Environ, cmd.Env)},
		nil
}

// gameFolder is what a Flatpak's sandbox is given to read: a folder game's own folder, else the file's; nothing for a
// BIOS, which has no game.
func gameFolder(game systems.File) []string {
	switch {
	case game.Path == "":
		return nil
	case game.Marker != "":
		return []string{game.Path}
	}
	return []string{filepath.Dir(game.Path)}
}

// PlanEmulator builds the command of b's own interface, installing b when it is missing. No game runs, so nothing a
// game needs (system files, a core) stops it: the emulator's interface is where some of that is put right. An
// emulator with no interface a controller drives (not emulators.Openable) is open_unsupported, and not installed.
// A Flatpak's sandbox is given gameDirs to read, the folders its game list shows.
func (r Runner) PlanEmulator(b emulators.Build, gameDirs []string) (Plan, error) {
	openable, ok := b.Emulator.(emulators.Openable)
	if !ok {
		return Plan{}, errs.New(errs.CodeOpenUnsupported, errs.Params{"emulator": b.ID},
			b.Name+" has no interface a controller can drive: it only runs games")
	}
	exe, err := r.installed(b)
	if err != nil {
		return Plan{}, err
	}
	cmd := b.Wrap(openable.OpenCommand(emulators.LaunchRequest{Executable: exe, Arch: r.Arch, Home: r.HomeOf(b),
		UIScale: r.UIScale}), gameDirs...)
	return Plan{Build: b, Emulator: b.ID, Args: cmd.Args, Env: environment(r.Environ, cmd.Env)}, nil
}

// installed returns what runs b, installing b first when it is missing and the runner installs.
func (r Runner) installed(b emulators.Build) (string, error) {
	exe, err := r.executable(b)
	if errs.CodeOf(err) != errs.CodeEmulatorMissing || r.Install == nil {
		return exe, err
	}
	if err := r.Install(b); err != nil {
		return "", err
	}
	return r.executable(b)
}

// core returns the file of the core b's frontend loads, installing what it lacks; "" for no core.
func (r Runner) core(b emulators.Build, core string) (string, error) {
	f, ok := b.Emulator.(emulators.Frontend)
	if core == "" || !ok {
		return "", nil
	}
	if r.InstallCore != nil {
		if err := r.InstallCore(b, core); err != nil {
			return "", err
		}
	}
	return emulators.CoresOf(f, r.HomeOf(b), r.Arch).Path(core)
}

// noPlaylists reports whether core, of b's frontend, loads no playlist (emulators.Core.NoPlaylists).
func noPlaylists(b emulators.Build, core string) bool {
	f, ok := b.Emulator.(emulators.Frontend)
	return ok && slices.ContainsFunc(f.Cores(), func(c emulators.Core) bool { return c.ID == core && c.NoPlaylists })
}

// executable returns what runs b's installed version, tidying up first what an older armcade installed (Ready).
func (r Runner) executable(b emulators.Build) (string, error) {
	if err := r.Emulators.Ready(b); err != nil {
		return "", err
	}
	return r.Emulators.CurrentExecutable(b)
}

// Run plans the game and execs its emulator. It returns only on failure; the result is recorded either way.
func (r Runner) Run(path string) error {
	path, err := paths.Resolve(path)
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

// RunEmulator plans opening b's own interface and execs it, as Run does a game; the result's path is
// "emulator:<build>".
func (r Runner) RunEmulator(b emulators.Build) error {
	path := "emulator:" + b.ID
	dirs := r.gameDirsOf(b)
	plan, err := r.PlanEmulator(b, dirs)
	if err != nil {
		return r.fail(Result{Path: path, Emulator: b.ID}, err)
	}
	if len(dirs) > 0 {
		// The interface is what was asked for, the game list an extra: a config that cannot be written (read-only,
		// a full disk) must not keep the emulator from opening.
		_ = b.Emulator.(emulators.GameDirs).AddGameDirs(r.HomeOf(b), dirs)
	}
	return r.start(plan, path)
}

// gameDirsOf returns the library's folders b's game list shows: those of GameDirs that exist, none when b keeps no
// game list.
func (r Runner) gameDirsOf(b emulators.Build) []string {
	if _, ok := b.Emulator.(emulators.GameDirs); !ok {
		return nil
	}
	return existingDirs(r.GameDirs)
}

// existingDirs returns the folders of dirs that exist.
func existingDirs(dirs []string) []string {
	return slices.DeleteFunc(slices.Clone(dirs), func(d string) bool {
		info, err := os.Stat(d)
		return err != nil || !info.IsDir()
	})
}

// start prepares the emulator's config, records the run and execs it, or supervises it when its build runs mounted.
func (r Runner) start(plan Plan, path string) error {
	result := Result{Path: path, Emulator: plan.Emulator, At: r.Now().UTC(), Status: StatusStarted}
	if r.Prepare != nil {
		if err := r.Prepare(plan.Build); err != nil {
			return r.fail(result, err)
		}
	}
	if c, ok := plan.Build.Emulator.(emulators.SaveCarrier); ok && r.HomeOf != nil {
		if other := systems.SetTwin(plan.Game); other != "" {
			if err := c.CarrySave(r.HomeOf(plan.Build), plan.Game.Path, other); err != nil {
				return r.fail(result, err)
			}
		}
	}
	_ = r.record(result) // a diagnostic: a full disk or a read-only log folder must not stop the game
	launch := r.Exec
	if plan.Build.Entry.Mounted() {
		launch = r.Supervise
	}
	if err := launch(plan.Args[0], plan.Args, plan.Env); err != nil {
		return r.fail(result, errs.New(errs.CodeExecFailed, errs.Params{"emulator": plan.Emulator, "errno": errno(err)},
			"cannot start "+plan.Emulator+": "+err.Error()))
	}
	return nil // unreachable in production: exec replaced the process, Supervise exited with the emulator's status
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
		coded = errs.New(errs.CodeInternal, nil, err.Error())
	}
	res.Status, res.Error, res.At = StatusFailed, coded, r.Now().UTC()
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
