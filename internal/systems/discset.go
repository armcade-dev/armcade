package systems

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/titles"
)

// A multi-disc game is a set: its discs, in one folder, and a playlist <name>.m3u next to them naming each on a
// line, which the emulator is given so it can change discs. The set's path is that .m3u, whether the file is
// there or not: armcade works the set out from the discs' names (titles.Disc) and writes the file when the game
// runs or is copied (WriteSet). A playlist the user wrote is the set as written, and is never touched. No system
// takes .m3u by name (Extensions), so a folder's listing and Recognise never see one: sets are asked for
// (Resolve, FolderSets).

// setExt is a set's extension, compared without case.
const setExt = ".m3u"

// setMark starts the first line of a playlist armcade wrote; setHeader is that line. Without it a playlist is the
// user's.
const (
	setMark   = "# armcade:"
	setHeader = setMark + " generated, rewritten at launch; delete this line to keep your edits"
)

// setTemp starts the hidden name a playlist is written to before it is renamed: the one games copy uses, so what a
// killed run left is removed by the next copy into the folder.
const setTemp = ".armcade-copy-"

// setSystems are the systems whose emulators take a playlist and change discs on their own or from a pad.
var setSystems = []ID{GameCubeID, PSXID, DreamcastID, SegaCDID, SaturnID}

// TakesSets reports whether the discs of a system's multi-disc games form sets.
func TakesSets(id ID) bool { return slices.Contains(setSystems, id) }

// IsSet reports whether path names a set, by its extension.
func IsSet(path string) bool { return strings.EqualFold(filepath.Ext(path), setExt) }

// Resolve identifies the game at path, as Recognise does, or the set path names (RecogniseSet): what every
// command given a game's path asks.
func Resolve(among []System, path string) (File, error) {
	if IsSet(path) {
		return RecogniseSet(among, path)
	}
	return Recognise(among, path)
}

// RecogniseSet identifies the set at path, an .m3u that may not exist. The file's name is taken as its folder
// spells it, and the folder by its real path, so a set has one path before and after its file is written. A
// playlist the user wrote that is no set is game_unknown; a path no discs make a set of is game_missing.
func RecogniseSet(among []System, path string) (File, error) {
	dir, name := filepath.Dir(path), filepath.Base(path)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	fo, err := readSetFolder(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return File{}, setMissing(filepath.Join(dir, name))
	}
	if err != nil {
		return File{}, err
	}
	lookup := func(p string) (File, error) { return Recognise(among, p) }
	if pl, ok := fo.lists[strings.ToLower(name)]; ok && !pl.mine {
		f, ok, err := fo.userSet(pl, lookup)
		if err == nil && !ok {
			err = unknown(filepath.Join(dir, pl.name))
		}
		return f, err
	}
	f, ok, err := fo.autoSet(name[:len(name)-len(setExt)], lookup)
	if err == nil && !ok {
		err = setMissing(filepath.Join(dir, name))
	}
	return f, err
}

// FolderSets returns the sets the games found in dir are discs of, each once. found are games recognised already
// (a listing's); a disc of a set that is not among them is read from the folder. A set one of whose discs cannot
// be read is left out.
func FolderSets(among []System, dir string, found []File) []File {
	fo, err := readSetFolder(dir)
	if err != nil {
		return nil
	}
	byPath := make(map[string]File, len(found))
	for _, f := range found {
		byPath[f.Path] = f
	}
	lookup := func(p string) (File, error) {
		if f, ok := byPath[p]; ok {
			return f, nil
		}
		return Recognise(among, p)
	}
	var sets []File
	add := func(f File, ok bool, err error) {
		if err == nil && ok && !slices.ContainsFunc(sets, func(s File) bool { return s.Path == f.Path }) {
			sets = append(sets, f)
		}
	}
	for _, f := range found {
		name := strings.ToLower(filepath.Base(f.Path))
		for _, pl := range fo.userLists() {
			if slices.Contains(pl.lines, name) {
				add(fo.userSet(pl, lookup))
			}
		}
		if tag, ok := titles.Disc(f.Path); ok && !fo.claimed[name] {
			add(fo.autoSet(tag.Key, lookup))
		}
	}
	return sets
}

