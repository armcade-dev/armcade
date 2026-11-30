// Package games lists the games in a folder. It stores nothing: every call reads the folder again.
package games

import (
	"cmp"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/titles"
)

// Game is a playable game file, with the updates and DLC found for it.
type Game struct {
	Path     string     `json:"path"`
	System   systems.ID `json:"system"`
	Title    string     `json:"title"`
	Identity string     `json:"identity,omitempty"`
	Extras   []string   `json:"extras"`
	// Emulator, its version and choice, and Problems are filled by the caller (packages choices and check):
	// listing only reads the folder.
	Emulator        string        `json:"emulator,omitempty"`
	EmulatorVersion string        `json:"emulator_version,omitempty"` // chosen for the game; "" runs the current one
	EmulatorChoice  string        `json:"emulator_choice,omitempty"`  // game, system or default
	Problems        []*errs.Error `json:"problems"`
}

// Skipped is a file that is not listed as a game, and why.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Skip reasons.
const (
	ReasonUnknown    = "unknown"      // not a file of any supported system
	ReasonNoBaseGame = "no_base_game" // update or DLC whose game is not in the folder
	ReasonUnreadable = "unreadable"
)

// Listing is the result of List.
type Listing struct {
	Games   []Game    `json:"games"`
	Skipped []Skipped `json:"skipped,omitempty"`
}

// Options narrow a listing.
type Options struct {
	Recursive bool
	Systems   []systems.System // the systems to recognise
}

// List recognises the games in dir.
func List(dir string, opts Options) (Listing, error) {
	paths, err := files(dir, opts.Recursive)
	if err != nil {
		return Listing{}, err
	}

	listing := Listing{Games: []Game{}} // [] rather than null in JSON
	var extras []systems.File
	for _, path := range paths {
		f, err := systems.Recognise(opts.Systems, path)
		switch {
		case err != nil:
			listing.Skipped = append(listing.Skipped, Skipped{path, reason(err)})
		case f.Kind == systems.KindGame:
			listing.Games = append(listing.Games, Game{
				Path: f.Path, System: f.System, Title: titles.Clean(f.Path), Identity: f.Identity,
				Extras: []string{}, Problems: []*errs.Error{},
			})
		default:
			extras = append(extras, f)
		}
	}
	listing.Skipped = append(listing.Skipped, attach(listing.Games, extras)...)

	slices.SortFunc(listing.Games, func(a, b Game) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), cmp.Compare(a.Path, b.Path))
	})
	return listing, nil
}

// attach adds each update or DLC to every game with its base identity, and returns the ones without a game.
func attach(games []Game, extras []systems.File) []Skipped {
	var orphans []Skipped
	for _, x := range extras {
		found := false
		for i := range games {
			if games[i].Identity == x.Base {
				games[i].Extras = append(games[i].Extras, x.Path)
				found = true
			}
		}
		if !found {
			orphans = append(orphans, Skipped{x.Path, ReasonNoBaseGame})
		}
	}
	return orphans
}

func reason(err error) string {
	if errs.CodeOf(err) == errs.GameUnknown {
		return ReasonUnknown
	}
	return ReasonUnreadable
}

// files returns the regular, non-hidden files in dir, in lexical order. dir may be a symlink (mount points often
// are) and is followed; returned paths keep dir as given. Symlinked files are listed when they point at a regular
// file; symlinked folders are not followed, so link loops cannot happen.
func files(dir string, recursive bool) ([]string, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, errs.NotFoundOf("dir", root)
	}
	if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
		return nil, errs.NotFoundOf("dir", root)
	}

	var paths []string
	err = filepath.WalkDir(resolved, func(path string, d fs.DirEntry, err error) error {
		if path == resolved {
			return err
		}
		hidden := strings.HasPrefix(d.Name(), ".")
		if d.IsDir() {
			if err != nil || hidden || !recursive {
				return fs.SkipDir // an unreadable subfolder must not stop the listing
			}
			return nil
		}
		if err != nil || hidden || !isRegularFile(path, d) {
			return nil
		}
		rel, err := filepath.Rel(resolved, path)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.Join(root, rel))
		return nil
	})
	return paths, err
}

func isRegularFile(path string, d fs.DirEntry) bool {
	if d.Type()&fs.ModeSymlink == 0 {
		return d.Type().IsRegular()
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
