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

// Supported returns every setting e takes, whatever the layer it is set at: system_files.dir when it needs system
// files, and what it declares.
func Supported(e emulators.Emulator) []config.Setting {
	var out []config.Setting
	if _, ok := e.(emulators.SystemFilesUser); ok {
		spec, _ := config.FindSpec(config.SystemFilesDir)
		out = append(out, config.Setting{Spec: spec})
	}
	if c, ok := e.(emulators.Configurable); ok {
		out = append(out, c.Settings()...)
	}
	return out
}

// Set validates raw for key at t and stores it.
func Set(store config.Store, t config.Target, key, raw string) (config.Value, error) {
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
	return config.Value{Key: key, Value: v, Source: t.Scope}, store.Set(t, key, v)
}

func wanted(spec config.Spec) string {
	if spec.Kind == config.KindEnum {
		return fmt.Sprintf("one of %v", spec.Options)
	}
	return "a " + string(spec.Kind)
}

// Unset removes key from t, so the next layer applies again.
func Unset(store config.Store, t config.Target, key string) error {
	if _, err := spec(t, key); err != nil {
		return err
	}
	return store.Unset(t, key)
}

// Get returns key's value at t.
func Get(store config.Store, t config.Target, key string) (config.Value, error) {
	if _, err := spec(t, key); err != nil {
		return config.Value{}, err
	}
	return store.Get(t, key)
}

// All returns every setting t offers, with its value.
func All(store config.Store, t config.Target) ([]config.Value, error) {
	offered, err := Offered(t)
	if err != nil {
		return nil, err
	}
	var out []config.Value
	for _, key := range keys(offered) {
		v, err := store.Get(t, key)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Values returns the value of every setting e takes that has one: what emulators.Configurable.ApplySettings
// writes.
func Values(store config.Store, e emulators.Emulator) (map[string]string, error) {
	values := map[string]string{}
	for _, key := range keys(Supported(e)) {
		v, err := store.Get(config.EmulatorTarget(e.ID()), key)
		if err != nil {
			return nil, err
		}
		if v.Value != "" {
			values[key] = v.Value
		}
	}
	return values, nil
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
