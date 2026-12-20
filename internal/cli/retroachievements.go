package cli

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/retroachievements"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

func newRetroAchievementsCmd(env *Env) *cobra.Command {
	cmd := newGroupCmd("retroachievements", "Sign every emulator that supports RetroAchievements in to one account",
		logged(newRALoginCmd(env)), newRAStatusCmd(env), logged(newRALogoutCmd(env)), logged(newRAHashCmd(env)),
		newRAListCmd(env), newRAShowCmd(env))
	cmd.Aliases = []string{"ra"}
	return cmd
}

// raClient returns a client of RetroAchievements that names armcade in its User-Agent.
func (e *Env) raClient() retroachievements.Client {
	return retroachievements.Client{URL: e.RAURL, HTTP: e.HTTP,
		UserAgent: "Armcade/" + version + " (+https://armcade.dev)"}
}

// hashCache returns where games' RetroAchievements hashes are cached.
func (e *Env) hashCache() retroachievements.HashCache {
	return retroachievements.HashCache{Dir: filepath.Join(e.Dirs.Cache(), "retroachievements", "hashes")}
}

// achievementsUsers returns the adapters that sign in to RetroAchievements, by ID.
func achievementsUsers() map[string]emulators.AchievementsUser {
	users := map[string]emulators.AchievementsUser{}
	for _, e := range emulators.All() {
		if u, ok := e.(emulators.AchievementsUser); ok {
			users[e.ID()] = u
		}
	}
	return users
}

// signIn writes a into every emulator that supports RetroAchievements (a zero a signs them out), installed or not,
// in armcade's config: one installed later finds it there; and into the config of every build found that keeps its
// own (a Flatpak), as the account is the user's. It returns the emulators' IDs.
func (e *Env) signIn(ctx context.Context, a emulators.Achievements) ([]string, error) {
	builds, err := e.builds(ctx)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	users := achievementsUsers()
	for _, id := range slices.Sorted(maps.Keys(users)) {
		if err := users[id].SetAchievements(e.home(), a); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	for _, b := range builds.All() {
		u, ok := users[b.Emulator.ID()]
		if home := e.homeOf(b); ok && home != e.home() {
			if err := u.SetAchievements(home, a); err != nil {
				return nil, err
			}
		}
	}
	return ids, nil
}

// prepare writes, before a run, what the build's emulator needs to run the game unattended (emulators.Preparer),
// and the RetroAchievements account armcade holds when the emulator lost it (one signs out after a refused login).
func (e *Env) prepare(b emulators.Build) error {
	home := e.homeOf(b)
	if p, ok := b.Emulator.(emulators.Preparer); ok {
		if err := p.Prepare(home); err != nil {
			return err
		}
	}
	u, ok := b.Emulator.(emulators.AchievementsUser)
	if !ok {
		return nil
	}
	a, found, err := retroachievements.Load(e.Dirs.Secrets())
	if err != nil || !found {
		return err
	}
	held, err := u.ReadAchievements(home)
	if err != nil || held.Account == (emulators.Achievements{User: a.User, Token: a.Token}) {
		return err
	}
	return u.SetAchievements(home, emulators.Achievements{User: a.User, Token: a.Token})
}

type raLoginOutput struct {
	retroachievements.Profile
	Emulators []string `json:"emulators"` // the emulators signed in
}

func (o raLoginOutput) String() string {
	return fmt.Sprintf("signed in as %s (%d points): %s", o.User, o.Score, strings.Join(o.Emulators, ", "))
}

func newRALoginCmd(env *Env) *cobra.Command {
	var user string
	cmd := &cobra.Command{
		Use:   "login --username <user>",
		Short: "Sign in with the password read from stdin and sign every supporting emulator in; the password is not kept",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			password, err := readSecret(env)
			if err != nil {
				return err
			}
			a, p, err := env.raClient().Login(cmd.Context(), user, password)
			if err != nil {
				return err
			}
			if err := retroachievements.Save(env.Dirs.Secrets(), a); err != nil {
				return err
			}
			ids, err := env.signIn(cmd.Context(), emulators.Achievements{User: a.User, Token: a.Token})
			if err != nil {
				return err
			}
			return env.Print(raLoginOutput{Profile: p, Emulators: ids})
		},
	}
	cmd.Flags().StringVar(&user, "username", "", "RetroAchievements user name")
	_ = cmd.MarkFlagRequired("username")
	return cmd
}

