package retroachievements

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
)

// warningAchievementID is the achievement RetroAchievements adds for a client it does not know
// (RC_CLIENT_ACHIEVEMENT_WARNING_ID); it is not part of the game.
const warningAchievementID = 101000001

// coreFlags is the Flags value of an official achievement (5 is unofficial).
const coreFlags = 3

// SystemGame is a game RetroAchievements has for a console.
type SystemGame struct {
	ID           int      `json:"id"`
	Title        string   `json:"title"`
	Icon         string   `json:"icon"`         // ImageUrl
	Achievements int      `json:"achievements"` // NumAchievements
	Points       int      `json:"points"`
	Hashes       []string `json:"hashes"` // SupportedHashes, lowercased
}

// Achievement is one achievement of a game's core set.
type Achievement struct {
	ID               int     `json:"id"`
	Title            string  `json:"title"`
	Description      string  `json:"description"`
	Points           int     `json:"points"`
	Type             string  `json:"type,omitempty"` // RA's Type as it comes (null is "")
	Badge            string  `json:"badge"`          // BadgeURL
	BadgeLocked      string  `json:"badge_locked"`   // BadgeLockedURL
	Rarity           float64 `json:"rarity"`
	RarityHardcore   float64 `json:"rarity_hardcore"`
	Unlocked         bool    `json:"unlocked"`
	UnlockedHardcore bool    `json:"unlocked_hardcore"`
}

// SystemGames lists the games RetroAchievements has achievements for on console (its console id), with the hashes
// it knows. It needs no account. Games with none (most of a listing) are left out, so they are never cached.
func (c Client) SystemGames(ctx context.Context, console uint32) ([]SystemGame, error) {
	var body struct {
		Response []struct {
			ID              int      `json:"ID"`
			Title           string   `json:"Title"`
			ImageURL        string   `json:"ImageUrl"`
			NumAchievements int      `json:"NumAchievements"`
			Points          int      `json:"Points"`
			SupportedHashes []string `json:"SupportedHashes"`
		} `json:"Response"`
	}
	form := url.Values{"r": {"systemgames"}, "s": {strconv.FormatUint(uint64(console), 10)}}
	if err := c.post(ctx, form, &body); err != nil {
		return nil, err
	}
	games := make([]SystemGame, 0, len(body.Response))
	for _, g := range body.Response {
		if g.NumAchievements == 0 {
			continue
		}
		hashes := make([]string, 0, len(g.SupportedHashes))
		for _, h := range g.SupportedHashes {
			hashes = append(hashes, strings.ToLower(h))
		}
		games = append(games, SystemGame{ID: g.ID, Title: g.Title, Icon: g.ImageURL,
			Achievements: g.NumAchievements, Points: g.Points, Hashes: hashes})
	}
	return games, nil
}

// Achievements lists the achievements of game's core set that are official (Flags 3), without the warning
// RetroAchievements adds for an unknown client. Unlocks are not set.
func (c Client) Achievements(ctx context.Context, a Account, game int) ([]Achievement, error) {
	var body struct {
		Sets []struct {
			Type         string `json:"Type"`
			Achievements []struct {
				ID             int     `json:"ID"`
				Title          string  `json:"Title"`
				Description    string  `json:"Description"`
				Points         int     `json:"Points"`
				Flags          int     `json:"Flags"`
				BadgeURL       string  `json:"BadgeURL"`
				BadgeLockedURL string  `json:"BadgeLockedURL"`
				Type           *string `json:"Type"`
				Rarity         float64 `json:"Rarity"`
				RarityHardcore float64 `json:"RarityHardcore"`
			} `json:"Achievements"`
		} `json:"Sets"`
	}
	form := url.Values{"r": {"achievementsets"}, "g": {strconv.Itoa(game)}, "u": {a.User}, "t": {a.Token}}
	if err := c.post(ctx, form, &body); err != nil {
		return nil, err
	}
	list := []Achievement{}
	for _, set := range body.Sets {
		if set.Type != "core" {
			continue
		}
		for _, x := range set.Achievements {
			if x.Flags != coreFlags || x.ID == warningAchievementID {
				continue
			}
			kind := ""
			if x.Type != nil {
				kind = *x.Type
			}
			list = append(list, Achievement{ID: x.ID, Title: x.Title, Description: x.Description, Points: x.Points,
				Type: kind, Badge: x.BadgeURL, BadgeLocked: x.BadgeLockedURL, Rarity: x.Rarity,
				RarityHardcore: x.RarityHardcore})
		}
	}
	return list, nil
}

// Unlocks lists the ids of game's achievements a has unlocked: hardcore only, or softcore and hardcore.
func (c Client) Unlocks(ctx context.Context, a Account, game int, hardcore bool) ([]int, error) {
	var body struct {
		UserUnlocks []int `json:"UserUnlocks"`
	}
	h := "0"
	if hardcore {
		h = "1"
	}
	form := url.Values{"r": {"unlocks"}, "g": {strconv.Itoa(game)}, "h": {h}, "u": {a.User}, "t": {a.Token}}
	if err := c.post(ctx, form, &body); err != nil {
		return nil, err
	}
	return body.UserUnlocks, nil
}

// Counts is how many of a game's achievements an account has unlocked, hardcore ones included in Unlocked.
type Counts struct {
	Unlocked         int `json:"unlocked"`
	UnlockedHardcore int `json:"unlocked_hardcore"`
}

// AllProgress returns a's unlock counters for every game of console that has any, by game id. It is empty when
// RetroAchievements answers an empty list.
func (c Client) AllProgress(ctx context.Context, a Account, console uint32) (map[int]Counts, error) {
	var body struct {
		Response json.RawMessage `json:"Response"` // an object keyed by game id, or [] when empty
	}
	form := url.Values{"r": {"allprogress"}, "c": {strconv.FormatUint(uint64(console), 10)}, "u": {a.User}, "t": {a.Token}}
	if err := c.post(ctx, form, &body); err != nil {
		return nil, err
	}
	var entries map[string]struct {
		Unlocked         int `json:"Unlocked"`
		UnlockedHardcore int `json:"UnlockedHardcore"`
	}
	var err error
	if raw := bytes.TrimSpace(body.Response); len(raw) > 0 && raw[0] == '[' {
		var list []json.RawMessage
		if err = json.Unmarshal(raw, &list); err == nil && len(list) > 0 {
			err = errors.New("a list of progress where an object was expected")
		}
	} else {
		err = json.Unmarshal(raw, &entries)
	}
	if err != nil {
		return nil, errs.New(errs.CodeDownloadFailed, errs.Params{"url": c.URL + "/dorequest.php"},
			"unexpected answer from RetroAchievements: "+err.Error())
	}
	progress := make(map[int]Counts, len(entries))
	for id, e := range entries {
		n, err := strconv.Atoi(id)
		if err != nil {
			continue
		}
		progress[n] = Counts{Unlocked: e.Unlocked, UnlockedHardcore: e.UnlockedHardcore}
	}
	return progress, nil
}
