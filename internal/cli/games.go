package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

func newGamesCmd(env *Env) *cobra.Command {
	return newGroupCmd("games", "Recognise games, inspect them and choose what runs them",
		newGamesListCmd(env), newGamesUseCmd(env))
}

func newGamesListCmd(env *Env) *cobra.Command {
	var (
		recursive, all bool
		system         string
	)
	cmd := &cobra.Command{
		Use:     "list <dir>",
		Aliases: []string{"ls"},
		Short:   "List the games in a folder and their system",
		Args:    cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			selected, err := selectSystems(system)
			if err != nil {
				return err
			}
			listing, err := games.List(args[0], games.Options{Recursive: recursive, Systems: selected})
			if err != nil {
				return err
			}
			if !all {
				listing.Skipped = nil
			}
			if err := annotate(listing.Games, env.checker(), choices.Store{Dirs: env.Dirs}, env.Arch); err != nil {
				return err
			}
			return env.Print(gamesListOutput(listing))
		},
	}
	cmd.Flags().BoolVar(&recursive, "recursive", true, "include subfolders")
	cmd.Flags().StringVar(&system, "system", "", "only this system (e.g. switch)")
	cmd.Flags().BoolVar(&all, "all", false, "also list files that are not games, and why")
	return cmd
}

// selectSystems returns every system, or only the one named.
func selectSystems(id string) ([]systems.System, error) {
	if id == "" {
		return systems.All(), nil
	}
	for _, s := range systems.All() {
		if string(s.ID()) == id {
			return []systems.System{s}, nil
		}
	}
	return nil, errs.NotFoundOf("system", id)
}

// annotate fills each game's emulator, as chosen, and what stops it from running.
func annotate(list []games.Game, checker *check.Checker, chosen choices.Store, arch platform.Arch) error {
	for i, g := range list {
		pick, ok, err := chosen.Pick(g.System, g.Identity, arch)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		problems, err := checker.Emulator(pick.Emulator)
		if err != nil {
			return err
		}
		list[i].Emulator, list[i].EmulatorVersion, list[i].EmulatorChoice = pick.Emulator.ID(), pick.Version, pick.Source
		list[i].Problems = problems
	}
	return nil
}

type gamesListOutput games.Listing

func (o gamesListOutput) String() string {
	if len(o.Games)+len(o.Skipped) == 0 {
		return "no games found"
	}
	var rows [][]string
	for _, g := range o.Games {
		extras := ""
		if n := len(g.Extras); n > 0 {
			extras = fmt.Sprintf("+%d", n)
		}
		rows = append(rows, []string{g.Title, string(g.System), extras, problemsText(g.Problems), g.Path})
	}
	for _, s := range o.Skipped {
		rows = append(rows, []string{"", "", "", "skipped: " + s.Reason, s.Path})
	}
	return table([]string{"TITLE", "SYSTEM", "EXTRAS", "STATUS", "PATH"}, rows)
}

// gameUseOutput is what now runs a game.
type gameUseOutput struct {
	Path     string `json:"path"`
	Identity string `json:"identity"`
	Emulator string `json:"emulator"`
	Version  string `json:"version,omitempty"` // "" runs the current one
	Choice   string `json:"choice"`            // game, system or default
}

func (o gameUseOutput) String() string {
	version := o.Version
	if version == "" {
		version = "its current version"
	}
	return fmt.Sprintf("%s runs with %s, %s (%s choice)", o.Path, o.Emulator, version, o.Choice)
}

func newGamesUseCmd(env *Env) *cobra.Command {
	var reset bool
	cmd := &cobra.Command{
		Use:   "use <path> <emulator> [<version>] | use <path> --default",
		Short: "Run a game with an emulator, or one of its versions, instead of its system's default",
		Args: func(cmd *cobra.Command, args []string) error {
			if reset {
				return cobra.ExactArgs(1)(cmd, args)
			}
			return cobra.RangeArgs(2, 3)(cmd, args)
		},
		RunE: func(_ *cobra.Command, args []string) error {
			game, err := gameToChoose(args[0])
			if err != nil {
				return err
			}
			chosen := choices.Store{Dirs: env.Dirs}
			if reset {
				err = chosen.ForgetGame(game.Identity)
			} else {
				err = useForGame(env, chosen, game, args[1:])
			}
			if err != nil {
				return err
			}
			pick, _, err := chosen.Pick(game.System, game.Identity, env.Arch)
			if err != nil {
				return err
			}
			return env.Print(gameUseOutput{game.Path, game.Identity, pick.Emulator.ID(), pick.Version, pick.Source})
		},
	}
	cmd.Flags().BoolVar(&reset, "default", false, "forget the game's choice: its system's default runs it again")
	return cmd
}

// gameToChoose recognises the game at path, which needs an identity to keep a choice.
func gameToChoose(path string) (systems.File, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return systems.File{}, err
	}
	if _, err := os.Stat(abs); errors.Is(err, fs.ErrNotExist) {
		return systems.File{}, errs.New(errs.GameMissing, errs.Params{"path": abs}, "game file not found: "+abs)
	}
	game, err := systems.Recognise(systems.All(), abs)
	if err != nil {
		return systems.File{}, err
	}
	if game.Kind != systems.KindGame || game.Identity == "" {
		return systems.File{}, errs.New(errs.GameUnknown, errs.Params{"path": abs},
			"not a game whose identity can be read: "+abs)
	}
	return game, nil
}

// useForGame records args (emulator, optional version) as the game's choice.
func useForGame(env *Env, chosen choices.Store, game systems.File, args []string) error {
	e, err := availableEmulator(env, args[0])
	if err != nil {
		return err
	}
	if !slices.Contains(e.Systems(), game.System) {
		return errs.UsageOf(fmt.Sprintf("%s does not run %s games", e.Name(), game.System))
	}
	c := choices.Choice{Emulator: e.ID()}
	if len(args) == 2 {
		if err := emulators.CheckVersion(args[1]); err != nil {
			return err
		}
		c.Version = args[1]
	}
	return chosen.UseForGame(game.Identity, c)
}
