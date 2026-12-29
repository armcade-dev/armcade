// Package systems recognises game files by content, one System per console. A system knows its files, never
// which emulator runs them.
package systems

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/archive"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/switchfs"
)

// ID names a system, using ES-DE's folder names ("switch", "ps2", "gc").
type ID string

// Kind is the role a file plays: a playable game or content added to one.
type Kind string

const (
	KindGame   Kind = "game"
	KindUpdate Kind = "update"
	KindDLC    Kind = "dlc"
)

// Format is the container a game file comes in, where emulators of its system differ in which they read: a fact of
// the file, read from its content by System.Match, never from its name.
type Format string

// The formats of the Switch family, the only systems that give one for now. A new one goes into its systems'
// Formats too.
const (
	FormatNSP Format = "nsp"
	FormatNSZ Format = "nsz" // an NSP holding compressed content (.ncz)
	FormatXCI Format = "xci"
	FormatXCZ Format = "xcz" // an XCI holding compressed content (.ncz)
	FormatNUP Format = "nup"
)

// File is a recognised game file.
type File struct {
	Path   string
	System ID
	Kind   Kind
	// Format is the file's container, one of its system's (FormatsOf); "" for a system that gives none, all of whose
	// emulators read every file of it. A system gives it for every file it recognises or for none.
	Format   Format
	Identity string // content identity ("switch:0100152000022000"); "" when unreadable
	Base     string // for updates and DLC: identity of the game they belong to
	// Version is an update's or DLC's, as its content metadata gives it, or the one a NUP file holds of its game: the
	// highest among the game's base and update packages, 0 for a base never updated. Nil when the file does not carry
	// it.
	Version *int
	// Parts are the unit's other paths, besides Path: a .cue's tracks, a sidecar next to the game. Some may be
	// missing.
	Parts []string
	// Marker is a folder game's file that says what it is (a FolderSystem's marker), as named on disk: for some
	// systems the one an emulator opens (an Xbox 360's default.xex). "" for a file.
	Marker string
	Title  string // the title the game itself gives, when it gives one; "" otherwise
	// Disc is the number the disc itself gives of its place in a multi-disc game, from 1; 0 when it gives none.
	Disc int
	// Discs are a disc set's discs, in order (see RecogniseSet): Path is then the set's .m3u, which may not
	// exist yet, and Parts every disc and its parts. Nil for any other game.
	Discs []File
}

// identity is how a game is named across armcade: its system and the ID its content carries ("gc:GALE01").
func identity(system ID, id string) string { return string(system) + ":" + id }

// SplitIdentity returns the system and the content's ID of an identity ("gc:GALE01"); ok is false for what is none.
func SplitIdentity(identity string) (system ID, id string, ok bool) {
	s, id, ok := strings.Cut(identity, ":")
	if !ok || s == "" || id == "" {
		return "", "", false
	}
	return ID(s), id, true
}

// FormatProvider is a system that tells the container of its files (File.Format), as its emulators differ in which
// they read. Formats are all of them: Match gives no other.
type FormatProvider interface {
	Formats() []Format
}

// FormatsOf returns the formats the system id gives its files; none for a system that gives no format.
func FormatsOf(id ID) []Format {
	for _, s := range All() {
		if g, ok := s.(FormatProvider); ok && s.ID() == id {
			return g.Formats()
		}
	}
	return nil
}

// System recognises the files of one console.
type System interface {
	ID() ID
	// Extensions are the lowercase file extensions worth reading, with the dot.
	Extensions() []string
	// Match reads r and returns the file it is, or ok=false when it is not one of this system's files.
	Match(r io.ReaderAt, size int64, path string) (f File, ok bool, err error)
}

// FolderSystem is a system whose games can be folders too: a PS3 disc dumped as its files. Markers are paths inside
// such a folder (PS3: "PS3_GAME/PARAM.SFO"); a folder holding one is worth reading, and the marker file goes through
// the system's Match, with the folder as its path.
type FolderSystem interface {
	System
	Markers() []string
}

// notWith is a FolderSystem whose marker says nothing in a folder that also holds one of these files.
type notWith interface{ NotWith() []string }

// marksOf returns the path of each marker of s that dir, whose entries are listed already, holds.
func marksOf(s FolderSystem, dir string, entries []fs.DirEntry) []string {
	holds := func(name string) bool { return markerIn(dir, entries, name) != "" }
	if n, ok := s.(notWith); ok && slices.ContainsFunc(n.NotWith(), holds) {
		return nil
	}
	var found []string
	for _, m := range s.Markers() {
		if path := markerIn(dir, entries, m); path != "" {
			found = append(found, path)
		}
	}
	return found
}

// All returns every supported system, without keys: what needs them to be read is identified by name only.
func All() []System { return With(Keys{}) }

// Keys are the console keys some systems read files with; armcade finds them in the emulators' system files.
type Keys struct {
	SwitchHeader *switchfs.HeaderKey // decrypts NCA headers (prod.keys' header_key)
}

// With returns every supported system, reading files with keys.
func With(keys Keys) []System { return slices.Concat(modern(keys), classic()) }

// modern returns the consoles of standalone emulators.
func modern(keys Keys) []System {
	return []System{Switch{HeaderKey: keys.SwitchHeader}, Switch2{}, GameCube{}, Wii{}, PS2{}, PSP{}, PSX{}, PS3{}, NDS{},
		N3DS{}, Xbox360{}}
}

// classic returns the cartridge and disc consoles libretro cores run. They come last: their discs share extensions
// with the PlayStations', which are tried first.
func classic() []System {
	return slices.Concat(nintendoCartridges(), segaCartridges(), otherCartridges(),
		[]System{SegaCD{}, Saturn{}, Dreamcast{}, Xbox{}})
}

