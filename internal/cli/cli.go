// Package cli defines armcade's command line. The command tree is built per call (no globals, no init),
// so every test gets a fresh tree.
package cli

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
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
	Stdin     io.Reader // secrets (a password) are read from it, never from arguments
	RAURL     string    // RetroAchievements' server; a test server in tests
	Buildbot  string    // the libretro buildbot, RetroArch's cores and resources; a test server in tests
	Releases  string    // the GitHub API, where armcade's own releases are; a test server in tests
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

// builds returns the emulators the catalog lists.
func (e *Env) builds(ctx context.Context) (emulators.Builds, error) {
	c, err := e.Catalog.Load(ctx)
	if err != nil {
		return emulators.Builds{}, err
	}
	return emulators.NewBuilds(c, emulators.Finder{LookPath: e.LookPath, Flatpaks: e.Flatpaks, Arch: e.Arch}), nil
}

// home returns where emulators keep their own config and data.
func (e *Env) home() emulators.Home {
	return emulators.Home{Config: e.Dirs.UserConfig, Data: e.Dirs.UserData}
}

// systems returns every system, reading files with the console keys installed for the emulators.
func (e *Env) systems() []systems.System {
	return systems.With(emulators.SystemKeys(e.home()))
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
		Installed: installed}, nil
}

// adapter returns the adapter named id, or the one running the emulator named id: settings and system files belong
// to the program, shared by all its builds.
func (e *Env) adapter(ctx context.Context, id string) (emulators.Emulator, error) {
	if a, ok := emulators.Find(id); ok {
		return a, nil
	}
	builds, err := e.builds(ctx)
	if err != nil {
		return nil, err
	}
	if b, ok := builds.Find(id); ok {
		return b.Emulator, nil
	}
	return nil, errs.NotFoundOf("emulator", id)
}

// checker returns a checker of what stops emulators and games from running, for one command.
func (e *Env) checker() *check.Checker {
	return check.New(e.installations(), e.home())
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
