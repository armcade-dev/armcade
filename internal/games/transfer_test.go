package games

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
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
	out := make([]string, 0, len(entries))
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

func TestCopyOfAnUpdateSaysItsKindAndBase(t *testing.T) {
	dir := tree(t, map[string][]byte{"MK8D v3.nsp": systemstest.SwitchGame("0100152000022800")})
	f, err := systems.Recognise(systems.All(), filepath.Join(dir, "MK8D v3.nsp"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := roomy().Copy(t.Context(), Of(f, systems.All()), filepath.Join(dir, "copy"))
	if err != nil || got.Kind != systems.KindUpdate || got.Base != "switch:"+mk8 {
		t.Errorf("got %+v, %v; want kind update, base switch:%s", got, err, mk8)
	}
}

func TestCopyIntoItsOwnFolderIsAlreadyExists(t *testing.T) {
	g := psxGame(t)
	before, _ := os.ReadFile(g.Path)
	_, err := roomy().Copy(t.Context(), g, filepath.Dir(g.Path))
	e, ok := errors.AsType[*errs.Error](err)
	if !ok || e.Code != errs.CodeAlreadyExists || e.Params["path"] != g.Path {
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
	if !ok || e.Code != errs.CodeDiskLow || e.Params["needed"] != g.Size || e.Params["free"] != uint64(g.Size-1) {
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
	if errs.CodeOf(err) != errs.CodeCancelled {
		t.Fatalf("got %v, want cancelled", err)
	}
	if n := names(t, dest); len(n) != 0 {
		t.Errorf("dest holds %v after a cancelled copy", n)
	}
}

func TestCopyRemovesOnlyTheTemporaryFilesOfCopiesGone(t *testing.T) {
	g := psxGame(t)
	dest := t.TempDir()
	stale := map[string]bool{
		".armcade-copy-old.bin":                         true,  // an older armcade's
		".armcade-copy-2147483647-0":                    true,  // a process that is no more
		fmt.Sprintf(".armcade-copy-%d-0", os.Getppid()): false, // a copy still running: go test's parent lives
	}
	for name := range stale {
		if err := os.WriteFile(filepath.Join(dest, name), []byte("half"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := roomy().Copy(t.Context(), g, dest); err != nil {
		t.Fatal(err)
	}
	for name, gone := range stale {
		if _, err := os.Stat(filepath.Join(dest, name)); errors.Is(err, fs.ErrNotExist) != gone {
			t.Errorf("%s: gone %v, want %v", name, !gone, gone)
		}
	}
}

func TestCopyNamesItsTemporaryFilesShort(t *testing.T) {
	src := t.TempDir()
	long := filepath.Join(src, strings.Repeat("n", 250)+".iso") // 254 characters: a prefix would pass 255
	if err := os.WriteFile(long, []byte("game"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := roomy().Copy(t.Context(), Game{Path: long, Files: []string{long}, Size: 4}, t.TempDir())
	if err != nil || out.Path != filepath.Join(filepath.Dir(out.Path), filepath.Base(long)) {
		t.Errorf("got %+v, %v", out, err)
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
	out := make([][]byte, 0, len(g.Files))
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
	if _, err := tr.Move(t.Context(), g, t.TempDir()); errs.CodeOf(err) != errs.CodeDiskLow {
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
	if _, err := tr.Move(ctx, g, dest); errs.CodeOf(err) != errs.CodeCancelled {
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
	if _, err := tr.Move(ctx, g, dest); errs.CodeOf(err) != errs.CodeCancelled {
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

// folderGame writes a folder game (the folders system of games_test.go) and returns it recognised.
func folderGame(t *testing.T) Game {
	t.Helper()
	root := tree(t, map[string][]byte{
		"Blur/GAME/ID.TXT":           []byte("BLUS30187"),
		"Blur/PS3_GAME/USRDIR/a.pak": bytes.Repeat([]byte("x"), 5000),
		"Blur/PS3_GAME/ICON0.PNG":    []byte("png"),
	})
	f, err := systems.Recognise([]systems.System{folders{}}, filepath.Join(root, "Blur"))
	if err != nil {
		t.Fatal(err)
	}
	return Of(f, []systems.System{folders{}})
}

// sameTree reports whether the regular files under a and b are the same, by relative path and content.
func sameTree(t *testing.T, a, b string) bool {
	t.Helper()
	read := func(root string) map[string]string {
		out := map[string]string{}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				rel, _ := filepath.Rel(root, path)
				data, _ := os.ReadFile(path)
				out[rel] = string(data)
			}
			return nil
		})
		return out
	}
	x, y := read(a), read(b)
	return len(x) == 3 && maps.Equal(x, y)
}

func TestCopyAFolderGame(t *testing.T) {
	g := folderGame(t)
	dest := t.TempDir()
	var last int64
	tr := roomy()
	tr.Progress = func(done int64) { last = done }
	got, err := tr.Copy(t.Context(), g, dest)
	want := filepath.Join(dest, "Blur")
	if err != nil || got.Path != want || !slices.Equal(got.Files, []string{want}) {
		t.Fatalf("got %+v, %v; want %s", got, err, want)
	}
	if !sameTree(t, g.Path, want) || last != g.Size || !slices.Equal(names(t, dest), []string{"Blur"}) {
		t.Errorf("tree differs, progress %d of %d, or dest holds %v", last, g.Size, names(t, dest))
	}
}

func TestCopyAFolderGameCancelledLeavesNothing(t *testing.T) {
	g := folderGame(t)
	dest := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	tr := roomy()
	tr.Progress = func(done int64) {
		if done > 0 {
			cancel()
		}
	}
	if _, err := tr.Copy(ctx, g, dest); errs.CodeOf(err) != errs.CodeCancelled {
		t.Fatalf("got %v, want cancelled", err)
	}
	if n := names(t, dest); len(n) != 0 {
		t.Errorf("dest holds %v", n)
	}
}

func TestMoveAFolderGameOnOneFileSystem(t *testing.T) {
	g := folderGame(t)
	before := t.TempDir()
	if _, err := roomy().Copy(t.Context(), g, before); err != nil { // a reference copy to compare with
		t.Fatal(err)
	}
	got, err := roomy().Move(t.Context(), g, filepath.Join(t.TempDir(), "ps3"))
	if err != nil || !gone(g.Files) || !sameTree(t, filepath.Join(before, "Blur"), got.Path) {
		t.Errorf("got %+v, %v; source gone %v", got, err, gone(g.Files))
	}
}

func TestMoveAFolderGameAcrossFileSystems(t *testing.T) {
	g := folderGame(t)
	before := t.TempDir()
	if _, err := roomy().Copy(t.Context(), g, before); err != nil {
		t.Fatal(err)
	}
	got, err := otherFileSystem().Move(t.Context(), g, t.TempDir())
	if err != nil || !gone(g.Files) || !sameTree(t, filepath.Join(before, "Blur"), got.Path) {
		t.Errorf("got %+v, %v; source gone %v", got, err, gone(g.Files))
	}
}

func TestMoveAFolderGameCancelledKeepsTheSource(t *testing.T) {
	g := folderGame(t)
	before := t.TempDir()
	if _, err := roomy().Copy(t.Context(), g, before); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	tr := otherFileSystem()
	tr.Progress = func(done int64) {
		if done > 0 {
			cancel()
		}
	}
	if _, err := tr.Move(ctx, g, dest); errs.CodeOf(err) != errs.CodeCancelled {
		t.Fatalf("got %v, want cancelled", err)
	}
	if !sameTree(t, filepath.Join(before, "Blur"), g.Path) || len(names(t, dest)) != 0 {
		t.Errorf("source changed or dest holds %v", names(t, dest))
	}
}

func TestRemoveAFolderGame(t *testing.T) {
	g := folderGame(t)
	if err := Remove(g); err != nil || !gone(g.Files) {
		t.Errorf("got %v; gone %v", err, gone(g.Files))
	}
}

func TestAGameNeverHoldsAFolderACueNames(t *testing.T) {
	files := psxBinCue("g.bin")
	files["g.cue"] = append(files["g.cue"], []byte("FILE \"..\" BINARY\n  TRACK 02 AUDIO\n    INDEX 01 00:00:00\n")...)
	root := tree(t, map[string][]byte{"other/keep.txt": []byte("keep")})
	dir := filepath.Join(root, "psx")
	for name, data := range files {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := systems.Recognise(systems.All(), filepath.Join(dir, "g.cue"))
	if err != nil {
		t.Fatal(err)
	}
	g := Of(f, systems.All())
	if want := []string{filepath.Join(dir, "g.cue"), filepath.Join(dir, "g.bin")}; !slices.Equal(g.Files, want) {
		t.Errorf("files %v, want %v", g.Files, want)
	}
	if err := Remove(g); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "other", "keep.txt")); err != nil {
		t.Errorf("removing the game removed a folder its .cue names: %v", err)
	}
}

func TestCopyOrMoveIntoTheGameItselfIsRefused(t *testing.T) {
	g := folderGame(t)
	inside := filepath.Join(g.Path, "PS3_GAME", "copy")
	for name, op := range map[string]func() (Copied, error){
		"copy": func() (Copied, error) { return roomy().Copy(t.Context(), g, inside) },
		"move": func() (Copied, error) { return roomy().Move(t.Context(), g, inside) },
	} {
		if _, err := op(); errs.CodeOf(err) != errs.CodeUsage {
			t.Errorf("%s: got %v, want usage", name, err)
		}
		if _, err := os.Stat(inside); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s created %s inside the game", name, inside)
		}
	}
}

func TestCheckWholeRefusesAFolderHoldingOtherGames(t *testing.T) {
	among := []systems.System{systems.Switch{}, folders{}}
	root := tree(t, map[string][]byte{
		"ps3/GAME/ID.TXT":         []byte("BLUS30187"), // a dump unpacked into the system's folder
		"ps3/Blur/GAME/ID.TXT":    []byte("BLES00759"),
		"alone/GAME/ID.TXT":       []byte("BCES00611"),
		"alone/PS3_GAME/data.bin": []byte("data"),
		"nsp/GAME/ID.TXT":         []byte("BCUS98208"),
		"nsp/deep/Mario.nsp":      nil,
	})
	for name, want := range map[string]errs.Code{"ps3": errs.CodeHoldsGames, "nsp": errs.CodeHoldsGames, "alone": ""} {
		f, err := systems.Recognise(among, filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := errs.CodeOf(CheckWhole(Of(f, among), among)); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}
