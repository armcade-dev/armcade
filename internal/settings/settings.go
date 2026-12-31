// Package settings joins armcade's vocabulary (package config) with what each emulator declares: the settings an
// emulator offers and the values it accepts.
package settings

import (
	"fmt"
	"maps"
	"slices"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
)

// Offered returns the settings that can be set at t: those whose emulator reads them at t's level, for t's system or
// core. Without a system, one each system holds on its own comes once per system.
func Offered(t config.Target) ([]config.Setting, error) {
	e, ok := emulators.Find(t.ID)
	if !ok {
		return nil, errs.NotFoundOf("emulator", t.ID)
	}
	return slices.DeleteFunc(Supported(e), func(s config.Setting) bool {
		return !slices.Contains(s.Scopes, t.Scope) || !covers(s, t)
	}), nil
}

// covers tells whether s is about t's system, core and game: a setting that names none is about them all.
func covers(s config.Setting, t config.Target) bool {
	return (t.System == "" || len(s.Systems) == 0 || slices.Contains(s.Systems, t.System)) &&
		(len(s.Cores) == 0 || slices.Contains(s.Cores, t.Core)) &&
		(t.Scope != config.ScopeGame || len(s.Games) == 0 || slices.Contains(s.Games, t.Game))
}

// Supported returns every setting e takes, whatever the layer it is set at.
func Supported(e emulators.Emulator) []config.Setting {
	if c, ok := e.(emulators.Configurable); ok {
		return c.Settings()
	}
	return nil
}

// Set validates raw for key at t and writes it into the emulator's config, under home.
func Set(home emulators.Home, t config.Target, key, raw string) (config.Value, error) {
	spec, err := spec(t, key)
	if err != nil {
		return config.Value{}, err
	}
	v, ok := spec.Normalise(raw)
	if !ok && spec.Kind == config.KindPreset {
		presets, err := Options(home, t, key)
		if err != nil {
			return config.Value{}, err
		}
		ok = slices.ContainsFunc(presets, func(p emulators.Preset) bool { return p.Value == raw })
	}
	if !ok {
		params := errs.Params{"key": key, "value": raw, "kind": spec.Kind}
		if spec.Kind != config.KindPreset { // a preset's are not the spec's: config options lists them
			params["options"] = spec.Options
		}
		return config.Value{}, errs.New(errs.CodeSettingInvalid, params,
			fmt.Sprintf("invalid value %q for %s (want %s)", raw, key, wanted(spec)))
	}
	if err := configurable(t).ApplySettings(home, place(t, t.Scope), map[string]string{key: v}); err != nil {
		return config.Value{}, err
	}
	return Get(home, t, key)
}

func wanted(spec config.Spec) string {
	switch spec.Kind {
	case config.KindEnum:
		return fmt.Sprintf("one of %v", spec.Options)
	case config.KindPreset:
		return config.PresetOff + ", or one that config options lists"
	case config.KindDir:
	}
	return "a " + string(spec.Kind)
}

// Options returns the presets t's emulator has installed under home for key, a setting of kind preset: its values
// besides off, those recommended at t (its system, or those its core runs) first. A key of another kind, whose
// options are its spec's, is setting_unsupported.
func Options(home emulators.Home, t config.Target, key string) ([]emulators.Preset, error) {
	e := emulatorOf(t)
	lister, ok := e.(emulators.PresetLister)
	ofPreset := slices.ContainsFunc(Supported(e), func(s config.Setting) bool {
		return s.Key == key && s.Kind == config.KindPreset
	})
	switch {
	case ok && ofPreset:
		at := place(t, t.Scope)
		at.System = t.System // also at a core's level: it runs several, for different screens
		return lister.Presets(home, at, key)
	case known(key):
		return nil, errs.New(errs.CodeSettingUnsupported, errs.Params{"key": key, "emulator": e.ID()},
			fmt.Sprintf("%s has no presets to list for %s: config specs gives a setting's options", e.Name(), key))
	}
	return nil, errs.NotFoundOf("setting", key)
}

