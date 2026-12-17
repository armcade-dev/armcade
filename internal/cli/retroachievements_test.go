package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/games"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/retroachievements"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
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

// raHashDir returns a folder holding a SNES ROM, which RetroAchievements hashes, and a Switch game, which it has no
// sets for.
func raHashDir(t *testing.T) (dir, snes string) {
	t.Helper()
	dir, err := paths.Resolve(t.TempDir()) // as games are named
	if err != nil {
		t.Fatal(err)
	}
	snes = filepath.Join(dir, "Super Mario World (USA).sfc")
	write(t, snes, strings.Repeat("\xa5", 0x8000))
	write(t, filepath.Join(dir, "Mario Kart 8 Deluxe (Europe).nsp"), string(systemstest.SwitchGame("0100152000022000")))
	return dir, snes
}

func TestRAHashContract(t *testing.T) {
	dir, _ := raHashDir(t)
	args := []string{"ra", "hash", dir}
	r := runIn(t, testDirs(t), append([]string{"--json"}, args...)...)
	golden(t, "ra-hash", args, strings.ReplaceAll(r.stdout, dir, "$ROMS"))
}

func TestMovingOrRemovingAGameForgetsItsHash(t *testing.T) {
	dirs := testDirs(t)
	cached := func(path string) bool {
		_, err := os.Stat(filepath.Join(dirs.Cache(), "retroachievements", "hashes", paths.GameFileName(path)+".ra"))
		return err == nil
	}
	dir, snes := raHashDir(t)
	if r := runIn(t, dirs, "ra", "hash", snes); r.code != ExitOK || !cached(snes) {
		t.Fatalf("ra hash: %d %s; cached %v", r.code, r.stderr, cached(snes))
	}
	if r := runIn(t, dirs, "games", "move", snes, filepath.Join(dir, "moved")); r.code != ExitOK {
		t.Fatalf("games move: %d %s", r.code, r.stderr)
	}
	if cached(snes) {
		t.Error("the moved game's hash is still cached under its old path")
	}
	moved := filepath.Join(dir, "moved", filepath.Base(snes))
	if r := runIn(t, dirs, "ra", "hash", moved); r.code != ExitOK || !cached(moved) {
		t.Fatalf("ra hash: %d %s; cached %v", r.code, r.stderr, cached(moved))
	}
	if r := runIn(t, dirs, "games", "remove", moved); r.code != ExitOK {
		t.Fatalf("games remove: %d %s", r.code, r.stderr)
	}
	if cached(moved) {
		t.Error("the removed game's hash is still cached")
	}
}

// A dump that cannot be hashed is an item of its own with ra_unhashable, and the games after it still come.
func TestADumpThatCannotBeHashedIsAProblemAndTheScanGoesOn(t *testing.T) {
	dirs := testDirs(t)
	dir, err := paths.Resolve(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "A.sfc"), strings.Repeat("\xa5", 0x8000))
	// A PlayStation disc whose boot executable rcheevos cannot find: recognised, but not hashable.
	write(t, filepath.Join(dir, "B.bin"), string(systemstest.RawBin(systemstest.PSXDisc("SCES_003.44"))))
	write(t, filepath.Join(dir, "B.cue"), "FILE \"B.bin\" BINARY\n  TRACK 01 MODE2/2352\n    INDEX 01 00:00:00\n")
	write(t, filepath.Join(dir, "C.sfc"), strings.Repeat("\x5a", 0x8000))
	r := runIn(t, dirs, "--json", "ra", "hash", dir)
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	got := make([]raItem, 0, len(lines)-1)
	for _, line := range lines[:len(lines)-1] { // the envelope last
		var item raItem
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			t.Fatal(err)
		}
		got = append(got, item)
	}
	if r.code != ExitOK || len(got) != 3 || !strings.Contains(lines[len(lines)-1], `"count":3`) {
		t.Fatalf("ra hash: %d, %d items\n%s", r.code, len(got), r.stdout)
	}
	if got[0].Hash == "" || got[2].Hash == "" {
		t.Errorf("the good ROMs: %+v, %+v", got[0], got[2])
	}
	b := got[1]
	if b.Hash != "" || b.Console != 12 || len(b.Problems) != 1 || b.Problems[0].Code != errs.CodeRAUnhashable ||
		b.Problems[0].Params["path"] != filepath.Join(dir, "B.cue") {
		t.Errorf("the bad dump: %+v %+v", b, b.Problems)
	}
	entries, _ := os.ReadDir(filepath.Join(dirs.Cache(), "retroachievements", "hashes"))
	for _, e := range entries {
		if strings.Contains(e.Name(), "B.cue") {
			t.Errorf("a hash cached for the bad dump: %s", e.Name())
		}
	}
}

