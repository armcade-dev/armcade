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
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/titles"
)

// Game is a playable game file, with the updates and DLC found for it.
type Game struct {
	Path     string       `json:"path"`
	System   systems.ID   `json:"system"`
	Systems  []systems.ID `json:"systems"` // the systems its name allows, as Candidate's
	Title    string       `json:"title"`
	Identity string       `json:"identity,omitempty"`
	Extras   []string     `json:"extras"`
	Files    []string     `json:"files"` // every existing file of the game, Path first: a .cue's tracks, its .sbi
	Size     int64        `json:"size"`  // bytes of Files
	// Emulator, its choice and Problems are filled by the caller (packages choices and check): listing only reads
	// the folder.
	Emulator       string        `json:"emulator,omitempty"`
	EmulatorChoice string        `json:"emulator_choice,omitempty"` // game, system or default
	Problems       []*errs.Error `json:"problems"`
}

// Candidate is a file whose name some system allows: maybe a game, as nothing was read.
type Candidate struct {
	Path    string       `json:"path"`
	Title   string       `json:"title"`
	Systems []systems.ID `json:"systems"`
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
	// A folder is a game when a system recognises it, or nearly does (an unreadable one is listed as skipped):
	// either way its files are its own, not games.
	isGame := func(dir string) bool {
		_, err := systems.Recognise(opts.Systems, dir)
		return errs.CodeOf(err) != errs.GameUnknown
	}
	paths, err := files(dir, opts.Recursive, isGame)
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
			files, size := unit(f)
			listing.Games = append(listing.Games, Game{
				Path: f.Path, System: f.System, Systems: systems.Candidates(opts.Systems, f.Path),
				Title: titles.Clean(f.Path), Identity: f.Identity, Extras: []string{}, Files: files, Size: size,
				Problems: []*errs.Error{},
			})
		default:
			extras = append(extras, f)
		}
	}
	listing.Skipped = append(listing.Skipped, attach(listing.Games, extras)...)
	listing.Skipped = slices.DeleteFunc(listing.Skipped, func(sk Skipped) bool {
		return slices.ContainsFunc(listing.Games, func(g Game) bool { return slices.Contains(g.Files, sk.Path) })
	})

	slices.SortFunc(listing.Games, func(a, b Game) int { return byTitle(a.Title, a.Path, b.Title, b.Path) })
	return listing, nil
}

// Candidates lists the files in dir whose name a system among opts.Systems allows, without reading any.
func Candidates(dir string, opts Options) ([]Candidate, error) {
	paths, err := files(dir, opts.Recursive, func(string) bool { return false })
	if err != nil {
		return nil, err
	}
	found := []Candidate{} // [] rather than null in JSON
	for _, path := range paths {
		if ids := systems.Candidates(opts.Systems, path); len(ids) > 0 {
			found = append(found, Candidate{Path: path, Title: titles.Clean(path), Systems: ids})
		}
	}
	slices.SortFunc(found, func(a, b Candidate) int { return byTitle(a.Title, a.Path, b.Title, b.Path) })
	return found, nil
}

// byTitle orders games by title, without case, then by path.
func byTitle(titleA, pathA, titleB, pathB string) int {
	return cmp.Or(cmp.Compare(strings.ToLower(titleA), strings.ToLower(titleB)), cmp.Compare(pathA, pathB))
}

// unit returns the existing files of game f, its path first, and their bytes.
func unit(f systems.File) ([]string, int64) {
	files, size := []string{}, int64(0)
	for _, path := range append([]string{f.Path}, f.Parts...) {
		if info, err := os.Stat(path); err == nil && !slices.Contains(files, path) {
			files, size = append(files, path), size+info.Size()
		}
	}
	return files, size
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

// files returns the regular, non-hidden files in dir and its game folders (isGame, not walked into, even when not
// recursive), by their real paths (paths.Resolve), sorted and each once. dir may be a symlink (mount points often
// are). Symlinked files are listed when they point at a regular file; symlinked folders are not followed, so link
// loops cannot happen.
func files(dir string, recursive bool, isGame func(dir string) bool) ([]string, error) {
	root, err := paths.Resolve(dir)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return nil, errs.NotFoundOf("dir", root)
	}

	var found []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if path == root {
			return err
		}
		hidden := strings.HasPrefix(d.Name(), ".")
		if d.IsDir() {
			if err != nil || hidden {
				return fs.SkipDir // an unreadable subfolder must not stop the listing
			}
			if isGame(path) {
				found = append(found, path) // under the resolved root and not a link: already its real path
				return fs.SkipDir
			}
			if !recursive {
				return fs.SkipDir
			}
			return nil
		}
		if err != nil || hidden || !isRegularFile(path, d) {
			return nil
		}
		if path, err = paths.Resolve(path); err != nil {
			return err
		}
		found = append(found, path)
		return nil
	})
	slices.Sort(found)
	return slices.Compact(found), err
}

func isRegularFile(path string, d fs.DirEntry) bool {
	if d.Type()&fs.ModeSymlink == 0 {
		return d.Type().IsRegular()
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
