package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	return newGroupCmd("games", "Recognise games, inspect them, choose what runs them, and copy, move or remove them",
		newGamesListCmd(env), newGamesShowCmd(env), logged(newGamesUseCmd(env)), logged(newGamesCopyCmd(env)),
		logged(newGamesMoveCmd(env)), logged(newGamesRemoveCmd(env)))
}

func newGamesListCmd(env *Env) *cobra.Command {
	var (
		recursive, all, long bool
		system, kind         string
	)
	cmd := &cobra.Command{
		Use:     "list <path>...",
		Aliases: []string{"ls"},
		Short:   "List the games in folders or files: by name, or recognised by content with --long",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if system != "" {
				if _, err := findSystem(system); err != nil {
					return err
				}
			}
			if all && !long {
				return errs.UsageOf("--all needs --long")
			}
			kinds, err := parseKinds(kind)
			if err != nil {
				return err
			}
			opts := games.Options{Recursive: recursive, Systems: env.systems(), Kinds: kinds, All: all}
			if !long {
				return env.stream(cmd.Context(), []string{"TITLE", "SYSTEMS", "KIND", "PATH"},
					candidateItems(games.Candidates(args, opts), systems.ID(system)), "no games found")
			}
			own, err := newOwnership(cmd.Context(), env)
			if err != nil {
				return err
			}
			return env.stream(cmd.Context(), []string{"TITLE", "SYSTEM", "KIND", "SIZE", "PATH"},
				gameItems(games.List(args, opts), systems.ID(system), own), "no games found")
		},
	}
	cmd.Flags().BoolVar(&recursive, "recursive", true, "include subfolders")
	cmd.Flags().BoolVarP(&long, "long", "l", false, "recognise each game by content: its system, identity, files")
	cmd.Flags().StringVar(&system, "system", "", "only this system (e.g. switch)")
	cmd.Flags().StringVar(&kind, "kind", "", "only these kinds, comma-separated: game, update, dlc; default all")
	cmd.Flags().BoolVar(&all, "all", false, "with --long, also list the files that are not games, and why")
	return cmd
}

// candidateItems are the items of games list without --long, of system alone when one is given; a path given that
// cannot be read comes all the same.
func candidateItems(listed iter.Seq[games.Listed[games.Candidate]], system systems.ID) iter.Seq2[any, []string] {
	return func(yield func(any, []string) bool) {
		for l := range listed {
			if sk := l.Skipped; sk != nil {
				if !yield(sk, []string{"", string(sk.Reason), "", sk.Path}) {
					return
				}
				continue
			}
			c := l.Found
			if system != "" && !slices.Contains(c.Systems, system) {
				continue
			}
			ids := make([]string, len(c.Systems))
			for i, id := range c.Systems {
				ids[i] = string(id)
			}
			if !yield(c, []string{c.Title, strings.Join(ids, ","), string(c.Kind), c.Path}) {
				return
			}
		}
	}
}

// gameItem is an item of games list --long: a game, update or DLC, what stops it from running whatever runs it
// (its system's problems are doctor's), and whether a game has its own emulator or settings.
type gameItem struct {
	games.Game
	Problems []*errs.Error `json:"problems"`
	Own      bool          `json:"own,omitempty"`
}

// gameItems are the items of games list --long, of system alone when one is given; a file not recognised (--all)
// or a path given that cannot be read comes all the same. Each game is checked on every core, in order, as it
// reads the file again (a PS3 ISO's disc key) and its settings; an error ends the stream.
func gameItems(listed iter.Seq[games.Listed[games.Game]], system systems.ID, own ownership) iter.Seq2[any, []string] {
	type item struct {
		v   any
		row []string
	}
	filtered := func(yield func(games.Listed[games.Game]) bool) {
		for l := range listed {
			if (l.Skipped != nil || system == "" || l.Found.System == system) && !yield(l) {
				return
			}
		}
	}
	items := games.Ordered(filtered, func(l games.Listed[games.Game]) item {
		if sk := l.Skipped; sk != nil {
			return item{sk, []string{"", string(sk.Reason), "", "", sk.Path}}
		}
		g := l.Found
		owned, err := own.of(g)
		if err != nil {
			return item{v: err}
		}
		row := []string{g.Title, string(g.System), string(g.Kind), strconv.FormatInt(g.Size, 10), g.Path}
		return item{gameItem{g, append([]*errs.Error{}, check.Game(g.System, g.Path)...), owned}, row}
	})
	return func(yield func(any, []string) bool) {
		for it := range items {
			if !yield(it.v, it.row) {
				return
			}
		}
	}
}

// ownership tells whether a game has its own emulator choice or settings, from what is read once per listing.
type ownership struct {
	home    emulators.Home
	choice  func(path string, system systems.ID) (bool, error)
	systems map[systems.ID]choices.Pick // what runs each system's games without a choice of their own
}

