// Package cli defines armcade's command line. The command tree is built per call (no globals, no init),
// so every test gets a fresh tree.
package cli

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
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
}

// checker returns a checker of what stops emulators and games from running, for one command.
func (e *Env) checker() *check.Checker {
	return check.New(emulators.NewStore(e.Dirs, e.Arch), config.Store{Dirs: e.Dirs}, systems.All())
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
	root.AddCommand(newVersionCmd(env), newGamesCmd(env), newEmulatorsCmd(env), newConfigCmd(env), newRunCmd(env))
	return root
}

// Run executes armcade with args and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	env := &Env{Stdout: stdout, Stderr: stderr, Arch: platform.Current(), Catalog: catalog.Embedded{}, HTTP: upstream.NewClient()}
	home, _ := os.UserHomeDir() // FromEnv reports a missing home if it matters
	dirs, err := paths.FromEnv(os.Getenv, home)
	if err != nil {
		env.JSON = wantsJSON(args)
		report(env, stderr, asError(err, false))
		return ExitError
	}
	env.Dirs = dirs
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
		return nil
	}
	root.SetArgs(args)
	root.SetOut(env.Stdout)
	root.SetErr(stderr)

	err := root.Execute()
	if err == nil {
		return ExitOK
	}
	usage := !started
	if usage && !env.JSON {
		env.JSON = wantsJSON(args) // cobra rejects unknown commands before parsing flags
	}
	coded := asError(err, usage)
	report(env, stderr, coded)
	if coded.Code == errs.Usage {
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
