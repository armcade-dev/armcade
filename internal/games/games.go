// Package games lists the games in folders. It stores nothing: every call reads the folders again.
package games

import (
	"cmp"
	"errors"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/titles"
)

// Game is a game, update or DLC file, recognised by its content. What runs it is not here: that depends on the
// device, not on the file.
type Game struct {
	Path     string       `json:"path"`
	System   systems.ID   `json:"system"`
	Systems  []systems.ID `json:"systems"` // the systems its name allows, as Candidate's
	Title    string       `json:"title"`
	Kind     systems.Kind `json:"kind"`
	Identity string       `json:"identity,omitempty"`
	Base     string       `json:"base,omitempty"` // an update's or DLC's game identity
	// Version is an update's or DLC's: its metadata's, else a "[v65536]" in its name. A NUP game's too, always: the
	// one its file holds (systems.File).
	Version *int     `json:"version,omitempty"`
	Files   []string `json:"files"` // every existing file of the game, Path first: a .cue's tracks, its .sbi
	Size    int64    `json:"size"`  // bytes of Files
	// Discs are a disc set's discs, in order: Path is then the set's .m3u, first of Files when the file is there
	// (it need not be: systems.RecogniseSet). Nil for any other game. Not part of a listing's item.
	Discs []Disc `json:"discs,omitempty"`
	// File is the recognised file the game was made of, whole: what picking its emulator and checking it take.
	File systems.File `json:"-"`
}

// Disc is one disc of a disc set.
type Disc struct {
	Path  string   `json:"path"`
	Disc  int      `json:"disc"`  // its place in the set, from 1
	Files []string `json:"files"` // the disc's own, Path first: a .cue's tracks
	Size  int64    `json:"size"`  // bytes of Files
}

// Candidate is a file whose name some system allows: maybe a game, as its content was not read (an archive:
// its directory alone). Its kind is what the name tells: a Switch title ID in brackets, a 3DS update's or DLC's title
// ID, else game.
type Candidate struct {
	Path    string       `json:"path"`
	Title   string       `json:"title"`
	Systems []systems.ID `json:"systems"`
	Kind    systems.Kind `json:"kind"`
	Base    string       `json:"base,omitempty"`
	Version *int         `json:"version,omitempty"`
}

// Skipped is a file listed as none of a system's, and why.
type Skipped struct {
	Path   string     `json:"path"`
	Reason SkipReason `json:"reason"`
}

// SkipReason is why a file is not a game.
type SkipReason string

// The reasons a file is skipped for.
const (
	SkipReasonUnknown    SkipReason = "unknown" // not a file of any supported system
	SkipReasonUnreadable SkipReason = "unreadable"
	SkipReasonMissing    SkipReason = "missing" // a path given that does not exist: a disk unplugged, a file removed
)

// Listed is one file of a listing: what it is (a Game, a Candidate) or, with Skipped set, why it is none.
type Listed[T any] struct {
	Found   T
	Skipped *Skipped
}

// Options narrow a listing.
type Options struct {
	Recursive bool
	Systems   []systems.System // the systems to recognise
	Kinds     []systems.Kind   // the kinds listed; none means every kind
	All       bool             // List also gives the files found that are of no system, last
	// GroupDiscs makes List give the discs of a multi-disc game as one game, the set (systems.FolderSets), in
	// place of each disc. Nothing is written: a set's .m3u may not exist.
	GroupDiscs bool
	// Scanning, when set, is told the folder the walk is in, as often as every entry it reads, from the walk's own
	// goroutine: how a caller shows where a long walk is while no item comes.
	Scanning func(dir string)
	// Done, when closed, stops the walk before its next entry (a cancelled job: ctx.Done()); the listing then ends
	// early, without the files it held for last.
	Done <-chan struct{}
}

// stopped reports whether Done is closed.
func (o Options) stopped() bool {
	select {
	case <-o.Done:
		return true
	default:
		return false
	}
}

func (o Options) lists(kind systems.Kind) bool {
	return len(o.Kinds) == 0 || slices.Contains(o.Kinds, kind)
}

