package retroachievements

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/systems"
)

// HashCache keeps each game's hash in a file of its own, Dir/<paths.GameFileName(path)>.ra, holding the hash and a
// newline, whose mtime is copied from the game's data file: the hash holds while both mtimes are equal. Anything
// else (missing, unreadable, not a hash, another mtime) only means hashing the game again, so a cache that cannot be
// read or written fails nothing.
type HashCache struct {
	Dir string // paths.Dirs.Cache()/retroachievements/hashes
}

func (c HashCache) file(path string) string {
	return filepath.Join(c.Dir, paths.GameFileName(path)+".ra")
}

// Hash returns the hash of f, from the cache while its data file is unchanged, else from HashGame, then cached.
// A disc set's is its first disc's, hashed and cached as that disc: what emulators send for its playlist, which
// may not be written yet.
func (c HashCache) Hash(f systems.File) (string, error) {
	if len(f.Discs) > 0 {
		f = f.Discs[0]
	}
	file := c.file(f.Path)
	mtime, known := dataMTime(f) // read before hashing: a file changed meanwhile is a miss next time
	if known {
		if h, ok := readHash(file, mtime); ok {
			return h, nil
		}
	}
	h, err := HashGame(f.System, f.Path)
	if err != nil {
		return "", err
	}
	if known {
		writeHash(file, h, mtime)
	}
	return h, nil
}

// Forget removes the hash cached for the game at path, if any: it moved or is gone.
func (c HashCache) Forget(path string) { _ = os.Remove(c.file(path)) }

// dataMTime returns the mtime of f's data file, the largest of its path and parts: a .cue's data track, a .gdi's
// track03.bin, the file itself for a CHD, ISO or archive. known is false when none of them can be read.
func dataMTime(f systems.File) (mtime time.Time, known bool) {
	var size int64 = -1
	for _, p := range append([]string{f.Path}, f.Parts...) {
		info, err := os.Stat(p)
		if err != nil { // a part may be missing
			continue
		}
		if info.Size() > size {
			size, mtime, known = info.Size(), info.ModTime(), true
		}
	}
	return mtime, known
}

func readHash(file string, mtime time.Time) (string, bool) {
	info, err := os.Stat(file)
	if err != nil || !info.ModTime().Equal(mtime) {
		return "", false
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	h := strings.TrimSuffix(string(b), "\n")
	if _, err := hex.DecodeString(h); err != nil || len(h) != 32 {
		return "", false
	}
	return h, true
}

// writeHash caches h with mtime; a failure is ignored, as the game is only hashed again.
func writeHash(file, h string, mtime time.Time) {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return
	}
	if err := os.WriteFile(file, []byte(h+"\n"), 0o644); err != nil {
		return
	}
	_ = os.Chtimes(file, mtime, mtime)
}
