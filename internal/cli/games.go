package cli

import (
	"cmp"
	"context"
	"fmt"
	"iter"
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
	return newGroupCmd("games", "Recognise games, inspect them, choose what runs them, prepare them, and copy, move or remove them",
		newGamesListCmd(env), newGamesShowCmd(env), logged(newGamesUseCmd(env)), logged(newGamesPrepareCmd(env)),
		logged(newGamesCopyCmd(env)), logged(newGamesMoveCmd(env)), logged(newGamesRemoveCmd(env)))
}

// groupDiscsHelp says what --group-discs does to a listing.
const groupDiscsHelp = "list the discs of a multi-disc game as one game, its .m3u (written when it runs)"

func newGamesListCmd(env *Env) *cobra.Command {
	var (
		recursive, all, long, groupDiscs bool
		system, kind                     string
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
			if groupDiscs && !long {
				return errs.UsageOf("--group-discs needs --long")
			}
			kinds, err := parseKinds(kind)
			if err != nil {
				return err
			}
			opts := games.Options{Recursive: recursive, Systems: env.systems(), Kinds: kinds, All: all,
				GroupDiscs: groupDiscs, Done: cmd.Context().Done()}
			env := env
			if env.JSON { // the walk reports where it is from its own goroutine, between the items
				out := &syncWriter{w: env.Stdout}
				opts.Scanning = scanProgress(out, env.clock())
				listing := *env
				listing.Stdout = out
				env = &listing
			}
			if !long {
				return env.stream(cmd.Context(), []string{"TITLE", "SYSTEMS", "KIND", "PATH"},
					candidateItems(games.Candidates(args, opts), systems.ID(system)), "no games found")
			}
			l, err := newListing(cmd.Context(), env)
			if err != nil {
				return err
			}
			return env.stream(cmd.Context(), []string{"TITLE", "SYSTEM", "KIND", "SIZE", "PATH"},
				gameItems(cmd.Context(), games.List(args, opts), systems.ID(system), l), "no games found")
		},
	}
	cmd.Flags().BoolVar(&recursive, "recursive", true, "include subfolders")
	cmd.Flags().BoolVarP(&long, "long", "l", false, "recognise each game by content: its system, identity, files")
	cmd.Flags().StringVar(&system, "system", "", "only this system (e.g. switch)")
	cmd.Flags().StringVar(&kind, "kind", "", "only these kinds, comma-separated: game, update, dlc; default all")
	cmd.Flags().BoolVar(&all, "all", false, "with --long, also list the files that are not games, and why")
	cmd.Flags().BoolVar(&groupDiscs, "group-discs", false, "with --long, "+groupDiscsHelp)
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

// gameItem is an item of games list --long: a game, update or DLC, what stops it alone from running (what stops
// every game of its emulator is doctor's), and whether a game has its own emulator or settings. A game also says
// what runs it on this device and why, as games show does: its file's format may take it to another emulator than
// its system's.
type gameItem struct {
	games.Game
	Emulator       string         `json:"emulator,omitempty"`
	EmulatorChoice choices.Source `json:"emulator_choice,omitempty"` // game, system or default
	// UnsupportedBy is the build passed over as it does not run this game (choices.Pick.PassedOver).
	UnsupportedBy string `json:"unsupported_by,omitempty"`
	// ExtrasFrom are the emulators (adapters) from whose updates.dir the game takes its updates and DLC, though another
	// runs it (emulators.ExtrasImporter); absent when it takes them from its own emulator's, or from none.
	ExtrasFrom []string      `json:"extras_from,omitempty"`
	Problems   []*errs.Error `json:"problems"`
	Own        bool          `json:"own,omitempty"`
}