// readSecret reads one line from stdin: a password, typed or piped, never an argument.
func readSecret(env *Env) (string, error) {
	line, err := bufio.NewReader(env.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	secret := strings.TrimRight(line, "\r\n")
	if secret == "" {
		return "", errs.UsageOf("no password on stdin")
	}
	return secret, nil
}

type raEmulatorStatus struct {
	Emulator     string `json:"emulator"`
	SignedIn     bool   `json:"signed_in"` // with armcade's account
	Achievements bool   `json:"achievements"`
	Hardcore     bool   `json:"hardcore"`
}

type raStatusOutput struct {
	SignedIn      bool               `json:"signed_in"`
	User          string             `json:"user,omitempty"`
	Score         *int               `json:"score,omitempty"` // omitted when RetroAchievements cannot be reached
	SoftcoreScore *int               `json:"softcore_score,omitempty"`
	Emulators     []raEmulatorStatus `json:"emulators"`
}

func (o raStatusOutput) String() string {
	head := "not signed in"
	if o.SignedIn {
		head = "signed in as " + o.User
		if o.Score != nil {
			head += fmt.Sprintf(" (%d points, %d softcore)", *o.Score, *o.SoftcoreScore)
		}
	}
	rows := make([][]string, 0, len(o.Emulators))
	yes := func(b bool) string { return map[bool]string{true: "yes", false: "no"}[b] }
	for _, e := range o.Emulators {
		rows = append(rows, []string{e.Emulator, yes(e.SignedIn), yes(e.Achievements), yes(e.Hardcore)})
	}
	return head + "\n\n" + table([]string{"emulator", "signed in", "achievements", "hardcore"}, rows)
}

func newRAStatusCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the account, its points, and which emulators are signed in to it, with achievements and hardcore",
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
			a, found, err := retroachievements.Load(env.Dirs.Secrets())
			if err != nil {
				return err
			}
			out := raStatusOutput{SignedIn: found, User: a.User, Emulators: []raEmulatorStatus{}}
			if found {
				p, err := env.raClient().Check(cmd.Context(), a)
				switch {
				case err == nil:
					out.Score, out.SoftcoreScore = &p.Score, &p.SoftcoreScore
				case errs.CodeOf(err) != errs.CodeDownloadFailed: // offline, the rest still holds
					return err
				}
			}
			users := achievementsUsers()
			for _, id := range slices.Sorted(maps.Keys(users)) {
				home := env.home() // the active build's, or armcade's for an emulator none of whose builds is installed
				if b, ok := builds.Active(id, chosen.Installed); ok {
					home = env.homeOf(b)
				}
				held, err := users[id].ReadAchievements(home)
				if err != nil {
					return err
				}
				out.Emulators = append(out.Emulators, raEmulatorStatus{Emulator: id,
					SignedIn:     found && strings.EqualFold(held.Account.User, a.User) && held.Account.Token == a.Token,
					Achievements: held.Enabled, Hardcore: held.Hardcore})
			}
			return env.Print(out)
		},
	}
}

type raLogoutOutput struct {
	Emulators []string `json:"emulators"` // the emulators signed out
}

func (o raLogoutOutput) String() string { return "signed out: " + strings.Join(o.Emulators, ", ") }

func newRALogoutCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Sign every supporting emulator out and forget the account",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ids, err := env.signIn(cmd.Context(), emulators.Achievements{})
			if err != nil {
				return err
			}
			if err := retroachievements.Remove(env.Dirs.Secrets()); err != nil {
				return err
			}
			// The account's caches: one left behind is only a miss to the next user, never shown, so failing to
			// remove it is logged and the logout goes on.
			forget := retroachievements.Session{Index: retroachievements.Index{Dir: env.Dirs.Cache()}}
			if err := forget.Forget(); err != nil {
				env.logLine("logout: account caches left: %v", err)
			}
			return env.Print(raLogoutOutput{Emulators: ids})
		},
	}
}

