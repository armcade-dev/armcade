package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/armcade-dev/armcade/internal/apply"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/settings"
	"github.com/spf13/cobra"
)

func newConfigCmd(env *Env) *cobra.Command {
	return newGroupCmd("config", "Read and change an emulator's settings, in its own config",
		newConfigSpecsCmd(env), newConfigGetCmd(env), newConfigSetCmd(env), newConfigUnsetCmd(env))
}

// applySetting re-applies what depends on key to the emulator of t when it is installed; installing an emulator
// applies everything to it. unset resets the key to the emulator's default.
func applySetting(env *Env, t config.Target, key string, unset bool) error {
	e, _ := emulators.Find(t.ID)
	_, installed, err := emulators.NewStore(env.Dirs, env.Arch).Installed(e.ID())
	if err != nil || !installed {
		return err
	}
	if key == config.SystemFilesDir {
		return apply.SystemFiles(env.checker(), env.Dirs, e)
	}
	var reset []string
	if unset {
		reset = []string{key}
	}
	return apply.Settings(config.Store{Dirs: env.Dirs}, env.Dirs, reset, e)
}

// targetFlag adds the required --emulator to cmd and returns a function resolving the layer it selects.
func targetFlag(cmd *cobra.Command) func() (config.Target, error) {
	var emulator string
	cmd.Flags().StringVar(&emulator, "emulator", "", "the emulator whose settings these are")
	_ = cmd.MarkFlagRequired("emulator") // the flag exists: cannot fail
	return func() (config.Target, error) {
		if _, ok := emulators.Find(emulator); !ok {
			return config.Target{}, errs.NotFoundOf("emulator", emulator)
		}
		return config.EmulatorTarget(emulator), nil
	}
}

func newConfigSpecsCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "specs",
		Short: "List the settings an emulator takes and their values",
		Args:  cobra.NoArgs,
	}
	target := targetFlag(cmd)
	cmd.RunE = func(*cobra.Command, []string) error {
		t, err := target()
		if err != nil {
			return err
		}
		offered, err := settings.Offered(t)
		if err != nil {
			return err
		}
		return env.Print(specsOutput(offered))
	}
	return cmd
}

func newConfigGetCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get [<key>]",
		Short: "Show the value of an emulator's setting, or of all of them",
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
			values, err := settings.All(store, t)
			if err != nil {
				return err
			}
			return env.Print(valuesOutput(values))
		}
		v, err := settings.Get(store, t, args[0])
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
		store := config.Store{Dirs: env.Dirs}
		if _, err := settings.Set(store, t, args[0], args[1]); err != nil {
			return err
		}
		return applyAndPrint(env, store, t, args[0], false)
	}
	return cmd
}

func newConfigUnsetCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove a setting, so the emulator's own default applies again",
		Args:  cobra.ExactArgs(1),
	}
	target := targetFlag(cmd)
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		t, err := target()
		if err != nil {
			return err
		}
		store := config.Store{Dirs: env.Dirs}
		if err := settings.Unset(store, t, args[0]); err != nil {
			return err
		}
		return applyAndPrint(env, store, t, args[0], true)
	}
	return cmd
}

// applyAndPrint writes a changed setting into emulators and prints its value as they now take it.
func applyAndPrint(env *Env, store config.Store, t config.Target, key string, unset bool) error {
	if err := applySetting(env, t, key, unset); err != nil {
		return err
	}
	v, err := settings.Get(store, t, key)
	if err != nil {
		return err
	}
	return env.Print(valueOutput(v))
}

type specsOutput []config.Setting

func (o specsOutput) String() string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, s := range o {
		key := s.Key
		if len(s.Systems) > 0 {
			key += " (" + joinIDs(s.Systems) + ")"
		}
		scopes := make([]string, len(s.Scopes))
		for i, sc := range s.Scopes {
			scopes[i] = string(sc)
		}
		kind := string(s.Kind)
		if len(s.Options) > 0 {
			kind += ": " + strings.Join(s.Options, " ")
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", key, strings.Join(scopes, ", "), s.Help, kind)
	}
	_ = w.Flush()
	return strings.TrimSuffix(b.String(), "\n")
}

type valueOutput config.Value

func (o valueOutput) String() string {
	value := o.Value
	if value == "" {
		value = "(emulator's default)"
	}
	return fmt.Sprintf("%s = %s", o.Key, value)
}

type valuesOutput []config.Value

func (o valuesOutput) String() string {
	lines := make([]string, len(o))
	for i, v := range o {
		lines[i] = valueOutput(v).String()
	}
	return strings.Join(lines, "\n")
}
