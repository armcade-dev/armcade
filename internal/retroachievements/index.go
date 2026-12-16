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
	path := x.path("console-" + strconv.FormatUint(uint64(console), 10) + ".json")
	var cached consoleFile
	found, err := state.Read(path, &cached)
	if err != nil {
		found = false // an unreadable cache is only a cache
	}
	if found && x.now().Sub(cached.FetchedAt) < listingTTL {
		return cached.Games, nil
	}
	games, err := x.Client.SystemGames(ctx, console)
	if err != nil {
		if found && errs.CodeOf(err) == errs.CodeDownloadFailed {
			return cached.Games, nil
		}
		return nil, err
	}
	_ = state.Write(path, consoleFile{FetchedAt: x.now(), Games: games}, 0o644) // a cache that cannot be written is refetched
	return games, nil
}

// Achievements lists game's achievements, from the cache while it is fresh. Unlocks are not set: they are never
// cached.
func (x Index) Achievements(ctx context.Context, a Account, game int) ([]Achievement, error) {
	path := x.path("game-" + strconv.Itoa(game) + ".json")
	var cached gameFile
	found, err := state.Read(path, &cached)
	if err != nil {
		found = false
	}
	if found && x.now().Sub(cached.FetchedAt) < listingTTL {
		return cached.Achievements, nil
	}
	list, err := x.Client.Achievements(ctx, a, game)
	if err != nil {
		if found && errs.CodeOf(err) == errs.CodeDownloadFailed {
			return cached.Achievements, nil
		}
		return nil, err
	}
	_ = state.Write(path, gameFile{FetchedAt: x.now(), Achievements: list}, 0o644)
	return list, nil
}