// A Famicom Disk System disk, an NES game to armcade, is hashed and looked up under RetroAchievements' FDS console.
func TestAFamicomDiskSystemDiskIsLookedUpUnderItsOwnConsole(t *testing.T) {
	dir, err := paths.Resolve(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fds := filepath.Join(dir, "Zelda no Densetsu (Japan).fds")
	write(t, fds, "FDS\x1a"+strings.Repeat("\x00", 12)+strings.Repeat("\x5a", 65500))
	var consoles []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		consoles = append(consoles, r.FormValue("s"))
		_, _ = w.Write([]byte(`{"Success":true,"Response":[]}`))
	}))
	t.Cleanup(s.Close)
	dirs := testDirs(t)
	r := runIn(t, dirs, "--json", "ra", "hash", fds)
	var item raItem
	if err := json.Unmarshal([]byte(strings.SplitN(r.stdout, "\n", 2)[0]), &item); err != nil || item.Hash == "" ||
		item.Console != 81 {
		t.Errorf("ra hash: %d %s", r.code, r.stdout)
	}
	d := raShowOf(t, runEnv(t, raShowEnv(t, dirs, s, ""), nil, "--json", "ra", "show", fds))
	if d.Hash != item.Hash || len(d.Problems) != 1 || d.Problems[0].Code != errs.CodeRADumpUnknown ||
		!slices.Equal(consoles, []string{"81"}) {
		t.Errorf("ra show: %+v %+v; systemgames of consoles %v", d, d.Problems, consoles)
	}
}

// A game whose files went between the walk and its hash (no Files left) is an item with ra_unhashable, and the
// games after it still come.
func TestAGameGoneMidScanIsUnhashableAndTheScanGoesOn(t *testing.T) {
	dir, snes := raHashDir(t)
	gone := filepath.Join(dir, "Gone (USA).sfc")
	listed := func(yield func(games.Listed[games.Game]) bool) {
		_ = yield(games.Listed[games.Game]{Found: games.Game{Path: gone, System: "snes"}}) &&
			yield(games.Listed[games.Game]{Found: games.Game{Path: snes, System: "snes", Files: []string{snes}}})
	}
	var got []raItem
	for item := range raHashItems(listed, retroachievements.HashCache{Dir: t.TempDir()}) {
		got = append(got, item.(raItem))
	}
	if len(got) != 2 || len(got[0].Problems) != 1 || got[0].Problems[0].Code != errs.CodeRAUnhashable ||
		got[1].Hash != raSNESHash || got[1].Problems == nil {
		t.Errorf("items: %+v", got)
	}
}

// raSNESHash is the hash of raHashDir's SNES ROM.
const raSNESHash = "98beb8bfbd5ebd919e0e55c0d3f12d32"

