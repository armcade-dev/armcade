package cli

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
)

func configValue(t *testing.T, r result) config.Value {
	t.Helper()
	if r.code != ExitOK {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	var v config.Value
	if err := json.Unmarshal(decode(t, r.stdout).Data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestConfigSetGetUnsetPerEmulator(t *testing.T) {
	dirs := testDirs(t)
	runIn(t, dirs, "config", "set", "system_files.dir", "/sd/BIOS")
	runIn(t, dirs, "config", "set", "--emulator", "eden", "system_files.dir", "/sd/keys")

	v := configValue(t, runIn(t, dirs, "--json", "config", "get", "--emulator", "eden", "system_files.dir"))
	if v.Value != "/sd/keys" || v.Source != config.Emulator {
		t.Errorf("eden: %+v", v)
	}
	v = configValue(t, runIn(t, dirs, "--json", "config", "unset", "--emulator", "eden", "system_files.dir"))
	if v.Value != "/sd/BIOS" || v.Source != config.Global {
		t.Errorf("after unset: %+v", v)
	}
}

func TestConfigErrors(t *testing.T) {
	tests := map[string]struct {
		args []string
		code string
	}{
		"unknown key":      {[]string{"config", "get", "nope"}, errs.NotFound},
		"unknown emulator": {[]string{"config", "get", "--emulator", "cemu"}, errs.NotFound},
		"invalid value":    {[]string{"config", "set", "system_files.dir", ""}, errs.SettingInvalid},
		"missing value":    {[]string{"config", "set", "system_files.dir"}, errs.Usage},
	}
	for name, tt := range tests {
		r := armcade(t, append([]string{"--json"}, tt.args...)...)
		if d := decode(t, r.stdout); d.Error == nil || d.Error.Code != tt.code {
			t.Errorf("%s: got code %d, envelope %+v; want %s", name, r.code, d, tt.code)
		}
	}
}

func TestConfigSpecsText(t *testing.T) {
	if r := armcade(t, "config", "specs"); r.code != ExitOK || r.stdout == "" {
		t.Errorf("got code %d, stdout %q", r.code, r.stdout)
	}
}

func TestConfigUpdatesDirReachesEden(t *testing.T) {
	dirs := testDirs(t)
	installEden(t, dirs)
	eden := filepath.Join(dirs.UserConfig, "eden", "qt-config.ini")
	steps := []struct {
		args []string
		want string
	}{
		{[]string{"config", "set", "updates.dir", "/sd/updates"}, `Paths\external_content_dirs\1\path="/sd/updates"`},
		{[]string{"config", "unset", "updates.dir"}, `Paths\external_content_dirs\size=0`},
	}
	for _, s := range steps {
		if r := runIn(t, dirs, s.args...); r.code != ExitOK {
			t.Fatalf("%v: code %d, stderr %q", s.args, r.code, r.stderr)
		}
		if got, _ := os.ReadFile(eden); !strings.Contains(string(got), s.want) {
			t.Errorf("after %v: Eden's config\n%s\nlacks %s", s.args, got, s.want)
		}
	}
}

func TestSettingsReachOnlyInstalledEmulators(t *testing.T) {
	dirs := testDirs(t)
	eden := filepath.Join(dirs.UserConfig, "eden", "qt-config.ini")
	runIn(t, dirs, "config", "set", "updates.dir", "/sd/updates")
	if _, err := os.Stat(eden); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Eden's config written with Eden not installed: %v", err)
	}
	installEden(t, dirs)
	if got, _ := os.ReadFile(eden); !strings.Contains(string(got), `"/sd/updates"`) {
		t.Errorf("Eden's config after install:\n%s", got)
	}
}

// installEden installs the test binary as Eden.
func installEden(t *testing.T, dirs paths.Dirs) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if r := runIn(t, dirs, "emulators", "install", "eden", "--from", self); r.code != ExitOK {
		t.Fatalf("install: %q", r.stderr)
	}
}

func TestApplyKeepsWhatTheUserSetInTheEmulator(t *testing.T) {
	dirs := testDirs(t)
	installEden(t, dirs)
	eden := filepath.Join(dirs.UserConfig, "eden", "qt-config.ini")
	chosenInEden := "[Renderer]\nresolution_setup\\default=false\nresolution_setup=7\n"
	write(t, eden, chosenInEden)

	runIn(t, dirs, "config", "set", "updates.dir", "/sd/updates")
	if got, _ := os.ReadFile(eden); !strings.Contains(string(got), chosenInEden) {
		t.Errorf("render scale chosen in Eden lost:\n%s", got)
	}
	runIn(t, dirs, "config", "set", "--emulator", "eden", "render_scale", "2")
	runIn(t, dirs, "config", "unset", "--emulator", "eden", "render_scale")
	if got, _ := os.ReadFile(eden); strings.Contains(string(got), "resolution_setup") {
		t.Errorf("unset should give Eden its default back:\n%s", got)
	}
}

func TestConfigSpecsPerTarget(t *testing.T) {
	var global, eden []config.Setting
	for _, s := range []struct {
		args []string
		out  *[]config.Setting
	}{
		{[]string{"--json", "config", "specs"}, &global},
		{[]string{"--json", "config", "specs", "--emulator", "eden"}, &eden},
	} {
		if err := json.Unmarshal(decode(t, armcade(t, s.args...).stdout).Data, s.out); err != nil {
			t.Fatal(err)
		}
	}
	has := func(list []config.Setting, key string) bool {
		return slices.ContainsFunc(list, func(s config.Setting) bool { return s.Key == key })
	}
	if has(global, config.RenderScale) || !has(eden, config.RenderScale) {
		t.Errorf("render_scale is set per emulator: global %v, eden %v", has(global, config.RenderScale),
			has(eden, config.RenderScale))
	}
	i := slices.IndexFunc(eden, func(s config.Setting) bool { return s.Key == config.Language })
	if i < 0 || eden[i].Default != "en-US" || eden[i].Native == "" {
		t.Errorf("eden's language: %+v", eden)
	}
}