// Unset removes key at t: the value of the next wider level that sets it applies again, or the emulator's default.
func Unset(home emulators.Home, t config.Target, key string) error {
	if _, err := spec(t, key); err != nil {
		return err
	}
	return configurable(t).ApplySettings(home, place(t, t.Scope), map[string]string{key: ""})
}

// Get returns key's value at t, read from the emulator's config: its own, else the one of the level it follows.
func Get(home emulators.Home, t config.Target, key string) (config.Value, error) {
	if _, err := spec(t, key); err != nil {
		return config.Value{}, err
	}
	values, err := All(home, t)
	if err != nil {
		return config.Value{}, err
	}
	return values[slices.IndexFunc(values, func(v config.Value) bool { return v.Key == key })], nil
}

// All returns every setting t offers, with its value, in Offered's order: what applies at t, from the narrowest of
// its levels that sets it.
func All(home emulators.Home, t config.Target) ([]config.Value, error) {
	offered, err := Offered(t)
	if err != nil || len(offered) == 0 {
		return []config.Value{}, err
	}
	type level struct {
		scope  config.Scope
		values map[string]string
	}
	var levels []level
	for _, scope := range scopesOf(t) {
		values, err := configurable(t).ReadSettings(home, place(t, scope))
		if err != nil {
			return nil, err
		}
		levels = append(levels, level{scope, values})
		if d, ok := emulatorOf(t).(emulators.GameDefaulter); ok && scope == config.ScopeGame {
			levels = append(levels, level{scope, d.GameDefaults(t.Game)})
		}
	}
	out := make([]config.Value, 0, len(offered))
	for _, s := range offered {
		v := config.Value{Key: s.Key}
		for _, l := range levels {
			if !slices.Contains(s.Scopes, l.scope) {
				continue
			}
			value, ok := l.values[s.Key]
			stored, custom := l.values[config.StoredKey(s.Key)]
			v.Value, v.Stored, v.From = value, stored, l.scope // the widest one's when none sets it
			if ok || custom {
				break
			}
		}
		if t.Scope == config.ScopeEmulator {
			v.From = "" // there is no other
		}
		out = append(out, v)
	}
	return out, nil
}

// Own reports whether the game of t, a game target, sets any setting offered for a game itself: its file may hold
// others (PPSSPP writes there every key it keeps per game). It reads the game's config alone.
func Own(home emulators.Home, t config.Target) (bool, error) {
	offered, err := Offered(t)
	if err != nil || len(offered) == 0 {
		return false, err
	}
	values, err := configurable(t).ReadSettings(home, place(t, t.Scope))
	return slices.ContainsFunc(offered, func(s config.Setting) bool {
		_, ok := values[s.Key]
		_, stored := values[config.StoredKey(s.Key)]
		return ok || stored
	}), err
}

// scopesOf returns the levels that say what applies at t: its own, then the wider ones. A game neither an identity
// nor a core tells where to keep settings has none of its own.
func scopesOf(t config.Target) []config.Scope {
	var scopes []config.Scope
	if t.Scope != config.ScopeGame || t.Game != "" || t.Core != "" {
		scopes = append(scopes, t.Scope)
	}
	if t.Scope == config.ScopeGame {
		switch {
		case t.Core != "":
			scopes = append(scopes, config.ScopeCore)
		case t.System != "":
			scopes = append(scopes, config.ScopeSystem)
		}
	}
	if t.Scope != config.ScopeEmulator {
		scopes = append(scopes, config.ScopeEmulator)
	}
	return scopes
}

// place returns where t's emulator keeps scope, t's level or a wider one.
func place(t config.Target, scope config.Scope) emulators.Place {
	at := emulators.Place{Scope: scope}
	switch scope {
	case config.ScopeGame:
		at.Game, at.Path, at.System, at.Core = t.Game, t.Path, t.System, t.Core
	case config.ScopeCore:
		at.Core = t.Core
	case config.ScopeSystem:
		at.System = t.System
	case config.ScopeEmulator:
	}
	return at
}

