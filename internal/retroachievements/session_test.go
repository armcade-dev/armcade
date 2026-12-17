package retroachievements

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/state"
)

var ana = Account{User: "ana", Token: "tok"}

// ra answers each request kind (the form's r) with its body; a kind without one is an HTTP 500.
func ra(bodies map[string]string) func(url.Values, http.ResponseWriter) {
	return func(form url.Values, w http.ResponseWriter) {
		key := form.Get("r")
		if key == "unlocks" {
			key += form.Get("h")
		}
		body, ok := bodies[key]
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(body))
	}
}

const (
	refused      = `{"Success":false,"Code":"invalid_credentials"}`
	progressBody = `{"Success":true,"Response":{"7":{"Unlocked":5,"UnlockedHardcore":3}}}`
	setOfThree   = `{"Success":true,"Sets":[{"Type":"core","Achievements":[
		{"ID":341,"Flags":3,"Title":"a"},{"ID":342,"Flags":3,"Title":"b"},{"ID":343,"Flags":3,"Title":"c"}]}]}`
)

func session(t *testing.T, c Client, now *time.Time, signedIn bool) *Session {
	t.Helper()
	s := &Session{Index: Index{Dir: t.TempDir(), Client: c, Now: func() time.Time { return *now }}, SignedIn: signedIn}
	if signedIn {
		s.Account = ana
	}
	return s
}

// again is the next invocation: a new Session on the same caches.
func again(s *Session) *Session {
	return &Session{Index: s.Index, Account: s.Account, SignedIn: s.SignedIn}
}

func writeProgress(t *testing.T, s *Session, console uint32, user string, at time.Time, games map[int]Counts) {
	t.Helper()
	f := progressFile{User: user, FetchedAt: at, Games: games}
	if err := state.Write(s.Index.path(progressName(console)), f, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readProgress(t *testing.T, s *Session, console uint32) progressFile {
	t.Helper()
	var f progressFile
	if found, err := state.Read(s.Index.path(progressName(console)), &f); !found || err != nil {
		t.Fatalf("progress file: %v %v", found, err)
	}
	return f
}

func TestFreshProgressIsReadWithoutARequest(t *testing.T) {
	c, f := newFake(t, ra(map[string]string{"allprogress": progressBody}))
	now := epoch.Add(4 * time.Minute)
	s := session(t, c, &now, true)
	writeProgress(t, s, 3, "ana", epoch, map[int]Counts{7: {Unlocked: 9, UnlockedHardcore: 1}})
	got, err := s.Progress(context.Background(), 3, 7)
	if err != nil || got == nil || *got != (Counts{Unlocked: 9, UnlockedHardcore: 1}) || f.count() != 0 {
		t.Errorf("got %+v %v, %d requests", got, err, f.count())
	}
	if got, err := s.Progress(context.Background(), 3, 8); err != nil || got == nil || *got != (Counts{}) {
		t.Errorf("a game without progress: %+v %v", got, err)
	}
}

func TestProgressOlderThanFiveMinutesIsFetchedAgain(t *testing.T) {
	c, f := newFake(t, ra(map[string]string{"allprogress": progressBody}))
	now := epoch.Add(6 * time.Minute)
	s := session(t, c, &now, true)
	writeProgress(t, s, 3, "ana", epoch, map[int]Counts{7: {Unlocked: 1}})
	for range 2 {
		got, err := s.Progress(context.Background(), 3, 7)
		if err != nil || got == nil || *got != (Counts{Unlocked: 5, UnlockedHardcore: 3}) {
			t.Fatalf("got %+v %v", got, err)
		}
	}
	if f.count() != 1 || f.last().Get("c") != "3" {
		t.Errorf("%d requests, last %v", f.count(), f.last())
	}
	if file := readProgress(t, s, 3); file.User != "ana" || !file.FetchedAt.Equal(now) || file.Games[7].Unlocked != 5 {
		t.Errorf("file %+v", file)
	}
}

func TestStaleProgressStandsWithDownloadFailed(t *testing.T) {
	c, _ := newFake(t, ra(nil))
	now := epoch.Add(30 * 24 * time.Hour)
	s := session(t, c, &now, true)
	writeProgress(t, s, 3, "ana", epoch, map[int]Counts{7: {Unlocked: 2}})
	got, err := s.Progress(context.Background(), 3, 7)
	if got == nil || got.Unlocked != 2 || errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("got %+v %v", got, err)
	}
}

func TestAnotherUsersProgressIsAMiss(t *testing.T) {
	c, f := newFake(t, ra(map[string]string{"allprogress": progressBody}))
	now := epoch
	s := session(t, c, &now, true)
	writeProgress(t, s, 3, "bob", epoch, map[int]Counts{7: {Unlocked: 12}})
	got, err := s.Progress(context.Background(), 3, 7)
	if err != nil || got == nil || got.Unlocked != 5 || f.count() != 1 {
		t.Errorf("got %+v %v, %d requests", got, err, f.count())
	}
	if file := readProgress(t, s, 3); file.User != "ana" {
		t.Errorf("not overwritten: %+v", file)
	}

	offline, _ := newFake(t, ra(nil))
	s = session(t, offline, &now, true)
	writeProgress(t, s, 3, "bob", epoch.Add(-time.Hour), map[int]Counts{7: {Unlocked: 12}})
	if got, err := s.Progress(context.Background(), 3, 7); got != nil || errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("another user's file served stale: %+v %v", got, err)
	}
}