// raShowServer is a RetroAchievements that knows raHashDir's SNES ROM as game 228 and raListDir's NES ROM as game
// 1000, and accepts user "ana" with token "tok"; it refuses token "refused" with HTTP 200, as RetroAchievements may,
// and any other with HTTP 401. It records each request's r and s, c or g (as "systemgames 3"), and fails the test on
// any that is not a read of games, sets, progress or unlocks.
func raShowServer(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var seen []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := r.FormValue("r")
		seen = append(seen, strings.TrimSpace(req+" "+r.FormValue("s")+r.FormValue("c")+r.FormValue("g")))
		if req != "systemgames" && (!strings.EqualFold(r.FormValue("u"), "ana") || r.FormValue("t") != "tok") {
			if r.FormValue("t") != "refused" {
				w.WriteHeader(http.StatusUnauthorized)
			}
			_, _ = w.Write([]byte(`{"Success":false,"Error":"Invalid credentials","Code":"invalid_credentials"}`))
			return
		}
		switch {
		case req == "systemgames" && r.FormValue("s") == "3":
			_, _ = w.Write([]byte(`{"Success":true,"Response":[
				{"ID":1,"Title":"Other","ImageUrl":"https://media.example/1.png","NumAchievements":5,"Points":50,
				 "SupportedHashes":["00000000000000000000000000000000"]},
				{"ID":228,"Title":"Super Mario World","ImageUrl":"https://media.example/228.png","NumAchievements":4,
				 "Points":40,"SupportedHashes":["98BEB8BFBD5EBD919E0E55C0D3F12D32"]}]}`))
		case req == "systemgames" && r.FormValue("s") == "7":
			_, _ = w.Write([]byte(`{"Success":true,"Response":[{"ID":1000,"Title":"The Legend of Zelda",
				"ImageUrl":"https://media.example/1000.png","NumAchievements":30,"Points":300,
				"SupportedHashes":["` + raNESHash + `"]}]}`))
		case req == "allprogress" && r.FormValue("c") == "3":
			_, _ = w.Write([]byte(`{"Success":true,"Response":{"1":{"Achievements":5,"Unlocked":5,"UnlockedHardcore":5},
				"228":{"Achievements":4,"Unlocked":2,"UnlockedHardcore":1}}}`))
		case req == "allprogress" && r.FormValue("c") == "7":
			_, _ = w.Write([]byte(`{"Success":true,"Response":[]}`))
		case req == "achievementsets" && r.FormValue("g") == "228":
			_, _ = w.Write([]byte(`{"Success":true,"Sets":[{"Type":"core","Achievements":[
				{"ID":341,"Title":"Yoshi","Description":"Find Yoshi","Points":5,"Flags":3,"BadgeURL":"https://media.example/b/341.png",
				 "BadgeLockedURL":"https://media.example/b/341_lock.png","Type":"progression","Rarity":80.5,"RarityHardcore":60.1},
				{"ID":342,"Title":"Cape","Description":"Fly","Points":10,"Flags":3,"BadgeURL":"https://media.example/b/342.png",
				 "BadgeLockedURL":"https://media.example/b/342_lock.png","Type":"missable","Rarity":40,"RarityHardcore":20},
				{"ID":344,"Title":"Coins","Description":"Get 99","Points":10,"Flags":3,"BadgeURL":"https://media.example/b/344.png",
				 "BadgeLockedURL":"https://media.example/b/344_lock.png","Type":null,"Rarity":30,"RarityHardcore":15},
				{"ID":343,"Title":"Star Road","Description":"Find it","Points":15,"Flags":3,"BadgeURL":"https://media.example/b/343.png",
				 "BadgeLockedURL":"https://media.example/b/343_lock.png","Type":"win_condition","Rarity":10,"RarityHardcore":5},
				{"ID":900,"Title":"Draft","Description":"Unofficial","Points":1,"Flags":5,"BadgeURL":"","BadgeLockedURL":"",
				 "Type":null,"Rarity":0,"RarityHardcore":0},
				{"ID":101000001,"Title":"Warning: Unknown Emulator","Description":"","Points":0,"Flags":3,"BadgeURL":"",
				 "BadgeLockedURL":"","Type":null,"Rarity":0,"RarityHardcore":0}]},
				{"Type":"bonus","Achievements":[{"ID":500,"Title":"Bonus","Description":"","Points":5,"Flags":3,
				 "BadgeURL":"","BadgeLockedURL":"","Type":null,"Rarity":0,"RarityHardcore":0}]}]}`))
		case req == "unlocks" && r.FormValue("g") == "228" && r.FormValue("h") == "0":
			_, _ = w.Write([]byte(`{"Success":true,"UserUnlocks":[341,342,101000001]}`))
		case req == "unlocks" && r.FormValue("g") == "228" && r.FormValue("h") == "1":
			_, _ = w.Write([]byte(`{"Success":true,"UserUnlocks":[341]}`))
		default:
			t.Errorf("unexpected request to RetroAchievements: %v", r.Form)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(s.Close)
	return s, &seen
}

// raShowEnv returns an environment on dirs whose RetroAchievements is s, signed in with token when it is not "".
func raShowEnv(t *testing.T, dirs paths.Dirs, s *httptest.Server, token string) *Env {
	t.Helper()
	if token != "" {
		if err := retroachievements.Save(dirs.Secrets(), retroachievements.Account{User: "Ana", Token: token}); err != nil {
			t.Fatal(err)
		}
	}
	env := testEnv(dirs)
	env.HTTP, env.RAURL = s.Client(), s.URL
	return env
}

// offlineEnv returns an environment on dirs, as the one that cached what it could, now without network.
func offlineEnv(dirs paths.Dirs) *Env {
	env := testEnv(dirs)
	env.HTTP, env.RAURL = &http.Client{Transport: offlineRA{}}, "https://retroachievements.invalid"
	return env
}

func TestRAShowContract(t *testing.T) {
	dir, snes := raHashDir(t)
	unknown := filepath.Join(dir, "Unknown (USA).sfc")
	write(t, unknown, strings.Repeat("\x11", 0x8000))
	s, _ := raShowServer(t)
	cached := testDirs(t) // what an earlier show cached, for the offline case
	if r := runEnv(t, raShowEnv(t, cached, s, "tok"), nil, "ra", "show", snes); r.code != ExitOK {
		t.Fatalf("online: %d %s", r.code, r.stderr)
	}
	for _, c := range []struct {
		name string
		env  *Env
		path string
	}{
		{"ra-show", raShowEnv(t, testDirs(t), s, "tok"), snes},
		{"ra-show-signed-out", raShowEnv(t, testDirs(t), s, ""), snes},
		{"ra-show-unknown", raShowEnv(t, testDirs(t), s, ""), unknown},
		{"ra-show-unsupported", raShowEnv(t, testDirs(t), s, ""), filepath.Join(dir, "Mario Kart 8 Deluxe (Europe).nsp")},
		{"ra-show-offline", offlineEnv(cached), snes},
		{"ra-show-refused", raShowEnv(t, testDirs(t), s, "refused"), snes},
	} {
		args := []string{"ra", "show", c.path}
		r := runEnv(t, c.env, nil, append([]string{"--json"}, args...)...)
		if r.code != ExitOK {
			t.Errorf("%s: exit %d %s", c.name, r.code, r.stderr)
		}
		golden(t, c.name, []string{"ra", "show", strings.ReplaceAll(c.path, dir, "$ROMS")},
			strings.ReplaceAll(r.stdout, dir, "$ROMS"))
	}
}

// ra show only reads: it never starts a session, pings or awards, which would show the player as playing.
func TestRAShowNeverStartsASession(t *testing.T) {
	_, snes := raHashDir(t)
	s, seen := raShowServer(t)
	r := runEnv(t, raShowEnv(t, testDirs(t), s, "tok"), nil, "ra", "show", snes)
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, "Super Mario World: 2/4 (1 hardcore)\nstory 1/2, next: Star Road\n") ||
		!strings.Contains(r.stdout, "✓") || !strings.Contains(r.stdout, "missable") {
		t.Fatalf("ra show: %d %s %s", r.code, r.stdout, r.stderr)
	}
	for _, req := range *seen {
		if r := strings.Fields(req)[0]; r != "systemgames" && r != "achievementsets" && r != "unlocks" {
			t.Errorf("requested %q", req)
		}
	}
	if !slices.Contains(*seen, "unlocks 228") {
		t.Errorf("the player's unlocks were not read: %v", *seen)
	}
}

