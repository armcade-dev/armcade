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

const (
	KindPath Kind = "path" // absolute; relative paths are resolved against the working directory
	KindEnum Kind = "enum" // one of the spec's options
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

// Setting keys.
const (
	SystemFilesDir = "system_files.dir"
	UpdatesDir     = "updates.dir"
	Language       = "language"
	Region         = "region"
	RenderScale    = "render_scale"
)

// Specs returns every setting armcade knows.
func Specs() []Spec {
	return []Spec{
		{Key: SystemFilesDir, Kind: KindPath, Scopes: []Scope{Global, Emulator},
			Help: "folder with your BIOS, keys and firmware dumps"},
		{Key: UpdatesDir, Kind: KindPath, Scopes: []Scope{Global, Emulator},
			Help: "folder with your game updates and DLC, loaded without installing them"},
		{Key: Language, Kind: KindEnum, Scopes: []Scope{Global}, Options: Languages,
			Help: "language of the consoles' system and of games that follow it"},
		{Key: Region, Kind: KindEnum, Scopes: []Scope{Global}, Options: Regions,
			Help: "console region"},
		{Key: RenderScale, Kind: KindEnum, Scopes: []Scope{Emulator}, Options: []string{"1", "2", "3", "4", "5", "6", "7", "8"},
			Help: "internal resolution, as a multiple of the console's"},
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

// Languages are the values of language: BCP 47 tags of the languages consoles offer.
var Languages = []string{
	"ja", "en-US", "en-GB", "fr-FR", "fr-CA", "de-DE", "it-IT", "es-ES", "es-419", "nl-NL", "pt-PT", "pt-BR",
	"ru-RU", "pl-PL", "ko-KR", "zh-CN", "zh-TW", "th-TH",
}

// Regions are the values of region.
var Regions = []string{"japan", "usa", "europe", "australia", "china", "korea", "taiwan"}

// normalise validates raw for the spec and returns its stored form.
func (s Spec) normalise(raw string) (string, bool) {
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

// allowed describes the values the spec accepts, for setting_invalid.
func (s Spec) allowed() any {
	if s.Kind == KindEnum {
		return s.Options
	}
	return s.Kind
}
