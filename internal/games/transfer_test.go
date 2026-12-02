package games

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// psxGame writes a BIN/CUE PlayStation game with its .sbi into a new folder and returns it recognised.
func psxGame(t *testing.T) Game {
	t.Helper()
	files := psxBinCue("g.bin")
	files["g.sbi"] = []byte("SBI")
	dir := tree(t, files)
	f, err := systems.Recognise(systems.All(), filepath.Join(dir, "g.cue"))
	if err != nil {
		t.Fatal(err)
	}
	return Of(f, systems.All())
}

// roomy is a Transfer onto a disk with room for anything.
func roomy() Transfer {
	return Transfer{Free: func(string) (uint64, error) { return 1 << 40, nil }, Rename: os.Rename}
}

// same reports whether the files at a and b hold the same bytes.
func same(t *testing.T, a, b string) bool {
	t.Helper()
	x, errA := os.ReadFile(a)
	y, errB := os.ReadFile(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func TestCopyCopiesEveryFileOfTheGame(t *testing.T) {
	g := psxGame(t)
	dest := filepath.Join(t.TempDir(), "ROMs", "psx") // not there yet
	var last int64
	tr := roomy()
	tr.Progress = func(done int64) { last = done }
	got, err := tr.Copy(t.Context(), g, dest)
	if err != nil {
		t.Fatal(err)
	}
	want := Copied{Path: filepath.Join(dest, "g.cue"),
		Files: []string{filepath.Join(dest, "g.cue"), filepath.Join(dest, "g.bin"), filepath.Join(dest, "g.sbi")}}
	if got.Path != want.Path || !slices.Equal(got.Files, want.Files) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	for i, f := range g.Files {
		if !same(t, f, want.Files[i]) {
			t.Errorf("%s is not a copy of %s", want.Files[i], f)
		}
	}
	if last != g.Size {
		t.Errorf("progress ended at %d, want %d", last, g.Size)
	}
	if n := names(t, dest); len(n) != 3 {
		t.Errorf("dest holds %v, want the three files only", n)
	}
}

func TestCopyIntoItsOwnFolderIsAlreadyExists(t *testing.T) {
	g := psxGame(t)
	before, _ := os.ReadFile(g.Path)
	_, err := roomy().Copy(t.Context(), g, filepath.Dir(g.Path))
	e, ok := errors.AsType[*errs.Error](err)
	if !ok || e.Code != errs.AlreadyExists || e.Params["path"] != g.Path {
		t.Fatalf("got %v, want already_exists for %s", err, g.Path)
	}
	if after, _ := os.ReadFile(g.Path); !bytes.Equal(before, after) || len(names(t, filepath.Dir(g.Path))) != 3 {
		t.Error("the source changed")
	}
}

func TestCopyWithoutRoomIsDiskLow(t *testing.T) {
	g := psxGame(t)
	dest := t.TempDir()
	tr := roomy()
	tr.Free = func(string) (uint64, error) { return uint64(g.Size - 1), nil }
	_, err := tr.Copy(t.Context(), g, dest)
	e, ok := errors.AsType[*errs.Error](err)
	if !ok || e.Code != errs.DiskLow || e.Params["needed"] != g.Size || e.Params["free"] != uint64(g.Size-1) {
		t.Fatalf("got %v, want disk_low", err)
	}
	if n := names(t, dest); len(n) != 0 {
		t.Errorf("dest holds %v", n)
	}
}

func TestCopyCancelledLeavesNothing(t *testing.T) {
	g := psxGame(t)
	dest := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	tr := roomy()
	tr.Progress = func(int64) { cancel() }
	_, err := tr.Copy(ctx, g, dest)
	if errs.CodeOf(err) != errs.Cancelled {
		t.Fatalf("got %v, want cancelled", err)
	}
	if n := names(t, dest); len(n) != 0 {
		t.Errorf("dest holds %v after a cancelled copy", n)
	}
}

func TestCopyRemovesStaleTemporaryFiles(t *testing.T) {
	g := psxGame(t)
	dest := t.TempDir()
	stale := filepath.Join(dest, ".armcade-copy-old.bin")
	if err := os.WriteFile(stale, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := roomy().Copy(t.Context(), g, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stale temporary file still there: %v", err)
	}
}

func TestCopyIntoAFileFails(t *testing.T) {
	g := psxGame(t)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := roomy().Copy(t.Context(), g, file); !errors.As(err, new(*fs.PathError)) {
		t.Errorf("got %v, want a path error (io_failed)", err)
	}
}

// otherFileSystem is a Transfer moving to another file system: a game's renames fail, while a copy's own renames,
// within its folder, work.
func otherFileSystem() Transfer {
	tr := roomy()
	tr.Rename = func(oldpath, newpath string) error {
		if strings.HasPrefix(filepath.Base(oldpath), tempPrefix) {
			return os.Rename(oldpath, newpath)
		}
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EXDEV}
	}
	return tr
}

// contents reads every file of g.
func contents(t *testing.T, g Game) [][]byte {
	t.Helper()
	var out [][]byte
	for _, f := range g.Files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, b)
	}
	return out
}

