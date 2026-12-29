package config

import "github.com/armcade-dev/armcade/internal/systems"

// Target is where a setting is read from or written to: a level (Scope) of one emulator (ID).
type Target struct {
	Scope Scope
	ID    string
	Game  string // the game's identity ("switch:0100152000022000") at the game scope
	// Path is the game's file at the game scope, for an emulator that names a game's config after what is in it
	// (ARMSX2: its boot ELF's CRC); "" when the caller has none at hand, as when a library is listed.
	Path   string
	System systems.ID // one of the emulator's systems; "" for all of them
	Core   string     // a frontend's core (RetroArch's): its own settings; "" for the frontend's
}

// EmulatorTarget is emulator id's own config.
func EmulatorTarget(id string) Target { return Target{Scope: ScopeEmulator, ID: id} }

// GameTarget is the config emulator id keeps for the game of identity game.
func GameTarget(id, game string) Target { return Target{Scope: ScopeGame, ID: id, Game: game} }

// StoredKey is where an emulator's ReadSettings puts what its config holds for key when armcade has no value for
// it (Value.Stored).
func StoredKey(key string) string { return key + "#stored" }

// Value is a setting's value as the emulator's config holds it; "" when it is at the emulator's default. Under
// the emulator's level, From says which level it comes from: the target's own, or a wider one it follows.
type Value struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	From  Scope  `json:"from,omitempty"`
	// Stored is what the emulator's config holds when armcade has no value for it, as set in the emulator's own
	// menu: Value is then "". It is the emulator's own text, shown as it is.
	Stored string `json:"stored,omitempty"`
}
