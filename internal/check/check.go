// Package check tells what stops an emulator, and so its games, from running (the emulator not installed, system
// files missing from its folders) and what stops a game alone. It only reads. Problems are coded errors, so the
// plugin shows them like any error.
package check

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Checker answers for one command run. It caches what it reads, so asking for every game of a folder reads each
// emulator once. Emulator, Game and GameOnly may be called from several goroutines.
type Checker struct {
	mu        sync.Mutex // guards problems and executables
	installed emulators.Installations
	homeOf    func(emulators.Build) emulators.Home // where each build keeps its config and data
	problems  map[string][]*errs.Error             // build ID → problems
	// executables is what runs each build's installed version, by build ID; "" for one not installed.
	executables map[string]string
}

// New returns a checker over the installed emulators and their files, each build's in homeOf(build).
func New(installed emulators.Installations, homeOf func(emulators.Build) emulators.Home) *Checker {
	return &Checker{installed: installed, homeOf: homeOf, problems: map[string][]*errs.Error{},
		executables: map[string]string{}}
}

// Emulator returns what stops b from running games; empty when it is ready.
func (c *Checker) Emulator(b emulators.Build) ([]*errs.Error, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if problems, ok := c.problems[b.ID]; ok {
		return problems, nil
	}
	problems := []*errs.Error{}
	if _, err := c.installed.CurrentExecutable(b); err != nil {
		coded, ok := errors.AsType[*errs.Error](err)
		if !ok || coded.Code != errs.CodeEmulatorMissing {
			return nil, err
		}
		problems = append(problems, coded)
	}
	installed, err := c.SystemFiles(b)
	if err != nil {
		return nil, err
	}
	if missing := emulators.MissingSystemFiles(b.Emulator, installed); missing != nil {
		problems = append(problems, missing)
	}
	c.problems[b.ID] = problems
	return problems, nil
}

// Core returns what stops b's core from running games: core_missing when it is not installed, and the system files
// it needs; empty when it is ready, or for no core ("").
func (c *Checker) Core(b emulators.Build, core string) ([]*errs.Error, error) {
	f, ok := b.Emulator.(emulators.Frontend)
	if core == "" || !ok {
		return nil, nil
	}
	var problems []*errs.Error
	if _, ok, err := emulators.CoresOf(f, c.homeOf(b), c.installed.Store.Arch).Find(core); err != nil {
		return nil, err
	} else if !ok {
		problems = append(problems, emulators.CoreMissing(f, core))
	}
	installed, err := c.SystemFiles(b)
	if err != nil {
		return nil, err
	}
	if missing := emulators.MissingCoreFiles(b.Emulator, core, installed); missing != nil {
		problems = append(problems, missing)
	}
	return problems, nil
}

// Pick returns what stops b, and its core when it loads one, from running games: a new list, never nil.
func (c *Checker) Pick(b emulators.Build, core string) ([]*errs.Error, error) {
	emulator, err := c.Emulator(b)
	if err != nil {
		return nil, err
	}
	cores, err := c.Core(b, core)
	if err != nil {
		return nil, err
	}
	return append(append([]*errs.Error{}, emulator...), cores...), nil
}

// SystemFiles returns where b reads each system file installed in its own folders, by key.
func (c *Checker) SystemFiles(b emulators.Build) (map[string]string, error) {
	user, ok := b.Emulator.(emulators.SystemFilesUser)
	if !ok {
		return nil, nil
	}
	return user.InstalledSystemFiles(c.homeOf(b))
}

// Game returns everything that stops game from running with b and the core it loads ("" for none), in order: a
// format b does not read, b's problems (Emulator), the core's (Core), the dump's own and what b's adapter needs of
// the game (emulators.GameChecker). A new list, never nil. It is the one question a run and a game's page ask.
func (c *Checker) Game(ctx context.Context, b emulators.Build, core string, game systems.File) ([]*errs.Error, error) {
	pick, err := c.Pick(b, core)
	if err != nil {
		return nil, err
	}
	format, rest, err := c.own(ctx, b, game)
	if err != nil {
		return nil, err
	}
	return join(format, pick, rest), nil
}

// GameOnly is Game without b's and its core's problems, the same for every game they run: what a listing says of
// each game, doctor saying the rest once. A new list, never nil.
func (c *Checker) GameOnly(ctx context.Context, b emulators.Build, game systems.File) ([]*errs.Error, error) {
	format, rest, err := c.own(ctx, b, game)
	if err != nil {
		return nil, err
	}
	return join(format, rest), nil
}

// own returns what stops game alone from running with b: its format when b does not read it, and the rest, the
// dump's problems and what b's adapter needs of the game. An adapter is not asked about a game it does not read.
func (c *Checker) own(ctx context.Context, b emulators.Build, game systems.File) (format, rest []*errs.Error, err error) {
	if !b.Reads(game.Format) {
		return []*errs.Error{FormatUnsupported(game, c.arch(), &b)}, dump(game), nil
	}
	adapter, err := c.adapter(ctx, b, game)
	if err != nil {
		return nil, nil, err
	}
	return nil, append(dump(game), adapter...), nil
}

