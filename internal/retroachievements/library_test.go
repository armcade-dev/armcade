package retroachievements

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
)

// fake answers dorequest.php with handler and records the forms it received.
type fake struct {
	mu    sync.Mutex
	forms []url.Values
}

func (f *fake) last() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.forms) == 0 {
		return nil
	}
	return f.forms[len(f.forms)-1]
}

func (f *fake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.forms)
}

func newFake(t *testing.T, handler func(form url.Values, w http.ResponseWriter)) (Client, *fake) {
	t.Helper()
	f := &fake{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		f.forms = append(f.forms, r.PostForm)
		f.mu.Unlock()
		handler(r.PostForm, w)
	}))
	t.Cleanup(s.Close)
	return Client{URL: s.URL, HTTP: s.Client(), UserAgent: "Armcade/test"}, f
}

const systemGamesBody = `{"Success":true,"Response":[
	{"ID":7,"Title":"Zelda","ImageUrl":"/i/7.png","NumAchievements":12,"Points":300,"SupportedHashes":["ABCDEF0123","ffff"]},
	{"ID":8,"Title":"Mario","ImageUrl":"/i/8.png","NumAchievements":0,"Points":0,"SupportedHashes":["0000"]}]}`

// A game with no achievements is left out: nothing about it is worth a cache entry, and its dump is ra_dump_unknown.
func TestSystemGamesPostsTheConsoleWithoutTheAccount(t *testing.T) {
	c, f := newFake(t, func(_ url.Values, w http.ResponseWriter) { _, _ = w.Write([]byte(systemGamesBody)) })
	games, err := c.SystemGames(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	form := f.last()
	if form.Get("r") != "systemgames" || form.Get("s") != "3" || form.Has("u") || form.Has("t") {
		t.Errorf("form %v", form)
	}
	want := SystemGame{ID: 7, Title: "Zelda", Icon: "/i/7.png", Achievements: 12, Points: 300,
		Hashes: []string{"abcdef0123", "ffff"}}
	if len(games) != 1 || games[0].ID != want.ID || games[0].Icon != want.Icon || games[0].Achievements != 12 ||
		games[0].Points != 300 || !slices.Equal(games[0].Hashes, want.Hashes) {
		t.Errorf("got %+v", games)
	}
}

func TestAnUnsuccessfulAnswerWithoutAccountIsNotAuthFailed(t *testing.T) {
	c, _ := newFake(t, func(_ url.Values, w http.ResponseWriter) { _, _ = w.Write([]byte(`{"Success":false}`)) })
	if _, err := c.SystemGames(context.Background(), 3); errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("got %v", err)
	}
}

const setsBody = `{"Success":true,"Sets":[
	{"Type":"core","Achievements":[
		{"ID":101000001,"Title":"Warning","Flags":3},
		{"ID":341,"Title":"First","Description":"d","Points":5,"Flags":3,"BadgeURL":"b","BadgeLockedURL":"bl","Type":null,"Rarity":12.5},
		{"ID":999,"Title":"Beta","Flags":5}]},
	{"Type":"bonus","Achievements":[{"ID":1,"Title":"Bonus","Flags":3}]}]}`

