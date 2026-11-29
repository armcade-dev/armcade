package config

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/state"
)

const schemaVersion = 1

// Target is the layer a setting is read from or written to: global, or one emulator (ID).
type Target struct {
	Scope Scope
	ID    string
}

// GlobalTarget is the global layer.
var GlobalTarget = Target{Scope: Global}

// EmulatorTarget is the layer of emulator id.
func EmulatorTarget(id string) Target { return Target{Scope: Emulator, ID: id} }

// Value is a setting's effective value and the layer it comes from ("default" when nothing was set).
type Value struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Source Scope  `json:"source"`
}

// SourceDefault marks a value no layer set.
const SourceDefault Scope = "default"

type file struct {
	SchemaVersion int                          `json:"schema_version"`
	Global        map[string]string            `json:"global,omitempty"`
	Emulators     map[string]map[string]string `json:"emulators,omitempty"`
}

// Store reads and writes config.json.
type Store struct {
	Dirs paths.Dirs
}

func (s Store) path() string { return filepath.Join(s.Dirs.Config, "config.json") }

// Get returns the effective value of key at target: the target's own value, else the global one, else the
// default.
func (s Store) Get(t Target, key string) (Value, error) {
	spec, err := s.spec(t, key)
	if err != nil {
		return Value{}, err
	}
	f, err := s.read()
	if err != nil {
		return Value{}, err
	}
	return f.resolve(t, spec), nil
}

// All returns the effective value of every setting that applies at target.
func (s Store) All(t Target) ([]Value, error) {
	f, err := s.read()
	if err != nil {
		return nil, err
	}
	var out []Value
	for _, spec := range Specs() {
		if slices.Contains(spec.Scopes, t.Scope) {
			out = append(out, f.resolve(t, spec))
		}
	}
	return out, nil
}

// Values returns the effective value of every setting for emulator id, global-only ones included: what is
// written into that emulator's config. An empty value is not set.
func (s Store) Values(id string) (map[string]string, error) {
	f, err := s.read()
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for _, spec := range Specs() {
		values[spec.Key] = f.resolve(EmulatorTarget(id), spec).Value
	}
	return values, nil
}

// Set validates raw and stores it at target.
func (s Store) Set(t Target, key, raw string) (Value, error) {
	spec, err := s.spec(t, key)
	if err != nil {
		return Value{}, err
	}
	v, ok := spec.normalise(raw)
	if !ok {
		return Value{}, errs.New(errs.SettingInvalid,
			errs.Params{"key": key, "value": raw, "allowed": spec.allowed()},
			fmt.Sprintf("invalid value %q for %s (allowed: %v)", raw, key, spec.allowed()))
	}
	return Value{Key: key, Value: v, Source: t.Scope}, s.update(func(f *file) { f.layer(t)[key] = v })
}

// Unset removes key from target, so the next layer applies again.
func (s Store) Unset(t Target, key string) error {
	if _, err := s.spec(t, key); err != nil {
		return err
	}
	return s.update(func(f *file) { delete(f.layer(t), key) })
}

// spec returns key's spec, checking it can be set at target.
func (s Store) spec(t Target, key string) (Spec, error) {
	spec, ok := FindSpec(key)
	if !ok {
		return Spec{}, errs.NotFoundOf("setting", key)
	}
	if !slices.Contains(spec.Scopes, t.Scope) {
		return Spec{}, errs.New(errs.SettingScope, errs.Params{"key": key, "scope": t.Scope},
			fmt.Sprintf("%s cannot be set per %s", key, t.Scope))
	}
	return spec, nil
}

func (s Store) update(change func(*file)) error {
	unlock, err := state.Lock(s.Dirs.Config)
	if err != nil {
		return err
	}
	defer unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	change(&f)
	f.prune()
	return state.Write(s.path(), f, 0o600)
}

func (s Store) read() (file, error) {
	f := file{SchemaVersion: schemaVersion}
	if _, err := state.Read(s.path(), &f); err != nil {
		return file{}, err
	}
	if f.SchemaVersion > schemaVersion {
		return file{}, errs.New(errs.StateNewer, errs.Params{"file": s.path()},
			"config written by a newer armcade: "+s.path())
	}
	return f, nil
}

func (f file) resolve(t Target, spec Spec) Value {
	if t.Scope == Emulator {
		if v, ok := f.Emulators[t.ID][spec.Key]; ok {
			return Value{Key: spec.Key, Value: v, Source: Emulator}
		}
	}
	if v, ok := f.Global[spec.Key]; ok {
		return Value{Key: spec.Key, Value: v, Source: Global}
	}
	return Value{Key: spec.Key, Value: spec.Default, Source: SourceDefault}
}

// layer returns the writable map of target, creating it.
func (f *file) layer(t Target) map[string]string {
	if t.Scope == Global {
		if f.Global == nil {
			f.Global = map[string]string{}
		}
		return f.Global
	}
	if f.Emulators == nil {
		f.Emulators = map[string]map[string]string{}
	}
	if f.Emulators[t.ID] == nil {
		f.Emulators[t.ID] = map[string]string{}
	}
	return f.Emulators[t.ID]
}

// prune drops empty layers, so unsetting everything leaves a clean file.
func (f *file) prune() {
	for id, layer := range f.Emulators {
		if len(layer) == 0 {
			delete(f.Emulators, id)
		}
	}
}
