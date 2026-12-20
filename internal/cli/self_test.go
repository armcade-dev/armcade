package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
)

func TestSelfUninstall(t *testing.T) {
	dirs := testDirs(t)
	installEden(t, dirs)
	runIn(t, dirs, "config", "set", "--emulator", "eden", "language", "es-ES")
	runIn(t, dirs, "systems", "use", "switch", "eden")
	eden := filepath.Join(dirs.UserConfig, "eden", "qt-config.ini")

	if d := decode(t, runIn(t, dirs, "--json", "self", "uninstall").stdout); d.Error == nil || d.Error.Code != errs.CodeUsage {
		t.Fatalf("without --yes: %+v", d)
	}
	if _, err := os.Stat(dirs.Data); err != nil {
		t.Fatal("without --yes, armcade's data must stay")
	}
	if r := runIn(t, dirs, "self", "uninstall", "--yes"); r.code != ExitOK {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	for _, dir := range []string{dirs.Config, dirs.Data} {
		if _, err := os.Stat(dir); err == nil {
			t.Errorf("%s is still there", dir)
		}
	}
	if _, err := os.Stat(eden); err != nil {
		t.Errorf("Eden's own config must stay: %v", err)
	}
	if r := runIn(t, dirs, "self", "uninstall", "--yes"); r.code != ExitOK || r.stdout != "nothing to remove\n" {
		t.Errorf("again: code %d, stdout %q", r.code, r.stdout)
	}
}

// TestSelfUninstallLink: the installer's link to armcade in ~/.local/bin goes with it; anything else there stays.
func TestSelfUninstallLink(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(link, binary string) error
		gone bool
	}{
		{"our link", func(link, binary string) error { return os.Symlink(binary, link) }, true},
		{"a link elsewhere", func(link, _ string) error { return os.Symlink("/usr/bin/true", link) }, false},
		{"a file of the user's", func(link, _ string) error { return os.WriteFile(link, nil, 0o755) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dirs := testDirs(t)
			dirs.Home = filepath.Join(filepath.Dir(dirs.UserConfig), "home")
			binary := filepath.Join(dirs.Data, "bin", "armcade")
			link := filepath.Join(dirs.Home, ".local", "bin", "armcade")
			for _, err := range []error{os.MkdirAll(filepath.Dir(binary), 0o755), os.WriteFile(binary, nil, 0o755),
				os.MkdirAll(filepath.Dir(link), 0o755), tc.make(link, binary)} {
				if err != nil {
					t.Fatal(err)
				}
			}

			var out struct {
				Removed []string `json:"removed"`
			}
			if err := json.Unmarshal(decode(t, runIn(t, dirs, "--json", "self", "uninstall", "--yes").stdout).Data, &out); err != nil {
				t.Fatal(err)
			}
			_, err := os.Lstat(link)
			if gone := err != nil; gone != tc.gone {
				t.Errorf("link gone: %v, want %v (lstat: %v)", gone, tc.gone, err)
			}
			if listed := slices.Contains(out.Removed, link); listed != tc.gone {
				t.Errorf("link in removed: %v, want %v: %v", listed, tc.gone, out.Removed)
			}
		})
	}
}

// selfReleases is a GitHub serving armcade's releases: each tag's binary for the device and its SHA256SUMS.
type selfReleases struct {
	srv      *httptest.Server
	latest   string
	binaries map[string][]byte // by tag
	sums     map[string]string // by tag: SHA256SUMS as published, when the test sets it
}

func newSelfReleases(t *testing.T, latest string, tags ...string) *selfReleases {
	t.Helper()
	r := &selfReleases{latest: latest, binaries: map[string][]byte{}, sums: map[string]string{}}
	name := "armcade-linux-" + string(platform.Current())
	for _, tag := range tags {
		r.binaries[tag] = []byte("#!/bin/sh\necho armcade " + tag + "\n")
		sum := sha256.Sum256(r.binaries[tag])
		r.sums[tag] = hex.EncodeToString(sum[:]) + "  " + name + "\n"
	}
	mux := http.NewServeMux()
	release := func(w http.ResponseWriter, tag string) {
		if _, ok := r.binaries[tag]; !ok {
			http.NotFound(w, nil)
			return
		}
		_, _ = fmt.Fprintf(w, `{"tag_name": %q, "assets": [{"name": %q, "browser_download_url": "%s/dl/%s/bin"},
			{"name": "SHA256SUMS", "browser_download_url": "%s/dl/%s/sums"}]}`,
			tag, name, r.srv.URL, tag, r.srv.URL, tag)
	}
	mux.HandleFunc("/repos/armcade-dev/armcade/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		release(w, r.latest)
	})
	mux.HandleFunc("/repos/armcade-dev/armcade/releases/tags/{tag}", func(w http.ResponseWriter, req *http.Request) {
		release(w, req.PathValue("tag"))
	})
	mux.HandleFunc("/dl/{tag}/bin", func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write(r.binaries[req.PathValue("tag")])
	})
	mux.HandleFunc("/dl/{tag}/sums", func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.WriteString(w, r.sums[req.PathValue("tag")])
	})
	r.srv = httptest.NewServer(mux)
	t.Cleanup(r.srv.Close)
	return r
}

