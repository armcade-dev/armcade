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
		newConfigSpecsCmd(env), newConfigOptionsCmd(env), newConfigGetCmd(env), logged(newConfigSetCmd(env)),
		logged(newConfigUnsetCmd(env)))
}

// targetFlag adds the required --emulator and the optional --system, --core and --game to cmd and returns a
// function resolving where the setting is: the build --emulator names (Env.target), whose config holds the
// setting, and the setting's level there: the emulator's own; one of its systems (--system) or, for a frontend
// (RetroArch), one of its cores (--core); or a game's, over its system's or the core's it runs on.
func targetFlag(cmd *cobra.Command, env *Env) func() (config.Target, emulators.Build, error) {
	var emulator, system, core, game string
	cmd.Flags().StringVar(&emulator, "emulator", "", "a build, for its own config, or an emulator, for its active build's")
	cmd.Flags().StringVar(&system, "system", "", "one of the emulator's systems: its own settings, over the emulator's")
	cmd.Flags().StringVar(&core, "core", "", "a core of a frontend (RetroArch): its own settings, over the frontend's")
	cmd.Flags().StringVar(&game, "game", "", "a game file: the game's own settings, over its system's or core's")
	_ = cmd.MarkFlagRequired("emulator") // the flag exists: cannot fail
	return func() (config.Target, emulators.Build, error) {
		var f systems.File
		if game != "" {
			var err error
			if f, err = gameToChoose(env, game); err != nil {
				return config.Target{}, emulators.Build{}, err
			}
		}
		b, runsOn, err := env.target(cmd.Context(), emulator, f)
		if err != nil {
			return config.Target{}, emulators.Build{}, err
		}
		if runsOn != "" {
			if core != "" && core != runsOn {
				return config.Target{}, emulators.Build{}, errs.UsageOf(
					fmt.Sprintf("--core %s, but the game runs on %s", core, runsOn))
			}
			core = runsOn
		}
		t, err := placeOf(b.Emulator, system, core, f)
		return t, b, err
	}
}

// ofBuild returns err naming b when it is core_missing: the adapter that gives it knows only the home it writes to,
// not which build's that is.
func ofBuild(err error, b emulators.Build, core string) error {
	if errs.CodeOf(err) == errs.CodeCoreMissing {
		return emulators.CoreMissing(b, core)
	}
	return err
}

// placeOf returns where a setting of e is: one of its systems, one of its cores and game's (when its Path is set).
// A game needs an identity to have settings of its own, but on a core: a frontend keeps a game's by its file, the
// one it is handed.
func placeOf(e emulators.Emulator, system, core string, game systems.File) (config.Target, error) {
	t := config.EmulatorTarget(e.ID())
	runs := e.Systems()
	var err error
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
	switch {
	case core != "":
		t.Scope = config.ScopeCore
	case system != "" && tellsSystems(e):
		t.Scope = config.ScopeSystem
	}
	switch {
	case game.Path == "":
		return t, nil
	case !runsSystem(e, game.System):
		return config.Target{}, unsupported(e, game.System)
	case t.System != "" && t.System != game.System:
		return config.Target{}, errs.UsageOf(fmt.Sprintf("--system %s, but the game is a %s game", t.System, game.System))
	case game.Identity == "" && core == "":
		return config.Target{}, errs.New(errs.CodeGameUnidentified, errs.Params{"path": game.Path},
			"cannot tell which game this is, to keep its own settings: "+game.Path)
	}
	return gameTarget(e, core, game), nil
}

// gameTarget returns where the settings of game are in e, on core when e is a frontend.
func gameTarget(e emulators.Emulator, core string, game systems.File) config.Target {
	t := config.GameTarget(e.ID(), game.Identity)
	t.System, t.Core, t.Path = game.System, core, emulators.LaunchedFile(e, core, game)
	return t
}

// tellsSystems reports whether e has settings of one of its systems; where it has none, naming the system is naming
// the emulator.
func tellsSystems(e emulators.Emulator) bool {
	return slices.ContainsFunc(settings.Supported(e), func(s config.Setting) bool {
		return slices.Contains(s.Scopes, config.ScopeSystem)
	})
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
		t, b, err := target()
		if err != nil {
			return err
		}
		offered, err := settings.Offered(t)
		if err != nil {
			return err
		}
		values, err := settings.All(env.homeOf(b), t) // one per offered entry, in order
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

func newConfigOptionsCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "options <key>",
		Short: "List the presets an emulator has installed for a setting of kind preset (a shader), its values",
		Long: "List the presets an emulator has installed for a setting of kind preset (a shader), its values.\n" +
			"Those recommended come first: with --game its system's, with --core those of the systems it\n" +
			"runs, or of the one --system names.",
		Args: cobra.ExactArgs(1),
	}
	target := targetFlag(cmd, env)
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		t, b, err := target()
		if err != nil {
			return err
		}
		options, err := settings.Options(env.homeOf(b), t, args[0])
		if err != nil {
			return err
		}
		return env.Print(optionsOutput{Emulator: t.ID, Key: args[0], Options: options})
	}
	return cmd
}

// optionsOutput is the values of a setting of kind preset, besides off: what the emulator has installed.
type optionsOutput struct {
	Emulator string             `json:"emulator"`
	Key      string             `json:"key"`
	Options  []emulators.Preset `json:"options"`
}

func (o optionsOutput) String() string {
	rows := make([][]string, len(o.Options))
	for i, p := range o.Options {
		rows[i] = []string{p.Value, ""}
		if p.Recommended {
			rows[i][1] = "yes"
		}
	}
	return table([]string{"VALUE", "RECOMMENDED"}, rows)
}

func newConfigGetCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <key>",
		Short: "Show the value of an emulator's setting (config specs shows all of them)",
		Args:  cobra.ExactArgs(1),
	}
	target := targetFlag(cmd, env)
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		t, b, err := target()
		if err != nil {
			return err
		}
		v, err := settings.Get(env.homeOf(b), t, args[0])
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
		t, b, err := target()
		if err != nil {
			return err
		}
		v, err := settings.Set(env.homeOf(b), t, args[0], args[1])
		if err != nil {
			return ofBuild(err, b, t.Core)
		}
		return env.Print(valueOutput(v))
	}
	return cmd
}

func newConfigUnsetCmd(env *Env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unset <key>",
		Short: "Remove a setting: the next wider level's value applies again, or the emulator's default",
		Args:  cobra.ExactArgs(1),
	}
	target := targetFlag(cmd, env)
	cmd.RunE = func(_ *cobra.Command, args []string) error {
		t, b, err := target()
		if err != nil {
			return err
		}
		home := env.homeOf(b)
		if err := settings.Unset(home, t, args[0]); err != nil {
			return ofBuild(err, b, t.Core)
		}
		v, err := settings.Get(home, t, args[0]) // what applies now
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
// one armcade has none for (Stored). Under the emulator's level, From says which level the value comes from.
type specValue struct {
	config.Setting
	Value  string       `json:"value"`
	Stored string       `json:"stored,omitempty"`
	From   config.Scope `json:"from,omitempty"`
}

func (o specsOutput) String() string {
	leveled := len(o.Settings) > 0 && o.Settings[0].From != ""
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
		if leveled {
			rows[i] = []string{key, value, string(s.From), s.Help, accepts}
		}
	}
	if leveled {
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
	if o.From != "" {
		value += " (" + string(o.From) + ")"
	}
	return fmt.Sprintf("%s = %s", o.Key, value)
}
