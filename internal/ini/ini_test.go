package ini

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSetAndDeleteKeepOtherLines(t *testing.T) {
	in := `; written by hand
[UI]
theme=dark
Paths\dirs\1\path=/old
Paths\dirs\size=1

[Audio]
volume=100
`
	f := Parse([]byte(in))
	f.DeleteFunc("UI", func(k string) bool { return strings.HasPrefix(k, `Paths\dirs\`) })
	f.Set("UI", `Paths\dirs\1\path`, "/new")
	f.Set("UI", `Paths\dirs\size`, "1")
	f.Set("Audio", "volume", "50")

	want := `; written by hand
[UI]
theme=dark
Paths\dirs\1\path=/new
Paths\dirs\size=1

[Audio]
volume=50
`
	if got := string(f.Bytes()); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSetAddsMissingSections(t *testing.T) {
	tests := map[string]struct{ in, want string }{
		"empty file":         {"", "[UI]\nkey=v\n"},
		"after other":        {"[Audio]\nvolume=1\n", "[Audio]\nvolume=1\n\n[UI]\nkey=v\n"},
		"empty section":      {"[UI]\n\n[Audio]\n", "[UI]\nkey=v\n\n[Audio]\n"},
		"same key elsewhere": {"[Audio]\nkey=x\n", "[Audio]\nkey=x\n\n[UI]\nkey=v\n"},
	}
	for name, tt := range tests {
		f := Parse([]byte(tt.in))
		f.Set("UI", "key", "v")
		if got := string(f.Bytes()); got != tt.want {
			t.Errorf("%s: got %q, want %q", name, got, tt.want)
		}
	}
}

func TestUnchangedFileIsIdentical(t *testing.T) {
	in := "[UI]\r\nodd line without equals\n  spaced = value \n"
	if got := string(Parse([]byte(in)).Bytes()); got != in {
		t.Errorf("got %q, want %q", got, in)
	}
}

func TestGet(t *testing.T) {
	f := Parse([]byte("[UI]\nkey = v\n[Audio]\nother=x\n"))
	if v, ok := f.Get("UI", "key"); !ok || v != "v" {
		t.Errorf("got %q, %v", v, ok)
	}
	if _, ok := f.Get("UI", "other"); ok {
		t.Error("found a key of another section")
	}
}

func TestIndexFollowsEdits(t *testing.T) {
	f := Parse([]byte("[UI]\na=1\nb=2\nc=3\n"))
	f.Delete("UI", "a")
	f.Set("UI", "b", "20")
	f.Set("UI", "d", "4")
	if got, want := string(f.Bytes()), "[UI]\nb=20\nc=3\nd=4\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, ok := f.Get("UI", "a"); ok {
		t.Error("deleted key still found")
	}
	if v, _ := f.Get("UI", "d"); v != "4" {
		t.Errorf("d = %q, want 4", v)
	}
}

func TestRepeatedSectionReadsAsOne(t *testing.T) {
	f := Parse([]byte("[UI]\na=1\n[Audio]\nv=1\n[UI]\nb=2\n"))
	if v, _ := f.Get("UI", "b"); v != "2" {
		t.Errorf("b = %q, want 2", v)
	}
	f.Set("UI", "c", "3")
	f.Delete("UI", "a")
	if got, want := string(f.Bytes()), "[UI]\n[Audio]\nv=1\n[UI]\nb=2\nc=3\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLoadSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "emu.ini")
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Set("UI", "key", "v")
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}

	if f, err = Load(path); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.Get("UI", "key"); v != "v" {
		t.Errorf("key = %q, want v", v)
	}
	f.Set("UI", "key", "w")
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600 kept", info.Mode().Perm())
	}
}

func TestSaveSkipsUnchangedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "emu.ini")
	if err := os.WriteFile(path, []byte("[UI]\nkey=v\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Set("UI", "key", "v")
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) { // a write replaces the file
		t.Error("wrote an unchanged file")
	}
}

func TestSaveTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "emu.ini")
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Set("UI", "a", "1")
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	f.Set("UI", "b", "2")
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "[UI]\na=1\nb=2\n"; string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSaveNeedsALoadedFile(t *testing.T) {
	for name, f := range map[string]*File{"parsed": Parse(nil), "zero": {}} {
		if err := f.Save(); err == nil {
			t.Errorf("%s: saved a file with no path", name)
		}
	}
}

func TestLoadFailsOnADirectory(t *testing.T) {
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("loaded a directory")
	}
}

func TestZeroFileEdits(t *testing.T) {
	var f File
	f.Set("UI", "key", "v")
	if got, want := string(f.Bytes()), "[UI]\nkey=v\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSetAfterLinesBeforeAnySection(t *testing.T) {
	f := Parse([]byte("; written by hand\nstray=1\n"))
	f.Set("UI", "key", "v")
	if got, want := string(f.Bytes()), "; written by hand\nstray=1\n\n[UI]\nkey=v\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, ok := f.Get("", "stray"); ok {
		t.Error("a key before any section was found")
	}
}

func TestRepeatedKeys(t *testing.T) {
	f := Parse([]byte("[UI]\nkey=1\nkey=2\n"))
	if v, _ := f.Get("UI", "key"); v != "1" {
		t.Errorf("key = %q, want the first, 1", v)
	}
	f.Set("UI", "key", "3")
	if got, want := string(f.Bytes()), "[UI]\nkey=3\nkey=2\n"; got != want {
		t.Errorf("set: got %q, want %q", got, want)
	}
	f.Delete("UI", "key")
	if got, want := string(f.Bytes()), "[UI]\n"; got != want {
		t.Errorf("delete: got %q, want %q", got, want)
	}
}

// A list is a key repeated, as PCSX2 and DuckStation write one: read whole, and added to after its last line.
func TestListsAreRepeatedKeys(t *testing.T) {
	f := Parse([]byte("[GameList]\nPaths=/a\nRecursivePaths=/b\nRecursivePaths=/c\nOther=1\n"))
	if got := f.Values("GameList", "RecursivePaths"); !slices.Equal(got, []string{"/b", "/c"}) {
		t.Errorf("values %q, want /b and /c", got)
	}
	if got := f.Values("GameList", "Missing"); got != nil {
		t.Errorf("values of a missing key %q, want none", got)
	}
	f.Add("GameList", "RecursivePaths", "/d")
	f.Add("GameList", "Excluded", "/e")
	f.Add("Other", "key", "v")
	want := "[GameList]\nPaths=/a\nRecursivePaths=/b\nRecursivePaths=/c\nRecursivePaths=/d\nOther=1\nExcluded=/e\n\n" +
		"[Other]\nkey=v\n"
	if got := string(f.Bytes()); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, _ := f.Get("GameList", "Other"); got != "1" {
		t.Errorf("Other = %q after adding, want 1: the index follows", got)
	}
}

// Remove takes a value out of a list, every line of it, leaving the list's other values and other keys.
func TestRemoveTakesAValueOutOfAList(t *testing.T) {
	f := Parse([]byte("[Patches]\nEnable=A\nEnable = Widescreen 16:9\nDisable=Widescreen 16:9\nEnable=Widescreen 16:9\n"))
	f.Remove("Patches", "Enable", "Widescreen 16:9")
	f.Remove("Patches", "Missing", "x")
	if got, want := string(f.Bytes()), "[Patches]\nEnable=A\nDisable=Widescreen 16:9\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestKeysListsASectionsKeysOnceInFileOrder(t *testing.T) {
	f := Parse([]byte("[A]\nx=1\n; note\ny=2\nx=3\n[B]\nz=4\n[A]\nw=5\n"))
	if got := f.Keys("A"); !slices.Equal(got, []string{"x", "y", "w"}) {
		t.Errorf("keys %q, want x, y and w", got)
	}
	if got := f.Keys("missing"); got != nil {
		t.Errorf("keys of a missing section %q, want none", got)
	}
}

func TestClearKeepsHeaderAndComments(t *testing.T) {
	f := Parse([]byte("[Pad1]\n; bindings\nA=1\nB=2\n[UI]\nx=1\n"))
	f.Clear("Pad1")
	f.Set("Pad1", "C", "3")
	if got, want := string(f.Bytes()), "[Pad1]\nC=3\n; bindings\n[UI]\nx=1\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func FuzzParseKeepsTheFile(f *testing.F) {
	f.Add("; c\n[UI]\r\nkey = v\n\n[UI]\nx\n")
	f.Add("\n")
	f.Fuzz(func(t *testing.T, data string) {
		want := data
		if want != "" && !strings.HasSuffix(want, "\n") {
			want += "\n"
		}
		if got := string(Parse([]byte(data)).Bytes()); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

// FuzzEditsKeepTheIndex checks that after an edit the index is the one parsing the result gives: the same values
// read, and a new key goes to the same place.
func FuzzEditsKeepTheIndex(f *testing.F) {
	f.Add("[s]\nx=1\n", "s", "a=b", "c", uint8(0))
	f.Add("[s]\nx=1\n", "s", "#k", "c", uint8(0))
	f.Add("h=1\n[s]\n;c\nx=1\n\n[s]\ny=2\n", "s", "x", "", uint8(1))
	f.Add("[s]\nx=1\n[t]\n", "s", "", "", uint8(2))
	f.Fuzz(func(t *testing.T, data, section, key, value string, op uint8) {
		if strings.ContainsRune(section+key+value, '\n') {
			t.Skip("a line break makes another line")
		}
		edited := Parse([]byte(data))
		switch op % 3 {
		case 0:
			edited.Set(section, key, value)
		case 1:
			edited.Delete(section, key)
		case 2:
			edited.Clear(section)
		}
		fresh := Parse(edited.Bytes())
		for _, g := range []*File{edited, fresh} {
			for name, blocks := range g.index {
				for _, b := range blocks {
					for k := range b.keys {
						v1, ok1 := edited.Get(name, k)
						v2, ok2 := fresh.Get(name, k)
						if v1 != v2 || ok1 != ok2 {
							t.Fatalf("[%s] %s: edited reads %q, %v; parsed %q, %v", name, k, v1, ok1, v2, ok2)
						}
					}
				}
			}
		}
		edited.Set(section, "probe", "1")
		fresh.Set(section, "probe", "1")
		if a, b := edited.Bytes(), fresh.Bytes(); !bytes.Equal(a, b) {
			t.Fatalf("a new key lands elsewhere:\nedited %q\nparsed %q", a, b)
		}
	})
}

func TestSetKeepsTheLineAroundTheValue(t *testing.T) {
	tests := map[string]struct{ in, want string }{
		"spacing":     {"[UI]\n  key  =  old  \n", "[UI]\n  key  =  new  \n"},
		"no spacing":  {"[UI]\nkey=old\n", "[UI]\nkey=new\n"},
		"crlf":        {"[UI]\r\nkey = old\r\n", "[UI]\r\nkey = new\r\n"},
		"empty value": {"[UI]\nkey =\n", "[UI]\nkey =new\n"},
		"= in value":  {"[UI]\nkey = a=b\n", "[UI]\nkey = new\n"},
	}
	for name, tt := range tests {
		f := Parse([]byte(tt.in))
		f.Set("UI", "key", "new")
		if got := string(f.Bytes()); got != tt.want {
			t.Errorf("%s: got %q, want %q", name, got, tt.want)
		}
	}
}

func TestByteOrderMarkIsKeptAndHidesNoSection(t *testing.T) {
	f := Parse([]byte("\xEF\xBB\xBF[A]\nx=1\n"))
	if got, _ := f.Get("A", "x"); got != "1" {
		t.Errorf("got %q", got)
	}
	f.Set("A", "x", "2")
	if got := string(f.Bytes()); got != "\xEF\xBB\xBF[A]\nx=2\n" {
		t.Errorf("wrote %q", got)
	}
}