// WriteSet writes the playlist of set, next to its discs, unless it is there already as it should be or the user
// wrote the one that is: a temporary hidden name first, then renamed, so no reader finds it half written.
func WriteSet(set File) error {
	lines := make([]string, 0, len(set.Discs)+1)
	lines = append(lines, setHeader)
	for _, d := range set.Discs {
		lines = append(lines, filepath.Base(d.Path))
	}
	want := []byte(strings.Join(lines, "\n") + "\n")
	have, err := os.ReadFile(set.Path)
	// One that names the same discs is left, however it is written: by another version, or in a folder that
	// cannot be written.
	if err == nil && (!ownPlaylist(have) || slices.Equal(playlistLines(have), playlistLines(want))) {
		return nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp := filepath.Join(filepath.Dir(set.Path), fmt.Sprintf("%s%d-m3u", setTemp, os.Getpid()))
	if err := os.WriteFile(tmp, want, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, set.Path); err != nil {
		_ = os.Remove(tmp) // best effort: the next copy into the folder removes what is left
		return err
	}
	return nil
}

// SetTwin returns the other path game's saves may be under, in an emulator that names them after the file it is
// given: a set's first disc, or the set a first disc is named as one of (titles.Disc), there or not. "" for any
// other game.
func SetTwin(game File) string {
	if len(game.Discs) > 0 {
		return game.Discs[0].Path
	}
	if tag, ok := titles.Disc(game.Path); ok && tag.Number == 1 && game.Kind == KindGame && TakesSets(game.System) {
		return filepath.Join(filepath.Dir(game.Path), tag.Key+setExt)
	}
	return ""
}

// DropSet removes the playlist at path when armcade wrote it: one left behind by discs that went without armcade
// (a set that is game_missing with its file there). Anything else is left.
func DropSet(path string) error {
	data, err := readPlaylist(path)
	if err != nil || !IsSet(path) || !ownPlaylist(data) {
		return nil
	}
	return os.Remove(path)
}

// TidySets brings the playlists armcade wrote in dir in line with the discs there now, after one was removed or
// moved: rewritten, or removed when its discs are a set no more. A playlist whose discs cannot be read is left as
// it is.
func TidySets(among []System, dir string) error {
	fo, err := readSetFolder(dir)
	if err != nil {
		return err
	}
	lookup := func(p string) (File, error) { return Recognise(among, p) }
	for _, pl := range fo.lists {
		if !pl.mine {
			continue
		}
		set, ok, err := fo.autoSet(pl.name[:len(pl.name)-len(setExt)], lookup)
		switch {
		case err != nil:
		case !ok:
			if err := os.Remove(filepath.Join(dir, pl.name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		default:
			if err := WriteSet(set); err != nil {
				return err
			}
		}
	}
	return nil
}

// setFolder is what a folder says of its sets without opening a disc.
type setFolder struct {
	dir      string
	names    []string            // its files, hidden ones aside
	lists    map[string]playlist // its playlists, by name in lowercase
	claimed  map[string]bool     // the names, in lowercase, the user's playlists list: discs of those alone
	writable bool
}

// playlist is an .m3u in a folder.
type playlist struct {
	name  string   // as the folder spells it
	mine  bool     // armcade wrote it, and may write it again
	lines []string // the files it names, in lowercase
}

// playlistMax is the most read of a playlist: a few lines; anything longer is not one.
const playlistMax = 64 << 10

// readSetFolder reads dir's names and playlists. In a folder that cannot be written no playlist is armcade's to
// write, so the ones there are read as the user's.
func readSetFolder(dir string) (setFolder, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return setFolder{}, err
	}
	fo := setFolder{dir: dir, lists: map[string]playlist{}, claimed: map[string]bool{},
		writable: syscall.Access(dir, 2 /* W_OK */) == nil}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		// Only regular files are discs: a link is listed by the path it points at, which is not in this folder.
		if e.Type().IsRegular() {
			fo.names = append(fo.names, name)
		}
		if !IsSet(name) {
			continue
		}
		// Whatever has a playlist's name, a folder too, holds it: read as the user's, of no discs when unreadable.
		pl := playlist{name: name}
		if data, err := readPlaylist(filepath.Join(dir, name)); err == nil {
			pl.mine = fo.writable && ownPlaylist(data)
			pl.lines = playlistLines(data)
		}
		fo.lists[strings.ToLower(name)] = pl
		if !pl.mine {
			for _, l := range pl.lines {
				fo.claimed[l] = true
			}
		}
	}
	return fo, nil
}

// userLists returns the playlists the user wrote, by name.
func (fo setFolder) userLists() []playlist {
	var lists []playlist
	for _, pl := range fo.lists {
		if !pl.mine {
			lists = append(lists, pl)
		}
	}
	slices.SortFunc(lists, func(a, b playlist) int { return strings.Compare(a.name, b.name) })
	return lists
}

func readPlaylist(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > playlistMax {
		return nil, fmt.Errorf("%s: not a playlist", path)
	}
	return os.ReadFile(path)
}

// ownPlaylist reports whether armcade wrote the playlist: its first line starts with setMark.
func ownPlaylist(data []byte) bool {
	return bytes.HasPrefix(bytes.TrimPrefix(data, []byte("\uFEFF")), []byte(setMark))
}

// playlistLines returns the files a playlist names, in lowercase: its lines, but for the blank ones and the
// comments (#EXTM3U and the like), without a byte order mark or carriage returns.
func playlistLines(data []byte) []string {
	var lines []string
	for l := range strings.SplitSeq(strings.TrimPrefix(string(data), "\uFEFF"), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			lines = append(lines, strings.ToLower(l))
		}
	}
	return lines
}

