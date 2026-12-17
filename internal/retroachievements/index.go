package retroachievements

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/state"
)

// listingTTL is how long a cached listing is used without asking RetroAchievements again.
const listingTTL = 7 * 24 * time.Hour

// Index caches what changes rarely: a console's games and a game's achievements, under Dir/retroachievements.
// A stale copy stands in when RetroAchievements cannot be reached.
type Index struct {
	Dir    string // paths.Dirs.Cache()
	Client Client
	Now    func() time.Time // time.Now when nil
}

type consoleFile struct {
	FetchedAt time.Time    `json:"fetched_at"`
	Games     []SystemGame `json:"games"`
}

type gameFile struct {
	FetchedAt    time.Time     `json:"fetched_at"`
	Achievements []Achievement `json:"achievements"`
}

func (x Index) now() time.Time {
	if x.Now == nil {
		return time.Now()
	}
	return x.Now()
}

func (x Index) path(name string) string { return filepath.Join(x.Dir, "retroachievements", name) }

// Lookup finds the game of console that has hash, whatever its case. ok is false when RetroAchievements has none.
func (x Index) Lookup(ctx context.Context, console uint32, hash string) (SystemGame, bool, error) {
	games, err := x.games(ctx, console)
	if err != nil {
		return SystemGame{}, false, err
	}
	hash = strings.ToLower(hash)
	for _, g := range games {
		if slices.Contains(g.Hashes, hash) {
			return g, true, nil
		}
	}
	return SystemGame{}, false, nil
}

func (x Index) games(ctx context.Context, console uint32) ([]SystemGame, error) {
	cached, found := x.cachedGames(console)
	if found && x.fresh(cached.FetchedAt, listingTTL) {
		return cached.Games, nil
	}
	games, err := x.Client.SystemGames(ctx, console)
	if err != nil {
		if found && errs.CodeOf(err) == errs.CodeDownloadFailed {
			return cached.Games, nil
		}
		return nil, err
	}
	x.storeGames(console, games)
	return games, nil
}

func consoleName(console uint32) string {
	return "console-" + strconv.FormatUint(uint64(console), 10) + ".json"
}

func gameName(game int) string { return "game-" + strconv.Itoa(game) + ".json" }

func (x Index) cachedGames(console uint32) (consoleFile, bool) {
	var cached consoleFile
	return cached, x.readCache(consoleName(console), &cached)
}

func (x Index) storeGames(console uint32, games []SystemGame) {
	x.writeCache(consoleName(console), consoleFile{FetchedAt: x.now(), Games: games})
}

func (x Index) cachedAchievements(game int) (gameFile, bool) {
	var cached gameFile
	return cached, x.readCache(gameName(game), &cached)
}

func (x Index) storeAchievements(game int, list []Achievement) {
	x.writeCache(gameName(game), gameFile{FetchedAt: x.now(), Achievements: list})
}

// fresh tells that something fetched at is younger than ttl.
func (x Index) fresh(at time.Time, ttl time.Duration) bool { return x.now().Sub(at) < ttl }

// readCache reads the cache file name into v; false when it is missing or unreadable: a cache is only a cache.
func (x Index) readCache(name string, v any) bool {
	found, err := state.Read(x.path(name), v)
	return found && err == nil
}

// writeCache writes v to the cache file name; one that cannot be written is fetched again next time.
func (x Index) writeCache(name string, v any) { _ = state.Write(x.path(name), v, 0o644) }

// Achievements lists game's achievements, from the cache while it is fresh. Unlocks are not set: they are never
// cached.
func (x Index) Achievements(ctx context.Context, a Account, game int) ([]Achievement, error) {
	cached, found := x.cachedAchievements(game)
	if found && x.fresh(cached.FetchedAt, listingTTL) {
		return cached.Achievements, nil
	}
	list, err := x.Client.Achievements(ctx, a, game)
	if err != nil {
		if found && errs.CodeOf(err) == errs.CodeDownloadFailed {
			return cached.Achievements, nil
		}
		return nil, err
	}
	x.storeAchievements(game, list)
	return list, nil
}