// newOwnership reads the choices once, for a listing.
func newOwnership(ctx context.Context, env *Env) (ownership, error) {
	builds, err := env.builds(ctx)
	if err != nil {
		return ownership{}, err
	}
	chosen := env.choices(builds)
	o := ownership{home: env.home(), systems: map[systems.ID]choices.Pick{}}
	if o.choice, err = chosen.OwnChoice(); err != nil {
		return ownership{}, err
	}
	for _, s := range env.systems() {
		p, ok, err := chosen.SystemPick(s.ID())
		if err != nil {
			return ownership{}, err
		}
		if ok {
			o.systems[s.ID()] = p
		}
	}
	return o, nil
}

// of reports whether g, a game (not an update or DLC), has its own emulator choice, or its own settings in the
// emulator its system runs it with; a game without identity can have none.
func (o ownership) of(g games.Game) (bool, error) {
	if g.Kind != systems.KindGame {
		return false, nil
	}
	if own, err := o.choice(g.Path, g.System); own || err != nil {
		return own, err
	}
	p, ok := o.systems[g.System]
	if !ok || g.Identity == "" {
		return false, nil
	}
	t := config.GameTarget(p.Build.Emulator.ID(), g.Identity)
	t.System = g.System
	return settings.Own(o.home, t)
}

// parseKinds reads --kind: kinds separated by commas, each game, update or dlc; none for "".
func parseKinds(s string) ([]systems.Kind, error) {
	var kinds []systems.Kind
	if s == "" {
		return nil, nil
	}
	for name := range strings.SplitSeq(s, ",") {
		k := systems.Kind(strings.TrimSpace(name))
		if !slices.Contains([]systems.Kind{systems.KindGame, systems.KindUpdate, systems.KindDLC}, k) {
			return nil, errs.UsageOf(fmt.Sprintf("--kind %q: want game, update or dlc, comma-separated", name))
		}
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	return kinds, nil
}

// annotate returns what games show says of game: the emulator chosen for it and what stops it from running. A
// system with no emulator on the device is a problem, so the game never reads as ready.
func annotate(game games.Game, checker *check.Checker, chosen choices.Store) (gameShowOutput, error) {
	out := gameShowOutput{Game: game, Problems: append([]*errs.Error{}, check.Game(game.System, game.Path)...),
		Settings: []config.Value{}}
	pick, ok, err := chosen.Pick(game.Path, game.System)
	if err != nil {
		return gameShowOutput{}, err
	}
	if !ok {
		out.Problems = append(out.Problems, errs.New(errs.CodeEmulatorUnsupported, errs.Params{"system": game.System},
			"no emulator runs "+string(game.System)+" games on this device"))
		return out, nil
	}
	problems, err := checker.Pick(pick.Build, pick.Core)
	if err != nil {
		return gameShowOutput{}, err
	}
	out.Problems = append(problems, out.Problems...)
	out.Emulator, out.EmulatorChoice = pick.Build.ID, pick.Source
	out.Core, out.CoreChoice = pick.Core, pick.CoreSource
	return out, nil
}

// gameUseOutput is what now runs a game.
type gameUseOutput struct {
	Path       string         `json:"path"`
	Emulator   string         `json:"emulator"`
	Choice     choices.Source `json:"choice"`                // game, system or default
	Core       string         `json:"core,omitempty"`        // a frontend's
	CoreChoice choices.Source `json:"core_choice,omitempty"` // game, system or default
}

func (o gameUseOutput) String() string {
	return fmt.Sprintf("%s runs with %s (%s)%s", o.Path, o.Emulator, o.Choice, coreText(o.Core, o.CoreChoice))
}

// coreText tells which core a frontend runs with and why; "" for no core.
func coreText(core string, choice choices.Source) string {
	if core == "" {
		return ""
	}
	return fmt.Sprintf(", core %s (%s)", core, choice)
}

func newGamesUseCmd(env *Env) *cobra.Command {
	var (
		reset bool
		core  string
	)
	cmd := &cobra.Command{
		Use:   "use <path> <emulator> [--core <c>] | use <path> --default",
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
				err = useForGame(cmd.Context(), env, chosen, game, args[1], core)
			}
			if err != nil {
				return err
			}
			pick, _, err := chosen.Pick(game.Path, game.System)
			if err != nil {
				return err
			}
			return env.Print(gameUseOutput{game.Path, pick.Build.ID, pick.Source, pick.Core, pick.CoreSource})
		},
	}
	cmd.Flags().BoolVar(&reset, "default", false, "forget the game's choice: its system's runs it again")
	cmd.Flags().StringVar(&core, "core", "", "the core a frontend (retroarch) loads; default: the system's")
	return cmd
}

