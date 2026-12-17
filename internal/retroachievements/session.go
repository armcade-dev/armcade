package retroachievements

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/armcade-dev/armcade/internal/errs"
)

// progressTTL is how long an account's progress on a console is used without asking RetroAchievements again.
const progressTTL = 5 * time.Minute

// Session is one invocation's view of RetroAchievements: the Index's listings plus the account's progress and
// unlocks, cached under the same directory for the account's user. Requests are made only when a cache is missing
// or old; after the first download_failed it makes no more requests, after the first auth_failed no more requests
// with the token. A cache of the same user stands in, whatever its age, when its request fails or is not made.
//
// Each method returns the best data it has and, when a request failed, its *errs.Error (download_failed or
// auth_failed): data with an error is last-known data; nil with an error means nothing is known. A Session is not
// safe for concurrent use.
type Session struct {
	Index    Index   // Dir, Client, Now
	Account  Account // zero when signed out
	SignedIn bool

	offline  error                      // the first download_failed: no more requests
	refused  error                      // the first auth_failed: no more requests with the token
	listings map[uint32]sessionListing  // by console, once asked in this invocation
	progress map[uint32]sessionProgress // by console, once asked in this invocation
}

type sessionListing struct {
	games []SystemGame
	err   error
}

type sessionProgress struct {
	games map[int]Counts // nil when nothing is known
	err   error
}

// progressFile is progress-<console>.json: the user's counts on each game of a console that has any.
type progressFile struct {
	User      string         `json:"user"`
	FetchedAt time.Time      `json:"fetched_at"`
	Games     map[int]Counts `json:"games"`
}

// unlocksFile is unlocks-<game>.json: what the user had unlocked, used only when RetroAchievements cannot tell.
type unlocksFile struct {
	User      string    `json:"user"`
	FetchedAt time.Time `json:"fetched_at"`
	Unlocked  []int     `json:"unlocked"` // softcore or hardcore
	Hardcore  []int     `json:"hardcore"`
}

func progressName(console uint32) string {
	return "progress-" + strconv.FormatUint(uint64(console), 10) + ".json"
}

func unlocksName(game int) string { return "unlocks-" + strconv.Itoa(game) + ".json" }

// request runs fetch unless an earlier failure stops it (token: fetch sends the account's token), and keeps a
// failure that stops the next ones.
func (s *Session) request(token bool, fetch func() error) error {
	if s.offline != nil {
		return s.offline
	}
	if token && s.refused != nil {
		return s.refused
	}
	err := fetch()
	if !token && errs.CodeOf(err) == errs.CodeAuthFailed {
		// refused without the token (a proxy's 401 or 403): not the account's fault, RetroAchievements is out of reach
		err = errs.New(errs.CodeDownloadFailed, errs.Params{"url": s.Index.Client.URL + "/dorequest.php"}, err.Error())
	}
	if code := errs.CodeOf(err); code == errs.CodeDownloadFailed {
		s.offline = err
	} else if code == errs.CodeAuthFailed {
		s.refused = err
	}
	return err
}

// stale tells that err is a failed or unmade request, after which a cached copy stands in.
func stale(err error) bool {
	code := errs.CodeOf(err)
	return code == errs.CodeDownloadFailed || code == errs.CodeAuthFailed
}

// Game finds the game of console that has hash, whatever its case. A dump RetroAchievements does not know is
// (nil, nil); a stale listing that lacks it is (nil, err), as a newer listing might have it.
func (s *Session) Game(ctx context.Context, console uint32, hash string) (*SystemGame, error) {
	listing, ok := s.listings[console]
	if !ok {
		listing = s.listing(ctx, console)
		if s.listings == nil {
			s.listings = map[uint32]sessionListing{}
		}
		s.listings[console] = listing
	}
	hash = strings.ToLower(hash)
	for _, g := range listing.games {
		if slices.Contains(g.Hashes, hash) {
			return &g, listing.err
		}
	}
	return nil, listing.err
}

func (s *Session) listing(ctx context.Context, console uint32) sessionListing {
	cached, found := s.Index.cachedGames(console)
	if found && s.Index.fresh(cached.FetchedAt, listingTTL) {
		return sessionListing{games: cached.Games}
	}
	var games []SystemGame
	err := s.request(false, func() (err error) {
		games, err = s.Index.Client.SystemGames(ctx, console)
		return err
	})
	switch {
	case err == nil:
		s.Index.storeGames(console, games)
		return sessionListing{games: games}
	case found && stale(err):
		return sessionListing{games: cached.Games, err: err}
	}
	return sessionListing{err: err}
}

// Progress returns the account's counts on game, {0, 0} when the console's progress does not list it. It is
// (nil, nil) when signed out.
func (s *Session) Progress(ctx context.Context, console uint32, game int) (*Counts, error) {
	if !s.SignedIn {
		return nil, nil
	}
	progress, ok := s.progress[console]
	if !ok {
		progress = s.fetchProgress(ctx, console)
		if s.progress == nil {
			s.progress = map[uint32]sessionProgress{}
		}
		s.progress[console] = progress
	}
	if progress.games == nil {
		return nil, progress.err
	}
	counts := progress.games[game]
	return &counts, progress.err
}

