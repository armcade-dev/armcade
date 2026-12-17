package retroachievements

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"
)

var epoch = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func answer(body string) func(url.Values, http.ResponseWriter) {
	return func(_ url.Values, w http.ResponseWriter) { _, _ = w.Write([]byte(body)) }
}

func TestAFreshListingIsReadWithoutARequest(t *testing.T) {
	c, f := newFake(t, answer(systemGamesBody))
	now := epoch
	s := session(t, c, &now, false)
	for _, next := range []*Session{s, again(s)} {
		g, err := next.Game(context.Background(), 3, "ffff")
		if err != nil || g == nil || g.ID != 7 {
			t.Fatalf("got %+v %v", g, err)
		}
	}
	if f.count() != 1 {
		t.Errorf("requests: %d", f.count())
	}
}

func TestAListingOlderThanAWeekIsFetchedAgain(t *testing.T) {
	c, f := newFake(t, answer(systemGamesBody))
	now := epoch
	s := session(t, c, &now, false)
	if _, err := s.Game(context.Background(), 3, "ffff"); err != nil {
		t.Fatal(err)
	}
	now = epoch.Add(7*24*time.Hour - time.Minute)
	if _, err := again(s).Game(context.Background(), 3, "ffff"); err != nil || f.count() != 1 {
		t.Fatalf("within the week: %v, %d requests", err, f.count())
	}
	now = epoch.Add(7*24*time.Hour + time.Minute)
	if _, err := again(s).Game(context.Background(), 3, "ffff"); err != nil || f.count() != 2 {
		t.Fatalf("after the week: %v, %d requests", err, f.count())
	}
}

func TestAListingFetchedInTheFutureIsFetchedAgain(t *testing.T) {
	c, f := newFake(t, answer(systemGamesBody))
	now := epoch.Add(24 * time.Hour) // the clock was ahead when it was fetched
	s := session(t, c, &now, false)
	if _, err := s.Game(context.Background(), 3, "ffff"); err != nil {
		t.Fatal(err)
	}
	now = epoch
	if _, err := again(s).Game(context.Background(), 3, "ffff"); err != nil || f.count() != 2 {
		t.Fatalf("%v, %d requests", err, f.count())
	}
}

func TestAGamesAchievementsAreCachedForAWeek(t *testing.T) {
	c, f := newFake(t, ra(map[string]string{"achievementsets": setsBody, "unlocks0": `{"Success":true,"UserUnlocks":[]}`}))
	now := epoch
	s := session(t, c, &now, true)
	sets := func() int {
		n := 0
		for _, form := range f.forms {
			if form.Get("r") == "achievementsets" {
				n++
			}
		}
		return n
	}
	for _, next := range []*Session{s, again(s)} {
		got, err := next.Achievements(context.Background(), 3, 5)
		if err != nil || len(got) != 1 || got[0].ID != 341 || got[0].Unlocked {
			t.Fatalf("got %+v %v", got, err)
		}
	}
	if sets() != 1 {
		t.Errorf("achievementsets requests: %d", sets())
	}
	if _, err := os.Stat(s.Index.path(gameName(5))); err != nil {
		t.Error(err)
	}
	now = epoch.Add(8 * 24 * time.Hour)
	if _, err := again(s).Achievements(context.Background(), 3, 5); err != nil || sets() != 2 {
		t.Errorf("after the week: %v, %d achievementsets requests", err, sets())
	}
}