type raShowData struct {
	Hash     string         `json:"hash"`
	Game     *raGameSummary `json:"game"`
	Progress *raProgress    `json:"progress"`
	Problems []*errs.Error  `json:"problems"`
}

func raShowOf(t *testing.T, r result) raShowData {
	t.Helper()
	d := decode(t, r.stdout)
	var data raShowData
	if r.code != ExitOK || !d.OK || json.Unmarshal(d.Data, &data) != nil {
		t.Fatalf("ra show: %d %s %s", r.code, r.stdout, r.stderr)
	}
	return data
}

// A token RetroAchievements now refuses still gives the game, with auth_failed so the plugin can ask to sign in.
func TestARefusedTokenStillGivesTheGame(t *testing.T) {
	_, snes := raHashDir(t)
	s, _ := raShowServer(t)
	d := raShowOf(t, runEnv(t, raShowEnv(t, testDirs(t), s, "expired"), nil, "--json", "ra", "show", snes))
	if d.Hash != raSNESHash || d.Game == nil || d.Game.ID != 228 || d.Progress != nil || len(d.Problems) != 1 ||
		d.Problems[0].Code != errs.CodeAuthFailed || d.Problems[0].Params["service"] != "retroachievements" {
		t.Errorf("refused token: %+v %+v", d, d.Problems)
	}
}

