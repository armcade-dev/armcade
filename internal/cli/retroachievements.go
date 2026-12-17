package cli

import (
	"bufio"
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

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/retroachievements"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

func newRetroAchievementsCmd(env *Env) *cobra.Command {
	cmd := newGroupCmd("retroachievements", "Sign every emulator that supports RetroAchievements in to one account",
		logged(newRALoginCmd(env)), newRAStatusCmd(env), logged(newRALogoutCmd(env)), logged(newRAHashCmd(env)))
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
			return env.Print(raLogoutOutput{Emulators: ids})
		},
	}
}

// raHashItem is an item of ra hash: a game's hash and the console RetroAchievements knows it on, or why it has none.
type raHashItem struct {
	Path     string        `json:"path"`
	System   systems.ID    `json:"system"`
	Console  uint32        `json:"console,omitempty"`
	Hash     string        `json:"hash,omitempty"`
	Problems []*errs.Error `json:"problems,omitempty"` // ra_unsupported or ra_unhashable
}

func newRAHashCmd(env *Env) *cobra.Command {
	var recursive bool
	cmd := &cobra.Command{
		Use:   "hash <path>...",
		Short: "Compute the hash RetroAchievements knows each game in folders or files by, offline, and cache it",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts := games.Options{Recursive: recursive, Systems: env.systems(), Kinds: []systems.Kind{systems.KindGame},
				Done: cmd.Context().Done()}
			env := env
			if env.JSON { // the walk reports where it is from its own goroutine, between the items
				out := &syncWriter{w: env.Stdout}
				opts.Scanning = scanProgress(out, env.clock())
				listing := *env
				listing.Stdout = out
				env = &listing
			}
			return env.stream(cmd.Context(), []string{"HASH", "CONSOLE", "SYSTEM", "PATH"},
				raHashItems(games.List(args, opts), env.hashCache()), "no games found")
		},
	}
	cmd.Flags().BoolVar(&recursive, "recursive", true, "include subfolders")
	return cmd
}

// raHashItems hashes each game listed through cache; a path given that cannot be read comes all the same. A game
// RetroAchievements cannot identify (ra_unsupported) or that cannot be hashed (ra_unhashable: a disc rcheevos finds
// no executable on, a corrupt image) is an item with that problem, and the stream goes on.
func raHashItems(listed iter.Seq[games.Listed[games.Game]], cache retroachievements.HashCache) iter.Seq2[any, []string] {
	return func(yield func(any, []string) bool) {
		for l := range listed {
			if sk := l.Skipped; sk != nil {
				if !yield(sk, []string{"", "", string(sk.Reason), sk.Path}) {
					return
				}
				continue
			}
			g := l.Found
			item := raHashItem{Path: g.Path, System: g.System}
			h, err := cache.Hash(systems.File{Path: g.Path, System: g.System, Parts: g.Files[1:]})
			var unsupported *retroachievements.UnsupportedError
			status := h
			switch {
			case errors.As(err, &unsupported):
				item.Problems = []*errs.Error{errs.New(errs.CodeRAUnsupported,
					errs.Params{"system": unsupported.System, "format": unsupported.Format}, unsupported.Error())}
				status = "unsupported"
			case err != nil:
				item.Console, _ = retroachievements.ConsoleOf(g.System)
				item.Problems = []*errs.Error{errs.New(errs.CodeRAUnhashable, errs.Params{"path": g.Path}, err.Error())}
				status = "unhashable"
			default:
				item.Console, _ = retroachievements.ConsoleOf(g.System)
				item.Hash = h
			}
			console := ""
			if item.Console != 0 {
				console = strconv.FormatUint(uint64(item.Console), 10)
			}
			row := []string{status, console, string(item.System), item.Path}
			if !yield(item, row) {
				return
			}
		}
	}
}
