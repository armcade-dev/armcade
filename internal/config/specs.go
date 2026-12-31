// Package config is armcade's settings vocabulary. Settings belong to one emulator, which declares which it takes
// and keeps their values in its own config (package settings joins both).
package config

import (
	"path/filepath"
	"slices"

	"github.com/armcade-dev/armcade/internal/systems"
)

// Scope is a level a setting can be set at. A setting declares those its emulator reads it at, no more and no less;
// a narrower level wins over a wider one.
type Scope string

// The levels, from the widest.
const (
	ScopeEmulator Scope = "emulator" // everything the emulator runs
	ScopeSystem   Scope = "system"   // one of its systems, for an emulator that tells them apart
	ScopeCore     Scope = "core"     // one of a frontend's cores
	ScopeGame     Scope = "game"
)

// Kind is a setting's value type. It validates and normalises what the user types.
type Kind string

const (
	KindDir  Kind = "dir"  // a folder's absolute path; a relative one is resolved against the working directory
	KindEnum Kind = "enum" // one of the options
	// KindPreset is PresetOff, or one of the presets the emulator has installed, by its path under the emulator's
	// preset folder ("crt/zfast-crt.slangp"): the emulator lists them (emulators.PresetLister), not the spec.
	KindPreset Kind = "preset"
)

// PresetOff is the value of a KindPreset setting that turns it off.
const PresetOff = "off"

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
// systems when empty), its default, and the native key it is written to. A frontend's setting of one of its cores
// names them in Cores: it is set with the core, and the frontend's own settings have none. A key no other emulator
// has is declared whole by its emulator, with no entry in the vocabulary. A
// frontend's setting without Cores and with ScopeCore is one it keeps for any core.
type Setting struct {
	Spec
	Systems []systems.ID `json:"systems,omitempty"`
	Cores   []string     `json:"cores,omitempty"`
	Games   []string     `json:"-"`                // identities of the only games that have it; all when empty
	Native  string       `json:"native,omitempty"` // for people: "qt-config.ini [System] language_index"
}

// Setting keys of the vocabulary: concepts at least two emulators share, or armcade's own.
const (
	UpdatesDir   = "updates.dir"
	Language     = "language"
	Region       = "region"
	RenderScale  = "render_scale"
	Controller   = "controller"
	AsyncShaders = "async_shaders"
	AspectRatio  = "aspect_ratio"
	Widescreen   = "widescreen"
	ConsoleMode  = "console_mode"
	VideoShader  = "video_shader"
	VSync        = "vsync"
	// GeometryCorrection and what follows are of several of RetroArch's cores.
	GeometryCorrection = "geometry_correction"
	ColorCorrection    = "color_correction"
	ReduceFlicker      = "reduce_flicker"
)

// Languages are the values of language: BCP 47 tags of the languages consoles offer.
var Languages = []string{
	"ja", "en-US", "en-GB", "fr-FR", "fr-CA", "de-DE", "it-IT", "es-ES", "es-419", "nl-NL", "pt-PT", "pt-BR",
	"ru-RU", "pl-PL", "ko-KR", "zh-CN", "zh-TW", "th-TH",
}

// RenderScales are the values of render_scale: every multiple any emulator offers, each offering its own.
var RenderScales = []string{
	"0.25", "0.5", "0.75", "1", "1.25", "1.5", "1.75", "2", "2.25", "2.5", "2.75", "3", "3.5", "4", "5", "6", "7", "8",
	"9", "10", "11", "12", "13", "14", "15", "16",
}

// Regions are the values of region.
var Regions = []string{"japan", "usa", "europe", "australia", "china", "korea", "taiwan"}

