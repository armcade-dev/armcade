package games

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Copied is where a game's files went: Path is the copy of the game's path, Files every copied file, Path first.
// Kind and Base are the game's.
type Copied struct {
	Path  string       `json:"path"`
	Kind  systems.Kind `json:"kind"`
	Base  string       `json:"base,omitempty"`
	Files []string     `json:"files"`
}

// Transfer copies and moves games between folders the caller names. Free and Rename are injected, so tests fake a
// full disk and another file system.
type Transfer struct {
	Free     func(path string) (uint64, error)   // bytes a user may write on the file system holding path
	Rename   func(oldpath, newpath string) error // os.Rename; also names a copy's files once all are written
	Progress func(done int64)                    // bytes copied so far; may be nil
}

// tempPrefix starts the hidden name a file is copied to before it is renamed, followed by the copying process's ID
// and the file's index (".armcade-copy-4242-0", short whatever the game's names): games list skips hidden names, so
// a half copy is never listed, and the next copy into the folder removes what a killed one left, sparing a copy
// still running.
const tempPrefix = ".armcade-copy-"

// chunk is how much is copied between two checks for cancellation and two progress reports.
const chunk = 4 << 20

// Copy copies every file of g into destdir, created when missing, keeping their names. Each goes to a hidden
// temporary name first; they are renamed only once all are copied, g's path last, so a game is listed whole or not
// at all. A cancelled or failed copy leaves nothing behind.
//
// A 3DS update's or DLC's CIA is copied unpacked, as Azahar installs it: a folder of the CIA's name holding its TMD
// and contents, which Azahar reads through a link (see the azahar adapter), where it reads no CIA.
func (t Transfer) Copy(ctx context.Context, g Game, destdir string) (Copied, error) {
	if err := outside(g, destdir); err != nil {
		return Copied{}, err
	}
	if err := os.MkdirAll(destdir, 0o755); err != nil {
		return Copied{}, err
	}
	if err := removeStale(destdir); err != nil {
		return Copied{}, err
	}
	if systems.N3DSUnpacksCIA(g.System, g.Kind, g.Path) {
		return t.unpack(ctx, g, destdir)
	}
	out, err := targets(g, destdir)
	if err != nil {
		return Copied{}, err
	}
	if err := t.room(destdir, g.Size); err != nil {
		return Copied{}, err
	}

	var temps []string
	clean := func() {
		for _, tmp := range temps {
			_ = os.RemoveAll(tmp) // best effort: the next copy into destdir removes what is left
		}
	}
	var done int64
	t.report(0)
	for i, src := range g.Files {
		tmp := filepath.Join(destdir, fmt.Sprintf("%s%d-%d", tempPrefix, os.Getpid(), i))
		temps = append(temps, tmp)
		if err := t.copyEntry(ctx, src, tmp, &done); err != nil {
			clean()
			return Copied{}, err
		}
	}
	// The game's own path last: until it appears, the copy is not a game.
	for i, temp := range slices.Backward(temps) {
		if err := t.Rename(temp, out.Files[i]); err != nil {
			clean()
			_ = Remove(Game{Files: out.Files[i+1:]}) // the names targets found free: ours, so a retry is not blocked
			return Copied{}, err
		}
	}
	return out, nil
}

// unpack writes the title the CIA g installs into a folder of its name in destdir, through a hidden temporary
// folder renamed once whole (as Copy). Each content is checked for its size as it is cut from the CIA.
func (t Transfer) unpack(ctx context.Context, g Game, destdir string) (Copied, error) {
	files, err := systems.N3DSUnpack(g.Path)
	if err != nil {
		return Copied{}, err
	}
	dst := filepath.Join(destdir, systems.N3DSTitleUnpacked(g.Path))
	if _, err := os.Lstat(dst); err == nil {
		return Copied{}, errs.New(errs.CodeAlreadyExists, errs.Params{"path": dst}, dst+" already exists")
	}
	var size int64
	for _, f := range files {
		size += f.Size + int64(len(f.Data))
	}
	if err := t.room(destdir, size); err != nil {
		return Copied{}, err
	}
	tmp := filepath.Join(destdir, fmt.Sprintf("%s%d-0", tempPrefix, os.Getpid()))
	if err := t.unpackTo(ctx, g.Path, files, tmp); err != nil {
		_ = os.RemoveAll(tmp) // best effort: the next copy into destdir removes what is left
		return Copied{}, err
	}
	if err := t.Rename(tmp, dst); err != nil {
		_ = os.RemoveAll(tmp)
		return Copied{}, err
	}
	return Copied{Path: dst, Kind: g.Kind, Base: g.Base, Files: []string{dst}}, nil
}