// List recognises the files under roots (folders or files) by their content, each file read by a worker of its own
// (ordered), and yields the games, updates and DLC of the kinds opts asks for in the order the walk finds them,
// each as soon as it and every one before it are known. A root that does not exist or cannot be read is yielded
// as Skipped where it comes. The files found that cannot be read (or are gone) come last, and with opts.All the
// ones of no system too: a .bin may come before the .cue that names it, and only once every game is known are its
// files told from the rest. Without opts.All a file of no system is left out, but one that may be a game is not.
func List(roots []string, opts Options) iter.Seq[Listed[Game]] {
	recognise := func(e entry) result {
		if e.reason != "" {
			return result{Skipped: &Skipped{e.path, e.reason}, given: true}
		}
		f, err := systems.Recognise(opts.Systems, e.path)
		if e.set {
			f, err = systems.Resolve(opts.Systems, e.path)
		}
		if err != nil {
			return result{Skipped: &Skipped{e.path, reason(err)}, given: e.set}
		}
		return result{Found: Of(f, opts.Systems), file: f}
	}
	results := ordered(files(roots, opts), workers(), recognise)
	if opts.GroupDiscs {
		results = grouped(results, opts.Systems)
	}
	return func(yield func(Listed[Game]) bool) {
		claimed := map[string]bool{} // the files of every game recognised, listed or not
		var held []Skipped
		for r := range results {
			switch {
			case r.given:
			case r.Skipped != nil:
				if opts.All || r.Skipped.Reason != SkipReasonUnknown {
					held = append(held, *r.Skipped)
				}
				continue
			default:
				for _, path := range r.Found.Files {
					claimed[path] = true
				}
				if !opts.lists(r.Found.Kind) {
					continue
				}
			}
			if !yield(r.Listed) {
				return
			}
		}
		if opts.stopped() {
			return
		}
		for _, sk := range held {
			if !claimed[sk.Path] && !yield(Listed[Game]{Skipped: &sk}) {
				return
			}
		}
	}
}

// result is one entry of the walk, recognised.
type result struct {
	Listed[Game]
	given bool         // a root that could not be walked, rather than a file found
	file  systems.File // what Found was made of
}

// grouped yields in's results with the discs of each set replaced by the set, once. A game that may be a set's
// disc (of a system that takes sets, named as a disc or in a folder with playlists) is held until the walk has
// left its folder and what is under it, as its set is known only with the folder's other discs; the set comes then, after the games
// held with it that are of no set. A disc given alone (a root) brings its set, read from its folder.
func grouped(in iter.Seq[result], among []systems.System) iter.Seq[result] {
	return func(yield func(result) bool) {
		held := map[string][]result{} // by folder
		var folders []string          // those with games held, in the order they came
		inSet := map[string]bool{}    // the sets given, and their discs
		lists := map[string]bool{}    // whether a folder has playlists
		mayBeDisc := func(r result) bool {
			if r.Skipped != nil || r.given || r.file.Kind != systems.KindGame || !systems.TakesSets(r.file.System) {
				return false
			}
			if _, ok := titles.Disc(r.file.Path); ok {
				return true
			}
			dir := filepath.Dir(r.file.Path)
			has, known := lists[dir]
			if !known {
				entries, _ := os.ReadDir(dir)
				has = slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return systems.IsSet(e.Name()) })
				lists[dir] = has
			}
			return has
		}
		flush := func(dir string) bool {
			rs := held[dir]
			delete(held, dir)
			found := make([]systems.File, len(rs))
			for i, r := range rs {
				found[i] = r.file
			}
			sets := systems.FolderSets(among, dir, found)
			var fresh []systems.File
			for _, set := range sets {
				if !inSet[set.Path] {
					fresh = append(fresh, set)
				}
				inSet[set.Path] = true
				for _, d := range set.Discs {
					inSet[d.Path] = true
				}
			}
			for _, r := range rs {
				if !inSet[r.file.Path] && !yield(r) {
					return false
				}
			}
			for _, set := range fresh {
				if !yield(result{Found: Of(set, among), file: set}) {
					return false
				}
			}
			return true
		}
		for r := range in {
			path := r.Found.Path
			if r.Skipped != nil {
				path = r.Skipped.Path
			}
			left := func(dir string) bool { return !strings.HasPrefix(path, dir+string(filepath.Separator)) }
			for _, dir := range slices.Clone(folders) {
				if left(dir) && !flush(dir) {
					return
				}
			}
			folders = slices.DeleteFunc(folders, left)
			switch {
			case inSet[path]: // a disc of a set already given, or the set again
			case len(r.file.Discs) > 0: // a set given by its own path
				inSet[path] = true
				for _, d := range r.file.Discs {
					inSet[d.Path] = true
				}
				if !yield(r) {
					return
				}
			case mayBeDisc(r):
				dir := filepath.Dir(path)
				if _, ok := held[dir]; !ok {
					folders = append(folders, dir)
				}
				held[dir] = append(held[dir], r)
			default:
				if !yield(r) {
					return
				}
			}
		}
		for _, dir := range folders {
			if !flush(dir) {
				return
			}
		}
	}
}