func TestOfflineAcrossConsolesMakesOneRequest(t *testing.T) {
	c, f := newFake(t, ra(nil))
	now := epoch
	s := session(t, c, &now, true)
	for _, console := range []uint32{3, 4, 7} {
		if g, err := s.Game(context.Background(), console, "ffff"); g != nil || errs.CodeOf(err) != errs.CodeDownloadFailed {
			t.Errorf("game of %d: %+v %v", console, g, err)
		}
		if p, err := s.Progress(context.Background(), console, 7); p != nil || errs.CodeOf(err) != errs.CodeDownloadFailed {
			t.Errorf("progress of %d: %+v %v", console, p, err)
		}
	}
	if list, err := s.Achievements(context.Background(), 3, 7); list != nil || errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("achievements: %v %v", list, err)
	}
	if f.count() != 1 {
		t.Errorf("%d requests", f.count())
	}
}

func TestAStaleListingStandsOffline(t *testing.T) {
	c, f := newFake(t, ra(map[string]string{"systemgames": systemGamesBody}))
	now := epoch
	s := session(t, c, &now, false)
	if g, err := s.Game(context.Background(), 3, "FFFF"); err != nil || g == nil || g.ID != 7 {
		t.Fatalf("got %+v %v", g, err)
	}
	if g, err := s.Game(context.Background(), 3, "0000"); g != nil || err != nil {
		t.Errorf("an unknown dump: %+v %v", g, err)
	}

	offline, _ := newFake(t, ra(nil))
	now = epoch.Add(8 * 24 * time.Hour)
	s = &Session{Index: Index{Dir: s.Index.Dir, Client: offline, Now: s.Index.Now}}
	if g, err := s.Game(context.Background(), 3, "ffff"); g == nil || g.ID != 7 || errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("stale: %+v %v", g, err)
	}
	if f.count() != 1 {
		t.Errorf("%d requests", f.count())
	}
}

func TestAuthFailedStopsTokenRequestsOnly(t *testing.T) {
	c, f := newFake(t, ra(map[string]string{"allprogress": refused, "systemgames": systemGamesBody}))
	now := epoch.Add(time.Hour)
	s := session(t, c, &now, true)
	writeProgress(t, s, 3, "ana", epoch, map[int]Counts{7: {Unlocked: 2}})
	writeProgress(t, s, 4, "bob", epoch, map[int]Counts{7: {Unlocked: 2}})
	// The spec keeps last-known progress with auth_failed.
	if p, err := s.Progress(context.Background(), 3, 7); p == nil || p.Unlocked != 2 || errs.CodeOf(err) != errs.CodeAuthFailed {
		t.Errorf("console 3: %+v %v", p, err)
	}
	if p, err := s.Progress(context.Background(), 4, 7); p != nil || errs.CodeOf(err) != errs.CodeAuthFailed {
		t.Errorf("console 4: %+v %v", p, err)
	}
	if list, err := s.Achievements(context.Background(), 4, 7); list != nil || errs.CodeOf(err) != errs.CodeAuthFailed {
		t.Errorf("achievements: %v %v", list, err)
	}
	if f.count() != 1 {
		t.Fatalf("token requests after auth_failed: %d requests", f.count())
	}
	if g, err := s.Game(context.Background(), 4, "ffff"); err != nil || g == nil || g.ID != 7 {
		t.Errorf("game: %+v %v", g, err)
	}
	if f.count() != 2 || f.last().Get("r") != "systemgames" {
		t.Errorf("%d requests, last %v", f.count(), f.last())
	}
}

