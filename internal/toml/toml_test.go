package toml

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetReplacesInPlaceAndKeepsEverythingElse(t *testing.T) {
	in := "# melonDS\nPauseLostFocus = true\n\n[Screen]\nUseGL = false\nVSync = true\n\n[Instance0.Joystick]\nA = -1\n"
	f := Parse([]byte(in))
	if got := string(f.Bytes()); got != in {
		t.Fatalf("unchanged bytes differ: %q", got)
	}
	f.Set("Screen", "UseGL", "true")
	f.Set("", "PauseLostFocus", "false")
	f.Set("Instance0.Joystick", "A", "1")
	want := "# melonDS\nPauseLostFocus = false\n\n[Screen]\nUseGL = true\nVSync = true\n\n[Instance0.Joystick]\nA = 1\n"
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSetAddsKeysAndTables(t *testing.T) {
	f := Parse([]byte("[Instance0]\nJoystickID = 2\n"))
	f.Set("Instance0", "EnableCheats", "false")
	f.Set("Instance0.Joystick", "B", "0")
	f.Set("", "LimitFPS", "true")
	want := "LimitFPS = true\n[Instance0]\nJoystickID = 2\nEnableCheats = false\n\n[Instance0.Joystick]\nB = 0\n"
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestTablesAreMatchedWhole(t *testing.T) {
	f := Parse([]byte("[Instance0]\nA = 1\n[Instance0.Joystick]\nA = 2\n"))
	if v, _ := f.Get("Instance0", "A"); v != "1" {
		t.Errorf("Instance0 A = %q", v)
	}
	if v, _ := f.Get("Instance0.Joystick", "A"); v != "2" {
		t.Errorf("joystick A = %q", v)
	}
	f.Set("Instance0", "A", "9")
	if v, _ := f.Get("Instance0.Joystick", "A"); v != "2" {
		t.Errorf("joystick A changed to %q", v)
	}
	if v, _ := f.Get("Instance0", "A"); v != "9" {
		t.Errorf("Instance0 A = %q", v)
	}
}

func TestGetDeleteAndOpaqueLines(t *testing.T) {
	f := Parse([]byte("RecentROM = []\nUsername = \"melonDS\"\n"))
	if v, ok := f.Get("", "RecentROM"); !ok || v != "[]" {
		t.Errorf("RecentROM = %q, %v", v, ok)
	}
	if v, ok := f.Get("", "Username"); !ok || v != `"melonDS"` {
		t.Errorf("Username = %q, %v", v, ok)
	}
	f.Delete("", "Username")
	if got := string(f.Bytes()); got != "RecentROM = []\n" {
		t.Errorf("after delete: %q", got)
	}
	e := Parse(nil)
	e.Set("Screen", "UseGL", "true")
	if got := string(e.Bytes()); got != "[Screen]\nUseGL = true\n" {
		t.Errorf("empty: %q", got)
	}
}

func TestQuote(t *testing.T) {
	if got := Quote(`a"b\c`); got != `"a\"b\\c"` {
		t.Errorf("got %s", got)
	}
	for raw, want := range map[string]string{
		Quote(`a"b\c`): `a"b\c`, `'C:\x'`: `C:\x`, `""`: "", "12": "12", `"`: `"`,
	} {
		if got := Unquote(raw); got != want {
			t.Errorf("Unquote(%s): got %q, want %q", raw, got, want)
		}
	}
}

func TestSetAddsAfterAMultiLineValue(t *testing.T) {
	in := "RecentROM = [\n    \"/r/a.nds\",\n]\n\n" +
		"[Instance0.DLDI]\nRecentROM = [\n    \"/r/b.nds\",\n]\n\n[Screen]\nUseGL = true\n"
	f := Parse([]byte(in))
	f.Set("", "LimitFPS", "true")
	f.Set("Instance0.DLDI", "Enable", "false")
	want := "RecentROM = [\n    \"/r/a.nds\",\n]\nLimitFPS = true\n\n" +
		"[Instance0.DLDI]\nRecentROM = [\n    \"/r/b.nds\",\n]\nEnable = false\n\n[Screen]\nUseGL = true\n"
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Xenia writes each key's description after its value, as a comment on the same line.
func TestGetLeavesOutATrailingComment(t *testing.T) {
	f := Parse([]byte("[GPU]\n" +
		"gpu = \"vulkan\"                                      \t# Graphics system. Use: [any, vulkan, null]\n" +
		"draw_resolution_scale_x = 2 # wider\n" +
		"path = \"a # b\" # a hash in a string is no comment\n" +
		"raw = 'c # d'\n" +
		"escaped = \"e \\\" # f\" # after an escaped quote\n"))
	for key, want := range map[string]string{
		"gpu": `"vulkan"`, "draw_resolution_scale_x": "2", "path": `"a # b"`, "raw": `'c # d'`,
		"escaped": `"e \" # f"`,
	} {
		if got, ok := f.Get("GPU", key); !ok || got != want {
			t.Errorf("%s: got %q, %v; want %q", key, got, ok, want)
		}
	}
}

func TestIndexFollowsEdits(t *testing.T) {
	f := Parse([]byte("[Screen]\nA = 1\nB = 2\n# end\n"))
	f.Delete("Screen", "A")
	f.Set("Screen", "B", "20")
	f.Set("Screen", "C", "3")
	if got, want := string(f.Bytes()), "[Screen]\nB = 20\n# end\nC = 3\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, ok := f.Get("Screen", "A"); ok {
		t.Error("deleted key still found")
	}
	if v, _ := f.Get("Screen", "C"); v != "3" {
		t.Errorf("C = %q, want 3", v)
	}
}

func TestArrayOfTablesIsNoTable(t *testing.T) {
	f := Parse([]byte("A = 1\n[[Profiles]]\nA = 2\n"))
	if v, _ := f.Get("", "A"); v != "1" {
		t.Errorf("root A = %q, want 1", v)
	}
	f.Set("", "B", "3")
	if got, want := string(f.Bytes()), "A = 1\nB = 3\n[[Profiles]]\nA = 2\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLoadSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "melonDS.toml")
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Set("Screen", "UseGL", "true")
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err = Load(path); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.Get("Screen", "UseGL"); v != "true" {
		t.Errorf("UseGL = %q, want true", v)
	}
	f.Set("Screen", "UseGL", "false")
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
	path := filepath.Join(t.TempDir(), "melonDS.toml")
	if err := os.WriteFile(path, []byte("[Screen]\nUseGL = true\n"), 0o644); err != nil {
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
	f.Set("Screen", "UseGL", "true")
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
	path := filepath.Join(t.TempDir(), "melonDS.toml")
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Set("Screen", "A", "1")
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	f.Set("Screen", "B", "2")
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "[Screen]\nA = 1\nB = 2\n"; string(got) != want {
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
	f.Set("", "LimitFPS", "true")
	f.Set("Screen", "UseGL", "true")
	if got, want := string(f.Bytes()), "LimitFPS = true\n\n[Screen]\nUseGL = true\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDeleteRemovesTheFirstOfEachKey(t *testing.T) {
	f := Parse([]byte("[J]\nA = 1\nA = 2\nB = 3\nC = 4\n"))
	f.Delete("J", "A", "B")
	if got, want := string(f.Bytes()), "[J]\nA = 2\nC = 4\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTableNamesReadWithoutWhitespace(t *testing.T) {
	f := Parse([]byte("[ a . b ]\nk = 1\n"))
	if v, _ := f.Get("a.b", "k"); v != "1" {
		t.Errorf("k = %q, want 1", v)
	}
	g := Parse(nil)
	g.Set("a . b", "k", "2")
	if v, ok := g.Get("a.b", "k"); !ok || v != "2" {
		t.Errorf("k = %q, %v; want 2", v, ok)
	}
}

func FuzzParseKeepsTheFile(f *testing.F) {
	f.Add("# c\nA = 1\n[ a . b ]\nB = [\n 1,\n]\n\n[[t]]\nC = 'x' # y\n")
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
	f.Add("[s]\nx = 1\n", "s", "a=b", "c", false)
	f.Add("[s]\nx = 1\n", "s", "#k", "c", false)
	f.Add("A = 1\n[s]\nB = [\n 1,\n]\n\n[[t]]\nC = 2\n[s]\nD = 3\n", "s", "D", "", true)
	f.Add("[a]\nx = 1\n", "a . b", "k", "1", false)
	f.Fuzz(func(t *testing.T, data, table, key, value string, del bool) {
		if strings.ContainsRune(table+key+value, '\n') {
			t.Skip("a line break makes another line")
		}
		edited := Parse([]byte(data))
		if del {
			edited.Delete(table, key)
		} else {
			edited.Set(table, key, value)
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
		edited.Set(table, "probe", "1")
		fresh.Set(table, "probe", "1")
		if a, b := edited.Bytes(), fresh.Bytes(); !bytes.Equal(a, b) {
			t.Fatalf("a new key lands elsewhere:\nedited %q\nparsed %q", a, b)
		}
	})
}

func TestSetKeepsTheLineAroundTheValue(t *testing.T) {
	tests := map[string]struct{ in, want string }{
		"spacing":    {"[GPU]\n  scale  =  1\n", "[GPU]\n  scale  =  2\n"},
		"no spacing": {"[GPU]\nscale=1\n", "[GPU]\nscale=2\n"},
		"comment": {
			"[GPU]\nscale = 1                     \t# Resolution scale.\n",
			"[GPU]\nscale = 2                     \t# Resolution scale.\n",
		},
		"hash in a string": {"[GPU]\nscale = \"a # b\" # c\n", "[GPU]\nscale = 2 # c\n"},
		"crlf":             {"[GPU]\r\nscale = 1\r\n", "[GPU]\r\nscale = 2\r\n"},
	}
	for name, tt := range tests {
		f := Parse([]byte(tt.in))
		f.Set("GPU", "scale", "2")
		if got := string(f.Bytes()); got != tt.want {
			t.Errorf("%s: got %q, want %q", name, got, tt.want)
		}
	}
}
