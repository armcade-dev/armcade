package ini

import (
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
