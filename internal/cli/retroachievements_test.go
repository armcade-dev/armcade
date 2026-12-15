package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
)

// raEnv returns an environment on dirs whose RetroAchievements answers for user "ana", password "pw", token "tok";
// password is what stdin holds.
func raEnv(t *testing.T, dirs paths.Dirs, password string) *Env {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.FormValue("u"), "ana") || (r.FormValue("p") != "pw" && r.FormValue("t") != "tok") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"Success":false,"Error":"Invalid User/Password combination.","Code":"invalid_credentials"}`))
			return
		}
		_, _ = w.Write([]byte(`{"Success":true,"User":"Ana","Token":"tok","Score":120,"SoftcoreScore":7}`))
	}))
	t.Cleanup(s.Close)
	env := testEnv(dirs)
	env.HTTP, env.RAURL, env.Stdin = s.Client(), s.URL, strings.NewReader(password+"\n")
	return env
}

func TestRetroAchievementsContract(t *testing.T) {
	dirs := testDirs(t)
	replacer := strings.NewReplacer(filepath.Dir(dirs.UserData), "$HOME")
	for _, s := range []struct {
		name     string
		password string
		args     []string
	}{
		{"ra-login", "pw", []string{"ra", "login", "--username", "ana"}},
		{"ra-status", "", []string{"ra", "status"}},
		{"ra-logout", "", []string{"ra", "logout"}},
		{"ra-status-signed-out", "", []string{"ra", "status"}},
		{"error-auth-failed", "wrong", []string{"ra", "login", "--username", "ana"}},
	} {
		r := runEnv(t, raEnv(t, dirs, s.password), nil, append([]string{"--json"}, s.args...)...)
		golden(t, s.name, s.args, replacer.Replace(r.stdout))
	}
}

func TestLoginSignsEveryEmulatorInAndKeepsOnlyTheToken(t *testing.T) {
	dirs := testDirs(t)
	if r := runEnv(t, raEnv(t, dirs, "pw"), nil, "ra", "login", "--username", "ana"); r.code != ExitOK {
		t.Fatalf("login: %d %s", r.code, r.stderr)
	}
	secrets, _ := os.ReadFile(dirs.Secrets())
	if strings.Contains(string(secrets), "pw") || !strings.Contains(string(secrets), `"token": "tok"`) {
		t.Errorf("secrets.json: %s", secrets)
	}
	home := emulators.Home{Config: dirs.UserConfig, Data: dirs.UserData}
	for id, u := range achievementsUsers() {
		if s, _ := u.ReadAchievements(home); s.Account != (emulators.Achievements{User: "Ana", Token: "tok"}) {
			t.Errorf("%s: %+v", id, s)
		}
	}
	if r := runEnv(t, raEnv(t, dirs, ""), nil, "ra", "login", "--username", "ana"); r.code != ExitUsage {
		t.Errorf("no password: code %d, want usage", r.code)
	}
}

// The account is the user's: every installation of an emulator is signed in, each in its own config, and the
// Flatpak of Dolphin over HTTPS, which its runtime's CA certificates reach.
func TestLoginSignsInEveryBuild(t *testing.T) {
	dirs := testDirs(t)
	env := raEnv(t, dirs, "pw")
	flatpak := withFlatpak(t, env, "dolphin-flatpak", "dolphin", "org.DolphinEmu.dolphin-emu")
	account := func(home emulators.Home) (string, string) {
		data, _ := os.ReadFile(filepath.Join(home.Config, "dolphin-emu", "RetroAchievements.ini"))
		f := ini.Parse(data)
		user, _ := f.Get("Achievements", "Username")
		host, _ := f.Get("Achievements", "HostUrl")
		return user, host
	}
	if r := runEnv(t, env, nil, "ra", "login", "--username", "ana"); r.code != ExitOK {
		t.Fatalf("login: %d %s", r.code, r.stderr)
	}
	if user, host := account(env.home()); user != "Ana" || host != "http://retroachievements.org" {
		t.Errorf("armcade's Dolphin: user %q, host %q; want Ana over HTTP", user, host)
	}
	if user, host := account(flatpak); user != "Ana" || host != "" {
		t.Errorf("the Flatpak: user %q, host %q; want Ana on Dolphin's own HTTPS host", user, host)
	}
	if _, err := os.Stat(filepath.Join(flatpak.Config, "ppsspp")); err == nil {
		t.Error("another emulator's account written into the Flatpak's config")
	}
	if r := runEnv(t, env, nil, "ra", "logout"); r.code != ExitOK {
		t.Fatalf("logout: %d %s", r.code, r.stderr)
	}
	if user, _ := account(flatpak); user != "" {
		t.Errorf("the Flatpak after logout: user %q", user)
	}
}

func TestRunRestoresAnAccountTheEmulatorLost(t *testing.T) {
	dirs := testDirs(t)
	env := raEnv(t, dirs, "pw")
	if r := runEnv(t, env, nil, "ra", "login", "--username", "ana"); r.code != ExitOK {
		t.Fatalf("login: %s", r.stderr)
	}
	home := env.home()
	if err := (emulators.ARMSX2{}).SetAchievements(home, emulators.Achievements{}); err != nil { // a refused login
		t.Fatal(err)
	}
	armsx2 := emulators.Build{ID: "armsx2", Emulator: emulators.ARMSX2{}}
	if err := env.prepare(armsx2); err != nil {
		t.Fatal(err)
	}
	if s, _ := (emulators.ARMSX2{}).ReadAchievements(home); s.Account.Token != "tok" || !s.Enabled {
		t.Errorf("after prepare: %+v", s)
	}
}

func TestStatusOfflineStillTellsWhoIsSignedIn(t *testing.T) {
	dirs := testDirs(t)
	if r := runEnv(t, raEnv(t, dirs, "pw"), nil, "ra", "login", "--username", "ana"); r.code != ExitOK {
		t.Fatalf("login: %s", r.stderr)
	}
	offline := &Env{Dirs: dirs, Arch: platform.Current(), Catalog: catalog.Embedded{}, HTTP: &http.Client{Transport: offlineRA{}},
		RAURL: "https://retroachievements.invalid"}
	r := runEnv(t, offline, nil, "--json", "ra", "status")
	if d := decode(t, r.stdout); !d.OK || !strings.Contains(string(d.Data), `"user":"Ana"`) ||
		strings.Contains(string(d.Data), "score") {
		t.Errorf("offline status: %s", r.stdout)
	}
}

// offlineRA fails every request, as without network.
type offlineRA struct{}

func (offlineRA) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errs.New(errs.CodeInternal, nil, "offline")
}
