package emulators

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
)

func TestEdenAppliesTheUpdatesDir(t *testing.T) {
	userConfig := t.TempDir()
	path := filepath.Join(userConfig, "eden", "qt-config.ini")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	before := `[UI]
Paths\external_content_dirs\1\path=/added/in/eden
Paths\external_content_dirs\size=1
theme=dark

[Audio]
volume=100
`
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}

	steps := []struct{ dir, want string }{
		{`/sd/updates, "new"`, `[UI]
theme=dark
Paths\external_content_dirs\1\path="/sd/updates, \"new\""
Paths\external_content_dirs\size=1

[Audio]
volume=100
`},
		{"", `[UI]
theme=dark
Paths\external_content_dirs\size=0

[Audio]
volume=100
`},
	}
	for _, s := range steps {
		for range 2 { // idempotent
			if err := (Eden{}).ApplySettings(userConfig, map[string]string{config.UpdatesDir: s.dir}); err != nil {
				t.Fatal(err)
			}
		}
		got, _ := os.ReadFile(path)
		if string(got) != s.want {
			t.Errorf("dir %q: got\n%s\nwant\n%s", s.dir, got, s.want)
		}
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want the file's own 0600", info.Mode().Perm())
	}
}

func TestEdenApplySettingsCreatesTheConfig(t *testing.T) {
	userConfig := t.TempDir()
	if err := (Eden{}).ApplySettings(userConfig, map[string]string{config.UpdatesDir: "/sd/updates"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(userConfig, "eden", "qt-config.ini"))
	want := "[UI]\nPaths\\external_content_dirs\\1\\path=\"/sd/updates\"\nPaths\\external_content_dirs\\size=1\n"
	if string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