// A server that takes the request and never answers is offline after raTimeout: the game from the stale cached
// listing, the last-known progress, and download_failed.
func TestAServerThatHangsStillGivesTheGame(t *testing.T) {
	dirs := testDirs(t)
	_, snes := raHashDir(t)
	s, _ := raShowServer(t)
	if r := runEnv(t, raShowEnv(t, dirs, s, "tok"), nil, "ra", "show", snes); r.code != ExitOK {
		t.Fatalf("online: %d %s", r.code, r.stderr)
	}
	release := make(chan struct{})
	var mu sync.Mutex
	var seen []string
	hung := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.FormValue("r"))
		mu.Unlock()
		select {
		case <-r.Context().Done(): // the client gave up
		case <-release:
		}
	}))
	t.Cleanup(hung.Close)
	t.Cleanup(func() { close(release) }) // before Close, which waits for the handler
	defer func(old time.Duration) { raTimeout = old }(raTimeout)
	raTimeout = 100 * time.Millisecond
	env := raShowEnv(t, dirs, hung, "")
	stale := time.Now().Add(8 * 24 * time.Hour) // past the listings' 7 days: each is asked for again
	env.Now = func() time.Time { return stale }
	d := raShowOf(t, runEnv(t, env, nil, "--json", "ra", "show", snes))
	if d.Game == nil || d.Game.Title != "Super Mario World" || d.Progress == nil || d.Progress.Unlocked != 2 ||
		len(d.Problems) != 1 || d.Problems[0].Code != errs.CodeDownloadFailed {
		t.Errorf("server hung: %+v %+v", d, d.Problems)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(seen, []string{"systemgames"}) {
		t.Errorf("requests after the first failure, or the stale listing not asked for again: %v", seen)
	}
}

// Offline with nothing cached, there is no game to give: download_failed, a problem as the path is fine.
func TestOfflineWithNoListingIsAProblem(t *testing.T) {
	_, snes := raHashDir(t)
	d := raShowOf(t, runEnv(t, offlineEnv(testDirs(t)), nil, "--json", "ra", "show", snes))
	if d.Hash != raSNESHash || d.Game != nil || len(d.Problems) != 1 || d.Problems[0].Code != errs.CodeDownloadFailed {
		t.Errorf("offline, nothing cached: %+v %+v", d, d.Problems)
	}
}

// Only the path fails ra show.
func TestRAShowFailsOnlyForThePath(t *testing.T) {
	dir, _ := raHashDir(t)
	r := runEnv(t, offlineEnv(testDirs(t)), nil, "--json", "ra", "show", filepath.Join(dir, "gone.sfc"))
	if d := decode(t, r.stdout); r.code == ExitOK || d.OK || d.Error.Code != errs.CodeGameMissing {
		t.Errorf("a missing game: %d %s", r.code, r.stdout)
	}
}