// Recognise identifies the game at path among the given systems: a file, an archive holding an Archived system's file,
// or a folder a FolderSystem's marker says is a game.
func Recognise(among []System, path string) (File, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return File{}, errs.New(errs.CodeGameMissing, errs.Params{"path": path}, "game file not found: "+path)
	}
	if err != nil {
		return File{}, err
	}
	if info.IsDir() {
		return recogniseDir(among, path)
	}
	if archive.Is(path) {
		return recogniseArchive(among, path)
	}

	candidates := slices.DeleteFunc(slices.Clone(among), func(s System) bool { return !takes(s, path) })
	if len(candidates) == 0 {
		return File{}, unknown(path)
	}

	f, err := os.Open(path)
	if err != nil {
		return File{}, err
	}
	defer func() { _ = f.Close() }() // read only: nothing to flush

	for _, s := range candidates {
		file, ok, err := s.Match(f, info.Size(), path)
		if err != nil {
			return File{}, err
		}
		if ok {
			return file, nil
		}
	}
	return File{}, unknown(path)
}

// Candidates returns the systems among whose extensions take path's, in among's order: what the name allows, not
// what the file is. An archive is opened, its directory alone: it is a candidate of the Archived systems that
// take the one file it holds, and of none otherwise.
func Candidates(among []System, path string) []ID {
	ids := []ID{}
	if archive.Is(path) {
		for _, s := range archiveCandidates(among, path) {
			ids = append(ids, s.ID())
		}
		return ids
	}
	for _, s := range among {
		if takes(s, path) {
			ids = append(ids, s.ID())
		}
	}
	return ids
}

// MayTake returns a test of a path's name alone: whether a system among could take it, Candidates without opening
// anything, so an archive may when a system among is Archived. A listing drops what none may take before reading it;
// the extensions are gathered once, as a listing tests every file it walks.
func MayTake(among []System) func(path string) bool {
	exts := map[string]bool{}
	for _, s := range among {
		for _, ext := range s.Extensions() {
			exts[ext] = true
		}
		if _, ok := s.(Archived); ok {
			for _, ext := range archive.Extensions() {
				exts[ext] = true
			}
		}
	}
	return func(path string) bool { return exts[strings.ToLower(filepath.Ext(path))] }
}

// takes reports whether s reads files with path's extension.
func takes(s System, path string) bool {
	return slices.Contains(s.Extensions(), strings.ToLower(filepath.Ext(path)))
}

// HasExtras reports whether a system's games have updates and DLC of their own, found next to the game: files
// (Switch, 3DS CIAs) or folders (PSP DLC, installed 3DS titles).
func HasExtras(id ID) bool { return id == SwitchID || HasExtraFolders(id) }

// HasExtraFolders reports whether a system's folders are updates or DLC, never games. Unlike a disc's dump, one is
// often unpacked next to games, which are then no part of it.
func HasExtraFolders(id ID) bool { return id == PSPID || id == N3DSID }

// recogniseDir identifies the game folder at path: the first system among whose marker it holds and whose Match
// accepts that marker.
func recogniseDir(among []System, path string) (File, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return File{}, unknown(path)
	}
	for _, s := range among {
		fsys, ok := s.(FolderSystem)
		if !ok {
			continue
		}
		for _, marker := range marksOf(fsys, path, entries) {
			file, ok, err := matchMarker(fsys, marker, path)
			if err != nil || ok {
				return file, err
			}
		}
	}
	return File{}, unknown(path)
}

// matchMarker passes the marker file to s's Match, with the folder dir as the game's path, and keeps where the marker
// is.
func matchMarker(s System, marker, dir string) (File, bool, error) {
	f, err := os.Open(marker)
	if err != nil {
		return File{}, false, err
	}
	defer func() { _ = f.Close() }() // read only
	info, err := f.Stat()
	if err != nil {
		return File{}, false, err
	}
	file, ok, err := s.Match(f, info.Size(), dir)
	if ok {
		file.Marker = marker
	}
	return file, ok, err
}

// FolderCandidates returns the systems among whose markers dir holds, without opening any: what the folder may be,
// not what it is. It is empty, not nil, when none.
func FolderCandidates(among []System, dir string) []ID {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []ID{}
	}
	return FolderCandidatesIn(among, dir, entries)
}

// FolderCandidatesIn is FolderCandidates of dir, whose entries the caller listed already (os.ReadDir): a walk reads
// each folder once.
func FolderCandidatesIn(among []System, dir string, entries []fs.DirEntry) []ID {
	ids := []ID{}
	for _, s := range among {
		if fsys, ok := s.(FolderSystem); ok && len(marksOf(fsys, dir, entries)) > 0 {
			ids = append(ids, s.ID())
		}
	}
	return ids
}

// markerIn returns the path of marker ("PS3_GAME/PARAM.SFO") inside dir, whose entries are listed already, its names
// compared without case (a dump copied from exFAT or NTFS may differ), or "" when dir does not hold it as a regular
// file.
func markerIn(dir string, entries []fs.DirEntry, marker string) string {
	path := dir
	for i, name := range strings.Split(marker, "/") {
		if i > 0 {
			var err error
			if entries, err = os.ReadDir(path); err != nil {
				return ""
			}
		}
		j := slices.IndexFunc(entries, func(e fs.DirEntry) bool { return strings.EqualFold(e.Name(), name) })
		if j < 0 {
			return ""
		}
		path = filepath.Join(path, entries[j].Name())
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path
}

func unknown(path string) error {
	return errs.New(errs.CodeGameUnknown, errs.Params{"path": path}, "not a game of any supported system: "+path)
}