// env returns an environment whose running armcade is a file in a temp folder, at version current.
func (r *selfReleases) env(t *testing.T, current string) (*Env, string) {
	t.Helper()
	old := version
	version = current
	t.Cleanup(func() { version = old })
	self := filepath.Join(t.TempDir(), "armcade")
	if err := os.WriteFile(self, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := testEnv(testDirs(t))
	env.HTTP, env.Releases = r.srv.Client(), r.srv.URL
	env.Executable = func() (string, error) { return self, nil }
	return env, self
}

func selfUpdate(t *testing.T, env *Env, args ...string) (selfUpdateOutput, *errs.Error) {
	t.Helper()
	r := runEnv(t, env, nil, append([]string{"--json", "self", "update"}, args...)...)
	d := decode(t, lastLine(r.stdout))
	var out selfUpdateOutput
	if d.Error == nil {
		if err := json.Unmarshal(d.Data, &out); err != nil {
			t.Fatal(err)
		}
	}
	return out, d.Error
}

func TestSelfUpdateReplacesTheRunningArmcadeWithTheNewestRelease(t *testing.T) {
	r := newSelfReleases(t, "v0.2.0", "v0.1.0", "v0.2.0")
	env, self := r.env(t, "v0.1.0")

	got, err := selfUpdate(t, env, "--check")
	if err != nil || got != (selfUpdateOutput{Current: "v0.1.0", Latest: "v0.2.0"}) {
		t.Fatalf("--check: %+v, %v", got, err)
	}
	if data, _ := os.ReadFile(self); string(data) != "old" {
		t.Fatal("--check replaced armcade")
	}
	got, err = selfUpdate(t, env)
	if err != nil || got != (selfUpdateOutput{Current: "v0.1.0", Latest: "v0.2.0", Updated: true}) {
		t.Fatalf("update: %+v, %v", got, err)
	}
	data, _ := os.ReadFile(self)
	info, _ := os.Stat(self)
	if string(data) != string(r.binaries["v0.2.0"]) || info.Mode().Perm() != 0o755 {
		t.Errorf("armcade is now %q, %v", data, info.Mode())
	}
	if entries, _ := os.ReadDir(filepath.Dir(self)); len(entries) != 1 {
		t.Errorf("left %v beside armcade", entries)
	}
}

func TestSelfUpdateKeepsANewerOrEqualArmcade(t *testing.T) {
	r := newSelfReleases(t, "v0.2.0", "v0.2.0")
	for _, current := range []string{"v0.2.0", "v0.2.0-3-gabc1234", "v0.3.0"} {
		env, self := r.env(t, current)
		got, err := selfUpdate(t, env)
		if data, _ := os.ReadFile(self); err != nil || got.Updated || string(data) != "old" {
			t.Errorf("%s: %+v, %v, armcade %q", current, got, err, data)
		}
	}
}

func TestSelfUpdateInstallsAVersionAskedFor(t *testing.T) {
	r := newSelfReleases(t, "v0.2.0", "v0.1.0", "v0.2.0")
	env, self := r.env(t, "v0.2.0")
	got, err := selfUpdate(t, env, "--version", "v0.1.0")
	if data, _ := os.ReadFile(self); err != nil || !got.Updated || string(data) != string(r.binaries["v0.1.0"]) {
		t.Errorf("back to v0.1.0: %+v, %v, armcade %q", got, err, data)
	}
	if _, err := selfUpdate(t, env, "--version", "v9.9.9"); err == nil || err.Code != errs.CodeNotFound {
		t.Errorf("a release that does not exist: %v", err)
	}
}

func TestSelfUpdateRefusesWhatItCannotCheck(t *testing.T) {
	for name, tt := range map[string]struct {
		sums string
		code errs.Code
	}{
		"a binary that does not match": {strings.Repeat("0", 64) + "  armcade-linux-" + string(platform.Current()) + "\n", errs.CodeInvalidFile},
		"no line for the binary":       {strings.Repeat("0", 64) + "  armcade-linux-riscv64\n", errs.CodeInvalidFile},
	} {
		r := newSelfReleases(t, "v0.2.0", "v0.2.0")
		r.sums["v0.2.0"] = tt.sums
		env, self := r.env(t, "v0.1.0")
		if _, err := selfUpdate(t, env); err == nil || err.Code != tt.code {
			t.Errorf("%s: got %v, want %s", name, err, tt.code)
		}
		if data, _ := os.ReadFile(self); string(data) != "old" {
			t.Errorf("%s: armcade was replaced", name)
		}
		if entries, _ := os.ReadDir(filepath.Dir(self)); len(entries) != 1 {
			t.Errorf("%s: left %v beside armcade", name, entries)
		}
	}
	r := newSelfReleases(t, "v0.2.0", "v0.2.0")
	env, _ := r.env(t, "v0.1.0")
	env.Arch = "riscv64"
	if _, err := selfUpdate(t, env); err == nil || err.Code != errs.CodeBuildUnavailable {
		t.Errorf("no build for the device: %v", err)
	}
}

func TestSelfUpdateContract(t *testing.T) {
	r := newSelfReleases(t, "v0.2.0", "v0.2.0")
	env, _ := r.env(t, "v0.1.0")
	args := []string{"--json", "self", "update", "--check"}
	golden(t, "self-update-check", args, runEnv(t, env, nil, args...).stdout)
}
