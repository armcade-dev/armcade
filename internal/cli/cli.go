// Package cli defines armcade's command line. The command tree is built per call (no globals, no init),
// so every test gets a fresh tree.
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/spf13/cobra"
)

// Exit codes (docs/cli.md#output).
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

// Env carries global flags, output and directories to every command; injected so tests can capture output
// and never touch the real home.
type Env struct {
	JSON   bool
	Stdout io.Writer
	Dirs   paths.Dirs
	Arch   platform.Arch // resolved once here; packages get it passed down
}

// Output is a command result: JSON with --json, its String() form otherwise.
type Output interface {
	fmt.Stringer
}

// envelope is the single JSON shape every command prints with --json.
type envelope struct {
	OK    bool        `json:"ok"`
	Data  any         `json:"data,omitempty"`
	Error *errs.Error `json:"error,omitempty"`
}

// Print writes a successful result.
func (e *Env) Print(v Output) error {
	if e.JSON {
		return json.NewEncoder(e.Stdout).Encode(envelope{OK: true, Data: v})
	}
	_, err := fmt.Fprintln(e.Stdout, v.String())
	return err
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
	root.AddCommand(newVersionCmd(env), newGamesCmd(env), newEmulatorsCmd(env), newRunCmd(env))
	return root
}

// Run executes armcade with args and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	env := &Env{Stdout: stdout, Arch: platform.Current()}
	home, _ := os.UserHomeDir() // FromEnv reports a missing home if it matters
	dirs, err := paths.FromEnv(os.Getenv, home)
	if err != nil {
		env.JSON = wantsJSON(args)
		report(env, stderr, asError(err, false))
		return ExitError
	}
	env.Dirs = dirs
	return execute(NewRootCmd(env), env, args, stderr)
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
			msg := "missing subcommand for " + cmd.CommandPath()
			return errs.New(errs.Usage, errs.Params{"detail": msg}, msg)
		},
	}
	cmd.AddCommand(subs...)
	return cmd
}

// wantsJSON reports whether --json appears among the flags (before a "--" terminator).
func wantsJSON(args []string) bool {
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "--json", "--json=true":
			return true
		}
	}
	return false
}

// report prints the error as a JSON envelope on stdout with --json, or as text on stderr otherwise.
// A failed write here has nowhere left to go.
func report(env *Env, stderr io.Writer, e *errs.Error) {
	if env.JSON {
		_ = json.NewEncoder(env.Stdout).Encode(envelope{OK: false, Error: e})
		return
	}
	_, _ = fmt.Fprintln(stderr, "armcade:", e.Message)
}