// raItem is what ra hash, list and show say of a game, each more: its hash and the console RetroAchievements knows
// it on (hash); the game RetroAchievements has for that hash and the account's progress on it (list); its
// achievements and story (show). What cannot be told is a problem, never an error.
type raItem struct {
	Path         string                          `json:"path"`
	System       systems.ID                      `json:"system"`
	Console      uint32                          `json:"console,omitempty"`
	Hash         string                          `json:"hash,omitempty"`
	Game         *raGameSummary                  `json:"game,omitempty"`     // nil when not known
	Progress     *raProgress                     `json:"progress,omitempty"` // signed in, fetched or cached
	Story        *retroachievements.Story        `json:"story,omitempty"`    // show, of a typed set
	Achievements []retroachievements.Achievement `json:"achievements,omitempty"`
	// ra_unsupported, ra_unhashable, ra_dump_unknown, or download_failed or auth_failed; empty, not absent
	Problems []*errs.Error `json:"problems"`
}

// raGameSummary is a game RetroAchievements has, without the hashes it was found by.
type raGameSummary struct {
	ID           int    `json:"id"`
	Title        string `json:"title"`
	Icon         string `json:"icon"`
	Achievements int    `json:"achievements"`
	Points       int    `json:"points"`
}

// raProgress is how many of a game's achievements the account has unlocked, softcore or hardcore, and hardcore;
// show adds how many missable ones are still locked.
type raProgress struct {
	Unlocked               int  `json:"unlocked"`
	UnlockedHardcore       int  `json:"unlocked_hardcore"`
	MissableLocked         *int `json:"missable_locked,omitempty"`
	MissableLockedHardcore *int `json:"missable_locked_hardcore,omitempty"`
}

// problem adds err to the item's problems, once per code: one failure stops the requests after it.
func (it *raItem) problem(err *errs.Error) {
	if !slices.ContainsFunc(it.Problems, func(p *errs.Error) bool { return p.Code == err.Code }) {
		it.Problems = append(it.Problems, err)
	}
}

// raProblem tells a failure that is the item's problem (RetroAchievements unreachable, the token refused) from
// one that fails the command.
func raProblem(err error) (*errs.Error, bool) {
	coded, ok := errors.AsType[*errs.Error](err)
	return coded, ok && (coded.Code == errs.CodeDownloadFailed || coded.Code == errs.CodeAuthFailed)
}

// raHashed is the item of the game at path, of system, whose other files are parts: hashed through cache, or with
// ra_unsupported or ra_unhashable.
func raHashed(cache retroachievements.HashCache, path string, system systems.ID, parts []string) raItem {
	item := raItem{Path: path, System: system, Problems: []*errs.Error{}}
	h, err := cache.Hash(systems.File{Path: path, System: system, Parts: parts})
	var unsupported *retroachievements.UnsupportedError
	switch {
	case errors.As(err, &unsupported):
		item.Problems = []*errs.Error{errs.New(errs.CodeRAUnsupported,
			errs.Params{"system": unsupported.System, "format": unsupported.Format}, unsupported.Error())}
	case err != nil:
		item.Console, _ = retroachievements.ConsoleOfFile(system, path)
		item.Problems = []*errs.Error{errs.New(errs.CodeRAUnhashable, errs.Params{"path": path}, err.Error())}
	default:
		item.Console, _ = retroachievements.ConsoleOfFile(system, path) // a hashed game has one
		item.Hash = h
	}
	return item
}

// lookUp adds to a hashed item its game, from the console's listing, or ra_dump_unknown. Failures are problems; an
// error is returned only for what is not RetroAchievements' (a cancel).
func (it *raItem) lookUp(ctx context.Context, s *retroachievements.Session) error {
	g, err := s.Game(ctx, it.Console, it.Hash)
	if err != nil {
		coded, ok := raProblem(err)
		if !ok {
			return err
		}
		it.problem(coded)
	}
	switch {
	case g != nil:
		it.Game = &raGameSummary{ID: g.ID, Title: g.Title, Icon: g.Icon, Achievements: g.Achievements, Points: g.Points}
	case err == nil:
		it.problem(errs.New(errs.CodeRADumpUnknown, errs.Params{"hash": it.Hash},
			"RetroAchievements knows no game with hash "+it.Hash))
	}
	return nil
}