func emulatorOf(t config.Target) emulators.Emulator {
	e, _ := emulators.Find(t.ID)
	return e
}

// configurable returns the emulator of t, which takes settings: spec checked it.
func configurable(t config.Target) emulators.Configurable {
	e, _ := emulators.Find(t.ID)
	return e.(emulators.Configurable)
}

// spec returns the spec key is validated with at t. Errors say why a key cannot be set there: another level
// (setting_scope), an emulator or a core without it (setting_unsupported), or a key no one has (not_found).
func spec(t config.Target, key string) (config.Spec, error) {
	offered, err := Offered(t)
	if err != nil {
		return config.Spec{}, err
	}
	if i := slices.IndexFunc(offered, func(s config.Setting) bool { return s.Key == key }); i >= 0 {
		return offered[i].Spec, nil
	}
	return config.Spec{}, unavailable(t, key)
}

func unavailable(t config.Target, key string) error {
	e := emulatorOf(t)
	elsewhere := slices.ContainsFunc(Supported(e), func(s config.Setting) bool {
		return s.Key == key && (covers(s, t) || t.Core == "" && len(s.Cores) > 0)
	})
	switch {
	case elsewhere:
		return errs.New(errs.CodeSettingScope, errs.Params{"key": key, "scope": t.Scope},
			fmt.Sprintf("%s cannot be set at the %s level", key, t.Scope))
	case known(key) && t.Core != "":
		return errs.New(errs.CodeSettingUnsupported, errs.Params{"key": key, "emulator": t.ID, "core": t.Core},
			fmt.Sprintf("%s's core %s has no %s setting", e.Name(), t.Core, key))
	case known(key):
		return errs.New(errs.CodeSettingUnsupported, errs.Params{"key": key, "emulator": t.ID},
			fmt.Sprintf("%s has no %s setting", e.Name(), key))
	}
	return errs.NotFoundOf("setting", key)
}

// known reports whether key is in the vocabulary or any emulator takes it.
func known(key string) bool {
	if _, ok := config.FindSpec(key); ok {
		return true
	}
	for _, e := range emulators.All() {
		if slices.Contains(keys(Supported(e)), key) {
			return true
		}
	}
	return false
}

// keys returns the distinct keys of settings, in order.
func keys(settings []config.Setting) []string {
	var out []string
	for _, s := range settings {
		if !slices.Contains(out, s.Key) {
			out = append(out, s.Key)
		}
	}
	return out
}

// SetDefaultController binds player 1 of emulator to Steam's virtual pad, the only one games Steam launches see, so
// they are playable without a settings screen; an emulator without a controller setting is left as is.
func SetDefaultController(home emulators.Home, emulator string) error {
	_, err := Set(home, config.EmulatorTarget(emulator), config.Controller, "steam")
	if code := errs.CodeOf(err); code == errs.CodeSettingUnsupported || code == errs.CodeSettingScope {
		return nil
	}
	return err
}

// SetInstallDefaults sets the values an emulator's first install brings (InstallDefaulter): the adapter leaves out
// those the user chose, so they stay.
func SetInstallDefaults(home emulators.Home, e emulators.Emulator) error {
	defaulter, ok := e.(emulators.InstallDefaulter)
	if !ok {
		return nil
	}
	defaults, err := defaulter.InstallDefaults(home)
	if err != nil {
		return err
	}
	t := config.EmulatorTarget(e.ID())
	for _, key := range slices.Sorted(maps.Keys(defaults)) {
		_, err := Set(home, t, key, defaults[key])
		if code := errs.CodeOf(err); err != nil && code != errs.CodeSettingUnsupported && code != errs.CodeSettingScope {
			return err
		}
	}
	return nil
}