func TestAchievementsKeepsTheCoreSetOnly(t *testing.T) {
	c, f := newFake(t, func(_ url.Values, w http.ResponseWriter) { _, _ = w.Write([]byte(setsBody)) })
	got, err := c.Achievements(context.Background(), Account{User: "ana", Token: "tok"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	form := f.last()
	if form.Get("r") != "achievementsets" || form.Get("g") != "5" || form.Get("u") != "ana" || form.Get("t") != "tok" {
		t.Errorf("form %v", form)
	}
	want := Achievement{ID: 341, Title: "First", Description: "d", Points: 5, Badge: "b", BadgeLocked: "bl", Rarity: 12.5}
	if len(got) != 1 || got[0] != want {
		t.Errorf("got %+v", got)
	}
}

func TestARefusedTokenIsAuthFailed(t *testing.T) {
	c, _ := newFake(t, func(_ url.Values, w http.ResponseWriter) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"Success":false,"Code":"invalid_credentials"}`))
	})
	a := Account{User: "ana", Token: "old"}
	if _, err := c.Achievements(context.Background(), a, 5); errs.CodeOf(err) != errs.CodeAuthFailed {
		t.Errorf("achievements: %v", err)
	}
	if _, err := c.Unlocks(context.Background(), a, 5, false); errs.CodeOf(err) != errs.CodeAuthFailed {
		t.Errorf("unlocks: %v", err)
	}
}

func TestUnlocksAsksHardcoreOrNot(t *testing.T) {
	c, f := newFake(t, func(_ url.Values, w http.ResponseWriter) {
		_, _ = w.Write([]byte(`{"Success":true,"UserUnlocks":[341,342]}`))
	})
	a := Account{User: "ana", Token: "tok"}
	for _, hardcore := range []bool{true, false} {
		ids, err := c.Unlocks(context.Background(), a, 5, hardcore)
		if err != nil || !slices.Equal(ids, []int{341, 342}) {
			t.Fatalf("got %v %v", ids, err)
		}
		form := f.last()
		want := map[bool]string{true: "1", false: "0"}[hardcore]
		if form.Get("r") != "unlocks" || form.Get("g") != "5" || form.Get("h") != want || form.Get("t") != "tok" {
			t.Errorf("hardcore %v: form %v", hardcore, form)
		}
	}
}

func TestAllProgressReadsEachGamesCounters(t *testing.T) {
	c, f := newFake(t, func(_ url.Values, w http.ResponseWriter) {
		_, _ = w.Write([]byte(`{"Success":true,"Response":{
			"7":{"Achievements":12,"Unlocked":5,"UnlockedHardcore":3},
			"8":{"Achievements":4},
			"9":{"Unlocked":2}}}`))
	})
	got, err := c.AllProgress(context.Background(), Account{User: "ana", Token: "tok"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	form := f.last()
	if form.Get("r") != "allprogress" || form.Get("c") != "3" || form.Get("u") != "ana" || form.Get("t") != "tok" {
		t.Errorf("form %v", form)
	}
	want := map[int]Counts{7: {Unlocked: 5, UnlockedHardcore: 3}, 8: {}, 9: {Unlocked: 2}}
	if !maps.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestAllProgressOfAnEmptyConsoleIsEmpty(t *testing.T) {
	for _, body := range []string{`{"Success":true,"Response":[]}`, `{"Success":true,"Response":[ ]}`} {
		c, _ := newFake(t, func(_ url.Values, w http.ResponseWriter) { _, _ = w.Write([]byte(body)) })
		got, err := c.AllProgress(context.Background(), Account{User: "ana", Token: "tok"}, 81)
		if err != nil || got == nil || len(got) != 0 {
			t.Errorf("%s: got %v %v", body, got, err)
		}
	}
}

func TestARefusedTokenAnsweredWithStatus200IsAuthFailed(t *testing.T) {
	a := Account{User: "ana", Token: "old"}
	for _, body := range []string{
		`{"Success":false,"Code":"invalid_credentials"}`,
		`{"Success":false,"Error":"Credentials invalid (0)"}`,
		`{"Success":false,"Status":401,"Error":"x","Code":"invalid_credentials"}`,
		`{"Success":false,"Status":"Invalid credentials"}`,
	} {
		c, _ := newFake(t, func(_ url.Values, w http.ResponseWriter) { _, _ = w.Write([]byte(body)) })
		if _, err := c.AllProgress(context.Background(), a, 3); errs.CodeOf(err) != errs.CodeAuthFailed {
			t.Errorf("%s: %v", body, err)
		}
	}
	c, _ := newFake(t, answer(`{"Success":false,"Status":"Invalid credentials","UserUnlocks":"not a list"}`))
	if _, err := c.Unlocks(context.Background(), a, 5, false); errs.CodeOf(err) != errs.CodeAuthFailed {
		t.Errorf("a refusal whose body does not fit: %v", err)
	}
	c, _ = newFake(t, func(_ url.Values, w http.ResponseWriter) {
		_, _ = w.Write([]byte(`{"Success":false,"Error":"Unknown game"}`))
	})
	if _, err := c.AllProgress(context.Background(), a, 3); errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("another error: %v", err)
	}
}

func TestAchievementsCarryHardcoreRarity(t *testing.T) {
	c, _ := newFake(t, func(_ url.Values, w http.ResponseWriter) {
		_, _ = w.Write([]byte(`{"Success":true,"Sets":[{"Type":"core","Achievements":[
			{"ID":1,"Flags":3,"Rarity":80.5,"RarityHardcore":41.2}]}]}`))
	})
	got, err := c.Achievements(context.Background(), Account{User: "ana", Token: "tok"}, 5)
	if err != nil || len(got) != 1 || got[0].Rarity != 80.5 || got[0].RarityHardcore != 41.2 {
		t.Errorf("got %+v %v", got, err)
	}
}

// An answer is read whole up to maxAnswer, and one larger is a download failure that says so, not a broken answer.
func TestLargeAnswersAreReadWholeUpToTheLimit(t *testing.T) {
	description := strings.Repeat("x", 5<<20) // larger than the 4 MiB once read
	c, _ := newFake(t, func(_ url.Values, w http.ResponseWriter) {
		_, _ = w.Write([]byte(`{"Success":true,"Sets":[{"Type":"core","Achievements":[` +
			`{"ID":1,"Title":"Big","Description":"` + description + `","Flags":3}]}]}`))
	})
	a := Account{User: "ana", Token: "tok"}
	got, err := c.Achievements(context.Background(), a, 5)
	if err != nil || len(got) != 1 || len(got[0].Description) != len(description) {
		t.Fatalf("got %d achievements, %v", len(got), err)
	}
	defer func(old int) { maxAnswer = old }(maxAnswer)
	maxAnswer = 1 << 20
	if _, err := c.Achievements(context.Background(), a, 5); errs.CodeOf(err) != errs.CodeDownloadFailed ||
		!strings.Contains(err.Error(), "more than 1 MiB") {
		t.Errorf("over the limit: %v", err)
	}
}