// addProgress adds to an item with a game the account's progress on it, from the console's progress (signed in).
func (it *raItem) addProgress(ctx context.Context, s *retroachievements.Session) error {
	p, err := s.Progress(ctx, it.Console, it.Game.ID)
	if err != nil {
		coded, ok := raProblem(err)
		if !ok {
			return err
		}
		it.problem(coded)
	}
	if p != nil {
		it.Progress = &raProgress{Unlocked: p.Unlocked, UnlockedHardcore: p.UnlockedHardcore}
	}
	return nil
}

// addAchievements adds to an item with a game its achievements with the account's unlocks, the progress counted
// over them, and the story (signed in). When they cannot be had, the last-known progress stands in.
func (it *raItem) addAchievements(ctx context.Context, s *retroachievements.Session) error {
	list, err := s.Achievements(ctx, it.Console, it.Game.ID)
	if err != nil {
		coded, ok := raProblem(err)
		if !ok {
			return err
		}
		it.problem(coded)
	}
	if list == nil {
		if err == nil { // signed out
			return nil
		}
		return it.addProgress(ctx, s) // the session makes no more token requests: only a cached copy
	}
	p := raProgress{}
	for _, a := range list {
		if a.Unlocked {
			p.Unlocked++
		}
		if a.UnlockedHardcore {
			p.UnlockedHardcore++
		}
	}
	missable, missableHardcore := retroachievements.MissableLocked(list)
	p.MissableLocked, p.MissableLockedHardcore = &missable, &missableHardcore
	it.Progress, it.Achievements, it.Story = &p, list, retroachievements.StoryOf(list)
	return nil
}

// raShowOutput is ra show's item, which prints as the game, its progress and story, and its achievements.
type raShowOutput struct{ raItem }

func (o raShowOutput) String() string {
	var lines []string
	switch {
	case o.Game != nil && o.Progress != nil:
		lines = append(lines, fmt.Sprintf("%s: %d/%d (%d hardcore)", o.Game.Title, o.Progress.Unlocked,
			cmp.Or(len(o.Achievements), o.Game.Achievements), o.Progress.UnlockedHardcore))
	case o.Game != nil:
		lines = append(lines, fmt.Sprintf("%s: %d achievements, %d points", o.Game.Title, o.Game.Achievements,
			o.Game.Points))
	}
	if line := o.storyLine(); line != "" {
		lines = append(lines, line)
	}
	for _, p := range o.Problems {
		lines = append(lines, p.Message)
	}
	head := strings.Join(lines, "\n")
	if len(o.Achievements) == 0 {
		return head
	}
	rows := make([][]string, 0, len(o.Achievements))
	mark := func(b bool, s string) string { return map[bool]string{true: s, false: ""}[b] }
	for _, a := range o.Achievements {
		rows = append(rows, []string{mark(a.Unlocked, "✓"), mark(a.UnlockedHardcore, "H"),
			strconv.Itoa(a.Points), a.Type, a.Title, a.Description})
	}
	return head + "\n\n" + table([]string{"", "", "points", "type", "title", "description"}, rows)
}

// storyLine is "story 1/2, next: <title>; 2 missable left", each part when there is one.
func (o raShowOutput) storyLine() string {
	var parts []string
	if st := o.Story; st != nil {
		story := fmt.Sprintf("story %d/%d", st.Unlocked, st.Total)
		if st.Beaten {
			story += ", beaten"
		} else if i := slices.IndexFunc(o.Achievements, func(a retroachievements.Achievement) bool {
			return a.ID == st.Next
		}); i >= 0 {
			story += ", next: " + o.Achievements[i].Title
		}
		parts = append(parts, story)
	}
	if p := o.Progress; p != nil && p.MissableLocked != nil && *p.MissableLocked > 0 {
		parts = append(parts, fmt.Sprintf("%d missable left", *p.MissableLocked))
	}
	return strings.Join(parts, "; ")
}

