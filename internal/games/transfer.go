package games

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/armcade-dev/armcade/internal/errs"
)

// Copied is where a game's files went: Path is the copy of the game's path, Files every copied file, Path first.
type Copied struct {
	Path  string   `json:"path"`
	Files []string `json:"files"`
}

// Transfer copies and moves games between folders the caller names. Free and Rename are injected, so tests fake a
// full disk and another file system.
type Transfer struct {
	Free     func(path string) (uint64, error)   // bytes a user may write on the file system holding path
	Rename   func(oldpath, newpath string) error // os.Rename; also names a copy's files once all are written
	Progress func(done int64)                    // bytes copied so far; may be nil
}

// tempPrefix starts the hidden name a file is copied to before it is renamed: games list skips hidden names, so a
// half copy is never listed, and the next copy into the folder removes what a killed one left.
const tempPrefix = ".armcade-copy-"

// chunk is how much is copied between two checks for cancellation and two progress reports.
const chunk = 4 << 20

// Copy copies every file of g into destdir, created when missing, keeping their names. Each goes to a hidden
// temporary name first; they are renamed only once all are copied, g's path last, so a game is listed whole or not
// at all. A cancelled or failed copy leaves nothing behind.
func (t Transfer) Copy(ctx context.Context, g Game, destdir string) (Copied, error) {
	if err := os.MkdirAll(destdir, 0o755); err != nil {
		return Copied{}, err
	}
	if err := removeStale(destdir); err != nil {
		return Copied{}, err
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
			_ = os.Remove(tmp) // best effort: the next copy into destdir removes what is left
		}
	}
	var done int64
	t.report(0)
	for i, src := range g.Files {
		tmp := filepath.Join(destdir, tempPrefix+filepath.Base(out.Files[i]))
		temps = append(temps, tmp)
		if err := t.copyFile(ctx, src, tmp, &done); err != nil {
			clean()
			return Copied{}, err
		}
	}
	// The game's own path last: until it appears, the copy is not a game.
	for i := len(temps) - 1; i >= 0; i-- {
		if err := t.Rename(temps[i], out.Files[i]); err != nil {
			clean()
			_ = Remove(Game{Files: out.Files[i+1:]}) // the names targets found free: ours, so a retry is not blocked
			return Copied{}, err
		}
	}
	return out, nil
}

// targets returns where g's files go in destdir, or already_exists for the first one that is there.
func targets(g Game, destdir string) (Copied, error) {
	out := Copied{Files: make([]string, len(g.Files))}
	for i, src := range g.Files {
		dst := filepath.Join(destdir, filepath.Base(src))
		if _, err := os.Lstat(dst); err == nil {
			return Copied{}, errs.New(errs.AlreadyExists, errs.Params{"path": dst}, dst+" already exists")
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
		return errs.New(errs.DiskLow, errs.Params{"path": destdir, "free": free, "needed": needed},
			fmt.Sprintf("%d MB free in %s, the game needs %d MB", free>>20, destdir, needed>>20))
	}
	return nil
}

// copyFile copies src to dst, synced to the disk, adding the bytes copied to done.
func (t Transfer) copyFile(ctx context.Context, src, dst string, done *int64) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	for {
		if ctx.Err() != nil {
			return errs.New(errs.Cancelled, nil, "cancelled")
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
		return errs.New(errs.Cancelled, nil, "cancelled")
	}
	if err := out.Sync(); err != nil {
		return err
	}
	// Flushing a big file to a slow card takes seconds: a SIGTERM meanwhile still cancels.
	if ctx.Err() != nil {
		return errs.New(errs.Cancelled, nil, "cancelled")
	}
	return nil
}

func (t Transfer) report(done int64) {
	if t.Progress != nil {
		t.Progress(done)
	}
}

// removeStale removes the temporary files a killed copy left in dir.
func removeStale(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tempPrefix) && e.Type().IsRegular() {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// Move moves every file of g into destdir, created when missing, keeping their names. On one file system the files
// are renamed, g's path last; across file systems they are copied (as Copy), checked by size, and only then removed
// from where they were, so a move that fails or is cancelled leaves the game where it was.
func (t Transfer) Move(ctx context.Context, g Game, destdir string) (Copied, error) {
	if err := os.MkdirAll(destdir, 0o755); err != nil {
		return Copied{}, err
	}
	out, err := targets(g, destdir)
	if err != nil {
		return Copied{}, err
	}
	var moved []int
	for i := len(g.Files) - 1; i >= 0; i-- { // the game's own path last
		err := t.Rename(g.Files[i], out.Files[i])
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
		return Copied{}, errs.New(errs.Cancelled, nil, "cancelled")
	}
	for i, src := range g.Files {
		a, errA := os.Stat(src)
		b, errB := os.Stat(out.Files[i])
		if err := errors.Join(errA, errB); err != nil || a.Size() != b.Size() {
			_ = Remove(Game{Files: out.Files}) // the sources are still there: drop the bad copy
			return Copied{}, errs.New(errs.IOFailed, errs.Params{"path": out.Files[i], "op": "copy"},
				"the copy of "+src+" differs in size")
		}
	}
	return out, Remove(g)
}

// Remove deletes every file of g, g's path first, so a game half removed is no longer listed. A file already gone
// is not an error.
func Remove(g Game) error {
	for _, f := range g.Files {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
