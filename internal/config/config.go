package config

// Target is where a setting is read from or written to: one emulator (ID), or one game within it.
type Target struct {
	Scope Scope
	ID    string
	Game  string // the game's identity ("switch:0100152000022000") at the game scope
}

// EmulatorTarget is emulator id's own config.
func EmulatorTarget(id string) Target { return Target{Scope: Emulator, ID: id} }

// GameTarget is the config emulator id keeps for the game of identity game.
func GameTarget(id, game string) Target { return Target{Scope: Game, ID: id, Game: game} }

// Where a game's value comes from.
const (
	FromGame     = "game"     // the game's own
	FromEmulator = "emulator" // the emulator's, as the game sets none
)

// Value is a setting's value as the emulator's config holds it; "" when it is at the emulator's default. For a game,
// From says whether it is the game's own.
type Value struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	From  string `json:"from,omitempty"`
}