// raTimeout bounds each request of ra list and ra show, which the plugin runs for its library and on every game
// page: a server that does not answer gives the cached data, with download_failed, instead of holding the page.
var raTimeout = 10 * time.Second

// raSession returns this invocation's session of RetroAchievements, with the account armcade holds, if any.
func (e *Env) raSession() (*retroachievements.Session, error) {
	a, signedIn, err := retroachievements.Load(e.Dirs.Secrets())
	if err != nil {
		return nil, err
	}
	client := e.raClient()
	client.Timeout = raTimeout
	return &retroachievements.Session{Index: retroachievements.Index{Dir: e.Dirs.Cache(), Client: client, Now: e.clock()},
		Account: a, SignedIn: signedIn}, nil
}

func newRAShowCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "show <path>",
		Short: "Show a game's RetroAchievements game, by its dump's hash, and, signed in, its achievements and story",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			game, err := gameToChoose(env, args[0])
			if err != nil {
				return err
			}
			s, err := env.raSession()
			if err != nil {
				return err
			}
			out, err := raShow(cmd.Context(), env.hashCache(), s, game)
			if err != nil {
				return err
			}
			return env.Print(out)
		},
	}
}

// raShow looks game up on RetroAchievements and, signed in, reads its achievements with the account's unlocks. It
// only reads: no session of play is started.
func raShow(ctx context.Context, cache retroachievements.HashCache, s *retroachievements.Session,
	game systems.File) (raShowOutput, error) {
	item := raHashed(cache, game.Path, game.System, game.Parts)
	if len(game.Discs) > 0 { // a disc set is known by its first disc
		item = raHashed(cache, game.Discs[0].Path, game.System, game.Discs[0].Parts)
		item.Path = game.Path
	}
	if item.Hash == "" {
		return raShowOutput{item}, nil
	}
	if err := item.lookUp(ctx, s); err != nil || item.Game == nil {
		return raShowOutput{item}, err
	}
	return raShowOutput{item}, item.addAchievements(ctx, s)
}

func newRAHashCmd(env *Env) *cobra.Command {
	var recursive, groupDiscs bool
	cmd := &cobra.Command{
		Use:   "hash <path>...",
		Short: "Compute the hash RetroAchievements knows each game in folders or files by, offline, and cache it",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return raStream(cmd.Context(), env, args, recursive, groupDiscs, []string{"HASH", "CONSOLE", "SYSTEM", "PATH"},
				func(listed iter.Seq[games.Listed[games.Game]]) iter.Seq2[any, []string] {
					return raHashItems(listed, env.hashCache())
				})
		},
	}
	cmd.Flags().BoolVar(&recursive, "recursive", true, "include subfolders")
	cmd.Flags().BoolVar(&groupDiscs, "group-discs", false, groupDiscsHelp)
	return cmd
}

func newRAListCmd(env *Env) *cobra.Command {
	var recursive, groupDiscs bool
	cmd := &cobra.Command{
		Use:     "list <path>...",
		Aliases: []string{"ls"},
		Short:   "List each game in folders or files with its RetroAchievements game and, signed in, the account's progress",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := env.raSession() // one for the run: a failure on one console stops the requests for the next
			if err != nil {
				return err
			}
			return raStream(cmd.Context(), env, args, recursive, groupDiscs, []string{"PROGRESS", "GAME", "SYSTEM", "PATH"},
				func(listed iter.Seq[games.Listed[games.Game]]) iter.Seq2[any, []string] {
					return raListItems(cmd.Context(), listed, env.hashCache(), s)
				})
		},
	}
	cmd.Flags().BoolVar(&recursive, "recursive", true, "include subfolders")
	cmd.Flags().BoolVar(&groupDiscs, "group-discs", false, groupDiscsHelp)
	return cmd
}

// raStream lists the games in paths as games list does, with scan progress in JSON, and streams the items that
// items makes of them under header.
func raStream(ctx context.Context, env *Env, paths []string, recursive, groupDiscs bool, header []string,
	items func(iter.Seq[games.Listed[games.Game]]) iter.Seq2[any, []string]) error {
	opts := games.Options{Recursive: recursive, Systems: env.systems(), Kinds: []systems.Kind{systems.KindGame},
		GroupDiscs: groupDiscs, Done: ctx.Done()}
	if env.JSON { // the walk reports where it is from its own goroutine, between the items
		out := &syncWriter{w: env.Stdout}
		opts.Scanning = scanProgress(out, env.clock())
		listing := *env
		listing.Stdout = out
		env = &listing
	}
	return env.stream(ctx, header, items(games.List(paths, opts)), "no games found")
}