// Candidates yields the files under roots (folders or files) whose name a system among opts.Systems allows, of the
// kinds opts asks for, in the order the walk finds them; a root that does not exist or cannot be read as Skipped.
// Only archives (zip, 7z) are opened, and only their directory (systems.Candidates).
func Candidates(roots []string, opts Options) iter.Seq[Listed[Candidate]] {
	candidate := func(e entry) *Listed[Candidate] {
		if e.reason != "" {
			return &Listed[Candidate]{Skipped: &Skipped{e.path, e.reason}}
		}
		ids := nameSystems(opts.Systems, e.path)
		if len(ids) == 0 {
			return nil
		}
		c := Candidate{Path: e.path, Title: titles.Clean(e.path), Systems: ids, Kind: systems.KindGame}
		switch {
		case slices.Contains(c.Systems, systems.SwitchID):
			c.Kind, c.Base = systems.SwitchNameKind(e.path)
		case slices.Contains(c.Systems, systems.PSPID) && isDir(e.path): // a folder only by its DLC marker
			c.Kind, c.Base = systems.PSPNameKind(e.path)
		case slices.Contains(c.Systems, systems.N3DSID) && (isDir(e.path) || strings.EqualFold(filepath.Ext(e.path), ".cia")):
			c.Kind, c.Base = systems.N3DSNameKind(e.path)
		}
		if !opts.lists(c.Kind) {
			return nil
		}
		c.Version = version(c.Kind, e.path)
		return &Listed[Candidate]{Found: c}
	}
	opts.All = false // a file no system takes by name is no candidate
	return func(yield func(Listed[Candidate]) bool) {
		for c := range ordered(files(roots, opts), workers(), candidate) {
			if c != nil && !yield(*c) {
				return
			}
		}
	}
}

