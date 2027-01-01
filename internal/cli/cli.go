// Package cli defines armcade's command line. The command tree is built per call (no globals, no init),
// so every test gets a fresh tree.
package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/device"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/retroachievements"
	"github.com/armcade-dev/armcade/internal/run"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/upstream"
	"github.com/spf13/cobra"
)

// Exit codes (docs/cli.md#output).
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

// Env carries global flags, output, directories and network access to every command; injected so tests can
// capture output and never touch the real home or the network.
type Env struct {
	JSON    bool
	Stdout  io.Writer
	Stderr  io.Writer // progress and logs
	Dirs    paths.Dirs
	Arch    platform.Arch // resolved once here; packages get it passed down
	Catalog catalog.Source
	HTTP    *http.Client
	Device  device.Source // what device show reads; a fake one in tests
	// LookPath finds the programs the system installed, and the flatpak command that gates Flatpaks (exec.LookPath);
	// nil, as in tests, finds none.
	LookPath func(name string) (string, error)
	// Flatpaks are the Flatpak installations to look in, the user's first; none, as in tests, finds no Flatpak.
	Flatpaks []emulators.FlatpakRoot
	// FreeSpace returns the bytes free for a user on the file system holding path; injected so tests fake it.
	FreeSpace func(path string) (uint64, error)
	// Executor executes a game's preparation (run.NewExecutor); tests give it groups of processes of their own.
	Executor run.Executor
	Stdin    io.Reader // secrets (a password) are read from it, never from arguments
	RAURL    string    // RetroAchievements' server; a test server in tests
	Buildbot string    // the libretro buildbot, RetroArch's cores and resources; a test server in tests
	Releases string    // the GitHub API, where armcade's own releases are; a test server in tests
	// Executable returns the path of the running armcade (os.Executable), which self update replaces.
	Executable func() (string, error)
	Now        func() time.Time // the clock; nil is time.Now, a frozen one in tests
}

// clock returns e.Now, or time.Now when unset.
func (e *Env) clock() func() time.Time {
	if e.Now == nil {
		return time.Now
	}
	return e.Now
}

// builds returns the emulators the catalog lists. Without a home folder no Flatpak is found: it would have none to
// keep its files in (emulators.Build.Home).
func (e *Env) builds(ctx context.Context) (emulators.Builds, error) {
	c, err := e.Catalog.Load(ctx)
	if err != nil {
		return emulators.Builds{}, err
	}
	find := emulators.Finder{LookPath: e.LookPath, Flatpaks: e.Flatpaks, Arch: e.Arch}
	if e.Dirs.Home == "" {
		find.Flatpaks = nil
	}
	return emulators.NewBuilds(c, find), nil
}

// home returns where armcade's own builds keep their config and data, and the system's, and the user's home.
func (e *Env) home() emulators.Home {
	return emulators.Home{Config: e.Dirs.UserConfig, Data: e.Dirs.UserData, User: e.Dirs.Home}
}

// homeOf returns where b keeps its config and data: its own for a Flatpak, else armcade's.
func (e *Env) homeOf(b emulators.Build) emulators.Home { return b.Home(e.home()) }

// systems returns every system, reading files with the console keys installed for the emulators: armcade's, else
// those of a Flatpak build of a Switch emulator, which keeps its own. The catalog is local (catalog.Embedded), so
// loading it here needs no context; if it fails, only armcade's keys are tried.
func (e *Env) systems() []systems.System {
	homes := []emulators.Home{e.home()}
	if builds, err := e.builds(context.Background()); err == nil {
		for _, b := range builds.All() {
			if h := e.homeOf(b); h != e.home() && b.Runs(systems.SwitchID) {
				homes = append(homes, h)
			}
		}
	}
	return systems.With(emulators.SystemKeys(homes...))
}

// choices returns the store of what the user chose to run each game and system, knowing which of builds armcade
// installed: what runs a game without a choice depends on it.
func (e *Env) choices(builds emulators.Builds) (choices.Store, error) {
	installations := e.installations()
	installed := map[string]bool{}
	for _, b := range builds.All() {
		if !b.Managed() {
			continue
		}
		_, found, err := installations.Installed(b)
		if err != nil {
			return choices.Store{}, err
		}
		if found {
			installed[b.ID] = true
		}
	}
	return choices.Store{Games: e.Dirs.Games(), Systems: e.Dirs.Systems(), Builds: builds, Arch: e.Arch,
		Installed: installed, Supports: supports(installations)}, nil
}

// supports answers choices.Store.Supports, looking for each build's installed version once: a listing asks of every
// game, from several goroutines.
func supports(installations emulators.Installations) func(emulators.Build, systems.File) choices.Support {
	var mu sync.Mutex
	executables := map[string]string{}
	return func(b emulators.Build, game systems.File) choices.Support {
		supporter, ok := b.Emulator.(emulators.GameSupporter)
		if !ok {
			return choices.Supported
		}
		mu.Lock()
		exe, known := executables[b.ID]
		if !known {
			exe, _ = installations.CurrentExecutable(b) // "" for one not installed, or not readable: a run says so
			executables[b.ID] = exe
		}
		mu.Unlock()
		switch {
		case exe == "":
			return choices.SupportUnknown
		case supporter.SupportsGame(game, exe):
			return choices.Supported
		}
		return choices.Unsupported
	}
}