// raHashItems hashes each game listed through cache; a path given that cannot be read comes all the same. A game
// RetroAchievements cannot identify (ra_unsupported) or that cannot be hashed (ra_unhashable: a disc rcheevos finds
// no executable on, a corrupt image) is an item with that problem, and the stream goes on.
func raHashItems(listed iter.Seq[games.Listed[games.Game]], cache retroachievements.HashCache) iter.Seq2[any, []string] {
	return raItems(listed, cache, nil, func(item raItem) []string {
		return []string{raHashStatus(item), raConsole(item.Console), string(item.System), item.Path}
	})
}

// raListItems is raHashItems' items, each hashed one with its game looked up through s and the account's progress
// on it: a console's listing and progress are read at its first game.
func raListItems(ctx context.Context, listed iter.Seq[games.Listed[games.Game]], cache retroachievements.HashCache,
	s *retroachievements.Session) iter.Seq2[any, []string] {
	more := func(item *raItem) error {
		if item.Hash == "" { // its problem says why: nothing to look up
			return nil
		}
		if err := item.lookUp(ctx, s); err != nil || item.Game == nil {
			return err
		}
		return item.addProgress(ctx, s)
	}
	return raItems(listed, cache, more, func(item raItem) []string {
		game := ""
		if item.Game != nil {
			game = item.Game.Title
		}
		return []string{raListProgress(item), game, string(item.System), item.Path}
	})
}

// raItems makes an item of each game listed, hashed through cache, then given more (when not nil), with row as its
// text; an error more returns (a cancel) ends the stream.
func raItems(listed iter.Seq[games.Listed[games.Game]], cache retroachievements.HashCache, more func(*raItem) error,
	row func(raItem) []string) iter.Seq2[any, []string] {
	return func(yield func(any, []string) bool) {
		for l := range listed {
			if sk := l.Skipped; sk != nil {
				if !yield(sk, []string{"", "", string(sk.Reason), sk.Path}) {
					return
				}
				continue
			}
			g := l.Found
			var parts []string // none when the game's files went between the walk and now: it fails to hash
			if len(g.Files) > 1 {
				parts = g.Files[1:]
			}
			item := raHashed(cache, g.Path, g.System, parts)
			if len(g.Discs) > 0 { // a disc set is known by its first disc
				item = raHashed(cache, g.Discs[0].Path, g.System, g.Discs[0].Files[min(1, len(g.Discs[0].Files)):])
				item.Path = g.Path
			}
			if more != nil {
				if err := more(&item); err != nil {
					yield(err, nil)
					return
				}
			}
			if !yield(item, row(item)) {
				return
			}
		}
	}
}

// raListProgress is an item's progress, 20/89, or -/89 without one; or why it has no game: unsupported,
// unhashable, unknown (RetroAchievements has none for its hash) or offline.
func raListProgress(item raItem) string {
	switch {
	case item.Game != nil && item.Progress != nil:
		return fmt.Sprintf("%d/%d", item.Progress.Unlocked, item.Game.Achievements)
	case item.Game != nil:
		return fmt.Sprintf("-/%d", item.Game.Achievements)
	case item.Hash == "":
		return raHashStatus(item)
	case slices.ContainsFunc(item.Problems, func(p *errs.Error) bool { return p.Code == errs.CodeRADumpUnknown }):
		return "unknown"
	}
	return "offline"
}

// raHashStatus is the hash of an item, or why it has none: unsupported or unhashable.
func raHashStatus(item raItem) string {
	switch {
	case item.Hash != "":
		return item.Hash
	case len(item.Problems) > 0 && item.Problems[0].Code == errs.CodeRAUnsupported:
		return "unsupported"
	}
	return "unhashable"
}

func raConsole(console uint32) string {
	if console == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(console), 10)
}
