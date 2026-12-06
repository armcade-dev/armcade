// Package games lists the games in a folder. It stores nothing: every call reads the folder again.
package games

import (
	"cmp"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/titles"
)

// Game is a playable game file, with the updates and DLC found for it. What runs it is not here: that depends on
// the device, not on the file.
type Game struct {
	Path     string       `json:"path"`
	System   systems.ID   `json:"system"`
	Systems  []systems.ID `json:"systems"` // the systems its name allows, as Candidate's
	Title    string       `json:"title"`
	Kind     systems.Kind `json:"kind"`
	Identity string       `json:"identity,omitempty"`
	Base     string       `json:"base,omitempty"`    // an update's or DLC's game identity
	Version  *int         `json:"version,omitempty"` // an update's or DLC's: its metadata's, else a "[v65536]" in its name
	Extras   []string     `json:"extras"`
	Files    []string     `json:"files"` // every existing file of the game, Path first: a .cue's tracks, its .sbi
	Size     int64        `json:"size"`  // bytes of Files
}

// Candidate is a file whose name some system allows: maybe a game, as its content was not read (a zip: its
// directory alone). Its kind is what the name tells: a Switch title ID in brackets, else game.
type Candidate struct {
	Path    string       `json:"path"`
	Title   string       `json:"title"`
	Systems []systems.ID `json:"systems"`
	Kind    systems.Kind `json:"kind"`
	Base    string       `json:"base,omitempty"`
	Version *int         `json:"version,omitempty"`
}

// Skipped is a file that is not listed as a game, and why; a recognised one says its kind (an update without its
// game, with that game's identity).
type Skipped struct {
	Path   string       `json:"path"`
	Reason SkipReason   `json:"reason"`
	Kind   systems.Kind `json:"kind,omitempty"`
	Base   string       `json:"base,omitempty"`
}

// SkipReason is why a file is not listed as a game.
type SkipReason string

// The reasons a file is skipped for.
const (
	SkipReasonUnknown    SkipReason = "unknown"      // not a file of any supported system
	SkipReasonNoBaseGame SkipReason = "no_base_game" // update or DLC whose game is not in the folder
	SkipReasonUnreadable SkipReason = "unreadable"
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
	// Kinds are the kinds listed as items of their own; none means games alone. An update or DLC whose kind is not
	// asked for goes under its game's Extras.
	Kinds []systems.Kind
}

func (o Options) lists(kind systems.Kind) bool {
	if len(o.Kinds) == 0 {
		return kind == systems.KindGame
	}
	return slices.Contains(o.Kinds, kind)
}

// List recognises the games in dir.
func List(dir string, opts Options) (Listing, error) {
	paths, err := files(dir, opts.Recursive, opts.Systems)
	if err != nil {
		return Listing{}, err
	}

	// Games are kept even when not asked for: the extras not asked for are attached to them, and their files are
	// not skipped.
	var found []Game
	var extras []systems.File
	listing := Listing{}
	for _, path := range paths {
		f, err := systems.Recognise(opts.Systems, path)
		switch {
		case err != nil:
			listing.Skipped = append(listing.Skipped, Skipped{Path: path, Reason: reason(err)})
		case f.Kind == systems.KindGame || opts.lists(f.Kind):
			found = append(found, Of(f, opts.Systems))
		default:
			extras = append(extras, f)
		}
	}
	listing.Skipped = append(listing.Skipped, attach(found, extras)...)
	listing.Skipped = slices.DeleteFunc(listing.Skipped, func(sk Skipped) bool {
		return slices.ContainsFunc(found, func(g Game) bool { return slices.Contains(g.Files, sk.Path) })
	})
	listing.Games = slices.DeleteFunc(found, func(g Game) bool { return !opts.lists(g.Kind) })
	if listing.Games == nil {
		listing.Games = []Game{} // [] rather than null in JSON
	}

	slices.SortFunc(listing.Games, func(a, b Game) int { return byTitle(a.Title, a.Path, b.Title, b.Path) })
	return listing, nil
}

// Candidates lists the files in dir whose name a system among opts.Systems allows, of the kinds opts asks for. Only zips are opened, and only
// their directory (systems.Candidates).
func Candidates(dir string, opts Options) ([]Candidate, error) {
	paths, err := files(dir, opts.Recursive, opts.Systems)
	if err != nil {
		return nil, err
	}
	ids := concurrently(paths, func(path string) []systems.ID { return nameSystems(opts.Systems, path) })
	found := []Candidate{} // [] rather than null in JSON
	for i, path := range paths {
		if len(ids[i]) > 0 {
			c := Candidate{Path: path, Title: titles.Clean(path), Systems: ids[i], Kind: systems.KindGame}
			if slices.Contains(c.Systems, systems.SwitchID) {
				c.Kind, c.Base = systems.SwitchNameKind(path)
			}
			if opts.lists(c.Kind) {
				c.Version = version(c.Kind, path)
				found = append(found, c)
			}
		}
	}
	slices.SortFunc(found, func(a, b Candidate) int { return byTitle(a.Title, a.Path, b.Title, b.Path) })
	return found, nil
}