// Right after play, show reads the unlocks, and the library's progress of the console has them with no request.
func TestShowAfterPlayUpdatesTheLibraryProgress(t *testing.T) {
	dirs := testDirs(t)
	_, snes := raHashDir(t)
	s, seen := raShowServer(t)
	env := raShowEnv(t, dirs, s, "tok")
	progress := filepath.Join(dirs.Cache(), "retroachievements", "progress-3.json")
	write(t, progress, `{"user":"Ana","fetched_at":"2026-12-01T00:00:00Z","games":{"228":{"unlocked":0,"unlocked_hardcore":0}}}`)
	if r := runEnv(t, env, nil, "ra", "show", snes); r.code != ExitOK {
		t.Fatalf("ra show: %d %s", r.code, r.stderr)
	}
	requests := len(*seen)
	session, err := env.raSession()
	if err != nil {
		t.Fatal(err)
	}
	p, err := session.Progress(t.Context(), 3, 228)
	if err != nil || p == nil || *p != (retroachievements.Counts{Unlocked: 2, UnlockedHardcore: 1}) {
		t.Errorf("progress after show: %+v %v", p, err)
	}
	if len(*seen) != requests {
		t.Errorf("the library asked again: %v", (*seen)[requests:])
	}
}

func TestLogoutRemovesAccountCaches(t *testing.T) {
	dirs := testDirs(t)
	cache := filepath.Join(dirs.Cache(), "retroachievements")
	for _, name := range []string{"progress-3.json", "unlocks-228.json", "console-3.json", "game-228.json"} {
		write(t, filepath.Join(cache, name), "{}")
	}
	if r := runEnv(t, raEnv(t, dirs, ""), nil, "ra", "logout"); r.code != ExitOK {
		t.Fatalf("logout: %d %s", r.code, r.stderr)
	}
	entries, _ := os.ReadDir(cache)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"console-3.json", "game-228.json"}) {
		t.Errorf("left %v", names)
	}
}

// A refused token keeps the account's last-known progress on the game, from its console's cached progress, without
// the missable counts only the achievements give, and asks allprogress nothing.
func TestARefusedTokenKeepsTheCachedProgress(t *testing.T) {
	dirs := testDirs(t)
	_, snes := raHashDir(t)
	s, seen := raShowServer(t)
	write(t, filepath.Join(dirs.Cache(), "retroachievements", "progress-3.json"),
		`{"user":"Ana","fetched_at":"2026-12-01T00:00:00Z","games":{"228":{"unlocked":3,"unlocked_hardcore":1}}}`)
	d := raShowOf(t, runEnv(t, raShowEnv(t, dirs, s, "refused"), nil, "--json", "ra", "show", snes))
	if d.Game == nil || d.Progress == nil || d.Progress.Unlocked != 3 || d.Progress.UnlockedHardcore != 1 ||
		d.Progress.MissableLocked != nil || d.Progress.MissableLockedHardcore != nil ||
		len(d.Problems) != 1 || d.Problems[0].Code != errs.CodeAuthFailed {
		t.Errorf("refused token, cached progress: %+v %+v %+v", d, d.Progress, d.Problems)
	}
	if slices.Contains(*seen, "allprogress 3") {
		t.Errorf("requested allprogress: %v", *seen)
	}
}

func TestRAShowTextSaysMissableLeftAndBeaten(t *testing.T) {
	two, zero := 2, 0
	achievements := []retroachievements.Achievement{{ID: 1, Title: "Go"}, {ID: 2, Title: "End"}}
	for _, c := range []struct {
		story    retroachievements.Story
		missable *int
		want     string
	}{
		{retroachievements.Story{Total: 2, Unlocked: 1, Next: 2}, &two, "story 1/2, next: End; 2 missable left"},
		{retroachievements.Story{Total: 2, Unlocked: 2, Beaten: true}, &zero, "story 2/2, beaten"},
	} {
		out := raShowOutput{raItem{Game: &raGameSummary{Title: "Game", Achievements: 2},
			Progress: &raProgress{Unlocked: 1, MissableLocked: c.missable}, Story: &c.story, Achievements: achievements}}
		if got := strings.SplitN(out.String(), "\n", 3)[1]; got != c.want {
			t.Errorf("story line %q, want %q", got, c.want)
		}
	}
}