// Unrunnable is everything that stops game, which no emulator runs on the device: the dump's own problems and
// NoRunner. What a game's page says of it. A new list, never nil.
func (c *Checker) Unrunnable(game systems.File) []*errs.Error {
	return join(dump(game), []*errs.Error{NoRunner(game, c.arch())})
}

// UnrunnableOnly is Unrunnable without a system no emulator runs at all, the same for every game of it: what a
// listing says of each game, doctor saying the rest once. A format no emulator reads is the game's own, so it stays.
// A new list, never nil.
func (c *Checker) UnrunnableOnly(game systems.File) []*errs.Error {
	if game.Format == "" {
		return join(dump(game))
	}
	return c.Unrunnable(game)
}

// arch is the device's: the one the installed builds are for.
func (c *Checker) arch() platform.Arch { return c.installed.Store.Arch }

// NoRunner is the problem of game, which no emulator runs on arch: none reads its format (FormatUnsupported), or,
// for a system that gives no format, none runs its system (NoEmulator).
func NoRunner(game systems.File, arch platform.Arch) *errs.Error {
	if game.Format == "" {
		return NoEmulator(game.System, arch)
	}
	return FormatUnsupported(game, arch, nil)
}

// NoEmulator is the problem of system, whose games no emulator runs on arch.
func NoEmulator(system systems.ID, arch platform.Arch) *errs.Error {
	return errs.New(errs.CodeEmulatorUnsupported, errs.Params{"system": system, "arch": arch},
		"no emulator runs "+string(system)+" games on "+string(arch))
}

// FormatUnsupported is the problem of game's format, which b does not read; with no b, which no emulator on arch
// reads. Its params are always system, format and arch, and emulator for b.
func FormatUnsupported(game systems.File, arch platform.Arch, b *emulators.Build) *errs.Error {
	return formatUnsupported(game.System, game.Format, arch, b)
}

// SystemFormatUnsupported is the problem of b as the emulator of the whole system: it does not read format, which
// the system's default does (emulators.Builds.Stranded).
func SystemFormatUnsupported(system systems.ID, format systems.Format, arch platform.Arch, b emulators.Build) *errs.Error {
	return formatUnsupported(system, format, arch, &b)
}

func formatUnsupported(system systems.ID, format systems.Format, arch platform.Arch, b *emulators.Build) *errs.Error {
	params := errs.Params{"system": system, "format": format, "arch": arch}
	if b == nil {
		return errs.New(errs.CodeFormatUnsupported, params,
			"no emulator reads "+string(system)+" games in "+string(format)+" files on "+string(arch))
	}
	params["emulator"] = b.ID
	return errs.New(errs.CodeFormatUnsupported, params,
		b.Name+" does not read "+string(system)+" games in "+string(format)+" files")
}

// join returns the problems of parts as a new list, never nil.
func join(parts ...[]*errs.Error) []*errs.Error {
	return append([]*errs.Error{}, slices.Concat(parts...)...)
}

// adapter returns what b's adapter needs of game and lacks (emulators.GameChecker), each problem with b as its
// emulator param; nothing for an adapter that needs nothing. The adapter sees the installed build, when there is one.
func (c *Checker) adapter(ctx context.Context, b emulators.Build, game systems.File) ([]*errs.Error, error) {
	checker, ok := b.Emulator.(emulators.GameChecker)
	if !ok {
		return nil, nil
	}
	exe, err := c.executable(b)
	if err != nil {
		return nil, err
	}
	problems, err := checker.GameProblems(ctx, game, c.homeOf(b), exe)
	if err != nil {
		return nil, err
	}
	for _, p := range problems {
		if p.Params == nil {
			p.Params = errs.Params{}
		}
		p.Params["emulator"] = b.ID
	}
	return problems, nil
}

// executable returns what runs b's installed version, "" when it is not installed.
func (c *Checker) executable(b emulators.Build) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	exe, known := c.executables[b.ID]
	if !known {
		var err error
		if exe, err = c.installed.CurrentExecutable(b); err != nil && errs.CodeOf(err) != errs.CodeEmulatorMissing {
			return "", err
		}
		c.executables[b.ID] = exe
	}
	return exe, nil
}

// dump returns what stops game from running whatever runs it: a PS3 ISO's missing disc key or an encrypted 3DS dump.
func dump(game systems.File) []*errs.Error {
	path := game.Path
	if game.System == systems.PS3ID && systems.DiscKeyMissing(path) {
		return []*errs.Error{errs.New(errs.CodeDiscKeyMissing, errs.Params{"path": path},
			"an encrypted PS3 ISO needs its disc key next to it (a .dkey with the ISO's name): "+path)}
	}
	if game.System == systems.N3DSID && systems.N3DSEncrypted(path) {
		return []*errs.Error{errs.New(errs.CodeGameEncrypted, errs.Params{"path": path},
			"encrypted 3DS dump: decrypt it (GodMode9) to play it with Azahar: "+path)}
	}
	return nil
}
