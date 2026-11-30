// Package settings joins armcade's vocabulary (package config) with what each emulator declares: the settings an
// emulator offers and the values it accepts.
package settings

import (
	"fmt"
	"slices"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
)

// Offered returns the settings that can be set at t, one entry per group of the emulator's systems with values of
// their own.
func Offered(t config.Target) ([]config.Setting, error) {
	e, ok := emulators.Find(t.ID)
	if !ok {
		return nil, errs.NotFoundOf("emulator", t.ID)
	}
	return slices.DeleteFunc(Supported(e), func(s config.Setting) bool {
		return !slices.Contains(s.Scopes, t.Scope)
	}), nil
}

// Supported returns every setting e takes, whatever the layer it is set at.
func Supported(e emulators.Emulator) []config.Setting {
	if c, ok := e.(emulators.Configurable); ok {
		return c.Settings()
	}
	return nil
}

// Set validates raw for key at t and writes it into the emulator's config, under userConfig (~/.config).
func Set(userConfig string, t config.Target, key, raw string) (config.Value, error) {
	spec, err := spec(t, key)
	if err != nil {
		return config.Value{}, err
	}
	v, ok := spec.Normalise(raw)
	if !ok {
		return config.Value{}, errs.New(errs.SettingInvalid,
			errs.Params{"key": key, "value": raw, "kind": spec.Kind, "options": spec.Options},
			fmt.Sprintf("invalid value %q for %s (want %s)", raw, key, wanted(spec)))
	}
	err = configurable(t).ApplySettings(userConfig, t.Game, map[string]string{key: v})
	if err != nil {
		return config.Value{}, err
	}
	return Get(userConfig, t, key)
}

func wanted(spec config.Spec) string {
	if spec.Kind == config.KindEnum {
		return fmt.Sprintf("one of %v", spec.Options)
	}
	return "a " + string(spec.Kind)
}

// Unset resets key at t to the emulator's default, or for a game to the emulator's value.
func Unset(userConfig string, t config.Target, key string) error {
	if _, err := spec(t, key); err != nil {
		return err
	}
	return configurable(t).ApplySettings(userConfig, t.Game, map[string]string{key: ""})
}

// Get returns key's value at t, read from the emulator's config: for a game, its own, else the emulator's.
func Get(userConfig string, t config.Target, key string) (config.Value, error) {
	if _, err := spec(t, key); err != nil {
		return config.Value{}, err
	}
	values, err := read(userConfig, t)
	if err != nil {
		return config.Value{}, err
	}
	return values[key], nil
}

// All returns every setting t offers, with its value.
func All(userConfig string, t config.Target) ([]config.Value, error) {
	offered, err := Offered(t)
	if err != nil || len(offered) == 0 {
		return []config.Value{}, err
	}
	values, err := read(userConfig, t)
	if err != nil {
		return nil, err
	}
	out := []config.Value{}
	for _, key := range keys(offered) {
		out = append(out, values[key])
	}
	return out, nil
}

// read returns the values at t by key. A game's is its own when it sets one, else the emulator's: what the game
// runs with.
func read(userConfig string, t config.Target) (map[string]config.Value, error) {
	c := configurable(t)
	emulator, err := c.ReadSettings(userConfig, "")
	if err != nil {
		return nil, err
	}
	var game map[string]string
	if t.Scope == config.Game {
		if game, err = c.ReadSettings(userConfig, t.Game); err != nil {
			return nil, err
		}
	}
	out := map[string]config.Value{}
	for _, key := range keys(Supported(emulatorOf(t))) {
		v := config.Value{Key: key, Value: emulator[key]}
		if t.Scope == config.Game {
			v.From = config.FromEmulator
			if own, ok := game[key]; ok {
				v.Value, v.From = own, config.FromGame
			}
		}
		out[key] = v
	}
	return out, nil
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

// spec returns the spec key is validated with at t, with the emulator's options on all its systems. Errors say
// why a key cannot be set there: another layer (setting_scope), an emulator without it (setting_unsupported), or
// a key no one has (not_found).
func spec(t config.Target, key string) (config.Spec, error) {
	offered, err := Offered(t)
	if err != nil {
		return config.Spec{}, err
	}
	var spec config.Spec
	for _, s := range offered {
		switch {
		case s.Key != key:
		case spec.Key == "":
			spec = s.Spec
			spec.Options = slices.Clone(s.Options)
		default:
			for _, o := range s.Options {
				if !slices.Contains(spec.Options, o) {
					spec.Options = append(spec.Options, o)
				}
			}
		}
	}
	if spec.Key != "" {
		return spec, nil
	}
	return config.Spec{}, unavailable(t, key)
}

func unavailable(t config.Target, key string) error {
	e, _ := emulators.Find(t.ID)
	switch {
	case slices.Contains(keys(Supported(e)), key):
		return errs.New(errs.SettingScope, errs.Params{"key": key, "scope": t.Scope},
			fmt.Sprintf("%s cannot be set at the %s layer", key, t.Scope))
	case known(key):
		return errs.New(errs.SettingUnsupported, errs.Params{"key": key, "emulator": t.ID},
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