// gameItems are the items of games list --long, of system alone when one is given; a file not recognised (--all)
// or a path given that cannot be read comes all the same. Each game is checked on every core, in order, as it
// reads the file again (a PS3 ISO's disc key) and its settings; an error ends the stream.
func gameItems(ctx context.Context, listed iter.Seq[games.Listed[games.Game]], system systems.ID,
	l listing) iter.Seq2[any, []string] {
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
	items := games.Ordered(filtered, func(found games.Listed[games.Game]) item {
		if sk := found.Skipped; sk != nil {
			return item{sk, []string{"", string(sk.Reason), "", "", sk.Path}}
		}
		g := found.Found
		it, err := l.of(ctx, g)
		if err != nil {
			return item{v: err}
		}
		row := []string{g.Title, string(g.System), string(g.Kind), strconv.FormatInt(g.Size, 10), g.Path}
		return item{it, row}
	})
	return func(yield func(any, []string) bool) {
		for it := range items {
			if !yield(it.v, it.row) {
				return
			}
		}
	}
}

// listing tells of each game of a listing what stops it alone and whether it has its own emulator choice or
// settings, from what is read once per listing. Its games are asked for from several goroutines.
type listing struct {
	builds  emulators.Builds
	homeOf  func(emulators.Build) emulators.Home
	pick    func(systems.File) (choices.Pick, bool, error)
	checker *check.Checker
}

// newListing reads the choices once, for a listing.
func newListing(ctx context.Context, env *Env) (listing, error) {
	builds, err := env.builds(ctx)
	if err != nil {
		return listing{}, err
	}
	chosen, err := env.choices(builds)
	if err != nil {
		return listing{}, err
	}
	l := listing{builds: builds, homeOf: env.homeOf, checker: env.checker()}
	if l.pick, err = chosen.Picker(); err != nil {
		return listing{}, err
	}
	return l, nil
}

// of returns g as a listing's item: what stops g alone from running (check.Checker.GameOnly, or UnrunnableOnly for
// one nothing runs: a game's page gives the same and adds what stops every game of its emulator), what runs it when
// it is a game, and whether it has its own emulator choice or settings (own). Only a game (not an update or DLC) can
// have settings: by its identity, or in RetroArch by its file.
func (l listing) of(ctx context.Context, g games.Game) (gameItem, error) {
	it := gameItem{Game: g}
	p, ok, err := l.pick(g.File)
	if err != nil {
		return gameItem{}, err
	}
	if !ok {
		it.Problems = l.checker.UnrunnableOnly(g.File)
		return it, nil
	}
	if it.Problems, err = l.checker.GameOnly(ctx, p.Build, g.File); err != nil {
		return gameItem{}, err
	}
	if g.Kind != systems.KindGame {
		return it, nil
	}
	it.Emulator, it.EmulatorChoice, it.UnsupportedBy = p.Build.ID, p.Source, p.PassedOver
	if importer, ok := p.Build.Emulator.(emulators.ExtrasImporter); ok && importer.ImportsExtras(g.File) {
		it.ExtrasFrom = updatesDirAdapters(l.builds, g.System)
	}
	switch {
	case p.Source == choices.SourceGame:
		it.Own = true
		return it, nil
	case g.Identity == "" && p.Core == "":
		return it, nil
	}
	it.Own, err = settings.Own(l.homeOf(p.Build), gameTarget(p.Build.Emulator, p.Core, g.File))
	return it, err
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

// annotate returns what games show says of game: the emulator chosen for it and everything that stops it from
// running (check.Checker.Game). No emulator for it on the device is a problem, so the game never reads as ready.
func annotate(ctx context.Context, game games.Game, checker *check.Checker, chosen choices.Store) (gameShowOutput, error) {
	out := gameShowOutput{Game: game, Settings: []config.Value{}, Emulators: []string{}}
	for _, b := range chosen.Builds.Available(chosen.Arch) {
		if b.Runs(game.File.System) && b.Reads(game.File.Format) {
			out.Emulators = append(out.Emulators, b.ID)
		}
	}
	pick, ok, err := chosen.Pick(game.File)
	if err != nil {
		return gameShowOutput{}, err
	}
	if !ok {
		out.Problems = checker.Unrunnable(game.File)
		return out, nil
	}
	if out.Problems, err = checker.Game(ctx, pick.Build, pick.Core, game.File); err != nil {
		return gameShowOutput{}, err
	}
	out.Emulator, out.EmulatorChoice, out.UnsupportedBy = pick.Build.ID, pick.Source, pick.PassedOver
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
			chosen, err := env.choices(builds)
			if err != nil {
				return err
			}
			if reset {
				err = chosen.ForgetGame(game.Path)
			} else {
				err = useForGame(cmd.Context(), env, chosen, game, args[1], core)
			}
			if err != nil {
				return err
			}
			pick, ok, err := chosen.Pick(game)
			if err != nil {
				return err
			}
			if !ok { // the choice is forgotten, and nothing on this device runs the game
				return check.NoRunner(game, env.Arch)
			}
			return env.Print(gameUseOutput{game.Path, pick.Build.ID, pick.Source, pick.Core, pick.CoreSource})
		},
	}
	cmd.Flags().BoolVar(&reset, "default", false, "forget the game's choice: its system's runs it again")
	cmd.Flags().StringVar(&core, "core", "", "the core a frontend (retroarch) loads; default: the system's")
	return cmd
}