// target returns the build whose config and system files emulator names (docs/cli.md): a build's ID names that
// build; an adapter's name, always the adapter, names its active build, or with none installed the adapter alone
// (no ID), in armcade's Home. With game, the build that runs it, which emulator must name or be the adapter of,
// and the core it runs on, of a frontend's build.
func (e *Env) target(ctx context.Context, emulator string, game systems.File) (emulators.Build, string, error) {
	none := emulators.Build{}
	builds, err := e.builds(ctx)
	if err != nil {
		return none, "", err
	}
	chosen, err := e.choices(builds)
	if err != nil {
		return none, "", err
	}
	var named emulators.Build
	if a, ok := emulators.Find(emulator); ok {
		if named, ok = builds.Active(a.ID(), chosen.Installed); !ok {
			named = emulators.Build{Emulator: a}
		}
	} else if named, ok = builds.Find(emulator); !ok {
		return none, "", errs.NotFoundOf("emulator", emulator)
	}
	if game.Path == "" {
		return named, "", nil
	}
	pick, ok, err := chosen.Pick(game)
	switch {
	case err != nil:
		return none, "", err
	case !ok || !runsSystem(named.Emulator, game.System): // nothing runs it, or not this one: the caller says so
		return named, "", nil
	case pick.Build.ID == emulator || pick.Build.Emulator.ID() == emulator:
		return pick.Build, pick.Core, nil
	}
	return none, "", errs.UsageOf(fmt.Sprintf("--emulator %s, but %s runs the game", emulator, pick.Build.ID))
}

// checker returns a checker of what stops emulators and games from running, for one command.
func (e *Env) checker() *check.Checker {
	return check.New(e.installations(), e.homeOf)
}

// installations returns what is on the device of each build.
func (e *Env) installations() emulators.Installations {
	return emulators.NewInstallations(emulators.NewStore(e.Dirs, e.Arch))
}

// NewRootCmd builds the full command tree around env.
func NewRootCmd(env *Env) *cobra.Command {
	root := &cobra.Command{
		Use:           "armcade",
		Short:         "Retro games in the Steam library of SteamOS-like ARM handhelds.",
		SilenceUsage:  true, // errors are reported once, by Run
		SilenceErrors: true,
	}
	root.PersistentFlags().BoolVar(&env.JSON, "json", false, "print machine-readable JSON (used by the Decky plugin)")
	root.AddCommand(newVersionCmd(env), newGamesCmd(env), newSystemsCmd(env), newEmulatorsCmd(env), newConfigCmd(env),
		newDeviceCmd(env), newDoctorCmd(env), logged(newRunCmd(env)), newLogsCmd(env), newRetroAchievementsCmd(env),
		newSelfCmd(env))
	return root
}

// Run executes armcade with args and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	env := &Env{Stdout: stdout, Stderr: stderr, Arch: platform.Current(), Catalog: catalog.Embedded{}, HTTP: upstream.NewClient(),
		Stdin: os.Stdin, RAURL: retroachievements.URL, Buildbot: upstream.Buildbot, Releases: upstream.GitHubAPI,
		Executable: os.Executable}
	env.Device = device.Source{Root: os.DirFS("/"), Getenv: os.Getenv, PageSize: os.Getpagesize(), Arch: env.Arch}
	env.FreeSpace = freeSpace
	env.Executor = run.NewExecutor(nil)
	env.LookPath = exec.LookPath
	home, _ := os.UserHomeDir() // FromEnv reports a missing home if it matters
	dirs, err := paths.FromEnv(os.Getenv, home)
	if err != nil {
		env.JSON = wantsJSON(args)
		report(env, stderr, asError(err, false))
		return ExitError
	}
	env.Dirs = dirs
	env.Flatpaks = []emulators.FlatpakRoot{{Dir: filepath.Join(dirs.UserData, "flatpak")}, {Dir: "/var/lib/flatpak", System: true}}
	// Commands stop on Ctrl-C or SIGTERM: a download in progress is cancelled and its partial file removed.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root := NewRootCmd(env)
	root.SetContext(ctx)
	return execute(root, env, args, stderr)
}

// execute runs root and reports errors per the contract. Errors raised before a command starts running
// (unknown command, bad flag, wrong arguments) are usage errors.
func execute(root *cobra.Command, env *Env, args []string, stderr io.Writer) int {
	started := false
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		// cobra validates required flags and flag groups after this hook; do it first so they count as usage.
		if err := cmd.ValidateRequiredFlags(); err != nil {
			return err
		}
		if err := cmd.ValidateFlagGroups(); err != nil {
			return err
		}
		started = true
		if cmd.Annotations[loggedKey] != "" {
			env.logLine("start  %s", commandLine(args)) // before running: run replaces armcade with the emulator
		}
		return nil
	}
	root.SetArgs(args)
	root.SetOut(env.Stdout)
	root.SetErr(stderr)

	cmd, err := root.ExecuteC()
	isLogged := started && cmd.Annotations[loggedKey] != ""
	if err == nil {
		if isLogged {
			env.logLine("done   %s", commandLine(args))
		}
		return ExitOK
	}
	usage := !started
	if usage && !env.JSON {
		env.JSON = wantsJSON(args) // cobra rejects unknown commands before parsing flags
	}
	coded := asError(err, usage)
	if isLogged {
		env.logLine("failed %s: %s: %s", commandLine(args), coded.Code, coded.Message)
	}
	report(env, stderr, coded)
	if coded.Code == errs.CodeUsage {
		return ExitUsage
	}
	return ExitError
}

// newGroupCmd returns a command that only groups subcommands. Cobra prints help and succeeds for a group run
// alone or with an unknown subcommand; that is reported as a usage error instead, so --json stays a contract.
func newGroupCmd(use, short string, subs ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs, // "games bogus": an unknown subcommand arrives as an argument
		RunE: func(cmd *cobra.Command, _ []string) error {
			return errs.UsageOf("missing subcommand for " + cmd.CommandPath())
		},
	}
	cmd.AddCommand(subs...)
	return cmd
}
