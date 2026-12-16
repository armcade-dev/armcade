package retroachievements

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/errs"
)

var epoch = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func answer(body string) func(url.Values, http.ResponseWriter) {
	return func(_ url.Values, w http.ResponseWriter) { _, _ = w.Write([]byte(body)) }
}

func TestAFreshListingIsReadWithoutARequest(t *testing.T) {
	c, f := newFake(t, answer(systemGamesBody))
	x := Index{Dir: t.TempDir(), Client: c, Now: func() time.Time { return epoch }}
	for range 2 {
		g, ok, err := x.Lookup(context.Background(), 3, "ffff")
		if err != nil || !ok || g.ID != 7 {
			t.Fatalf("got %+v %v %v", g, ok, err)
		}
	}
	if f.count() != 1 {
		t.Errorf("requests: %d", f.count())
	}
	if _, ok, err := x.Lookup(context.Background(), 3, "0000"); ok || err != nil {
		t.Errorf("unknown hash: %v %v", ok, err)
	}
}

func TestAListingOlderThanAWeekIsFetchedAgain(t *testing.T) {
	c, f := newFake(t, answer(systemGamesBody))
	now := epoch
	x := Index{Dir: t.TempDir(), Client: c, Now: func() time.Time { return now }}
	if _, _, err := x.Lookup(context.Background(), 3, "ffff"); err != nil {
		t.Fatal(err)
	}
	now = epoch.Add(7*24*time.Hour - time.Minute)
	if _, _, err := x.Lookup(context.Background(), 3, "ffff"); err != nil || f.count() != 1 {
		t.Fatalf("within the week: %v, %d requests", err, f.count())
	}
	now = epoch.Add(7*24*time.Hour + time.Minute)
	if _, _, err := x.Lookup(context.Background(), 3, "ffff"); err != nil || f.count() != 2 {
		t.Fatalf("after the week: %v, %d requests", err, f.count())
	}
}

func TestAStaleListingStandsWhenRetroAchievementsCannotBeReached(t *testing.T) {
	c, f := newFake(t, answer(systemGamesBody))
	now := epoch
	x := Index{Dir: t.TempDir(), Client: c, Now: func() time.Time { return now }}
	if _, _, err := x.Lookup(context.Background(), 3, "ffff"); err != nil {
		t.Fatal(err)
	}
	now = epoch.Add(30 * 24 * time.Hour)
	x.Client.URL = "http://127.0.0.1:1"
	g, ok, err := x.Lookup(context.Background(), 3, "ffff")
	if err != nil || !ok || g.ID != 7 {
		t.Errorf("got %+v %v %v", g, ok, err)
	}
	if f.count() != 1 {
		t.Errorf("requests: %d", f.count())
	}
}

func TestNoListingAndNoAnswerIsDownloadFailed(t *testing.T) {
	c, _ := newFake(t, answer(systemGamesBody))
	c.URL = "http://127.0.0.1:1"
	x := Index{Dir: t.TempDir(), Client: c}
	if _, _, err := x.Lookup(context.Background(), 3, "ffff"); errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("got %v", err)
	}
}

func TestTheHashIsLookedUpWhateverItsCase(t *testing.T) {
	c, _ := newFake(t, answer(systemGamesBody))
	x := Index{Dir: t.TempDir(), Client: c}
	for _, h := range []string{"abcdef0123", "ABCDEF0123"} {
		if g, ok, err := x.Lookup(context.Background(), 3, h); err != nil || !ok || g.ID != 7 {
			t.Errorf("%s: %+v %v %v", h, g, ok, err)
		}
	}
}

func TestAGamesAchievementsAreCachedForAWeek(t *testing.T) {
	c, f := newFake(t, answer(setsBody))
	now := epoch
	dir := t.TempDir()
	x := Index{Dir: dir, Client: c, Now: func() time.Time { return now }}
	a := Account{User: "ana", Token: "tok"}
	for range 2 {
		got, err := x.Achievements(context.Background(), a, 5)
		if err != nil || len(got) != 1 || got[0].ID != 341 || got[0].Unlocked {
			t.Fatalf("got %+v %v", got, err)
		}
	}
	if f.count() != 1 {
		t.Errorf("requests: %d", f.count())
	}
	if _, err := os.Stat(filepath.Join(dir, "retroachievements", "game-5.json")); err != nil {
		t.Error(err)
	}
	now = epoch.Add(8 * 24 * time.Hour)
	if _, err := x.Achievements(context.Background(), a, 5); err != nil || f.count() != 2 {
		t.Errorf("after the week: %v, %d requests", err, f.count())
	}
}
