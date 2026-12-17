package retroachievements

import (
	"path/filepath"
	"strconv"
	"time"

	"github.com/armcade-dev/armcade/internal/state"
)

// listingTTL is how long a cached listing is used without asking RetroAchievements again.
const listingTTL = 7 * 24 * time.Hour

// Index is where what changes rarely is cached, a console's games and a game's achievements, under
// Dir/retroachievements, and the client that refreshes it; a Session reads it.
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

// fresh tells that something fetched at is younger than ttl; one fetched in the future (a clock set back) is not.
func (x Index) fresh(at time.Time, ttl time.Duration) bool {
	age := x.now().Sub(at)
	return age >= 0 && age < ttl
}

// readCache reads the cache file name into v; false when it is missing or unreadable: a cache is only a cache.
func (x Index) readCache(name string, v any) bool {
	found, err := state.Read(x.path(name), v)
	return found && err == nil
}

// writeCache writes v to the cache file name; one that cannot be written is fetched again next time.
func (x Index) writeCache(name string, v any) { _ = state.Write(x.path(name), v, 0o644) }
