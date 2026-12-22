package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/device"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/proc"
	"github.com/armcade-dev/armcade/internal/proc/proctest"
	"github.com/armcade-dev/armcade/internal/run"
	"github.com/spf13/cobra"
)

type result struct {
	code           int
	stdout, stderr string
}

// testDirs returns armcade directories inside a test's temporary folder.
func testDirs(t *testing.T) paths.Dirs {
	t.Helper()
	root := t.TempDir()
	return paths.Dirs{
		Config: filepath.Join(root, "config", "armcade"), Data: filepath.Join(root, "data", "armcade"),
		UserConfig: filepath.Join(root, "config"), UserData: filepath.Join(root, "data"),
	}
}

func armcade(t *testing.T, args ...string) result {
	t.Helper()
	return runIn(t, testDirs(t), args...)
}

// runIn runs armcade against dirs, so a test can run several commands on the same state.
func runIn(t *testing.T, dirs paths.Dirs, args ...string) result {
	t.Helper()
	return runWith(t, dirs, nil, args...)
}

// runWith runs a tree extended with an extra command (when not nil), to test error reporting without real
// commands.
func runWith(t *testing.T, dirs paths.Dirs, extra func(env *Env) *cobra.Command, args ...string) result {
	t.Helper()
	return runEnv(t, testEnv(dirs), extra, args...)
}

// testEnv returns an environment on dirs with the embedded catalog and no network.
func testEnv(dirs paths.Dirs) *Env {
	return &Env{Dirs: dirs, Arch: platform.Current(), Catalog: catalog.Embedded{}, HTTP: &http.Client{Transport: offline{}},
		Executor: testExecutor(), Device: fakeDevice, FreeSpace: func(string) (uint64, error) { return 64 << 30, nil },
		Now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }} // frozen: outputs stay the same
}

// testExecutor executes a prepare's tool in a plain process group, as the tests' machine may make no other.
func testExecutor() run.Executor {
	groups := &proctest.Groups{}
	return run.Executor{Start: groups.Start, Stop: groups.Stop, Active: groups.Active, Running: proc.Running}
}

// fakeDevice is a handheld with Steam's virtual pad and one screen, in Spanish.
var fakeDevice = device.Source{
	Root: fstest.MapFS{
		"proc/bus/input/devices": {Data: []byte("I: Bus=0003 Vendor=28de Product=11ff Version=0001\n" +
			"N: Name=\"Microsoft X-Box 360 pad 0\"\nH: Handlers=event5 js0\n")},
		"sys/class/drm/card0-DSI-1/status":                  {Data: []byte("connected\n")},
		"sys/class/drm/card0-DSI-1/modes":                   {Data: []byte("1080x1920\n")},
		"usr/share/vulkan/icd.d/freedreno_icd.aarch64.json": {Data: []byte("{}")},
	},
	Getenv:   func(k string) string { return map[string]string{"LANG": "es_ES.UTF-8"}[k] },
	PageSize: 4096, Arch: "aarch64",
}

type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) { return nil, errors.New("offline") }

// runEnv runs armcade in env, so a test can change what commands download.
func runEnv(t *testing.T, env *Env, extra func(env *Env) *cobra.Command, args ...string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	env.Stdout, env.Stderr = &out, &errOut
	root := NewRootCmd(env)
	if extra != nil {
		root.AddCommand(extra(env))
	}
	code := execute(root, env, args, &errOut)
	return result{code, out.String(), errOut.String()}
}

type decoded struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *errs.Error     `json:"error"`
}

func decode(t *testing.T, s string) decoded {
	t.Helper()
	var d decoded
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		t.Fatalf("stdout is not a JSON envelope: %v (%q)", err, s)
	}
	return d
}

func TestVersionText(t *testing.T) {
	r := armcade(t, "version")
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, "armcade dev") {
		t.Fatalf("got code %d, stdout %q; want 0 and prefix %q", r.code, r.stdout, "armcade dev")
	}
}

func TestVersionJSON(t *testing.T) {
	r := armcade(t, "--json", "version")
	d := decode(t, r.stdout)
	var v VersionInfo
	if err := json.Unmarshal(d.Data, &v); err != nil {
		t.Fatal(err)
	}
	if r.code != ExitOK || !d.OK || v.Version != "dev" || v.API != apiVersion || v.Arch != platform.Current() {
		t.Errorf("got code %d, envelope ok=%v, data %+v", r.code, d.OK, v)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{{"nope"}, {"version", "extra"}, {"--bogus"}, {"games"}, {"games", "bogus"}, {"emulators", "bogus"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			r := armcade(t, append([]string{"--json"}, args...)...)
			d := decode(t, r.stdout)
			if r.code != ExitUsage || d.OK || d.Error == nil || d.Error.Code != errs.CodeUsage || d.Error.Message == "" {
				t.Errorf("got code %d, envelope %+v; want exit 2 and code %q", r.code, d, errs.CodeUsage)
			}
		})
	}
}

func TestUsageErrorTextGoesToStderr(t *testing.T) {
	r := armcade(t, "nope")
	if r.code != ExitUsage || r.stdout != "" || !strings.HasPrefix(r.stderr, "armcade: ") {
		t.Errorf("got code %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestCommandErrorKeepsCodeAndParams(t *testing.T) {
	failing := func(*Env) *cobra.Command {
		return &cobra.Command{Use: "fail", RunE: func(*cobra.Command, []string) error {
			return errs.New(errs.CodeGameMissing, errs.Params{"path": "/x.nsp"}, "Game file not found")
		}}
	}
	r := runWith(t, testDirs(t), failing, "--json", "fail")
	d := decode(t, r.stdout)
	if r.code != ExitError || d.Error == nil || d.Error.Code != errs.CodeGameMissing || d.Error.Params["path"] != "/x.nsp" {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

func TestUncodedCommandErrorIsInternal(t *testing.T) {
	failing := func(*Env) *cobra.Command {
		return &cobra.Command{Use: "fail", RunE: func(*cobra.Command, []string) error { return errors.New("boom") }}
	}
	r := runWith(t, testDirs(t), failing, "--json", "fail")
	if d := decode(t, r.stdout); r.code != ExitError || d.Error == nil || d.Error.Code != errs.CodeInternal {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

func TestRunWithoutHomeFailsWithJSON(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	var out, errOut bytes.Buffer
	code := Run([]string{"--json", "version"}, &out, &errOut)
	if d := decode(t, out.String()); code != ExitError || d.Error == nil || d.Error.Code != errs.CodeInternal {
		t.Errorf("got code %d, envelope %+v", code, d)
	}
}

func TestMissingRequiredFlagIsUsage(t *testing.T) {
	withRequired := func(*Env) *cobra.Command {
		cmd := &cobra.Command{Use: "needs", RunE: func(*cobra.Command, []string) error { return nil }}
		cmd.Flags().String("from", "", "")
		_ = cmd.MarkFlagRequired("from")
		return cmd
	}
	r := runWith(t, testDirs(t), withRequired, "--json", "needs")
	if d := decode(t, r.stdout); r.code != ExitUsage || d.Error == nil || d.Error.Code != errs.CodeUsage {
		t.Errorf("got code %d, envelope %+v", r.code, d)
	}
}

func TestFileSystemErrorsAreIOFailed(t *testing.T) {
	err := &fs.PathError{Op: "open", Path: "/ro/qt-config.ini", Err: fs.ErrPermission}
	if e := asError(err, false); e.Code != errs.CodeIOFailed || e.Params["path"] != "/ro/qt-config.ini" {
		t.Errorf("got %+v", e)
	}
}