func TestARefusalWithoutTheTokenIsDownloadFailed(t *testing.T) {
	c, f := newFake(t, func(_ url.Values, w http.ResponseWriter) { w.WriteHeader(http.StatusForbidden) })
	now := epoch
	s := session(t, c, &now, true)
	if g, err := s.Game(context.Background(), 3, "ffff"); g != nil || errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("game: %+v %v", g, err)
	}
	if p, err := s.Progress(context.Background(), 3, 7); p != nil || errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("progress: %+v %v", p, err)
	}
	if f.count() != 1 {
		t.Errorf("%d requests", f.count())
	}
}

func TestSignedOutAsksNoAccountData(t *testing.T) {
	c, f := newFake(t, ra(nil))
	now := epoch
	s := session(t, c, &now, false)
	if p, err := s.Progress(context.Background(), 3, 7); p != nil || err != nil {
		t.Errorf("progress: %+v %v", p, err)
	}
	if list, err := s.Achievements(context.Background(), 3, 7); list != nil || err != nil {
		t.Errorf("achievements: %v %v", list, err)
	}
	if f.count() != 0 {
		t.Errorf("%d requests", f.count())
	}
}

func unlockedIDs(list []Achievement, hardcore bool) []int {
	var ids []int
	for _, a := range list {
		if (hardcore && a.UnlockedHardcore) || (!hardcore && a.Unlocked) {
			ids = append(ids, a.ID)
		}
	}
	return ids
}

func TestAchievementsAreUnlockedFromAFreshFetch(t *testing.T) {
	c, f := newFake(t, ra(map[string]string{"achievementsets": setOfThree,
		"unlocks0": `{"Success":true,"UserUnlocks":[341,342]}`, "unlocks1": `{"Success":true,"UserUnlocks":[341]}`}))
	now := epoch.Add(time.Minute)
	s := session(t, c, &now, true)
	writeProgress(t, s, 3, "ana", epoch, map[int]Counts{7: {Unlocked: 1}, 8: {Unlocked: 4}})
	writeProgress(t, s, 4, "ana", epoch, map[int]Counts{})
	list, err := s.Achievements(context.Background(), 3, 7)
	if err != nil || len(list) != 3 || !slices.Equal(unlockedIDs(list, false), []int{341, 342}) ||
		!slices.Equal(unlockedIDs(list, true), []int{341}) {
		t.Fatalf("got %+v %v", list, err)
	}
	if f.count() != 3 {
		t.Errorf("%d requests", f.count())
	}
	file := readProgress(t, s, 3)
	if !file.FetchedAt.Equal(epoch) || file.Games[7] != (Counts{Unlocked: 2, UnlockedHardcore: 1}) ||
		file.Games[8].Unlocked != 4 {
		t.Errorf("write-through: %+v", file)
	}
	if other := readProgress(t, s, 4); len(other.Games) != 0 {
		t.Errorf("another console's file changed: %+v", other)
	}

	next := again(s)
	if p, err := next.Progress(context.Background(), 3, 7); err != nil || *p != (Counts{Unlocked: 2, UnlockedHardcore: 1}) ||
		f.count() != 3 {
		t.Errorf("next list: %+v %v, %d requests", p, err, f.count())
	}
	// Unlocks are always fetched; the achievements come from their cache.
	if _, err := again(s).Achievements(context.Background(), 3, 7); err != nil || f.count() != 5 {
		t.Errorf("show again: %v, %d requests", err, f.count())
	}
}

func TestWriteThroughSkipsAnotherUsersProgress(t *testing.T) {
	c, _ := newFake(t, ra(map[string]string{"achievementsets": setOfThree,
		"unlocks0": `{"Success":true,"UserUnlocks":[341]}`, "unlocks1": `{"Success":true,"UserUnlocks":[]}`}))
	now := epoch
	s := session(t, c, &now, true)
	writeProgress(t, s, 3, "bob", epoch, map[int]Counts{7: {Unlocked: 3}})
	if _, err := s.Achievements(context.Background(), 3, 7); err != nil {
		t.Fatal(err)
	}
	if file := readProgress(t, s, 3); file.User != "bob" || file.Games[7].Unlocked != 3 {
		t.Errorf("bob's file: %+v", file)
	}
	if _, err := s.Achievements(context.Background(), 4, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.Index.path(progressName(4))); !os.IsNotExist(err) {
		t.Errorf("a progress file was created: %v", err)
	}
}

