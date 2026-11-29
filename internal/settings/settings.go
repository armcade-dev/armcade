// Package settings joins armcade's vocabulary (package config) with what each emulator declares: the settings a
// target offers, the values it accepts, and what each emulator receives from the layered values.
package settings

import (
	"fmt"
	"slices"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Value is a setting's effective value at a target and, for a value with options, what each emulator takes from
// it.
type Value struct {
	config.Value
	Applied []Applied `json:"applied,omitempty"`
}

// Applied is what one emulator takes from a value on some of its systems (all when Systems is empty).
type Applied struct {
	Emulator string       `json:"emulator"`
	Systems  []systems.ID `json:"systems,omitempty"`
	Value    string       `json:"value"` // its option closest to the value; "" when none is: it keeps its own
	Exact    bool         `json:"exact"`
}

// Offered returns the settings that can be set at t: the vocabulary's global ones, or those emulator t.ID takes
// at its own layer, one entry per group of systems with its own values.
func Offered(t config.Target) ([]config.Setting, error) {
	if t.Scope == config.Global {
		var out []config.Setting
		for _, spec := range config.Specs() {
			if slices.Contains(spec.Scopes, config.Global) {
				out = append(out, config.Setting{Spec: spec})
			}
		}
		return out, nil
	}
	e, ok := emulators.Find(t.ID)
	if !ok {
		return nil, errs.NotFoundOf("emulator", t.ID)
	}
	return slices.DeleteFunc(Supported(e), func(s config.Setting) bool {
		return !slices.Contains(s.Scopes, config.Emulator)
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

// Get returns key's effective value at t and what each emulator t reaches takes from it.
func Get(store config.Store, t config.Target, key string) (Value, error) {
	if _, err := spec(t, key); err != nil {
		return Value{}, err
	}
	v, err := store.Get(t, key)
	if err != nil {
		return Value{}, err
	}
	applied, err := appliedTo(store, t, key)
	return Value{Value: v, Applied: applied}, err
}

// All returns every setting t offers, with its value.
func All(store config.Store, t config.Target) ([]Value, error) {
	offered, err := Offered(t)
	if err != nil {
		return nil, err
	}
	var out []Value
	for _, key := range keys(offered) {
		v, err := Get(store, t, key)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Values returns the effective value of every setting e takes that has one, as set in armcade: what
// emulators.Configurable.ApplySettings writes.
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

// appliedTo reports what each emulator t reaches (every one for the global layer) takes from key's value at its
// own layer, for settings with options.
func appliedTo(store config.Store, t config.Target, key string) ([]Applied, error) {
	among := emulators.All()
	if t.Scope == config.Emulator {
		e, _ := emulators.Find(t.ID)
		among = []emulators.Emulator{e}
	}
	var out []Applied
	for _, e := range among {
		v, err := store.Get(config.EmulatorTarget(e.ID()), key)
		if err != nil {
			return nil, err
		}
		for _, s := range Supported(e) {
			if s.Key != key || s.Kind != config.KindEnum || v.Value == "" {
				continue
			}
			option, ok := config.Closest(key, v.Value, s.Options)
			out = append(out, Applied{Emulator: e.ID(), Systems: s.Systems, Value: option, Exact: ok && option == v.Value})
		}
	}
	return out, nil
}

// spec returns the spec key is validated with at t: for an emulator, its options on all its systems. Errors say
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
	scope := errs.New(errs.SettingScope, errs.Params{"key": key, "scope": t.Scope},
		fmt.Sprintf("%s cannot be set at the %s layer", key, t.Scope))
	if t.Scope == config.Emulator {
		e, _ := emulators.Find(t.ID)
		if slices.Contains(keys(Supported(e)), key) {
			return scope
		}
		if known(key) {
			return errs.New(errs.SettingUnsupported, errs.Params{"key": key, "emulator": t.ID},
				fmt.Sprintf("%s has no %s setting", e.Name(), key))
		}
	} else if known(key) {
		return scope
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
