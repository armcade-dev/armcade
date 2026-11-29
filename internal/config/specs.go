// Package config is armcade's settings vocabulary and their layered store: a value set for an emulator overrides
// the global one. What each emulator accepts is declared by the emulator (package settings joins both).
package config

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/systems"
)

// Scope is a layer a setting can be set at.
type Scope string

const (
	Global   Scope = "global"
	Emulator Scope = "emulator"
)

// Kind is a setting's value type. It validates and normalises what the user types.
type Kind string

const (
	KindPath Kind = "path" // absolute; relative paths are resolved against the working directory
	KindEnum Kind = "enum" // one of the options
)

// Spec declares one setting.
type Spec struct {
	Key     string   `json:"key"`
	Kind    Kind     `json:"kind"`
	Scopes  []Scope  `json:"scopes"`
	Options []string `json:"options,omitempty"` // KindEnum's values
	Default string   `json:"default,omitempty"`
	Help    string   `json:"help"`
}

// Setting is a spec as an emulator supports it: options narrowed to the values it takes on Systems (all of its
// systems when empty), its default, and the native key it is written to. A key no other emulator has is declared
// whole by its emulator, with no entry in the vocabulary.
type Setting struct {
	Spec
	Systems []systems.ID `json:"systems,omitempty"`
	Native  string       `json:"native,omitempty"` // for people: "qt-config.ini [System] language_index"
}

// Setting keys of the vocabulary: concepts at least two emulators share, or armcade's own.
const (
	SystemFilesDir = "system_files.dir"
	UpdatesDir     = "updates.dir"
	Language       = "language"
	Region         = "region"
	RenderScale    = "render_scale"
)

// Languages are the values of language: BCP 47 tags of the languages consoles offer.
var Languages = []string{
	"ja", "en-US", "en-GB", "fr-FR", "fr-CA", "de-DE", "it-IT", "es-ES", "es-419", "nl-NL", "pt-PT", "pt-BR",
	"ru-RU", "pl-PL", "ko-KR", "zh-CN", "zh-TW", "th-TH",
}

// Regions are the values of region.
var Regions = []string{"japan", "usa", "europe", "australia", "china", "korea", "taiwan"}

// Specs returns the vocabulary: every shared setting with all the values any emulator may take.
func Specs() []Spec {
	return []Spec{
		{Key: SystemFilesDir, Kind: KindPath, Scopes: []Scope{Global, Emulator},
			Help: "folder with your BIOS, keys and firmware dumps"},
		{Key: UpdatesDir, Kind: KindPath, Scopes: []Scope{Global, Emulator},
			Help: "folder with your game updates and DLC, loaded without installing them"},
		{Key: Language, Kind: KindEnum, Scopes: []Scope{Global, Emulator}, Options: Languages,
			Help: "language of the console's system and of games that follow it"},
		{Key: Region, Kind: KindEnum, Scopes: []Scope{Global, Emulator}, Options: Regions,
			Help: "console region"},
		{Key: RenderScale, Kind: KindEnum, Scopes: []Scope{Emulator},
			Options: []string{"1", "2", "3", "4", "5", "6", "7", "8"},
			Help:    "internal resolution, as a multiple of the console's"},
	}
}

// FindSpec returns the vocabulary's spec of key.
func FindSpec(key string) (Spec, bool) {
	specs := Specs()
	i := slices.IndexFunc(specs, func(s Spec) bool { return s.Key == key })
	if i < 0 {
		return Spec{}, false
	}
	return specs[i], true
}

// Normalise validates raw for the spec and returns its stored form.
func (s Spec) Normalise(raw string) (string, bool) {
	switch s.Kind {
	case KindPath:
		if raw == "" {
			return "", false
		}
		abs, err := filepath.Abs(raw)
		return abs, err == nil
	case KindEnum:
		return raw, slices.Contains(s.Options, raw)
	}
	return "", false
}

// Closest returns the option nearest to value, so a value set for every emulator reaches each as well as it
// can: value itself, or for a language the first option with the same base language (es-419 → es-ES). ok is
// false when none is near: the emulator keeps its own value. Without options (a path) any value is taken.
func Closest(key, value string, options []string) (string, bool) {
	if len(options) == 0 || slices.Contains(options, value) {
		return value, true
	}
	if key != Language {
		return "", false
	}
	base, _, _ := strings.Cut(value, "-")
	for _, o := range options {
		if b, _, _ := strings.Cut(o, "-"); b == base {
			return o, true
		}
	}
	return "", false
}