// gameToChoose recognises the game at path: a file, a folder, or a disc set by its .m3u, there or not.
func gameToChoose(env *Env, path string) (systems.File, error) {
	abs, err := paths.Resolve(path)
	if err != nil {
		return systems.File{}, err
	}
	game, err := systems.Resolve(env.systems(), abs)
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
	if b, ok := chosen.Builds.Find(c.Emulator); ok && !b.Reads(game.Format) {
		return check.FormatUnsupported(game, env.Arch, &b)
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
	// UnsupportedBy is the build passed over as it does not run this game (choices.Pick.PassedOver).
	UnsupportedBy string         `json:"unsupported_by,omitempty"`
	Core          string         `json:"core,omitempty"`        // the core a frontend loads
	CoreChoice    choices.Source `json:"core_choice,omitempty"` // game, system or default
	// Emulators are the builds that can run the game on this device: those games use takes for it.
	Emulators []string `json:"emulators"`
	Extras    []string `json:"extras"` // its updates and DLC, in its folder and in its emulators' updates.dir
	// ExtrasSize is the bytes of Extras; absent with none.
	ExtrasSize int64          `json:"extras_size,omitempty"`
	Problems   []*errs.Error  `json:"problems"`
	Settings   []config.Value `json:"settings"` // effective, each saying whether it is the game's own or the emulator's
	// Generated is what emulators made from the game and keep outside it, which games remove deletes with it; none
	// when there is nothing.
	Generated *generatedOutput `json:"generated,omitempty"`
}

func (o gameShowOutput) String() string {
	var b strings.Builder
	fields := make([][2]string, 0, 6+len(o.Extras)+len(o.Discs))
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
	for _, d := range o.Discs {
		fields = append(fields, [2]string{"disc " + strconv.Itoa(d.Disc), d.Path})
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

func newGamesShowCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "show <path>",
		Short: "Show a game: its system, identity, updates and DLC, emulator, settings and what stops it from running",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			game, err := gameToChoose(env, args[0])
			if err != nil {
				return err
			}
			g := games.Of(game, env.systems())
			builds, err := env.builds(cmd.Context())
			if err != nil {
				return err
			}
			chosen, err := env.choices(builds)
			if err != nil {
				return err
			}
			out, err := annotate(cmd.Context(), g, env.checker(), chosen)
			if err != nil {
				return err
			}
			out.Extras = []string{}
			found, err := extras(env, g, builds)
			if err != nil {
				return err
			}
			for _, x := range found {
				out.Extras = append(out.Extras, x.Path)
				out.ExtrasSize += x.Size
			}
			if b, ok := builds.Find(out.Emulator); ok {
				if out.Settings, err = settings.All(env.homeOf(b), gameTarget(b.Emulator, out.Core, out.File)); err != nil {
					return err
				}
			}
			within, cancel := context.WithTimeout(cmd.Context(), generatedSizeWithin)
			defer cancel()
			out.Generated = generated(within, generatedPaths(generators(env, builds, game)))
			return env.Print(out)
		},
	}
}

