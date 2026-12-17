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
	got := make([]raHashItem, 0, len(lines)-1)
	for _, line := range lines[:len(lines)-1] { // the envelope last
		var item raHashItem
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
	var item raHashItem
	if err := json.Unmarshal([]byte(strings.SplitN(r.stdout, "\n", 2)[0]), &item); err != nil || item.Hash == "" ||
		item.Console != 81 {
		t.Errorf("ra hash: %d %s", r.code, r.stdout)
	}
	d := raGameOf(t, runEnv(t, raGameEnv(t, dirs, s, ""), nil, "--json", "ra", "game", fds))
	if d.Hash != item.Hash || len(d.Problems) != 1 || d.Problems[0].Code != errs.CodeRADumpUnknown ||
		!slices.Equal(consoles, []string{"81"}) {
		t.Errorf("ra game: %+v %+v; systemgames of consoles %v", d, d.Problems, consoles)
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
	var got []raHashItem
	for item := range raHashItems(listed, retroachievements.HashCache{Dir: t.TempDir()}) {
		got = append(got, item.(raHashItem))
	}
	if len(got) != 2 || len(got[0].Problems) != 1 || got[0].Problems[0].Code != errs.CodeRAUnhashable ||
		got[1].Hash != raGameHash || got[1].Problems == nil {
		t.Errorf("items: %+v", got)
	}
}

// raGameHash is the hash of raHashDir's SNES ROM.
const raGameHash = "98beb8bfbd5ebd919e0e55c0d3f12d32"

// raGameServer is a RetroAchievements that knows raHashDir's SNES ROM as game 228 and accepts user "ana" with token
// "tok". It records each request's r and fails the test on any that is not a read of games, sets or unlocks.
func raGameServer(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var seen []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := r.FormValue("r")
		seen = append(seen, req)
		if req != "systemgames" && (!strings.EqualFold(r.FormValue("u"), "ana") || r.FormValue("t") != "tok") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"Success":false,"Error":"Invalid credentials","Code":"invalid_credentials"}`))
			return
		}
		switch {
		case req == "systemgames" && r.FormValue("s") == "3":
			_, _ = w.Write([]byte(`{"Success":true,"Response":[
				{"ID":1,"Title":"Other","ImageUrl":"https://media.example/1.png","NumAchievements":5,"Points":50,
				 "SupportedHashes":["00000000000000000000000000000000"]},
				{"ID":228,"Title":"Super Mario World","ImageUrl":"https://media.example/228.png","NumAchievements":3,
				 "Points":30,"SupportedHashes":["98BEB8BFBD5EBD919E0E55C0D3F12D32"]}]}`))
		case req == "achievementsets" && r.FormValue("g") == "228":
			_, _ = w.Write([]byte(`{"Success":true,"Sets":[{"Type":"core","Achievements":[
				{"ID":341,"Title":"Yoshi","Description":"Find Yoshi","Points":5,"Flags":3,"BadgeURL":"https://media.example/b/341.png",
				 "BadgeLockedURL":"https://media.example/b/341_lock.png","Type":"progression","Rarity":80.5,"RarityHardcore":60.1},
				{"ID":342,"Title":"Cape","Description":"Fly","Points":10,"Flags":3,"BadgeURL":"https://media.example/b/342.png",
				 "BadgeLockedURL":"https://media.example/b/342_lock.png","Type":null,"Rarity":40,"RarityHardcore":20},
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

// raGameEnv returns an environment on dirs whose RetroAchievements is s, signed in with token when it is not "".
func raGameEnv(t *testing.T, dirs paths.Dirs, s *httptest.Server, token string) *Env {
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

func TestRAGameContract(t *testing.T) {
	dir, snes := raHashDir(t)
	unknown := filepath.Join(dir, "Unknown (USA).sfc")
	write(t, unknown, strings.Repeat("\x11", 0x8000))
	s, _ := raGameServer(t)
	for _, c := range []struct {
		name  string
		token string
		path  string
	}{
		{"ra-game", "tok", snes},
		{"ra-game-signed-out", "", snes},
		{"ra-game-unknown", "", unknown},
		{"ra-game-unsupported", "", filepath.Join(dir, "Mario Kart 8 Deluxe (Europe).nsp")},
	} {
		args := []string{"ra", "game", c.path}
		r := runEnv(t, raGameEnv(t, testDirs(t), s, c.token), nil, append([]string{"--json"}, args...)...)
		if r.code != ExitOK {
			t.Errorf("%s: exit %d %s", c.name, r.code, r.stderr)
		}
		golden(t, c.name, []string{"ra", "game", strings.ReplaceAll(c.path, dir, "$ROMS")}, r.stdout)
	}
}

// ra game only reads: it never starts a session, pings or awards, which would show the player as playing.
func TestRAGameNeverStartsASession(t *testing.T) {
	_, snes := raHashDir(t)
	s, seen := raGameServer(t)
	r := runEnv(t, raGameEnv(t, testDirs(t), s, "tok"), nil, "ra", "game", snes)
	if r.code != ExitOK || !strings.HasPrefix(r.stdout, "Super Mario World: 2/3\n") || !strings.Contains(r.stdout, "✓") {
		t.Fatalf("ra game: %d %s %s", r.code, r.stdout, r.stderr)
	}
	for _, req := range *seen {
		if req != "systemgames" && req != "achievementsets" && req != "unlocks" {
			t.Errorf("requested %q", req)
		}
	}
	if !slices.Contains(*seen, "unlocks") {
		t.Errorf("the player's unlocks were not read: %v", *seen)
	}
}

type raGameData struct {
	Hash     string          `json:"hash"`
	Game     *raGameSummary  `json:"game"`
	Progress *raGameProgress `json:"progress"`
	Problems []*errs.Error   `json:"problems"`
}

func raGameOf(t *testing.T, r result) raGameData {
	t.Helper()
	d := decode(t, r.stdout)
	var data raGameData
	if r.code != ExitOK || !d.OK || json.Unmarshal(d.Data, &data) != nil {
		t.Fatalf("ra game: %d %s %s", r.code, r.stdout, r.stderr)
	}
	return data
}

// A token RetroAchievements now refuses still gives the game, with auth_failed so the plugin can ask to sign in.
func TestARefusedTokenStillGivesTheGame(t *testing.T) {
	_, snes := raHashDir(t)
	s, _ := raGameServer(t)
	d := raGameOf(t, runEnv(t, raGameEnv(t, testDirs(t), s, "expired"), nil, "--json", "ra", "game", snes))
	if d.Hash != raGameHash || d.Game == nil || d.Game.ID != 228 || d.Progress != nil || len(d.Problems) != 1 ||
		d.Problems[0].Code != errs.CodeAuthFailed || d.Problems[0].Params["service"] != "retroachievements" {
		t.Errorf("refused token: %+v %+v", d, d.Problems)
	}
}

// Offline, signed in, with the listing cached: the game from the cache, and download_failed for the account's part.
func TestOfflineSignedInStillGivesTheGame(t *testing.T) {
	dirs := testDirs(t)
	_, snes := raHashDir(t)
	s, _ := raGameServer(t)
	if r := runEnv(t, raGameEnv(t, dirs, s, "tok"), nil, "ra", "game", snes); r.code != ExitOK {
		t.Fatalf("online: %d %s", r.code, r.stderr)
	}
	offline := testEnv(dirs)
	offline.HTTP, offline.RAURL = &http.Client{Transport: offlineRA{}}, "https://retroachievements.invalid"
	d := raGameOf(t, runEnv(t, offline, nil, "--json", "ra", "game", snes))
	if d.Game == nil || d.Game.Title != "Super Mario World" || d.Progress != nil || len(d.Problems) != 1 ||
		d.Problems[0].Code != errs.CodeDownloadFailed {
		t.Errorf("offline: %+v %+v", d, d.Problems)
	}
}

// A server that takes the request and never answers is offline after raGameTimeout: the game from the stale cached
// listing, and download_failed for the account's part.
func TestAServerThatHangsStillGivesTheGame(t *testing.T) {
	dirs := testDirs(t)
	_, snes := raHashDir(t)
	s, _ := raGameServer(t)
	if r := runEnv(t, raGameEnv(t, dirs, s, "tok"), nil, "ra", "game", snes); r.code != ExitOK {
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
	defer func(old time.Duration) { raGameTimeout = old }(raGameTimeout)
	raGameTimeout = 100 * time.Millisecond
	env := raGameEnv(t, dirs, hung, "")
	stale := time.Now().Add(8 * 24 * time.Hour) // past the listings' 7 days: each is asked for again
	env.Now = func() time.Time { return stale }
	d := raGameOf(t, runEnv(t, env, nil, "--json", "ra", "game", snes))
	if d.Game == nil || d.Game.Title != "Super Mario World" || d.Progress != nil || len(d.Problems) != 1 ||
		d.Problems[0].Code != errs.CodeDownloadFailed {
		t.Errorf("server hung: %+v %+v", d, d.Problems)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(seen, "systemgames") {
		t.Errorf("the stale listing was not asked for again: %v", seen)
	}
}

// Offline with nothing cached, there is no game to give: download_failed.
func TestOfflineWithNoListingFails(t *testing.T) {
	_, snes := raHashDir(t)
	offline := testEnv(testDirs(t))
	offline.HTTP, offline.RAURL = &http.Client{Transport: offlineRA{}}, "https://retroachievements.invalid"
	r := runEnv(t, offline, nil, "--json", "ra", "game", snes)
	if d := decode(t, r.stdout); r.code == ExitOK || d.OK || d.Error.Code != errs.CodeDownloadFailed {
		t.Errorf("offline, nothing cached: %d %s", r.code, r.stdout)
	}
}