// workers bound the files read at once: a zip's directory is a seek and a small read, slow on a microSD or USB
// disk, so a few in flight hide the latency without flooding the device.
const workers = 8

// concurrently returns f of each path, in paths' order, calling it from a fixed pool of workers.
func concurrently[T any](paths []string, f func(string) T) []T {
	out := make([]T, len(paths))
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(workers, len(paths)) {
		wg.Go(func() {
			for i := range next {
				out[i] = f(paths[i])
			}
		})
	}
	for i := range paths {
		next <- i
	}
	close(next)
	wg.Wait()
	return out
}

// byTitle orders games by title, without case, then by path.
func byTitle(titleA, pathA, titleB, pathB string) int {
	return cmp.Or(cmp.Compare(strings.ToLower(titleA), strings.ToLower(titleB)), cmp.Compare(pathA, pathB))
}

// Of returns the game f is, alone: its extras are found by listing its folder (List). among are the systems its
// name is checked against.
func Of(f systems.File, among []systems.System) Game {
	files, size := unit(f)
	return Game{
		Path: f.Path, System: f.System, Systems: nameSystems(among, f.Path),
		Title: cmp.Or(f.Title, titles.Clean(f.Path)), Kind: f.Kind,
		Identity: f.Identity, Base: f.Base, Version: cmp.Or(f.Version, version(f.Kind, f.Path)), Extras: []string{}, Files: files,
		Size: size,
	}
}

// versionTag is the version dump tools put in a file's name: "Game [0100152000022800][v65536].nsp".
var versionTag = regexp.MustCompile(`\[v(\d+)\]`)

// version returns the version an update's or DLC's name gives; nil for a game or a name without one.
func version(kind systems.Kind, path string) *int {
	m := versionTag.FindStringSubmatch(filepath.Base(path))
	if kind == systems.KindGame || m == nil {
		return nil
	}
	v, err := strconv.Atoi(m[1])
	if err != nil {
		return nil
	}
	return &v
}

// nameSystems returns the systems among that path's name allows: a file's extension, a folder's markers.
func nameSystems(among []systems.System, path string) []systems.ID {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return systems.FolderCandidates(among, path)
	}
	return systems.Candidates(among, path)
}

// unit returns the existing files of game f, its path first, and their bytes: a folder game is the folder alone,
// its bytes those of its tree.
func unit(f systems.File) ([]string, int64) {
	if info, err := os.Stat(f.Path); err == nil && info.IsDir() {
		return []string{f.Path}, treeSize(f.Path)
	}
	files, size := []string{}, int64(0)
	for _, path := range append([]string{f.Path}, f.Parts...) {
		// Regular files only: a .cue may name "." or "..", which must never become part of a game to copy or remove.
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && !slices.Contains(files, path) {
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
			if games[i].Kind == systems.KindGame && games[i].Identity == x.Base {
				games[i].Extras = append(games[i].Extras, x.Path)
				found = true
			}
		}
		if !found {
			orphans = append(orphans, Skipped{Path: x.Path, Reason: SkipReasonNoBaseGame, Kind: x.Kind, Base: x.Base})
		}
	}
	return orphans
}

func reason(err error) SkipReason {
	if errs.CodeOf(err) == errs.CodeGameUnknown {
		return SkipReasonUnknown
	}
	return SkipReasonUnreadable
}

// files returns the regular, non-hidden files in dir and its game folders (a marker of a system among, see
// systems.FolderCandidates: nothing is opened), by their real paths (paths.Resolve), sorted and each once. A game
// folder is never walked into, even when not recursive. When dir is one (a dump unpacked straight into a system's
// folder), it is listed with the game folders in it, and its files, the game's own, are not. dir may be a
// symlink (mount points often are). Symlinked files are listed when they point at a regular file; symlinked folders
// are not followed, so link loops cannot happen.
func files(dir string, recursive bool, among []systems.System) ([]string, error) {
	root, err := paths.Resolve(dir)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return nil, errs.NotFoundOf("dir", root)
	}
	isGame := func(dir string) bool { return len(systems.FolderCandidates(among, dir)) > 0 }
	var found []string
	rootIsGame := isGame(root)
	if rootIsGame {
		found = append(found, root)
	}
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
		if err != nil || hidden || rootIsGame || !isRegularFile(path, d) {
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

// treeSize returns the bytes of the regular files under dir; what cannot be read counts as nothing.
func treeSize(dir string) int64 {
	var size int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
		}
		return nil // an unreadable subfolder must not stop the count
	})
	return size
}
