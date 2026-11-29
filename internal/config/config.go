package config

// Target is where a setting is read from or written to: one emulator (ID), later a game within it.
type Target struct {
	Scope Scope
	ID    string
}

// EmulatorTarget is emulator id's own config.
func EmulatorTarget(id string) Target { return Target{Scope: Emulator, ID: id} }

// Value is a setting's value as the emulator's config holds it; "" when it is at the emulator's default.
type Value struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}
