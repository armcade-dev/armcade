package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/armcade-dev/armcade/internal/apply"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/spf13/cobra"
)

func newConfigCmd(env *Env) *cobra.Command {
	return newGroupCmd("config", "Read and change settings, globally or per emulator",
		newConfigSpecsCmd(env), newConfigGetCmd(env), newConfigSetCmd(env), newConfigUnsetCmd(env))
}

// applySetting re-applies what depends on key to the installed emulators target affects (all of them for a global
// value); installing an emulator applies everything to it. unset resets the key in emulators that no other layer
// gives a value to.
func applySetting(env *Env, t config.Target, key string, unset bool) error {
	among := emulators.All()
	if t.Scope == config.Emulator {
		e, _ := emulators.Find(t.ID)
		among = []emulators.Emulator{e}
	}
	statuses, err := emulators.NewStore(env.Dirs, env.Arch).Statuses(among)
	if err != nil {
		return err
	}
	var affected []emulators.Emulator
	for i, s := range statuses {
		if s.Installed {
			affected = append(affected, among[i])
		}
	}
	if key == config.SystemFilesDir {
		return apply.SystemFiles(env.checker(), env.Dirs, affected...)
	}
	var reset []string
	if unset {
		reset = []string{key}
	}
	return apply.Settings(config.Store{Dirs: env.Dirs}, env.Dirs, reset, affected...)
}

// targetFlag adds --emulator to cmd and returns a function resolving the layer it selects.
func targetFlag(cmd *cobra.Command) func() (config.Target, error) {
	var emulator string
	cmd.Flags().StringVar(&emulator, "emulator", "", "the setting of this emulator instead of the global one")
	return func() (config.Target, error) {
		if emulator == "" {
			return config.GlobalTarget, nil
		}
		if _, ok := emulators.Find(emulator); !ok {
			return config.Target{}, errs.NotFoundOf("emulator", emulator)
		}
		return config.EmulatorTarget(emulator), nil
	}
}

func newConfigSpecsCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "specs",
		Short: "List the settings, their type and where they can be set",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return env.Print(specsOutput(config.Specs()))
		},
	}
}

func newConfigGetCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get [<key>]",
		Short: "Show the effective value of a setting, or of all of them, and where it comes from",
		Args:  cobra.MaximumNArgs(1),
	}
	target := targetFlag(cmd)
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		t, err := target()
		if err != nil {
			return err
		}
		store := config.Store{Dirs: env.Dirs}
		if len(args) == 0 {
			values, err := store.All(t)
			if err != nil {
				return err
			}
			return env.Print(valuesOutput(values))
		}
		v, err := store.Get(t, args[0])
		if err != nil {
			return err
		}
		return env.Print(valueOutput(v))
	}
	return cmd
}

func newConfigSetCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a setting",
		Args:  cobra.ExactArgs(2),
	}
	target := targetFlag(cmd)
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		t, err := target()
		if err != nil {
			return err
		}
		v, err := config.Store{Dirs: env.Dirs}.Set(t, args[0], args[1])
		if err != nil {
			return err
		}
		if err := applySetting(env, t, args[0], false); err != nil {
			return err
		}
		return env.Print(valueOutput(v))
	}
	return cmd
}

func newConfigUnsetCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove a setting, so the global value or the default applies again",
		Args:  cobra.ExactArgs(1),
	}
	target := targetFlag(cmd)
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		t, err := target()
		if err != nil {
			return err
		}
		store := config.Store{Dirs: env.Dirs}
		if err := store.Unset(t, args[0]); err != nil {
			return err
		}
		if err := applySetting(env, t, args[0], true); err != nil {
			return err
		}
		v, err := store.Get(t, args[0])
		if err != nil {
			return err
		}
		return env.Print(valueOutput(v))
	}
	return cmd
}

type specsOutput []config.Spec

func (o specsOutput) String() string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, s := range o {
		scopes := make([]string, len(s.Scopes))
		for i, sc := range s.Scopes {
			scopes[i] = string(sc)
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", s.Key, s.Kind, strings.Join(scopes, ", "), s.Help)
	}
	_ = w.Flush()
	return strings.TrimSuffix(b.String(), "\n")
}

type valueOutput config.Value

func (o valueOutput) String() string {
	value := o.Value
	if value == "" {
		value = "(not set)"
	}
	return fmt.Sprintf("%s = %s  [%s]", o.Key, value, o.Source)
}

type valuesOutput []config.Value

func (o valuesOutput) String() string {
	lines := make([]string, len(o))
	for i, v := range o {
		lines[i] = valueOutput(v).String()
	}
	return strings.Join(lines, "\n")
}
