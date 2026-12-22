package emulators

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/systems"
)

// PPSSPP and Azahar read a game's updates and DLC from their own storage only, with no folder to point at. So
// armcade keeps the updates folder in a section of its own of their config, which they write back as it is, and
// links what is in it into that storage: when the setting changes, and before each run, as Eden scans its folder
// when it boots a game. The files stay where the user keeps them, one copy, read by every build sharing the config.

// extraLinks are the links into an emulator's storage that an updates folder asks for.
type extraLinks struct {
	root    string            // the storage links go in
	parents []string          // the folders of root that hold them, "." for root itself
	want    map[string]string // a link's path in root → its target
	read    bool              // the updates folder could be read: what want lacks is gone from it
	// ours tells a link armcade made from the user's own, by its target, which is in an updates folder.
	ours func(target string) bool
}

// apply makes root hold the links of want, and no other of armcade's into old or dir, the updates folder before and
// now ("" for none). A name root holds otherwise (a real folder, the user's own link) is left alone. While dir
// cannot be read (a card not in), its links stay, to work again with it.
func (l extraLinks) apply(old, dir string) error {
	have := map[string]bool{}
	for _, parent := range l.parents {
		entries, err := os.ReadDir(filepath.Join(l.root, parent))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, e := range entries {
			name := filepath.Join(parent, e.Name())
			if l.keep(name, old, dir) {
				have[name] = true
			} else if err := os.Remove(filepath.Join(l.root, name)); err != nil {
				return err
			}
		}
	}
	for name, target := range l.want {
		if have[name] {
			continue
		}
		path := filepath.Join(l.root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(target, path); err != nil {
			return err
		}
	}
	return nil
}

// keep reports whether what root holds as name stays.
func (l extraLinks) keep(name, old, dir string) bool {
	target, err := os.Readlink(filepath.Join(l.root, name))
	switch {
	case err != nil: // not a link
		return true
	case under(target, dir):
		if !l.read || l.want[name] == target {
			return true
		}
	case !under(target, old):
		return true
	}
	_, err = os.Stat(target)
	return !errors.Is(err, fs.ErrNotExist) && !l.ours(target)
}

// changeLinks moves an emulator's links from the updates folder old to dir, links giving those a folder asks for.
// When it cannot, it puts old's back, so a caller that then keeps old in the config leaves no link it forgot.
func changeLinks(links func(dir string) extraLinks, old, dir string) error {
	err := links(dir).apply(old, dir)
	if err != nil {
		_ = links(old).apply(dir, old) // best effort: err is what failed
	}
	return err
}

// findExtras returns the folders of updates and DLC of s in dir, its subfolders included, the ones nearest to dir
// first, then in lexical order; read is false when dir cannot be read. It walks into no game folder, nor into
// hidden ones (a copy under way), but dir itself may be one: a DLC unpacked straight into it hides no other. Their
// paths are in dir as given, a link or not.
func findExtras(dir string, s systems.System) (found []systems.File, read bool) {
	if dir == "" {
		return nil, false
	}
	root, err := filepath.EvalSymlinks(dir) // WalkDir follows no link, dir included
	if err != nil {
		return nil, false
	}
	if _, err := os.ReadDir(root); err != nil {
		return nil, false
	}
	all, among := systems.All(), []systems.System{s}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil // an unreadable subfolder must not hide the others
		}
		if path != root && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		if len(systems.FolderCandidates(all, path)) == 0 {
			return nil
		}
		if f, err := systems.Recognise(among, path); err == nil && f.Kind != systems.KindGame {
			f.Path = filepath.Join(dir, strings.TrimPrefix(path, root))
			found = append(found, f)
		}
		if path == root {
			return nil
		}
		return filepath.SkipDir
	})
	depth := func(f systems.File) int { return strings.Count(f.Path, string(filepath.Separator)) }
	slices.SortStableFunc(found, func(a, b systems.File) int { return depth(a) - depth(b) })
	return found, true
}

// under reports whether path is dir or inside it; never for a dir "".
func under(path, dir string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