// userSet returns the set a playlist the user wrote names: each line a file of the folder, by its bare name
// (compared without case: the folder may be exFAT), all games of one system that takes sets (GameCube discs: of
// one game), none twice. ok is
// false for any other playlist; err is a disc that could not be read.
func (fo setFolder) userSet(pl playlist, lookup func(string) (File, error)) (File, bool, error) {
	discs := make([]File, 0, len(pl.lines))
	for _, line := range pl.lines {
		i := slices.IndexFunc(fo.names, func(n string) bool { return strings.ToLower(n) == line })
		if i < 0 || IsSet(line) {
			return File{}, false, nil
		}
		f, ok, err := disc(filepath.Join(fo.dir, fo.names[i]), lookup)
		if err != nil || !ok || slices.ContainsFunc(discs, func(d File) bool { return d.Path == f.Path }) {
			return File{}, false, err
		}
		// Discs that say their number (GameCube's) say their game too: a list of several games is no set.
		if f.Disc != 0 && len(discs) > 0 && f.Identity != discs[0].Identity {
			return File{}, false, nil
		}
		discs = append(discs, f)
	}
	return setOf(filepath.Join(fo.dir, pl.name), discs)
}

// autoSet returns the set of the discs in the folder whose names share key (titles.Disc), compared without case.
// There is none (ok false) unless they are numbered 1 to N, N at least 2 and what "of N" says when a name does;
// nor when the user's playlists have that name or those discs, when another file is named key (the two games would
// share their saves), when a name would break a playlist ("#" starts a comment, "|" a label), or when the folder
// cannot be written and holds no playlist. GameCube discs say their number and game: the name's, and one game.
func (fo setFolder) autoSet(key string, lookup func(string) (File, error)) (File, bool, error) {
	name := key + setExt
	if pl, ok := fo.lists[strings.ToLower(name)]; ok {
		if !pl.mine {
			return File{}, false, nil
		}
		name = pl.name
	} else if !fo.writable {
		return File{}, false, nil
	}
	type numbered struct {
		name string
		tag  titles.DiscTag
	}
	var tagged []numbered
	for _, n := range fo.names {
		tag, ok := titles.Disc(n)
		switch {
		case IsSet(n):
		case strings.EqualFold(strings.TrimSuffix(n, filepath.Ext(n)), key):
			return File{}, false, nil
		case ok && strings.EqualFold(tag.Key, key) && !fo.claimed[strings.ToLower(n)]:
			if strings.HasPrefix(n, "#") || strings.Contains(n, "|") {
				return File{}, false, nil
			}
			tagged = append(tagged, numbered{n, tag})
		}
	}
	// A disc's own files are named as it is (the .bin of a .cue): they are its parts, not discs.
	type read struct {
		f  File
		ok bool
	}
	found := make(map[string]read, len(tagged))
	parts := map[string]bool{}
	for _, t := range tagged {
		f, ok, err := disc(filepath.Join(fo.dir, t.name), lookup)
		if err != nil {
			return File{}, false, err
		}
		found[t.name] = read{f, ok}
		for _, part := range f.Parts {
			parts[part] = true
		}
	}
	tagged = slices.DeleteFunc(tagged, func(t numbered) bool { return parts[filepath.Join(fo.dir, t.name)] })
	if len(tagged) < 2 {
		return File{}, false, nil
	}
	slices.SortFunc(tagged, func(a, b numbered) int { return a.tag.Number - b.tag.Number })
	discs := make([]File, len(tagged))
	for i, t := range tagged {
		if t.tag.Number != i+1 || t.tag.Of != 0 && t.tag.Of != len(tagged) {
			return File{}, false, nil
		}
		f, ok := found[t.name].f, found[t.name].ok
		// A disc that says its number (GameCube's) says its game too; a PlayStation's discs have a serial each.
		if !ok || f.Disc != 0 && (f.Disc != t.tag.Number || f.Identity != discs[0].Identity && i > 0) {
			return File{}, false, nil
		}
		discs[i] = f
	}
	if _, ok := fo.lists[strings.ToLower(name)]; !ok {
		name = tagged[0].tag.Key + setExt // as the discs spell it, whatever the path asked for
	}
	return setOf(filepath.Join(fo.dir, name), discs)
}

// disc returns the game at path when it can be a set's disc: a game of a system that takes sets. ok is false for
// anything else a system knows or none does; err is a file that could not be read.
func disc(path string, lookup func(string) (File, error)) (File, bool, error) {
	f, err := lookup(path)
	switch {
	case errs.CodeOf(err) == errs.CodeGameUnknown:
		return File{}, false, nil
	case err != nil:
		return File{}, false, err
	}
	return f, f.Kind == KindGame && TakesSets(f.System) && len(f.Discs) == 0, nil
}

// setOf returns the set at path of discs, which must be of one system: the game is its first disc's.
func setOf(path string, discs []File) (File, bool, error) {
	if len(discs) == 0 {
		return File{}, false, nil
	}
	set := File{Path: path, System: discs[0].System, Kind: KindGame, Identity: discs[0].Identity,
		Title: discs[0].Title, Discs: discs}
	for _, d := range discs {
		if d.System != set.System {
			return File{}, false, nil
		}
		set.Parts = append(append(set.Parts, d.Path), d.Parts...)
	}
	return set, true, nil
}

func setMissing(path string) error {
	return errs.New(errs.CodeGameMissing, errs.Params{"path": path}, "game file not found: "+path)
}
