// Package config stores armcade's settings in layers: a value set for an emulator overrides the global one,
// which overrides the default. Every key is declared by a Spec: unknown keys and values are refused.
package config

import (
	"path/filepath"
	"slices"
)

// Scope is a layer a setting can be set at.
type Scope string

const (
	Global   Scope = "global"
	Emulator Scope = "emulator"
)

// Kind is a setting's value type. It validates and normalises what the user types.
type Kind string

// KindPath is an absolute path; relative ones are resolved against the working directory.
const KindPath Kind = "path"

// Spec declares one setting.
type Spec struct {
	Key     string  `json:"key"`
	Kind    Kind    `json:"kind"`
	Scopes  []Scope `json:"scopes"`
	Default string  `json:"default,omitempty"`
	Help    string  `json:"help"`
}

// Setting keys.
const (
	SystemFilesDir = "system_files.dir"
	UpdatesDir     = "updates.dir"
)

// Specs returns every setting armcade knows.
func Specs() []Spec {
	return []Spec{
		{Key: SystemFilesDir, Kind: KindPath, Scopes: []Scope{Global, Emulator},
			Help: "folder with your BIOS, keys and firmware dumps"},
		{Key: UpdatesDir, Kind: KindPath, Scopes: []Scope{Global, Emulator},
			Help: "folder with your game updates and DLC, loaded without installing them"},
	}
}

// FindSpec returns the spec of key.
func FindSpec(key string) (Spec, bool) {
	i := slices.IndexFunc(Specs(), func(s Spec) bool { return s.Key == key })
	if i < 0 {
		return Spec{}, false
	}
	return Specs()[i], true
}

// normalise validates raw for kind and returns its stored form.
func (k Kind) normalise(raw string) (string, bool) {
	if k == KindPath && raw != "" {
		abs, err := filepath.Abs(raw)
		return abs, err == nil
	}
	return "", false
}
