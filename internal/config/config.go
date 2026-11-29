package config

import (
	"path/filepath"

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

// Value is a setting's effective value and the layer it comes from ("default", with no value, when nothing was
// set).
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

// Get returns the effective value of key at target: the target's own value, else the global one, else "" from
// the default layer. Keys are not checked: package settings validates them.
func (s Store) Get(t Target, key string) (Value, error) {
	f, err := s.read()
	if err != nil {
		return Value{}, err
	}
	return f.resolve(t, key), nil
}

// Set stores value, already validated and normalised, at target.
func (s Store) Set(t Target, key, value string) error {
	return s.update(func(f *file) { f.layer(t)[key] = value })
}

// Unset removes key from target, so the next layer applies again.
func (s Store) Unset(t Target, key string) error {
	return s.update(func(f *file) { delete(f.layer(t), key) })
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

func (f file) resolve(t Target, key string) Value {
	if t.Scope == Emulator {
		if v, ok := f.Emulators[t.ID][key]; ok {
			return Value{Key: key, Value: v, Source: Emulator}
		}
	}
	if v, ok := f.Global[key]; ok {
		return Value{Key: key, Value: v, Source: Global}
	}
	return Value{Key: key, Source: SourceDefault}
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
