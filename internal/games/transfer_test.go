package games

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
