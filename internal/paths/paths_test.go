package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestFromEnv(t *testing.T) {
	tests := []struct {
		name         string
		vars         map[string]string
		home         string
		config, data string
	}{
		{"defaults", nil, "/home/a", "/home/a/.config/armcade", "/home/a/.local/share/armcade"},
		{"xdg", map[string]string{"XDG_CONFIG_HOME": "/c", "XDG_DATA_HOME": "/d"}, "/home/a", "/c/armcade", "/d/armcade"},
		{"relative xdg ignored", map[string]string{"XDG_DATA_HOME": "rel"}, "/home/a",
			"/home/a/.config/armcade", "/home/a/.local/share/armcade"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := FromEnv(env(tt.vars), tt.home)
			if err != nil || d.Config != tt.config || d.Data != tt.data || d.Data != filepath.Join(d.UserData, "armcade") ||
				d.Config != filepath.Join(d.UserConfig, "armcade") {
				t.Errorf("got %+v, %v; want %s, %s", d, err, tt.config, tt.data)
			}
		})
	}
}

func TestFromEnvWithoutHome(t *testing.T) {
	if _, err := FromEnv(env(nil), ""); err == nil {
		t.Error("want an error without HOME or XDG variables")
	}
}

func TestResolveFollowsSymlinks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.iso"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "SD")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(link)
	tests := []struct{ path, want string }{
		{filepath.Join(link, "a.iso"), filepath.Join(dir, "a.iso")},
		{"a.iso", filepath.Join(dir, "a.iso")},
		{link + "/./x/../a.iso", filepath.Join(dir, "a.iso")},
		// Kept for its caller to report, in its folder's real path: a game that is gone has one path too.
		{filepath.Join(link, "missing.iso"), filepath.Join(dir, "missing.iso")},
		{filepath.Join(link, "gone", "missing.iso"), filepath.Join(link, "gone", "missing.iso")},
	}
	for _, tt := range tests {
		if got, err := Resolve(tt.path); err != nil || got != tt.want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", tt.path, got, err, tt.want)
		}
	}
}

func TestGameFileNameKeepsPathsApart(t *testing.T) {
	tests := map[string]string{
		"/sd/ROMs/Mario-Kart.nsp": "-sd-ROMs-Mario--Kart.nsp",
		"/a-b/c":                  "-a--b-c",
		"/a/b-c":                  "-a-b--c",
	}
	for path, want := range tests {
		if got := GameFileName(path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}