// Specs returns the vocabulary: the settings several emulators share, with every value any of them may take. Keys
// and values mean the same in every emulator, so the plugin shows them alike.
func Specs() []Spec {
	return []Spec{
		{Key: UpdatesDir, Kind: KindDir, Scopes: []Scope{ScopeEmulator},
			Help: "folder with your game updates and DLC, loaded without installing them"},
		{Key: Language, Kind: KindEnum, Scopes: []Scope{ScopeEmulator, ScopeGame}, Options: Languages,
			Help: "language of the console's system and of games that follow it"},
		{Key: Region, Kind: KindEnum, Scopes: []Scope{ScopeEmulator, ScopeGame}, Options: Regions,
			Help: "console region"},
		{Key: RenderScale, Kind: KindEnum, Scopes: []Scope{ScopeEmulator, ScopeGame}, Options: RenderScales,
			Help: "internal resolution, as a multiple of the console's (0.75 is three quarters of it)"},
		{Key: Controller, Kind: KindEnum, Scopes: []Scope{ScopeEmulator}, Options: []string{"steam"},
			Help: "the pad player 1 plays with: steam is the virtual gamepad Steam gives the games it launches"},
		{Key: AsyncShaders, Kind: KindEnum, Scopes: []Scope{ScopeEmulator, ScopeGame}, Options: []string{"on", "off"},
			Help: "build shaders in the background, so the game does not stop for them: less stutter"},
		{Key: AspectRatio, Kind: KindEnum, Scopes: []Scope{ScopeEmulator, ScopeGame},
			Options: []string{"auto", "4:3", "16:9", "stretch"},
			Help:    "shape of the picture: the game's own (auto), forced 4:3 or 16:9, or stretched to the screen"},
		{Key: Widescreen, Kind: KindEnum, Scopes: []Scope{ScopeEmulator, ScopeGame}, Options: []string{"on", "off"},
			Help: "draw 4:3 games in 16:9, showing more of the scene; some games glitch at the edges"},
		{Key: ConsoleMode, Kind: KindEnum, Scopes: []Scope{ScopeEmulator, ScopeGame},
			Options: []string{"docked", "handheld"},
			Help:    "run games as on a Switch docked to a TV (higher resolution) or handheld"},
		{Key: GeometryCorrection, Kind: KindEnum, Scopes: []Scope{ScopeCore, ScopeGame}, Options: []string{"on", "off"},
			Help: "draw a PlayStation's 3D steady, without its wobbling polygons and warped textures (PGXP); a few " +
				"games glitch"},
		{Key: ColorCorrection, Kind: KindEnum, Scopes: []Scope{ScopeCore, ScopeGame}, Options: []string{"on", "off"},
			Help: "colours as the handheld's own screen showed them, softer than the game's"},
		{Key: ReduceFlicker, Kind: KindEnum, Scopes: []Scope{ScopeCore, ScopeGame}, Options: []string{"on", "off"},
			Help: "draw every sprite of a line, beyond the console's limit: less flicker; a few games glitch"},
		{Key: VideoShader, Kind: KindPreset, Scopes: []Scope{ScopeEmulator, ScopeCore, ScopeGame}, Default: PresetOff,
			Help: "filter the picture is drawn with, as a CRT's scanlines or a handheld's LCD grid"},
		// The emulator's alone: it is about how its frames reach the screen, whatever the game.
		{Key: VSync, Kind: KindEnum, Scopes: []Scope{ScopeEmulator}, Options: []string{"on", "off"},
			Help: "wait for the screen before showing each frame: adds input lag, but some emulators stutter without it"},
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

// Normalise validates raw for the spec and returns its stored form. Of a preset it knows PresetOff alone: the
// others are the emulator's to tell (settings.Set).
func (s Spec) Normalise(raw string) (string, bool) {
	switch s.Kind {
	case KindDir:
		if raw == "" {
			return "", false
		}
		abs, err := filepath.Abs(raw)
		return abs, err == nil
	case KindEnum:
		return raw, slices.Contains(s.Options, raw)
	case KindPreset:
		return raw, raw == PresetOff
	}
	return "", false
}