func gone(paths []string) bool {
	for _, p := range paths {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
	}
	return true
}

func TestMoveRenamesOnOneFileSystem(t *testing.T) {
	g := psxGame(t)
	before := contents(t, g)
	dest := filepath.Join(t.TempDir(), "psx")
	got, err := roomy().Move(t.Context(), g, dest)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != filepath.Join(dest, "g.cue") || len(got.Files) != 3 || !gone(g.Files) {
		t.Fatalf("got %+v; sources gone: %v", got, gone(g.Files))
	}
	for i, f := range got.Files {
		if b, _ := os.ReadFile(f); !bytes.Equal(b, before[i]) {
			t.Errorf("%s differs from its source", f)
		}
	}
}

func TestMoveAcrossFileSystemsCopiesThenRemoves(t *testing.T) {
	g := psxGame(t)
	before := contents(t, g)
	dest := t.TempDir()
	got, err := otherFileSystem().Move(t.Context(), g, dest)
	if err != nil {
		t.Fatal(err)
	}
	if !gone(g.Files) || len(got.Files) != 3 {
		t.Fatalf("got %+v; sources gone: %v", got, gone(g.Files))
	}
	for i, f := range got.Files {
		if b, _ := os.ReadFile(f); !bytes.Equal(b, before[i]) {
			t.Errorf("%s differs from its source", f)
		}
	}
}

func TestMoveAcrossFileSystemsWithoutRoomKeepsTheSource(t *testing.T) {
	g := psxGame(t)
	before := contents(t, g)
	tr := otherFileSystem()
	tr.Free = func(string) (uint64, error) { return 0, nil }
	if _, err := tr.Move(t.Context(), g, t.TempDir()); errs.CodeOf(err) != errs.DiskLow {
		t.Fatalf("got %v, want disk_low", err)
	}
	if after := contents(t, g); !slices.EqualFunc(before, after, bytes.Equal) {
		t.Error("the source changed")
	}
}

func TestMoveAcrossFileSystemsCancelledKeepsTheSource(t *testing.T) {
	g := psxGame(t)
	before := contents(t, g)
	dest := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	tr := otherFileSystem()
	tr.Progress = func(done int64) {
		if done > 0 {
			cancel()
		}
	}
	if _, err := tr.Move(ctx, g, dest); errs.CodeOf(err) != errs.Cancelled {
		t.Fatalf("got %v, want cancelled", err)
	}
	if after := contents(t, g); !slices.EqualFunc(before, after, bytes.Equal) || len(names(t, dest)) != 0 {
		t.Errorf("source changed or dest holds %v", names(t, dest))
	}
}

func TestRemoveDeletesEveryFileOfTheGame(t *testing.T) {
	g := psxGame(t)
	if err := Remove(g); err != nil || !gone(g.Files) {
		t.Fatalf("got %v; files gone: %v", err, gone(g.Files))
	}
	if err := Remove(g); err != nil {
		t.Errorf("removing it again: %v", err)
	}
}

func TestMoveCancelledOnceTheCopyIsDoneKeepsTheSource(t *testing.T) {
	g := psxGame(t)
	before := contents(t, g)
	dest := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	tr := roomy()
	tr.Rename = func(oldpath, newpath string) error {
		if !strings.HasPrefix(filepath.Base(oldpath), tempPrefix) {
			return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EXDEV}
		}
		cancel() // SIGTERM while the copy finishes (its last sync, its renames)
		return os.Rename(oldpath, newpath)
	}
	if _, err := tr.Move(ctx, g, dest); errs.CodeOf(err) != errs.Cancelled {
		t.Fatalf("got %v, want cancelled", err)
	}
	if after := contents(t, g); !slices.EqualFunc(before, after, bytes.Equal) || len(names(t, dest)) != 0 {
		t.Errorf("source changed or dest holds %v", names(t, dest))
	}
}

func TestCopyFailingToRenameLeavesNothing(t *testing.T) {
	g := psxGame(t)
	dest := t.TempDir()
	tr := roomy()
	renames := 0
	tr.Rename = func(oldpath, newpath string) error {
		if renames++; renames == 2 {
			return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EIO}
		}
		return os.Rename(oldpath, newpath)
	}
	if _, err := tr.Copy(t.Context(), g, dest); err == nil {
		t.Fatal("want the rename's error")
	}
	if n := names(t, dest); len(n) != 0 {
		t.Errorf("dest holds %v: a retry would be already_exists", n)
	}
	if _, err := roomy().Copy(t.Context(), g, dest); err != nil {
		t.Errorf("a retry: %v", err)
	}
}
