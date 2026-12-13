package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/settings"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

func newConfigCmd(env *Env) *cobra.Command {
	return newGroupCmd("config", "Read and change an emulator's settings, in its own config",
		newConfigSpecsCmd(env), newConfigGetCmd(env), logged(newConfigSetCmd(env)), logged(newConfigUnsetCmd(env)))
}

// targetFlag adds the required --emulator and the optional --system, --core and --game to cmd and returns a
// function resolving the setting's place, in three dimensions: the emulator's adapter, as every build of a program
// shares its config; one of its systems, for a setting each holds on its own (without it, all); and for a frontend
// (RetroArch), one of its cores, which has settings of its own. The game's identity names its own settings, on the
// game's system.
func targetFlag(cmd *cobra.Command, env *Env) func() (config.Target, error) {
	var emulator, system, core, game string
	cmd.Flags().StringVar(&emulator, "emulator", "", "the emulator whose settings these are (shared by all its builds)")
	cmd.Flags().StringVar(&system, "system", "", "one of the emulator's systems (default: all of them)")
	cmd.Flags().StringVar(&core, "core", "", "a core of a frontend (RetroArch): its own settings")
	cmd.Flags().StringVar(&game, "game", "", "a game file: the game's own settings, over the emulator's")
	_ = cmd.MarkFlagRequired("emulator") // the flag exists: cannot fail
	return func() (config.Target, error) {
		e, err := env.adapter(cmd.Context(), emulator)
		if err != nil {
			return config.Target{}, err
		}
		t := config.EmulatorTarget(e.ID())
		runs := e.Systems()
		if core != "" {
			if runs, err = coreSystems(e, core); err != nil {
				return config.Target{}, err
			}
			t.Core = core
		}
		if system != "" {
			s, err := findSystem(system)
			if err != nil {
				return config.Target{}, err
			}
			if t.System = s.ID(); !slices.Contains(runs, t.System) {
				return config.Target{}, unsupported(e, t.System)
			}
		}
		if game == "" {
			return t, nil
		}
		f, err := gameToChoose(env, game)
		switch {
		case err != nil:
			return config.Target{}, err
		case !runsSystem(e, f.System):
			return config.Target{}, unsupported(e, f.System)
		case t.System != "" && t.System != f.System:
			return config.Target{}, errs.UsageOf(fmt.Sprintf("--system %s, but the game is a %s game", t.System, f.System))
		case f.Identity == "":
			return config.Target{}, errs.New(errs.CodeGameUnidentified, errs.Params{"path": f.Path},
				"cannot tell which game this is, to keep its own settings: "+f.Path)
		}
		t = config.GameTarget(e.ID(), f.Identity)
		t.System = f.System
		return t, nil
	}
}

// runsSystem reports whether e runs system's games: one of its own, or for a frontend (RetroArch), which runs none
// itself, one of its cores'.
func runsSystem(e emulators.Emulator, system systems.ID) bool {
	if slices.Contains(e.Systems(), system) {
		return true
	}
	f, ok := e.(emulators.Frontend)
	if !ok {
		return false
	}
	return slices.ContainsFunc(f.Cores(), func(c emulators.Core) bool { return slices.Contains(c.Systems, system) })
}

// coreSystems returns the systems core, one of frontend e's, is recommended for.
func coreSystems(e emulators.Emulator, core string) ([]systems.ID, error) {
	if err := emulators.CheckCore(core); err != nil {
		return nil, err
	}
	f, ok := e.(emulators.Frontend)
	if !ok {
		return nil, errs.UsageOf(e.Name() + " loads no cores")
	}
	var runs []systems.ID
	for _, c := range f.Cores() {
		if c.ID == core {
			runs = c.Systems
		}
	}
	return runs, nil
}

func unsupported(e emulators.Emulator, system systems.ID) error {
	return errs.New(errs.CodeEmulatorUnsupported, errs.Params{"emulator": e.ID(), "system": system},
		fmt.Sprintf("%s does not run %s games", e.Name(), system))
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
		values, err := settings.All(env.home(), t) // one per offered entry, in order
		if err != nil {
			return err
		}
		out := specsOutput{Emulator: t.ID, Core: t.Core, Game: t.Game, Settings: []specValue{}}
		for i, s := range offered {
			out.Settings = append(out.Settings, specValue{Setting: s, Value: values[i].Value, Stored: values[i].Stored,
				From: values[i].From})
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
		v, err := settings.Get(env.home(), t, args[0])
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
		v, err := settings.Set(env.home(), t, args[0], args[1])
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
		if err := settings.Unset(env.home(), t, args[0]); err != nil {
			return err
		}
		v, err := settings.Get(env.home(), t, args[0]) // the default, or for a game the emulator's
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
	Core     string      `json:"core,omitempty"` // with --core
	Game     string      `json:"game,omitempty"` // the game's identity, with --game
	Settings []specValue `json:"settings"`
}

// specValue is a setting and its value in the emulator's config; "" when at the emulator's default, or when it holds
// one armcade has none for (Stored). For a game, From says whether the value is the game's own or the emulator's.
type specValue struct {
	config.Setting
	Value  string        `json:"value"`
	Stored string        `json:"stored,omitempty"`
	From   config.Source `json:"from,omitempty"`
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
		value := s.Value
		if s.Stored != "" {
			value = s.Stored + " (the emulator's own)"
		}
		rows[i] = []string{key, value, s.Help, accepts}
		if o.Game != "" {
			rows[i] = []string{key, value, string(s.From), s.Help, accepts}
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
	switch {
	case o.Stored != "":
		value = o.Stored + " (the emulator's own, armcade has no value for it)"
	case value == "":
		value = "(emulator's default)"
	}
	if o.From == config.SourceEmulator {
		value += " (the emulator's)"
	}
	return fmt.Sprintf("%s = %s", o.Key, value)
}