// Of returns the game f is. among are the systems its name is checked against.
func Of(f systems.File, among []systems.System) Game {
	files, size := unit(f)
	g := Game{
		Path: f.Path, System: f.System, Systems: nameSystems(among, f.Path),
		Title: cmp.Or(f.Title, titles.Clean(f.Path)), Kind: f.Kind,
		Identity: f.Identity, Base: f.Base, Version: cmp.Or(f.Version, version(f.Kind, f.Path)), Files: files,
		Size: size, File: f,
	}
	if len(f.Discs) > 0 { // a set: no system takes its .m3u by name, its discs' they do
		g.Systems = nameSystems(among, f.Discs[0].Path)
		g.Discs = make([]Disc, len(f.Discs))
		for i, d := range f.Discs {
			files, size := unit(d)
			g.Discs[i] = Disc{Path: d.Path, Disc: i + 1, Files: files, Size: size}
		}
	}
	return g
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
	if isDir(path) {
		return systems.FolderCandidates(among, path)
	}
	return systems.Candidates(among, path)
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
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

func reason(err error) SkipReason {
	if code := errs.CodeOf(err); code == errs.CodeGameUnknown {
		return SkipReasonUnknown
	} else if code == errs.CodeGameMissing {
		return SkipReasonMissing
	}
	return SkipReasonUnreadable
}

// entry is a file or game folder the walk found, or a root it could not walk, with the reason.
type entry struct {
	path   string
	reason SkipReason
	set    bool // a root that is a disc set's path, asked for with opts.GroupDiscs
}

// files yields, for each of roots in turn, the regular, non-hidden files in it (in its subfolders too when
// opts.Recursive) and its game folders (a marker of a system among opts.Systems, see systems.FolderCandidates:
// nothing is opened), by their real paths (paths.Resolve), each once, in lexical order, as the walk finds them. A
// game folder is never walked into, even when not recursive. When a root is one (a dump unpacked straight into a
// system's folder), it is yielded with the game folders in it, and its files, the game's own, are not. A root that
// is a file is yielded itself; one that does not exist or cannot be read, with its reason. A root may be a symlink
// (mount points often are). Symlinked files are yielded when they point at a regular file; symlinked folders are not
// followed, so link loops cannot happen. Unless opts.All, a file in a folder is left out, before anything reads it,
// when no system may take its name (systems.MayTake): the dump folder of a console no system is for can hold tens
// of thousands.
func files(roots []string, opts Options) iter.Seq[entry] {
	return func(yield func(entry) bool) {
		seen := map[string]bool{}
		emit := func(e entry) bool {
			if seen[e.path] {
				return true
			}
			seen[e.path] = true
			return yield(e)
		}
		for _, root := range roots {
			if opts.stopped() {
				return
			}
			path, err := paths.Resolve(root)
			if err != nil {
				path = root
			}
			info, err := os.Stat(path)
			var more bool
			switch {
			case opts.GroupDiscs && systems.IsSet(path): // a disc set, by its playlist, a file or not yet
				more = emit(entry{path: path, set: true})
			case errors.Is(err, fs.ErrNotExist):
				more = emit(entry{path: path, reason: SkipReasonMissing})
			case err != nil:
				more = emit(entry{path: path, reason: SkipReasonUnreadable})
			case info.IsDir():
				more = walk(path, opts, emit)
			default:
				more = !info.Mode().IsRegular() || emit(entry{path: path})
			}
			if !more {
				return
			}
		}
	}
}

// walk emits what files yields of the folder root, a real path, and reports whether emit wants more. Each folder
// is read once, its game folder markers looked for in that listing, in lexical order as filepath.WalkDir would.
func walk(root string, opts Options, emit func(entry) bool) bool {
	isGame := func(dir string, entries []fs.DirEntry) bool {
		return len(systems.FolderCandidatesIn(opts.Systems, dir, entries)) > 0
	}
	mayTake := systems.MayTake(opts.Systems)
	scanning := opts.Scanning
	if scanning == nil {
		scanning = func(string) {}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return emit(entry{path: root, reason: SkipReasonUnreadable})
	}
	// The files next to an update's or DLC's marker may be games: a DLC unpacked where its game is.
	onlyExtras := func(dir string, entries []fs.DirEntry) bool {
		return !slices.ContainsFunc(systems.FolderCandidatesIn(opts.Systems, dir, entries),
			func(id systems.ID) bool { return !systems.HasExtraFolders(id) })
	}
	rootIsGame := isGame(root, entries)
	skipFiles := rootIsGame && !onlyExtras(root, entries)
	if rootIsGame && !emit(entry{path: root}) {
		return false
	}
	var folder func(dir string, entries []fs.DirEntry) bool
	filesOnly := func(entries []fs.DirEntry) []fs.DirEntry {
		return slices.DeleteFunc(slices.Clone(entries), func(d fs.DirEntry) bool { return d.IsDir() })
	}
	folder = func(dir string, entries []fs.DirEntry) bool {
		for _, d := range entries {
			if opts.stopped() {
				return false
			}
			scanning(dir)
			path := filepath.Join(dir, d.Name())
			switch {
			case strings.HasPrefix(d.Name(), "."):
			case d.IsDir():
				inner, err := os.ReadDir(path)
				switch {
				case err != nil: // an unreadable subfolder must not stop the listing
				case isGame(path, inner):
					// Under the resolved root and not a link: already its real path.
					if !emit(entry{path: path}) {
						return false
					}
					if opts.Recursive && onlyExtras(path, inner) && !folder(path, filesOnly(inner)) {
						return false
					}
				case opts.Recursive:
					if !folder(path, inner) {
						return false
					}
				}
			case skipFiles || !opts.All && !mayTake(path) || !isRegularFile(path, d):
			default:
				if d.Type()&fs.ModeSymlink != 0 { // anything else under the resolved root is already its real path
					resolved, err := paths.Resolve(path)
					if err != nil {
						continue
					}
					path = resolved
				}
				if !emit(entry{path: path}) {
					return false
				}
			}
		}
		return true
	}
	if rootIsGame && !skipFiles { // its content/ is a 3DS title's own
		entries = slices.DeleteFunc(entries, func(d fs.DirEntry) bool {
			return d.IsDir() && strings.EqualFold(d.Name(), "content")
		})
	}
	return folder(root, entries)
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