// unpackTo writes files, cut from the CIA at src, under dir.
func (t Transfer) unpackTo(ctx context.Context, src string, files []systems.N3DSContentRange, dir string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only
	var done int64
	t.report(0)
	for _, f := range files {
		path := filepath.Join(dir, f.Path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		var r io.Reader = io.NewSectionReader(in, f.Offset, f.Size)
		want := f.Size
		if f.Data != nil {
			r, want = bytes.NewReader(f.Data), int64(len(f.Data))
		}
		before := done
		if err := t.copyFrom(ctx, r, path, &done); err != nil {
			return err
		}
		if done-before != want { // the CIA shrank since it was read
			return errs.New(errs.CodeIOFailed, errs.Params{"path": path, "op": "copy"}, src+" ends before its content")
		}
	}
	return nil
}

// targets returns where g's files go in destdir, or already_exists for the first one that is there.
func targets(g Game, destdir string) (Copied, error) {
	out := Copied{Kind: g.Kind, Base: g.Base, Files: make([]string, len(g.Files))}
	for i, src := range g.Files {
		dst := filepath.Join(destdir, filepath.Base(src))
		if _, err := os.Lstat(dst); err == nil {
			return Copied{}, errs.New(errs.CodeAlreadyExists, errs.Params{"path": dst}, dst+" already exists")
		}
		out.Files[i] = dst
	}
	out.Path = out.Files[0]
	return out, nil
}

// room returns disk_low when destdir's file system has less than needed bytes free.
func (t Transfer) room(destdir string, needed int64) error {
	free, err := t.Free(destdir)
	if err != nil {
		return err
	}
	if free < uint64(needed) {
		return errs.New(errs.CodeDiskLow, errs.Params{"path": destdir, "free": free, "needed": needed},
			fmt.Sprintf("%d MB free in %s, the game needs %d MB", free>>20, destdir, needed>>20))
	}
	return nil
}

// copyFile copies src to dst, synced to the disk, adding the bytes copied to done.
func (t Transfer) copyFile(ctx context.Context, src, dst string, done *int64) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only
	return t.copyFrom(ctx, in, dst, done)
}

// copyFrom copies what in holds to dst, synced to the disk, adding the bytes copied to done.
func (t Transfer) copyFrom(ctx context.Context, in io.Reader, dst string, done *int64) (err error) {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	for {
		if ctx.Err() != nil {
			return errs.New(errs.CodeCancelled, nil, "cancelled")
		}
		n, err := io.CopyN(out, in, chunk)
		*done += n
		t.report(*done)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return errs.New(errs.CodeCancelled, nil, "cancelled")
	}
	if err := out.Sync(); err != nil {
		return err
	}
	// Flushing a big file to a slow card takes seconds: a SIGTERM meanwhile still cancels.
	if ctx.Err() != nil {
		return errs.New(errs.CodeCancelled, nil, "cancelled")
	}
	return nil
}

func (t Transfer) report(done int64) {
	if t.Progress != nil {
		t.Progress(done)
	}
}

