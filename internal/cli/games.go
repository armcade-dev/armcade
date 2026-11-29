package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/choices"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

func newGamesCmd(env *Env) *cobra.Command {
	return newGroupCmd("games", "Recognise games and inspect them", newGamesListCmd(env))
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
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, g := range o.Games {
		extras := ""
		if n := len(g.Extras); n > 0 {
			extras = fmt.Sprintf("+%d extras", n)
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", g.Title, g.System, extras, problemsText(g.Problems), g.Path)
	}
	for _, s := range o.Skipped {
		_, _ = fmt.Fprintf(w, "-\tskipped: %s\t\t%s\n", s.Reason, s.Path)
	}
	_ = w.Flush()
	if b.Len() == 0 {
		return "no games found"
	}
	return strings.TrimSuffix(b.String(), "\n")
}