func (s *Session) fetchProgress(ctx context.Context, console uint32) sessionProgress {
	cached, found := s.cachedProgress(console)
	if found && s.Index.fresh(cached.FetchedAt, progressTTL) {
		return sessionProgress{games: cached.Games}
	}
	var games map[int]Counts
	err := s.request(true, func() (err error) {
		games, err = s.Index.Client.AllProgress(ctx, s.Account, console)
		return err
	})
	switch {
	case err == nil:
		s.Index.writeCache(progressName(console), progressFile{User: s.Account.User, FetchedAt: s.Index.now(), Games: games})
		return sessionProgress{games: games}
	case found && stale(err):
		return sessionProgress{games: cached.Games, err: err}
	}
	return sessionProgress{err: err}
}

// cachedProgress reads the console's progress file; another user's is not found.
func (s *Session) cachedProgress(console uint32) (progressFile, bool) {
	var cached progressFile
	if !s.Index.readCache(progressName(console), &cached) || cached.User != s.Account.User {
		return progressFile{}, false
	}
	if cached.Games == nil {
		cached.Games = map[int]Counts{}
	}
	return cached, true
}

// Achievements lists game's achievements with what the account has unlocked. The achievements come from their
// cache while it is fresh; the unlocks are always fetched (hardcore ones only when any is unlocked), and their
// cache stands in only when the fetch fails. Fetched unlocks update the game's counts in the console's progress
// file, when there is one of this user. It is (nil, nil) when signed out.
func (s *Session) Achievements(ctx context.Context, console uint32, game int) ([]Achievement, error) {
	if !s.SignedIn {
		return nil, nil
	}
	list, listErr := s.achievements(ctx, game)
	if list == nil && listErr != nil {
		return nil, listErr
	}
	unlocks, err := s.unlocks(ctx, game)
	if err != nil {
		cached, found := s.cachedUnlocks(game)
		if !found || !stale(err) {
			return nil, err
		}
		unlocks = cached
	} else {
		s.writeThrough(console, game, list, unlocks)
	}
	out := make([]Achievement, len(list))
	for i, a := range list {
		a.UnlockedHardcore = slices.Contains(unlocks.Hardcore, a.ID)
		a.Unlocked = a.UnlockedHardcore || slices.Contains(unlocks.Unlocked, a.ID)
		out[i] = a
	}
	return out, cmp.Or(listErr, err) // the first failure; a later request was not made
}

func (s *Session) achievements(ctx context.Context, game int) ([]Achievement, error) {
	cached, found := s.Index.cachedAchievements(game)
	if found && s.Index.fresh(cached.FetchedAt, listingTTL) {
		return cached.Achievements, nil
	}
	var list []Achievement
	err := s.request(true, func() (err error) {
		list, err = s.Index.Client.Achievements(ctx, s.Account, game)
		return err
	})
	switch {
	case err == nil:
		s.Index.storeAchievements(game, list)
		return list, nil
	case found && stale(err):
		return cached.Achievements, err
	}
	return nil, err
}

// unlocks fetches the account's unlocks of game and, on success, caches them.
func (s *Session) unlocks(ctx context.Context, game int) (unlocksFile, error) {
	var unlocked, hardcore []int
	err := s.request(true, func() (err error) {
		unlocked, err = s.Index.Client.Unlocks(ctx, s.Account, game, false)
		return err
	})
	if err == nil && len(unlocked) > 0 {
		err = s.request(true, func() (err error) {
			hardcore, err = s.Index.Client.Unlocks(ctx, s.Account, game, true)
			return err
		})
	}
	if err != nil {
		return unlocksFile{}, err
	}
	f := unlocksFile{User: s.Account.User, FetchedAt: s.Index.now(), Unlocked: unlocked, Hardcore: hardcore}
	if f.Unlocked == nil {
		f.Unlocked = []int{}
	}
	if f.Hardcore == nil {
		f.Hardcore = []int{}
	}
	s.Index.writeCache(unlocksName(game), f)
	return f, nil
}

// cachedUnlocks reads game's unlocks file; another user's is not found.
func (s *Session) cachedUnlocks(game int) (unlocksFile, bool) {
	var cached unlocksFile
	if !s.Index.readCache(unlocksName(game), &cached) || cached.User != s.Account.User {
		return unlocksFile{}, false
	}
	return cached, true
}

// writeThrough sets game's counts in the console's progress file of this user, if any, keeping its fetched_at, so
// that the next list is right without a request.
func (s *Session) writeThrough(console uint32, game int, list []Achievement, unlocks unlocksFile) {
	if len(list) == 0 { // no core achievement to count: the listing's counts stand
		return
	}
	var counts Counts
	for _, a := range list {
		hardcore := slices.Contains(unlocks.Hardcore, a.ID)
		if hardcore || slices.Contains(unlocks.Unlocked, a.ID) {
			counts.Unlocked++
		}
		if hardcore {
			counts.UnlockedHardcore++
		}
	}
	if p, ok := s.progress[console]; ok && p.games != nil {
		p.games[game] = counts
	}
	cached, found := s.cachedProgress(console)
	if !found {
		return
	}
	cached.Games[game] = counts
	s.Index.writeCache(progressName(console), cached)
}

// Forget removes the account's caches, progress-* and unlocks-* (ra logout); the listings stay.
func (s *Session) Forget() error {
	entries, err := os.ReadDir(s.Index.path(""))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var failed []error
	for _, e := range entries {
		name := e.Name()
		account := strings.HasPrefix(name, "progress-") || strings.HasPrefix(name, "unlocks-")
		if e.IsDir() || !account || filepath.Ext(name) != ".json" {
			continue
		}
		if err := os.Remove(s.Index.path(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}