// gameToChoose recognises the game at path.
func gameToChoose(env *Env, path string) (systems.File, error) {
	abs, err := paths.Resolve(path)
	if err != nil {
		return systems.File{}, err
	}
	if _, err := os.Stat(abs); errors.Is(err, fs.ErrNotExist) {
		return systems.File{}, errs.New(errs.CodeGameMissing, errs.Params{"path": abs}, "game file not found: "+abs)
	}
	game, err := systems.Recognise(env.systems(), abs)
	if err != nil {
		return systems.File{}, err
	}
	if game.Kind != systems.KindGame {
		return systems.File{}, errs.New(errs.CodeNotAGame, errs.Params{"path": abs, "kind": game.Kind},
			"not a playable game but "+string(game.Kind)+": "+abs)
	}
	return game, nil
}

// useForGame records emulator, and a frontend's core, as the game's choice.
func useForGame(ctx context.Context, env *Env, chosen choices.Store, game systems.File, emulator, core string) error {
	c, err := choiceFor(ctx, env, emulator, core, game.System)
	if err != nil {
		return err
	}
	return chosen.UseForGame(game.Path, c)
}

// choiceFor returns the choice of emulator, which must run games of system, and of core, which it must load.
func choiceFor(ctx context.Context, env *Env, emulator, core string, system systems.ID) (choices.Choice, error) {
	b, err := buildFor(ctx, env, emulator, system)
	if err != nil || core == "" {
		return choices.Choice{Emulator: b.ID}, err
	}
	if _, err := frontendOf(b); err != nil {
		return choices.Choice{}, err
	}
	return choices.Choice{Emulator: b.ID, Core: core}, emulators.CheckCore(core)
}

// buildFor returns the emulator named id when it is built for the device and runs games of system.
func buildFor(ctx context.Context, env *Env, id string, system systems.ID) (emulators.Build, error) {
	b, err := availableBuild(ctx, env, id)
	if err != nil {
		return emulators.Build{}, err
	}
	if !b.Runs(system) {
		return emulators.Build{}, errs.New(errs.CodeEmulatorUnsupported, errs.Params{"emulator": b.ID, "system": system},
			fmt.Sprintf("%s does not run %s games", b.Name, system))
	}
	return b, nil
}

// gameShowOutput is everything about one game: what games list --long says of it, what runs it on this device and
// the settings it runs with.
type gameShowOutput struct {
	games.Game
	Emulator       string         `json:"emulator,omitempty"`
	EmulatorChoice choices.Source `json:"emulator_choice,omitempty"` // game, system or default
	Core           string         `json:"core,omitempty"`            // the core a frontend loads
	CoreChoice     choices.Source `json:"core_choice,omitempty"`     // game, system or default
	Extras         []string       `json:"extras"`                    // its updates and DLC in its folder
	Problems       []*errs.Error  `json:"problems"`
	Settings       []config.Value `json:"settings"` // effective, each saying whether it is the game's own or the emulator's
}

func (o gameShowOutput) String() string {
	var b strings.Builder
	fields := make([][2]string, 0, 6+len(o.Extras))
	fields = append(fields,
		[2]string{"title", o.Title}, [2]string{"system", string(o.System)},
		[2]string{"identity", cmp.Or(o.Identity, "unknown")},
		[2]string{"emulator", fmt.Sprintf("%s (%s)%s", cmp.Or(o.Emulator, "none"), o.EmulatorChoice,
			coreText(o.Core, o.CoreChoice))},
		[2]string{"status", problemsText(o.Problems)}, [2]string{"path", o.Path},
	)
	for _, x := range o.Extras {
		fields = append(fields, [2]string{"extra", x})
	}
	for _, f := range fields {
		fmt.Fprintf(&b, "%-9s %s\n", f[0]+":", f[1])
	}
	if len(o.Settings) > 0 {
		rows := make([][]string, len(o.Settings))
		for i, s := range o.Settings {
			rows[i] = []string{s.Key, s.Value, string(s.From)}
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
			// A game whose system has updates and DLC as files has its folder listed to find them next to it; any
			// other game is read alone, without opening the rest of its folder.
			extras := func(g games.Game) []string {
				found := []string{}
				if !systems.HasExtras(g.System) || g.Identity == "" {
					return found
				}
				opts := games.Options{Systems: env.systems(), Kinds: []systems.Kind{systems.KindUpdate, systems.KindDLC}}
				for l := range games.List([]string{filepath.Dir(g.Path)}, opts) {
					if l.Skipped == nil && l.Found.Base == g.Identity {
						found = append(found, l.Found.Path)
					}
				}
				return found
			}
			show := func(path string) (gameShowOutput, error) {
				game, err := gameToChoose(env, path)
				if err != nil {
					return gameShowOutput{}, err
				}
				g := games.Of(game, env.systems())
				builds, err := env.builds(cmd.Context())
				if err != nil {
					return gameShowOutput{}, err
				}
				out, err := annotate(g, env.checker(), env.choices(builds))
				if err != nil {
					return gameShowOutput{}, err
				}
				out.Extras = extras(g)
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
		values[i].From = config.SourceEmulator
	}
	return values, err
}