// extras returns the updates and DLC of g: those in its folder, then those in the updates folders
// (config.UpdatesDir) of the emulators of its system, subfolders included as they read them. Whether the emulator
// that runs g loads them does not matter: they are listed for the room they take, and deleted with g when asked. A
// game whose system has none as files is read alone, without opening the rest of its folder.
func extras(env *Env, g games.Game, builds emulators.Builds) ([]games.Game, error) {
	if !systems.HasExtras(g.System) || g.Identity == "" {
		return nil, nil
	}
	dirs, err := updatesDirs(env, g.System, builds)
	if err != nil {
		return nil, err
	}
	found := extrasIn(env, g, filepath.Dir(g.Path), false)
	for _, dir := range dirs {
		for _, x := range extrasIn(env, g, dir, true) {
			if !slices.ContainsFunc(found, func(f games.Game) bool { return f.Path == x.Path }) {
				found = append(found, x)
			}
		}
	}
	return found, nil
}

// extraFiles returns the updates and DLC of game as files, each with the version its name tells when its content does
// not.
func extraFiles(env *Env, game systems.File, builds emulators.Builds) ([]systems.File, error) {
	found, err := extras(env, games.Game{Path: game.Path, System: game.System, Identity: game.Identity}, builds)
	files := make([]systems.File, len(found))
	for i, x := range found {
		files[i] = x.File
		files[i].Version = x.Version
	}
	return files, err
}

// updatesDirAdapters returns the adapters of system's emulators that have an updates folder, each once.
func updatesDirAdapters(builds emulators.Builds, system systems.ID) []string {
	var ids []string
	for _, b := range builds.All() {
		if b.Runs(system) && b.HasUpdatesDir() && !slices.Contains(ids, b.Emulator.ID()) {
			ids = append(ids, b.Emulator.ID())
		}
	}
	return ids
}

// updatesDirs returns the updates folders set in the emulators of system, each once: most builds share a config.
func updatesDirs(env *Env, system systems.ID, builds emulators.Builds) ([]string, error) {
	var dirs []string
	for _, b := range builds.All() {
		if !b.Runs(system) || !b.HasUpdatesDir() {
			continue
		}
		v, err := settings.Get(env.homeOf(b), config.EmulatorTarget(b.Emulator.ID()), config.UpdatesDir)
		if err != nil {
			return nil, err
		}
		if v.Value != "" && !slices.Contains(dirs, v.Value) {
			dirs = append(dirs, v.Value)
		}
	}
	return dirs, nil
}

// extrasOptions are the options to look for g's updates and DLC with: among its system's files alone, as an updates
// folder may hold other systems' games, slow to open one by one.
func extrasOptions(env *Env, g games.Game, recursive bool) games.Options {
	own := slices.DeleteFunc(env.systems(), func(s systems.System) bool { return s.ID() != g.System })
	return games.Options{Systems: own, Kinds: []systems.Kind{systems.KindUpdate, systems.KindDLC},
		Recursive: recursive}
}

// extrasIn returns the updates and DLC of g in dir; none when dir cannot be read. One that is a link to elsewhere is
// left out: it takes no room in dir, and deleting it would delete a file the user keeps in another place.
func extrasIn(env *Env, g games.Game, dir string, recursive bool) []games.Game {
	dir, err := paths.Resolve(dir)
	if err != nil {
		return nil
	}
	inside := func(path string) bool {
		rel, err := filepath.Rel(dir, path)
		return err == nil && filepath.IsLocal(rel)
	}
	opts := extrasOptions(env, g, recursive)
	roots := []string{dir}
	if g.System == systems.PSPID { // DLC is told by its folder's marker: no image next to the game needs opening
		var dlc []string
		for l := range games.Candidates(roots, opts) {
			if l.Skipped == nil {
				dlc = append(dlc, l.Found.Path)
			}
		}
		roots = dlc
	}
	var found []games.Game
	for l := range games.List(roots, opts) {
		if l.Skipped == nil && l.Found.Base == g.Identity && inside(l.Found.Path) {
			found = append(found, l.Found)
		}
	}
	return found
}
