package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/retroachievements"
	"github.com/spf13/cobra"
)

func newRetroAchievementsCmd(env *Env) *cobra.Command {
	cmd := newGroupCmd("retroachievements", "Sign every emulator that supports RetroAchievements in to one account",
		logged(newRALoginCmd(env)), newRAStatusCmd(env), logged(newRALogoutCmd(env)))
	cmd.Aliases = []string{"ra"}
	return cmd
}

// raClient returns a client of RetroAchievements that names armcade in its User-Agent.
func (e *Env) raClient() retroachievements.Client {
	return retroachievements.Client{URL: e.RAURL, HTTP: e.HTTP,
		UserAgent: "Armcade/" + version + " (+https://armcade.dev)"}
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
