package cli

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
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
	// Generated are the files emulators had made from the game, deleted with it.
	Generated []string `json:"generated,omitempty"`
	// Extras are the game's updates and DLC deleted with it, when asked.
	Extras []string `json:"extras,omitempty"`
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
	if err := setFree(game, destdir); err != nil {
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
		if out, err = setCopied(game, out); err != nil {
			return err
		}
		return env.Print(copiedOutput{out, "copied"})
	}
	out, err := t.Move(cmd.Context(), g, destdir)
	if err != nil {
		return err
	}
	if out, err = setCopied(game, out); err != nil {
		return err
	}
	forgetHashes(env, g)
	chosen, err := env.choices(emulators.Builds{})
	if err != nil {
		return err
	}
	if err := chosen.MoveGame(g.Path, out.Path); err != nil {
		return err
	}
	if err := tidySets(env, game); err != nil { // last: the game is moved whatever becomes of a playlist
		return err
	}
	return env.Print(copiedOutput{out, "moved"})
}

func newGamesRemoveCmd(env *Env) *cobra.Command {
	var keepGenerated, withExtras bool
	cmd := &cobra.Command{
		Use:   "remove <path> [--extras] [--keep-generated]",
		Short: "Delete a game's files and forget the emulator chosen for it; a game already gone is only forgotten",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := paths.Resolve(args[0])
			if err != nil {
				return err
			}
			chosen, err := env.choices(emulators.Builds{})
			if err != nil {
				return err
			}
			game, err := gameToTransfer(env, path)
			// A set has a path without a file: only a path with neither is a game already gone.
			// The playlist armcade wrote for discs that are a set no more is all that is left of one: it goes.
			_, lerr := os.Lstat(path)
			if errs.CodeOf(err) == errs.CodeGameMissing && (errors.Is(lerr, fs.ErrNotExist) || systems.IsSet(path)) {
				if err := systems.DropSet(path); err != nil {
					return err
				}
				env.hashCache().Forget(path)
				return printForgotten(env, chosen.ForgetGame(path), gameRemoveOutput{Path: path})
			}
			if err != nil {
				return err
			}
			g := games.Of(game, env.systems())
			if err := games.CheckWhole(g, env.systems()); err != nil {
				return err
			}
			out := gameRemoveOutput{Path: game.Path, Kind: game.Kind, Base: game.Base}
			// What emulators made from the game goes first: stopped between the two, the game is still there, only
			// to be prepared again, and not gone with gigabytes of it left that nothing names any more.
			if !keepGenerated {
				builds, err := env.builds(cmd.Context())
				if err != nil {
					return err
				}
				if out.Generated, err = removeGenerated(env, generators(env, builds, game)); err != nil {
					return err
				}
			}
			if withExtras && game.Kind == systems.KindGame {
				if out.Extras, err = removeExtras(cmd.Context(), env, g); err != nil {
					return err
				}
			}
			if err := games.Remove(g); err != nil {
				return err
			}
			forgetHashes(env, g)
			if err := chosen.ForgetGame(game.Path); err != nil {
				return err
			}
			if err := tidySets(env, game); err != nil { // last: the game is gone whatever becomes of a playlist
				return err
			}
			return env.Print(out)
		},
	}
	cmd.Flags().BoolVar(&withExtras, "extras", false,
		"delete the game's updates and DLC too: the extras games show lists")
	cmd.Flags().BoolVar(&keepGenerated, "keep-generated", false,
		"keep the files emulators made from the game: another file of the same game uses them")
	return cmd
}

// removeExtras deletes the updates and DLC of g, the ones games show lists as its extras, and returns their paths.
// They go before the game: stopped half way, the game is still there to ask again.
func removeExtras(ctx context.Context, env *Env, g games.Game) ([]string, error) {
	builds, err := env.builds(ctx)
	if err != nil {
		return nil, err
	}
	chosen, err := env.choices(builds)
	if err != nil {
		return nil, err
	}
	pick, ok, err := chosen.Pick(g.File)
	if err != nil || !ok {
		return nil, err
	}
	var removed []string
	for _, found := range extras(env, g, pick.Build) {
		path := found.Path
		extra, err := systems.Resolve(env.systems(), path)
		if err != nil {
			return removed, err
		}
		x := games.Of(extra, env.systems())
		if err := games.CheckWhole(x, env.systems()); err != nil {
			return removed, err
		}
		if err := games.Remove(x); err != nil {
			return removed, err
		}
		forgetHashes(env, x)
		removed = append(removed, path)
	}
	return removed, nil
}

func printForgotten(env *Env, err error, out gameRemoveOutput) error {
	if err != nil {
		return err
	}
	return env.Print(out)
}

// gameToTransfer recognises the file at path: a game (a disc set too, by its .m3u), an update or DLC, all of which
// can be copied and removed.
func gameToTransfer(env *Env, path string) (systems.File, error) {
	abs, err := paths.Resolve(path)
	if err != nil {
		return systems.File{}, err
	}
	return systems.Resolve(env.systems(), abs)
}

// setFree refuses to copy or move a disc set whose .m3u is not written yet into a folder that has something of
// its name, whatever its extension or case: the set would not be one there, or would be another file.
func setFree(game systems.File, destdir string) error {
	if len(game.Discs) == 0 || there(game.Path) {
		return nil
	}
	key := strings.TrimSuffix(filepath.Base(game.Path), filepath.Ext(game.Path))
	entries, err := os.ReadDir(destdir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if name := e.Name(); strings.EqualFold(strings.TrimSuffix(name, filepath.Ext(name)), key) {
			dst := filepath.Join(destdir, name)
			return errs.New(errs.CodeAlreadyExists, errs.Params{"path": dst}, dst+" already exists")
		}
	}
	return nil
}

// setCopied writes the .m3u of a disc set where its discs were copied or moved, when it did not come with them
// (its file was not written yet), and returns out with it as the copy's path, first of its files: a set copied
// has its file from the start. The discs are named as they were copied, not looked for again.
func setCopied(game systems.File, out games.Copied) (games.Copied, error) {
	if len(game.Discs) == 0 || systems.IsSet(out.Path) {
		return out, nil
	}
	dir := filepath.Dir(out.Path)
	set := systems.File{Path: filepath.Join(dir, filepath.Base(game.Path)), Discs: make([]systems.File, len(game.Discs))}
	for i, d := range game.Discs {
		set.Discs[i].Path = filepath.Join(dir, filepath.Base(d.Path))
	}
	if err := systems.WriteSet(set); err != nil {
		return games.Copied{}, err
	}
	out.Path, out.Files = set.Path, append([]string{set.Path}, out.Files...)
	return out, nil
}

// tidySets brings the .m3u files armcade wrote in game's folder in line with the discs left there, after game, a
// disc that may have been one of a set's, was removed or moved away.
func tidySets(env *Env, game systems.File) error {
	if len(game.Discs) > 0 || game.Kind != systems.KindGame || !systems.TakesSets(game.System) {
		return nil
	}
	return systems.TidySets(env.systems(), filepath.Dir(game.Path))
}

// forgetHashes forgets the hashes cached for g and, a disc set's being its first disc's, for its files.
func forgetHashes(env *Env, g games.Game) {
	env.hashCache().Forget(g.Path)
	for _, d := range g.Discs {
		env.hashCache().Forget(d.Path)
	}
}

// there reports whether path is there, a dangling link too.
func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
