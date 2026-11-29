package paths

import (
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
