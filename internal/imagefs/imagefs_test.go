package imagefs_test

import (
	"errors"
	"io"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/armcade-dev/armcade/internal/imagefs"
)

var errDamaged = errors.New("damaged")

// image is "hello" and "world", in a tree whose directories are told apart by their offset.
func image() *imagefs.FS {
	dirs := map[int64][]imagefs.Entry{
		0: {{Name: "Hello.TXT", Size: 5}, {Name: "DIR", Offset: 1, Dir: true}, {Name: "cut", Offset: 5, Size: 100},
			{Name: "LOOP", Offset: 2, Size: 1, Dir: true}, {Name: "BAD", Offset: 3, Dir: true},
			{Name: "DEEP", Offset: 100, Size: 1, Dir: true}},
		1: {{Name: "world", Offset: 5, Size: 5}, {Name: "WORLD", Size: 1}, {Name: ".."}, {Name: "a/b"}, {Name: ""},
			{Name: "ſ", Size: 1}, {Name: "s", Size: 1}},
		2: {{Name: "A", Offset: 2, Size: 1, Dir: true}, {Name: "B", Offset: 2, Size: 1, Dir: true},
			{Name: "ROOT", Size: 1, Dir: true}, {Name: "SUB", Offset: 4, Size: 1, Dir: true}},
		4: {{Name: "UP", Offset: 2, Size: 1, Dir: true}, {Name: "file", Size: 5}},
		3: {{Name: "read", Size: 5}},
	}
	return &imagefs.FS{R: strings.NewReader("helloworld"), Root: imagefs.Entry{Dir: true},
		List: func(d imagefs.Entry) ([]imagefs.Entry, error) {
			if d.Offset == 3 {
				return slices.Clone(dirs[3]), errDamaged
			}
			if d.Offset >= 100 { // each holds another
				return []imagefs.Entry{{Name: "D", Offset: d.Offset + 1, Size: 1, Dir: true}}, nil
			}
			return slices.Clone(dirs[d.Offset]), nil
		}}
}

func TestFS(t *testing.T) {
	im := image()
	sub, err := fs.Sub(im, "DIR")
	if err != nil {
		t.Fatal(err)
	}
	if err := fstest.TestFS(sub, "world"); err != nil {
		t.Error(err)
	}
	for name, want := range map[string]string{"hello.txt": "hello", "dir/WORLD": "world", "BAD/read": "hello"} {
		if got, err := fs.ReadFile(im, name); err != nil || string(got) != want {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
	for name, want := range map[string]error{"nope": fs.ErrNotExist, "hello.txt/x": fs.ErrNotExist,
		"/hello.txt": fs.ErrInvalid, "../x": fs.ErrInvalid, "BAD/nope": errDamaged} {
		var pathErr *fs.PathError
		if _, err := im.Open(name); !errors.Is(err, want) || !errors.As(err, &pathErr) {
			t.Errorf("%s: got %v, want %v", name, err, want)
		}
	}
}

func TestAFileTheImageEndsBeforeIsNotReadShort(t *testing.T) {
	if got, err := fs.ReadFile(image(), "cut"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestADamagedDirectoryListsWhatItCould(t *testing.T) {
	entries, err := fs.ReadDir(image(), "BAD")
	if len(entries) != 1 || !errors.Is(err, errDamaged) {
		t.Errorf("got %v, %v", entries, err)
	}
	f, err := image().Open("BAD")
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := f.(fs.ReadDirFile).ReadDir(5); len(entries) != 1 || !errors.Is(err, errDamaged) {
		t.Errorf("a few at a time: got %v, %v", entries, err)
	}
}

func TestDirectoriesHoldingThemselvesAreLeftOut(t *testing.T) {
	var got []string
	err := fs.WalkDir(image(), "LOOP", func(path string, _ fs.DirEntry, err error) error {
		got = append(got, path)
		return err
	})
	if want := []string{"LOOP", "LOOP/SUB", "LOOP/SUB/file"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
}

func TestDirectoriesNestedTooDeepAreAnError(t *testing.T) {
	visits := 0
	err := fs.WalkDir(image(), "DEEP", func(_ string, _ fs.DirEntry, err error) error {
		visits++
		return err
	})
	if err == nil || visits > 20 {
		t.Errorf("got %v after %d visits", err, visits)
	}
}
