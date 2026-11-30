package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/settings"
	"github.com/spf13/cobra"
)

func newConfigCmd(env *Env) *cobra.Command {
	return newGroupCmd("config", "Read and change an emulator's settings, in its own config",
		newConfigSpecsCmd(env), newConfigGetCmd(env), logged(newConfigSetCmd(env)), logged(newConfigUnsetCmd(env)))
}

// targetFlag adds the required --emulator and the optional --game to cmd and returns a function resolving the
// layer they select: the emulator's adapter, as every build of a program shares its config, and the game's
// identity, which names its own settings.
func targetFlag(cmd *cobra.Command, env *Env) func() (config.Target, error) {
	var emulator, game string
	cmd.Flags().StringVar(&emulator, "emulator", "", "the emulator whose settings these are (shared by all its builds)")
	cmd.Flags().StringVar(&game, "game", "", "a game file: the game's own settings, over the emulator's")
	_ = cmd.MarkFlagRequired("emulator") // the flag exists: cannot fail
	return func() (config.Target, error) {
		e, err := env.adapter(cmd.Context(), emulator)
		if err != nil || game == "" {
			return config.EmulatorTarget(idOf(e)), err
		}
		f, err := gameToChoose(env, game)
		if err != nil {
			return config.Target{}, err
		}
		if !slices.Contains(e.Systems(), f.System) {
			return config.Target{}, errs.New(errs.EmulatorUnsupported, errs.Params{"emulator": e.ID(), "system": f.System},
				fmt.Sprintf("%s does not run %s games", e.Name(), f.System))
		}
		if f.Identity == "" {
			return config.Target{}, errs.New(errs.GameUnidentified, errs.Params{"path": f.Path},
				"cannot tell which game this is, to keep its own settings: "+f.Path)
		}
		return config.GameTarget(e.ID(), f.Identity), nil
	}
}

func idOf(e emulators.Emulator) string {
	if e == nil {
		return ""
	}
	return e.ID()
}

func newConfigSpecsCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "specs",
		Short: "List the settings an emulator takes, the values each accepts and the one it has",
		Args:  cobra.NoArgs,
	}
	target := targetFlag(cmd, env)
	cmd.RunE = func(*cobra.Command, []string) error {
		t, err := target()
		if err != nil {
			return err
		}
		offered, err := settings.Offered(t)
		if err != nil {
			return err
		}
		values, err := settings.All(env.Dirs.UserConfig, t)
		if err != nil {
			return err
		}
		out := specsOutput{Emulator: t.ID, Game: t.Game, Settings: []specValue{}}
		for _, s := range offered {
			i := slices.IndexFunc(values, func(v config.Value) bool { return v.Key == s.Key })
			out.Settings = append(out.Settings, specValue{Setting: s, Value: values[i].Value, From: values[i].From})
		}
		return env.Print(out)
	}
	return cmd
}

func newConfigGetCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <key>",
		Short: "Show the value of an emulator's setting (config specs shows all of them)",
		Args:  cobra.ExactArgs(1),
	}
	target := targetFlag(cmd, env)
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		t, err := target()
		if err != nil {
			return err
		}
		v, err := settings.Get(env.Dirs.UserConfig, t, args[0])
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
	target := targetFlag(cmd, env)
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		t, err := target()
		if err != nil {
			return err
		}
		v, err := settings.Set(env.Dirs.UserConfig, t, args[0], args[1])
		if err != nil {
			return err
		}
		return env.Print(valueOutput(v))
	}
	return cmd
}

func newConfigUnsetCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove a setting: the emulator's default applies again, or for a game the emulator's value",
		Args:  cobra.ExactArgs(1),
	}
	target := targetFlag(cmd, env)
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		t, err := target()
		if err != nil {
			return err
		}
		if err := settings.Unset(env.Dirs.UserConfig, t, args[0]); err != nil {
			return err
		}
		v, err := settings.Get(env.Dirs.UserConfig, t, args[0]) // the default, or for a game the emulator's
		if err != nil {
			return err
		}
		return env.Print(valueOutput(v))
	}
	return cmd
}

// specsOutput is what an emulator takes, with the value it has: everything a settings screen needs.
type specsOutput struct {
	Emulator string      `json:"emulator"`
	Game     string      `json:"game,omitempty"` // the game's identity, with --game
	Settings []specValue `json:"settings"`
}

// specValue is a setting and its value in the emulator's config; "" when at the emulator's default. For a game,
// From says whether the value is the game's own or the emulator's.
type specValue struct {
	config.Setting
	Value string `json:"value"`
	From  string `json:"from,omitempty"`
}

func (o specsOutput) String() string {
	rows := make([][]string, len(o.Settings))
	for i, s := range o.Settings {
		key := s.Key
		if len(s.Systems) > 0 {
			key += " (" + joinIDs(s.Systems) + ")"
		}
		accepts := string(s.Kind)
		if len(s.Options) > 0 {
			accepts = strings.Join(s.Options, " ")
		}
		rows[i] = []string{key, s.Value, s.Help, accepts}
		if o.Game != "" {
			rows[i] = []string{key, s.Value, s.From, s.Help, accepts}
		}
	}
	if o.Game != "" {
		return table([]string{"KEY", "VALUE", "FROM", "DESCRIPTION", "ACCEPTS"}, rows)
	}
	return table([]string{"KEY", "VALUE", "DESCRIPTION", "ACCEPTS"}, rows)
}

type valueOutput config.Value

func (o valueOutput) String() string {
	value := o.Value
	if value == "" {
		value = "(emulator's default)"
	}
	if o.From == config.FromEmulator {
		value += " (the emulator's)"
	}
	return fmt.Sprintf("%s = %s", o.Key, value)
}
