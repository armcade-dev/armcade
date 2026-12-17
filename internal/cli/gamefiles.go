package cli

import (
	"errors"
	"io/fs"
	"os"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/spf13/cobra"
)

// copiedOutput is where games copy or games move put a game.
type copiedOutput struct {
	games.Copied
	verb string // "copied", "moved"
}

func (o copiedOutput) String() string { return o.verb + " to " + o.Path }

// gameRemoveOutput is the game games remove deleted; its kind is unknown when it was already gone.
type gameRemoveOutput struct {
	Path string       `json:"path"`
	Kind systems.Kind `json:"kind,omitempty"`
	Base string       `json:"base,omitempty"`
}

func (o gameRemoveOutput) String() string { return "removed " + o.Path }

func newGamesCopyCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "copy <path> <destdir>",
		Short: "Copy a game's files (its tracks, its .sbi) into a folder, created when missing",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return transferGame(cmd, env, args[0], args[1], false)
		},
	}
}

func newGamesMoveCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "move <path> <destdir>",
		Short: "Move a game's files into a folder, created when missing; the emulator chosen for it follows it",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return transferGame(cmd, env, args[0], args[1], true)
		},
	}
}

// transferGame copies or moves the game at path into destdir, reporting its progress as step "copy".
func transferGame(cmd *cobra.Command, env *Env, path, destdir string, move bool) error {
	game, err := gameToTransfer(env, path)
	if err != nil {
		return err
	}
	// The folder is created first so its real path is known: the copy's path is what games list will give.
	if err := os.MkdirAll(destdir, 0o755); err != nil {
		return err
	}
	if destdir, err = paths.Resolve(destdir); err != nil {
		return err
	}
	g := games.Of(game, env.systems())
	if err := games.CheckWhole(g, env.systems()); err != nil {
		return err
	}
	p := newProgress(env, "copy", g.Path, "copying "+g.Title, g.Size)
	t := games.Transfer{
		Free:     func(dir string) (uint64, error) { return env.FreeSpace(existing(dir)) },
		Rename:   os.Rename,
		Progress: p.at,
	}
	if !move {
		out, err := t.Copy(cmd.Context(), g, destdir)
		if err != nil {
			return err
		}
		return env.Print(copiedOutput{out, "copied"})
	}
	out, err := t.Move(cmd.Context(), g, destdir)
	if err != nil {
		return err
	}
	env.hashCache().Forget(g.Path)
	chosen, err := env.choices(emulators.Builds{})
	if err != nil {
		return err
	}
	if err := chosen.MoveGame(g.Path, out.Path); err != nil {
		return err
	}
	return env.Print(copiedOutput{out, "moved"})
}

func newGamesRemoveCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <path>",
		Short: "Delete a game's files and forget the emulator chosen for it; a game already gone is only forgotten",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			path, err := paths.Resolve(args[0])
			if err != nil {
				return err
			}
			chosen, err := env.choices(emulators.Builds{})
			if err != nil {
				return err
			}
			if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
				env.hashCache().Forget(path)
				return printForgotten(env, chosen.ForgetGame(path), gameRemoveOutput{Path: path})
			}
			game, err := gameToTransfer(env, path)
			if err != nil {
				return err
			}
			g := games.Of(game, env.systems())
			if err := games.CheckWhole(g, env.systems()); err != nil {
				return err
			}
			if err := games.Remove(g); err != nil {
				return err
			}
			env.hashCache().Forget(game.Path)
			return printForgotten(env, chosen.ForgetGame(game.Path), gameRemoveOutput{game.Path, game.Kind, game.Base})
		},
	}
}

func printForgotten(env *Env, err error, out gameRemoveOutput) error {
	if err != nil {
		return err
	}
	return env.Print(out)
}

// gameToTransfer recognises the file at path: a game, an update or DLC, all of which can be copied and removed.
func gameToTransfer(env *Env, path string) (systems.File, error) {
	abs, err := paths.Resolve(path)
	if err != nil {
		return systems.File{}, err
	}
	return systems.Recognise(env.systems(), abs)
}