// removeStale removes the temporary files a killed copy left in dir: those of a process that is no more.
func removeStale(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if isStale(e.Name()) && (e.Type().IsRegular() || e.IsDir()) {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// isStale tells whether name is a temporary file whose copy is gone: its process is not running, or it has no
// process ID (an older armcade's).
func isStale(name string) bool {
	rest, ok := strings.CutPrefix(name, tempPrefix)
	if !ok {
		return false
	}
	pid, err := strconv.Atoi(strings.SplitN(rest, "-", 2)[0])
	return err != nil || pid <= 0 || errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// Move moves every file of g into destdir, created when missing, keeping their names. On one file system the files
// are renamed, g's path last; across file systems they are copied (as Copy), checked by size, and only then removed
// from where they were, so a move that fails or is cancelled leaves the game where it was. A 3DS CIA is unpacked
// (as Copy), then removed.
func (t Transfer) Move(ctx context.Context, g Game, destdir string) (Copied, error) {
	if err := outside(g, destdir); err != nil {
		return Copied{}, err
	}
	if systems.N3DSUnpacksCIA(g.System, g.Kind, g.Path) {
		out, err := t.Copy(ctx, g, destdir)
		if err != nil {
			return Copied{}, err
		}
		return out, Remove(g)
	}
	if err := os.MkdirAll(destdir, 0o755); err != nil {
		return Copied{}, err
	}
	out, err := targets(g, destdir)
	if err != nil {
		return Copied{}, err
	}
	var moved []int
	for i, file := range slices.Backward(g.Files) { // the game's own path last
		err := t.Rename(file, out.Files[i])
		if err == nil {
			moved = append(moved, i)
			continue
		}
		for _, j := range moved { // put back what was moved: the game stays whole where it was
			_ = t.Rename(out.Files[j], g.Files[j])
		}
		if len(moved) == 0 && errors.Is(err, syscall.EXDEV) {
			return t.moveByCopy(ctx, g, destdir)
		}
		return Copied{}, err
	}
	t.report(g.Size)
	return out, nil
}

// moveByCopy moves g to another file system: a copy, checked file by file against its source's size, then the
// sources removed.
func (t Transfer) moveByCopy(ctx context.Context, g Game, destdir string) (Copied, error) {
	out, err := t.Copy(ctx, g, destdir)
	if err != nil {
		return Copied{}, err
	}
	if ctx.Err() != nil { // stopped while the copy finished: the game stays where it was
		_ = Remove(Game{Files: out.Files})
		return Copied{}, errs.New(errs.CodeCancelled, nil, "cancelled")
	}
	for i, src := range g.Files {
		a, errA := entrySize(src)
		b, errB := entrySize(out.Files[i])
		if err := errors.Join(errA, errB); err != nil || a != b {
			_ = Remove(Game{Files: out.Files}) // the sources are still there: drop the bad copy
			return Copied{}, errs.New(errs.CodeIOFailed, errs.Params{"path": out.Files[i], "op": "copy"},
				"the copy of "+src+" differs in size")
		}
	}
	return out, Remove(g)
}

// Remove deletes every file of g, g's path first, so a game half removed is no longer listed; a folder game goes
// with its tree, and only a folder game: any other entry is removed as a file. A file already gone is not an
// error.
func Remove(g Game) error {
	if isFolderGame(g) {
		return os.RemoveAll(g.Files[0])
	}
	for _, f := range g.Files {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// copyEntry copies src to dst: a file, or a folder game's tree.
func (t Transfer) copyEntry(ctx context.Context, src, dst string, done *int64) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return t.copyFile(ctx, src, dst, done)
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err // a folder game copied in part is no copy: stop
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type().IsRegular():
			return t.copyFile(ctx, path, target, done)
		}
		return nil // links and devices are no part of a game dump
	})
}

// entrySize returns the bytes of a file, or of a folder's tree.
func entrySize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if info.IsDir() {
		return treeSize(path), nil
	}
	return info.Size(), nil
}

// CheckWhole refuses a folder game that holds other games: a dump unpacked straight into ROMs/ps3 next to other
// dumps is a game by its marker, but copying, moving or removing it would take the others along. It looks for
// another game folder (a marker of a system among) or a file a system takes by name, anywhere in the tree. In an
// update's or DLC's folder, whose data may have such a name (a .BIN), a file of another system must also read as a
// game; an installed 3DS title's contents (content/*.app) are its own.
func CheckWhole(g Game, among []systems.System) error {
	if !isFolderGame(g) {
		return nil
	}
	holds := func(inner string) error {
		return errs.New(errs.CodeHoldsGames, errs.Params{"path": g.Path, "game": inner},
			g.Path+" holds another game, "+inner+": move or remove them one by one")
	}
	own := func(path string) bool {
		if g.Kind == systems.KindGame {
			return false
		}
		if slices.Contains(systems.Candidates(among, path), g.System) {
			rel, err := filepath.Rel(g.Path, path)
			return err == nil && g.System == systems.N3DSID && strings.EqualFold(filepath.Ext(path), ".app") &&
				strings.HasPrefix(strings.ToLower(rel), "content"+string(filepath.Separator))
		}
		_, err := systems.Recognise(among, path)
		return errs.CodeOf(err) == errs.CodeGameUnknown // one that cannot be read may be a game
	}
	return filepath.WalkDir(g.Path, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil || path == g.Path:
			return err
		case d.IsDir() && len(systems.FolderCandidates(among, path)) > 0:
			return holds(path)
		case d.Type().IsRegular() && len(systems.Candidates(among, path)) > 0 && !own(path):
			return holds(path)
		}
		return nil
	})
}

// isFolderGame reports whether g is a folder game: the folder is its only file.
func isFolderGame(g Game) bool {
	if len(g.Files) != 1 {
		return false
	}
	info, err := os.Stat(g.Files[0])
	return err == nil && info.IsDir()
}

// outside refuses a destdir that is a folder game itself or inside it: the copy would copy itself again and again.
func outside(g Game, destdir string) error {
	if !isFolderGame(g) {
		return nil
	}
	dest, err := filepath.Abs(destdir)
	if err != nil {
		return err
	}
	if dest == g.Path || strings.HasPrefix(dest, g.Path+string(filepath.Separator)) {
		return errs.UsageOf(destdir + " is inside the game " + g.Path)
	}
	return nil
}
