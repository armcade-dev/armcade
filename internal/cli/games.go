package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/settings"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

func newGamesCmd(env *Env) *cobra.Command {
	return newGroupCmd("games", "Recognise games, inspect them and choose what runs them",
		newGamesListCmd(env), newGamesShowCmd(env), logged(newGamesUseCmd(env)))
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
		problems, err := checker.Emulator(pick.Build)
		if err != nil {
			return err
		}
		list[i].Emulator, list[i].EmulatorChoice = pick.Build.ID, pick.Source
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
	Choice   string `json:"choice"` // game, system or default
}

func (o gameUseOutput) String() string {
	return fmt.Sprintf("%s runs with %s (%s)", o.Path, o.Emulator, o.Choice)
}

func newGamesUseCmd(env *Env) *cobra.Command {
	var reset bool
	cmd := &cobra.Command{
		Use:   "use <path> <emulator> | use <path> --default",
		Short: "Run a game with an emulator (eden, eden-nightly…) instead of its system's",
		Args: func(cmd *cobra.Command, args []string) error {
			if reset {
				return cobra.ExactArgs(1)(cmd, args)
			}
			return cobra.ExactArgs(2)(cmd, args)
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
				err = useForGame(cmd.Context(), env, chosen, game, args[1])
			}
			if err != nil {
				return err
			}
			pick, _, err := chosen.Pick(game.Path, game.System)
			if err != nil {
				return err
			}
			return env.Print(gameUseOutput{game.Path, pick.Build.ID, pick.Source})
		},
	}
	cmd.Flags().BoolVar(&reset, "default", false, "forget the game's choice: its system's runs it again")
	return cmd
}

// gameToChoose recognises the game at path.
func gameToChoose(env *Env, path string) (systems.File, error) {
	abs, err := paths.Resolve(path)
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

// useForGame records emulator as the game's choice.
func useForGame(ctx context.Context, env *Env, chosen choices.Store, game systems.File, emulator string) error {
	b, err := buildFor(ctx, env, emulator, game.System)
	if err != nil {
		return err
	}
	return chosen.UseForGame(game.Path, choices.Choice{Emulator: b.ID})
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

// gameShowOutput is everything about one game: what games list says of it, and the settings it runs with.
type gameShowOutput struct {
	games.Game
	Settings []config.Value `json:"settings"` // effective, each saying whether it is the game's own or the emulator's
}

func (o gameShowOutput) String() string {
	var b strings.Builder
	fields := [][2]string{
		{"title", o.Title}, {"system", string(o.System)}, {"identity", cmp.Or(o.Identity, "unknown")},
		{"emulator", fmt.Sprintf("%s (%s)", cmp.Or(o.Emulator, "none"), o.EmulatorChoice)},
		{"status", problemsText(o.Problems)}, {"path", o.Path},
	}
	for _, x := range o.Extras {
		fields = append(fields, [2]string{"extra", x})
	}
	for _, f := range fields {
		fmt.Fprintf(&b, "%-9s %s\n", f[0]+":", f[1])
	}
	if len(o.Settings) > 0 {
		rows := make([][]string, len(o.Settings))
		for i, s := range o.Settings {
			rows[i] = []string{s.Key, s.Value, s.From}
		}
		b.WriteString("\n" + table([]string{"SETTING", "VALUE", "FROM"}, rows))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// gamesShowOutput is games show with several paths: one entry per path, in the order given.
type gamesShowOutput struct {
	Games []gameShowEntry `json:"games"`
}

// gameShowEntry is a game as games show gives it, or why its path could not be shown: one bad path (a file gone,
// a disk unplugged) does not hide the rest of a library.
type gameShowEntry struct {
	*gameShowOutput
	Path  string      `json:"path"`
	Error *errs.Error `json:"error,omitempty"`
}

func (o gamesShowOutput) String() string {
	rows := make([][]string, len(o.Games))
	for i, g := range o.Games {
		if g.Error != nil {
			rows[i] = []string{"", "", "", g.Error.Message, g.Path}
			continue
		}
		rows[i] = []string{g.Title, string(g.System), g.Emulator, problemsText(g.Problems), g.Path}
	}
	return table([]string{"TITLE", "SYSTEM", "EMULATOR", "STATUS", "PATH"}, rows)
}

func newGamesShowCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use: "show <path>...",
		Short: "Show a game: its system, identity, updates and DLC, emulator, settings and what stops it from " +
			"running; several paths give one entry each",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Each folder is listed once, to find the updates and DLC next to a game, as games list does.
			folders := map[string]games.Listing{}
			show := func(path string) (gameShowOutput, error) {
				game, err := gameToChoose(env, path)
				if err != nil {
					return gameShowOutput{}, err
				}
				dir := filepath.Dir(game.Path)
				listing, listed := folders[dir]
				if !listed {
					if listing, err = games.List(dir, games.Options{Systems: env.systems()}); err != nil {
						return gameShowOutput{}, err
					}
					folders[dir] = listing
				}
				i := slices.IndexFunc(listing.Games, func(g games.Game) bool { return g.Path == game.Path })
				if i < 0 {
					return gameShowOutput{}, errs.New(errs.GameUnknown, errs.Params{"path": game.Path},
						"not a game: "+game.Path)
				}
				builds, err := env.builds(cmd.Context())
				if err != nil {
					return gameShowOutput{}, err
				}
				list := []games.Game{listing.Games[i]}
				if err := annotate(list, env.checker(), env.choices(builds)); err != nil {
					return gameShowOutput{}, err
				}
				out := gameShowOutput{Game: list[0], Settings: []config.Value{}}
				if b, ok := builds.Find(out.Emulator); ok {
					if out.Settings, err = gameSettings(env, b.Emulator, out.Identity, out.System); err != nil {
						return gameShowOutput{}, err
					}
				}
				return out, nil
			}
			if len(args) == 1 {
				out, err := show(args[0])
				if err != nil {
					return err
				}
				return env.Print(out)
			}
			out := gamesShowOutput{Games: make([]gameShowEntry, len(args))}
			for i, path := range args {
				game, err := show(path)
				if err != nil {
					abs, _ := paths.Resolve(path)
					out.Games[i] = gameShowEntry{Path: cmp.Or(abs, path), Error: asError(err, false)}
					continue
				}
				out.Games[i] = gameShowEntry{gameShowOutput: &game, Path: game.Path}
			}
			return env.Print(out)
		},
	}
}

// gameSettings returns the settings a game runs with in e: its own over e's, or e's alone for a game without
// identity, which cannot have its own.
func gameSettings(env *Env, e emulators.Emulator, identity string, system systems.ID) ([]config.Value, error) {
	if _, ok := e.(emulators.Configurable); !ok {
		return []config.Value{}, nil
	}
	t := config.EmulatorTarget(e.ID())
	if identity != "" {
		t = config.GameTarget(e.ID(), identity)
	}
	t.System = system
	values, err := settings.All(env.home(), t)
	if identity != "" {
		return values, err
	}
	for i := range values {
		values[i].From = config.FromEmulator
	}
	return values, err
}
