package cli

import (
	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

func newSystemsCmd(env *Env) *cobra.Command {
	return newGroupCmd("systems", "See and choose the emulator each system's games run with",
		newSystemsListCmd(env), logged(newSystemsUseCmd(env)))
}

// systemPick is the emulator a system's games run with, when they have no choice of their own.
type systemPick struct {
	System     systems.ID     `json:"system"`
	Emulator   string         `json:"emulator,omitempty"` // "" when none is built for the device
	Choice     choices.Source `json:"choice"`             // system or default
	Core       string         `json:"core,omitempty"`     // the core a frontend loads
	CoreChoice choices.Source `json:"core_choice,omitempty"`
}

type systemsOutput struct {
	Systems []systemPick `json:"systems"`
}

func (o systemsOutput) String() string {
	rows := make([][]string, len(o.Systems))
	for i, s := range o.Systems {
		rows[i] = []string{string(s.System), s.Emulator, string(s.Choice), s.Core, string(s.CoreChoice)}
	}
	return table([]string{"SYSTEM", "EMULATOR", "CHOICE", "CORE", "CORE CHOICE"}, rows)
}

func pickOf(chosen choices.Store, system systems.ID) (systemPick, error) {
	p, ok, err := chosen.SystemPick(system)
	if err != nil || !ok {
		return systemPick{System: system, Choice: choices.SourceDefault}, err
	}
	return systemPick{System: system, Emulator: p.Build.ID, Choice: p.Source, Core: p.Core, CoreChoice: p.CoreSource}, nil
}

func newSystemsListCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List each system and the emulator its games run with",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			builds, err := env.builds(cmd.Context())
			if err != nil {
				return err
			}
			chosen, err := env.choices(builds)
			if err != nil {
				return err
			}
			out := systemsOutput{Systems: []systemPick{}}
			for _, s := range systems.All() {
				p, err := pickOf(chosen, s.ID())
				if err != nil {
					return err
				}
				out.Systems = append(out.Systems, p)
			}
			return env.Print(out)
		},
	}
}

type systemUseOutput systemPick

func (o systemUseOutput) String() string {
	return string(o.System) + " games run with " + o.Emulator + " (" + string(o.Choice) + ")" + coreText(o.Core, o.CoreChoice)
}

func newSystemsUseCmd(env *Env) *cobra.Command {
	var (
		reset bool
		core  string
	)
	cmd := &cobra.Command{
		Use:   "use <system> <emulator> [--core <c>] | use <system> --default",
		Short: "Run a system's games with an emulator, unless a game has its own choice",
		Args: func(cmd *cobra.Command, args []string) error {
			if reset {
				return cobra.ExactArgs(1)(cmd, args)
			}
			return cobra.ExactArgs(2)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := findSystem(args[0])
			if err != nil {
				return err
			}
			system := s.ID()
			builds, err := env.builds(cmd.Context())
			if err != nil {
				return err
			}
			chosen, err := env.choices(builds)
			if err != nil {
				return err
			}
			if reset {
				err = chosen.ForgetSystem(system)
			} else {
				err = useForSystem(cmd, env, chosen, system, args[1], core)
			}
			if err != nil {
				return err
			}
			p, err := pickOf(chosen, system)
			if err != nil {
				return err
			}
			return env.Print(systemUseOutput(p))
		},
	}
	cmd.Flags().BoolVar(&reset, "default", false, "forget the system's choice: the catalog's default runs its games again")
	cmd.Flags().StringVar(&core, "core", "", "the core a frontend (retroarch) loads; default: the first recommended")
	return cmd
}

// useForSystem records emulator id, and a frontend's core, as system's choice. One that does not read a format the
// system's default reads is refused: it would run only some of the system's games, and the rest would not follow the
// choice. Such an emulator still runs the files it reads, by default or as a game's own choice.
func useForSystem(cmd *cobra.Command, env *Env, chosen choices.Store, system systems.ID, id, core string) error {
	c, err := choiceFor(cmd.Context(), env, id, core, system)
	if err != nil {
		return err
	}
	if b, ok := chosen.Builds.Find(c.Emulator); ok {
		if format, stranded := chosen.Builds.Stranded(b, system, env.Arch, chosen.Installed); stranded {
			return check.SystemFormatUnsupported(system, format, env.Arch, b)
		}
	}
	return chosen.UseForSystem(system, c)
}

// findSystem returns the system named id.
func findSystem(id string) (systems.System, error) {
	for _, s := range systems.All() {
		if string(s.ID()) == id {
			return s, nil
		}
	}
	return nil, errs.NotFoundOf("system", id)
}
