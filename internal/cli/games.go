package cli

import (
	"context"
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
		RunE: func(cmd *cobra.Command, args []string) error {
			selected, err := selectSystems(env, system)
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
			builds, err := env.builds(cmd.Context())
			if err != nil {
				return err
			}
			if err := annotate(listing.Games, env.checker(), env.choices(builds)); err != nil {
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

// selectSystems returns every system, or only the one named, reading files with the installed keys.
func selectSystems(env *Env, id string) ([]systems.System, error) {
	all := env.systems()
	if id == "" {
		return all, nil
	}
	if _, err := findSystem(id); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(s systems.System) bool { return string(s.ID()) != id }), nil
}

// annotate fills each game's emulator, as chosen, and what stops it from running.
func annotate(list []games.Game, checker *check.Checker, chosen choices.Store) error {
	for i, g := range list {
		pick, ok, err := chosen.Pick(g.Path, g.System)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		problems, err := checker.Pick(pick)
		if err != nil {
			return err
		}
		list[i].Emulator, list[i].EmulatorVersion, list[i].EmulatorChoice = pick.Build.ID, pick.Version, pick.Source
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
	Emulator string `json:"emulator"`
	Version  string `json:"version,omitempty"` // "" runs the current one
	Choice   string `json:"choice"`            // game, system or default
}

func (o gameUseOutput) String() string {
	version := o.Version
	if version == "" {
		version = "its current version"
	}
	return fmt.Sprintf("%s runs with %s, %s (%s)", o.Path, o.Emulator, version, o.Choice)
}

func newGamesUseCmd(env *Env) *cobra.Command {
	var reset bool
	cmd := &cobra.Command{
		Use:   "use <path> <emulator> [<version>] | use <path> --default",
		Short: "Run a game with an emulator, or one of its versions, instead of its system's",
		Args: func(cmd *cobra.Command, args []string) error {
			if reset {
				return cobra.ExactArgs(1)(cmd, args)
			}
			return cobra.RangeArgs(2, 3)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			game, err := gameToChoose(env, args[0])
			if err != nil {
				return err
			}
			builds, err := env.builds(cmd.Context())
			if err != nil {
				return err
			}
			chosen := env.choices(builds)
			if reset {
				err = chosen.ForgetGame(game.Path)
			} else {
				err = useForGame(cmd.Context(), env, chosen, game, args[1:])
			}
			if err != nil {
				return err
			}
			pick, _, err := chosen.Pick(game.Path, game.System)
			if err != nil {
				return err
			}
			return env.Print(gameUseOutput{game.Path, pick.Build.ID, pick.Version, pick.Source})
		},
	}
	cmd.Flags().BoolVar(&reset, "default", false, "forget the game's choice: its system's runs it again")
	return cmd
}

// gameToChoose recognises the game at path.
func gameToChoose(env *Env, path string) (systems.File, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return systems.File{}, err
	}
	if _, err := os.Stat(abs); errors.Is(err, fs.ErrNotExist) {
		return systems.File{}, errs.New(errs.GameMissing, errs.Params{"path": abs}, "game file not found: "+abs)
	}
	game, err := systems.Recognise(env.systems(), abs)
	if err != nil {
		return systems.File{}, err
	}
	if game.Kind != systems.KindGame {
		return systems.File{}, errs.New(errs.NotAGame, errs.Params{"path": abs, "kind": game.Kind},
			"not a playable game but "+string(game.Kind)+": "+abs)
	}
	return game, nil
}

// useForGame records args (emulator, optional version) as the game's choice.
func useForGame(ctx context.Context, env *Env, chosen choices.Store, game systems.File, args []string) error {
	b, err := buildFor(ctx, env, args[0], game.System)
	if err != nil {
		return err
	}
	c := choices.Choice{Emulator: b.ID}
	if len(args) == 2 {
		if err := emulators.CheckVersion(args[1]); err != nil {
			return err
		}
		c.Version = args[1]
	}
	return chosen.UseForGame(game.Path, c)
}

// buildFor returns the emulator named id when it is built for the device and runs games of system.
func buildFor(ctx context.Context, env *Env, id string, system systems.ID) (emulators.Build, error) {
	b, err := availableBuild(ctx, env, id)
	if err != nil {
		return emulators.Build{}, err
	}
	if !b.Runs(system) {
		return emulators.Build{}, errs.New(errs.EmulatorUnsupported, errs.Params{"emulator": b.ID, "system": system},
			fmt.Sprintf("%s does not run %s games", b.Name, system))
	}
	return b, nil
}