func TestWriteThroughSkipsASetWithoutCoreAchievements(t *testing.T) {
	c, _ := newFake(t, ra(map[string]string{"achievementsets": `{"Success":true,"Sets":[]}`,
		"unlocks0": `{"Success":true,"UserUnlocks":[]}`}))
	now := epoch
	s := session(t, c, &now, true)
	writeProgress(t, s, 3, "ana", epoch, map[int]Counts{7: {Unlocked: 4, UnlockedHardcore: 2}})
	if _, err := s.Achievements(context.Background(), 3, 7); err != nil {
		t.Fatal(err)
	}
	if file := readProgress(t, s, 3); file.Games[7] != (Counts{Unlocked: 4, UnlockedHardcore: 2}) {
		t.Errorf("counts overwritten: %+v", file.Games[7])
	}
}

func TestHardcoreUnlocksAreSkippedWhenNoneIsUnlocked(t *testing.T) {
	c, f := newFake(t, ra(map[string]string{"achievementsets": setOfThree, "unlocks0": `{"Success":true,"UserUnlocks":[]}`}))
	now := epoch
	s := session(t, c, &now, true)
	list, err := s.Achievements(context.Background(), 3, 7)
	if err != nil || len(list) != 3 || len(unlockedIDs(list, false)) != 0 {
		t.Fatalf("got %+v %v", list, err)
	}
	if f.count() != 2 || f.last().Get("h") != "0" {
		t.Errorf("%d requests, last %v", f.count(), f.last())
	}
}

func TestUnlocksFallBackToTheirCacheOnFailure(t *testing.T) {
	bodies := map[string]string{"achievementsets": setOfThree,
		"unlocks0": `{"Success":true,"UserUnlocks":[341,343]}`, "unlocks1": `{"Success":true,"UserUnlocks":[343]}`}
	c, _ := newFake(t, ra(bodies))
	now := epoch
	s := session(t, c, &now, true)
	if _, err := s.Achievements(context.Background(), 3, 7); err != nil {
		t.Fatal(err)
	}

	offline, f := newFake(t, ra(map[string]string{"achievementsets": setOfThree}))
	now = epoch.Add(30 * 24 * time.Hour)
	next := &Session{Index: Index{Dir: s.Index.Dir, Client: offline, Now: s.Index.Now}, Account: ana, SignedIn: true}
	list, err := next.Achievements(context.Background(), 3, 7)
	if errs.CodeOf(err) != errs.CodeDownloadFailed || !slices.Equal(unlockedIDs(list, false), []int{341, 343}) ||
		!slices.Equal(unlockedIDs(list, true), []int{343}) {
		t.Errorf("got %+v %v", list, err)
	}
	if f.count() != 2 {
		t.Errorf("%d requests", f.count())
	}

	bob := &Session{Index: next.Index, Account: Account{User: "bob", Token: "x"}, SignedIn: true}
	if list, err := bob.Achievements(context.Background(), 3, 7); list != nil || errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("ana's unlocks served to bob: %+v %v", list, err)
	}
}

func TestUnlocksFallBackToTheirCacheWhenTheTokenIsRefused(t *testing.T) {
	c, f := newFake(t, ra(map[string]string{"unlocks0": refused}))
	now := epoch.Add(time.Hour)
	s := session(t, c, &now, true)
	s.Index.storeAchievements(7, []Achievement{{ID: 341, Title: "a"}, {ID: 342, Title: "b"}})
	s.Index.writeCache(unlocksName(7), unlocksFile{User: "ana", FetchedAt: epoch, Unlocked: []int{341, 342},
		Hardcore: []int{342}})
	list, err := s.Achievements(context.Background(), 3, 7)
	if errs.CodeOf(err) != errs.CodeAuthFailed || !slices.Equal(unlockedIDs(list, false), []int{341, 342}) ||
		!slices.Equal(unlockedIDs(list, true), []int{342}) {
		t.Errorf("got %+v %v", list, err)
	}
	if f.count() != 1 || f.last().Get("r") != "unlocks" {
		t.Errorf("%d requests, last %v", f.count(), f.last())
	}
}

func TestForgetRemovesOnlyAccountFiles(t *testing.T) {
	now := epoch
	s := session(t, Client{}, &now, true)
	dir := filepath.Join(s.Index.Dir, "retroachievements")
	keep := []string{"console-3.json", "game-7.json"}
	for _, name := range append([]string{"progress-3.json", "unlocks-7.json"}, keep...) {
		if err := state.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Forget(); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, keep) {
		t.Errorf("left %v", names)
	}
	if err := (&Session{Index: Index{Dir: t.TempDir()}}).Forget(); err != nil {
		t.Errorf("no cache: %v", err)
	}
}