// raNESHash is the hash of raListDir's NES ROM.
const raNESHash = "5A6CF859C3551CFDF35DD07614D3CECC"

// raListDir returns raHashDir with an SNES ROM RetroAchievements does not know, a copy of the one it knows, and an
// NES ROM it knows: two consoles.
func raListDir(t *testing.T) string {
	t.Helper()
	dir, _ := raHashDir(t)
	write(t, filepath.Join(dir, "Unknown (USA).sfc"), strings.Repeat("\x11", 0x8000))
	write(t, filepath.Join(dir, "Super Mario World (USA) (Rev 1).sfc"), strings.Repeat("\xa5", 0x8000))
	write(t, filepath.Join(dir, "Zelda (USA).nes"),
		"NES\x1a\x02\x01"+strings.Repeat("\x00", 10)+strings.Repeat("\x3c", 0x8000+0x2000))
	return dir
}

func TestRAListContract(t *testing.T) {
	dir, _ := raHashDir(t)
	write(t, filepath.Join(dir, "Unknown (USA).sfc"), strings.Repeat("\x11", 0x8000))
	s, _ := raShowServer(t)
	for _, c := range []struct {
		name  string
		token string
	}{
		{"ra-list", "tok"},
		{"ra-list-signed-out", ""},
	} {
		args := []string{"ra", "list", dir}
		r := runEnv(t, raShowEnv(t, testDirs(t), s, c.token), nil, append([]string{"--json"}, args...)...)
		if r.code != ExitOK {
			t.Errorf("%s: exit %d %s", c.name, r.code, r.stderr)
		}
		golden(t, c.name, []string{"ra", "list", "$ROMS"}, strings.ReplaceAll(r.stdout, dir, "$ROMS"))
	}
}

// raListOf runs ra list (as ls) in JSON and returns its items by file name.
func raListOf(t *testing.T, env *Env, dir string) map[string]raItem {
	t.Helper()
	r := runEnv(t, env, nil, "--json", "ra", "ls", dir)
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if r.code != ExitOK || !strings.Contains(lines[len(lines)-1], `"ok":true`) {
		t.Fatalf("ra list: %d %s %s", r.code, r.stdout, r.stderr)
	}
	items := map[string]raItem{}
	for _, line := range lines[:len(lines)-1] {
		var item raItem
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			t.Fatal(err)
		}
		items[filepath.Base(item.Path)] = item
	}
	return items
}

// A library reads each console's listing and progress once, at its first game; a game the progress does not list
// has none unlocked.
func TestRAListReadsEachConsoleOnce(t *testing.T) {
	dir := raListDir(t)
	s, seen := raShowServer(t)
	items := raListOf(t, raShowEnv(t, testDirs(t), s, "tok"), dir)
	slices.Sort(*seen)
	if want := []string{"allprogress 3", "allprogress 7", "systemgames 3", "systemgames 7"}; !slices.Equal(*seen, want) {
		t.Errorf("requests %v, want %v", *seen, want)
	}
	for name, want := range map[string]raProgress{"Super Mario World (USA).sfc": {Unlocked: 2, UnlockedHardcore: 1},
		"Super Mario World (USA) (Rev 1).sfc": {Unlocked: 2, UnlockedHardcore: 1}, "Zelda (USA).nes": {}} {
		if it := items[name]; it.Game == nil || it.Progress == nil || *it.Progress != want || len(it.Problems) != 0 {
			t.Errorf("%s: %+v %+v", name, it, it.Progress)
		}
	}
	if it := items["Unknown (USA).sfc"]; it.Game != nil || it.Progress != nil || len(it.Problems) != 1 ||
		it.Problems[0].Code != errs.CodeRADumpUnknown {
		t.Errorf("the unknown dump: %+v %+v", it, it.Problems)
	}
}

