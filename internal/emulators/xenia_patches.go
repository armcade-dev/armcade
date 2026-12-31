package emulators

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

// xeniaFrameRate is a setting of the games locked at 30 frames a second that a patch frees.
const xeniaFrameRate = "frame_rate"

// xeniaBytePatch changes one byte of a version of a game, told by the hash of its default.xex.
type xeniaBytePatch struct {
	hash    string
	address uint32
	value   byte
}

// frameRateFile is where the patch of game for one of its versions is kept: Xenia reads every <TITLE ID>*.patch.toml
// in patches/, and applies those enabled whose hash is the game's.
func (x xeniaProgram) frameRateFile(home Home, game string, p xeniaBytePatch) string {
	id := strings.TrimPrefix(game, string(systems.Xbox360ID)+":")
	return filepath.Join(x.root(home), "patches", fmt.Sprintf("%s armcade 60 FPS %s.patch.toml", id, p.hash))
}

// readFrameRate returns game's frame_rate, "" when unset.
func (x xeniaProgram) readFrameRate(home Home, game string) (string, error) {
	for _, p := range x.fps60[game] {
		data, err := os.ReadFile(x.frameRateFile(home, game, p))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if strings.Contains(string(data), "is_enabled = true") {
			return "60", nil
		}
		return "30", nil
	}
	return "", nil
}

// applyFrameRate writes game's patches, one a version, enabled for 60; without a rate it removes them.
func (x xeniaProgram) applyFrameRate(home Home, game, rate string) error {
	for _, p := range x.fps60[game] {
		path := x.frameRateFile(home, game, p)
		if rate == "" {
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			continue
		}
		id := strings.TrimPrefix(game, string(systems.Xbox360ID)+":")
		data := fmt.Sprintf(`title_name = "%s"
title_id = "%s"
hash = "%s"

[[patch]]
    name = "60 FPS"
    author = "armcade"
    is_enabled = %t

    [[patch.be8]]
        address = 0x%08x
        value = 0x%02x
`, id, id, p.hash, rate == "60", p.address, p.value)
		if err := state.WriteFile(path, []byte(data), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// frameRate declares frame_rate for the games the program has a patch of; ok is false when it has none.
func (x xeniaProgram) frameRate() (s config.Setting, ok bool) {
	games := make([]string, 0, len(x.fps60))
	for game := range x.fps60 {
		games = append(games, game)
	}
	spec := config.Spec{Key: xeniaFrameRate, Kind: config.KindEnum, Scopes: []config.Scope{config.ScopeGame},
		Options: []string{"30", "60"}, Default: "30",
		Help: "frames a second the game aims at: 60 patches a game made for 30, and asks more of the GPU"}
	return config.Setting{Spec: spec, Games: games, Native: "patches/<title ID> armcade 60 FPS <hash>.patch.toml"},
		len(games) > 0
}