// Offline with nothing cached, a library of two consoles makes one request: each game has download_failed.
func TestRAListOfflineWithAColdCacheMakesOneRequest(t *testing.T) {
	dirs := testDirs(t)
	dir := raListDir(t)
	if err := retroachievements.Save(dirs.Secrets(), retroachievements.Account{User: "Ana", Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	requests := 0
	env := testEnv(dirs)
	env.HTTP, env.RAURL = &http.Client{Transport: countingOffline{&requests}}, "https://retroachievements.invalid"
	items := raListOf(t, env, dir)
	if requests != 1 {
		t.Errorf("%d requests, want 1", requests)
	}
	for name, it := range items {
		if it.Hash == "" { // the Switch game: no request to make
			continue
		}
		if it.Game != nil || it.Progress != nil || len(it.Problems) != 1 || it.Problems[0].Code != errs.CodeDownloadFailed {
			t.Errorf("%s: %+v %+v", name, it, it.Problems)
		}
	}
}

// countingOffline fails every request, as without network, and counts them.
type countingOffline struct{ n *int }

func (c countingOffline) RoundTrip(*http.Request) (*http.Response, error) {
	*c.n++
	return nil, errs.New(errs.CodeInternal, nil, "offline")
}

// A refused token over two consoles: each game keeps its listing and auth_failed, a game with cached same-user
// progress keeps it, and allprogress is asked once.
func TestRAListWithARefusedTokenAsksAllprogressOnce(t *testing.T) {
	dirs := testDirs(t)
	dir := raListDir(t)
	s, seen := raShowServer(t)
	// Fetched in 2020, past the 5 minutes against the frozen clock (2026-12-01): allprogress is asked for.
	write(t, filepath.Join(dirs.Cache(), "retroachievements", "progress-3.json"),
		`{"user":"Ana","fetched_at":"2020-01-01T00:00:00Z","games":{"228":{"unlocked":3,"unlocked_hardcore":1}}}`)
	items := raListOf(t, raShowEnv(t, dirs, s, "refused"), dir)
	for name, it := range items {
		if it.Game == nil {
			continue
		}
		if len(it.Problems) != 1 || it.Problems[0].Code != errs.CodeAuthFailed {
			t.Errorf("%s: %+v", name, it.Problems)
		}
		wantProgress := it.System == "snes"
		if got := it.Progress != nil; got != wantProgress || (got && *it.Progress != raProgress{Unlocked: 3, UnlockedHardcore: 1}) {
			t.Errorf("%s: progress %+v", name, it.Progress)
		}
	}
	if items["Zelda (USA).nes"].Game == nil || items["Super Mario World (USA).sfc"].Game == nil {
		t.Errorf("games lost: %+v", items)
	}
	n := 0
	for _, r := range *seen {
		if strings.HasPrefix(r, "allprogress") {
			n++
		}
	}
	if n != 1 || !slices.Contains(*seen, "systemgames 3") || !slices.Contains(*seen, "systemgames 7") {
		t.Errorf("requests %v", *seen)
	}
}

func TestRAListText(t *testing.T) {
	dir := raListDir(t)
	s, _ := raShowServer(t)
	for _, c := range []struct {
		token string
		want  []string
	}{
		{"tok", []string{"PROGRESS GAME SYSTEM PATH", "2/4 Super Mario World snes", "0/30 The Legend of Zelda nes",
			"unknown - snes", "unsupported - switch"}},
		{"", []string{"-/4 Super Mario World snes", "-/30 The Legend of Zelda nes"}},
	} {
		r := runEnv(t, raShowEnv(t, testDirs(t), s, c.token), nil, "ra", "list", dir)
		for _, want := range c.want {
			if r.code != ExitOK || !strings.Contains(strings.Join(strings.Fields(r.stdout), " "), want) {
				t.Errorf("signed in %v: no %q in\n%s%s", c.token != "", want, r.stdout, r.stderr)
			}
		}
	}
	r := runEnv(t, offlineEnv(testDirs(t)), nil, "ra", "list", dir)
	if r.code != ExitOK || !strings.Contains(strings.Join(strings.Fields(r.stdout), " "), "offline - snes") {
		t.Errorf("offline: %s", r.stdout)
	}
}
