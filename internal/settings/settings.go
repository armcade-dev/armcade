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
	"github.com/armcade-dev/armcade/internal/systems"
)

// Offered returns the settings that can be set at t, one entry per group of the emulator's systems with values of
// their own; only those of t's system when it names one. With a core, a frontend's, its own; without, the
// frontend's. A setting every core has (AnyCore) names t's core as its own.
func Offered(t config.Target) ([]config.Setting, error) {
	e, ok := emulators.Find(t.ID)
	if !ok {
		return nil, errs.NotFoundOf("emulator", t.ID)
	}
	offered := slices.DeleteFunc(Supported(e), func(s config.Setting) bool {
		ofCore := s.AnyCore || slices.Contains(s.Cores, t.Core)
		return !slices.Contains(s.Scopes, t.Scope) || (t.System != "" && !covers(s, t.System)) ||
			(t.Core == "" && (s.AnyCore || len(s.Cores) > 0)) || (t.Core != "" && !ofCore)
	})
	for i, s := range offered {
		if s.AnyCore {
			offered[i].Cores = []string{t.Core}
		}
	}
	return offered, nil
}

// covers tells whether s is the entry of system: one for all of the emulator's systems, or for system's group.
func covers(s config.Setting, system systems.ID) bool {
	return len(s.Systems) == 0 || slices.Contains(s.Systems, system)
}

// Supported returns every setting e takes, whatever the layer it is set at.
func Supported(e emulators.Emulator) []config.Setting {
	if c, ok := e.(emulators.Configurable); ok {
		return c.Settings()
	}
	return nil
}

// Set validates raw for key at t and writes it into the emulator's config, under home: for t's system, or for each
// of the emulator's systems that takes the value (a language one console lacks is written to the others).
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
	for _, system := range systemsOf(t) {
		s, ok := entry(t, key, system)
		if !ok || (s.Kind == config.KindEnum && !slices.Contains(s.Options, v)) {
			continue
		}
		if err := configurable(t).ApplySettings(home, place(t, system), map[string]string{key: v}); err != nil {
			return config.Value{}, err
		}
	}
	got, err := Get(home, t, key)
	if errs.CodeOf(err) == errs.CodeSettingDiffers { // written where it is taken; another system keeps its own
		got, err = config.Value{Key: key, Value: v}, nil
		if t.Scope == config.ScopeGame {
			got.From = config.SourceGame
		}
	}
	return got, err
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
// besides off, those recommended at t (its game's system, or its core's) first. A key of another kind, whose
// options are its spec's, is setting_unsupported.
func Options(home emulators.Home, t config.Target, key string) ([]emulators.Preset, error) {
	e := emulatorOf(t)
	lister, ok := e.(emulators.PresetLister)
	ofPreset := slices.ContainsFunc(Supported(e), func(s config.Setting) bool {
		return s.Key == key && s.Kind == config.KindPreset
	})
	switch {
	case ok && ofPreset:
		return lister.Presets(home, place(t, t.System), key)
	case known(key):
		return nil, errs.New(errs.CodeSettingUnsupported, errs.Params{"key": key, "emulator": e.ID()},
			fmt.Sprintf("%s has no presets to list for %s: config specs gives a setting's options", e.Name(), key))
	}
	return nil, errs.NotFoundOf("setting", key)
}

// Unset resets key at t to the emulator's default, or for a game to the emulator's value, on t's system or all.
func Unset(home emulators.Home, t config.Target, key string) error {
	if _, err := spec(t, key); err != nil {
		return err
	}
	for _, system := range systemsOf(t) {
		if _, ok := entry(t, key, system); ok {
			if err := configurable(t).ApplySettings(home, place(t, system), map[string]string{key: ""}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Get returns key's value at t, read from the emulator's config: for a game, its own, else the emulator's. Without
// a system, systems that hold it differently are setting_differs: there is no one value to give.
func Get(home emulators.Home, t config.Target, key string) (config.Value, error) {
	if _, err := spec(t, key); err != nil {
		return config.Value{}, err
	}
	var got []config.Value
	bySystem := map[systems.ID]string{}
	for _, system := range systemsOf(t) {
		if _, ok := entry(t, key, system); !ok {
			continue
		}
		values, err := read(home, t, system)
		if err != nil {
			return config.Value{}, err
		}
		got = append(got, values[key])
		bySystem[system] = values[key].Value + values[key].Stored
	}
	for _, v := range got[1:] {
		if v.Value != got[0].Value || v.Stored != got[0].Stored {
			return config.Value{}, errs.New(errs.CodeSettingDiffers, errs.Params{"key": key, "values": bySystem},
				fmt.Sprintf("%s differs between systems (%v): ask for one with --system", key, bySystem))
		}
	}
	return got[0], nil
}

// All returns every setting t offers, with its value: one per entry, so a setting each system holds on its own
// comes once per system, saying which.
func All(home emulators.Home, t config.Target) ([]config.Value, error) {
	offered, err := Offered(t)
	if err != nil || len(offered) == 0 {
		return []config.Value{}, err
	}
	bySystem := map[systems.ID]map[string]config.Value{}
	out := make([]config.Value, 0, len(offered))
	for _, s := range offered {
		system := t.System
		if system == "" {
			system = systemsOf(t)[0]
			if len(s.Systems) > 0 {
				system = s.Systems[0]
			}
		}
		if bySystem[system] == nil {
			if bySystem[system], err = read(home, t, system); err != nil {
				return nil, err
			}
		}
		v := bySystem[system][s.Key]
		if len(s.Systems) > 0 && t.System == "" {
			v.Systems = s.Systems
		}
		out = append(out, v)
	}
	return out, nil
}

// Own reports whether the game of t, a game target, sets any setting itself on t's system (all the emulator's
// without one). It reads the game's config alone, not the emulator's.
func Own(home emulators.Home, t config.Target) (bool, error) {
	if offered, err := Offered(t); err != nil || len(offered) == 0 {
		return false, err
	}
	for _, system := range systemsOf(t) {
		values, err := configurable(t).ReadSettings(home, place(t, system))
		if err != nil || len(values) > 0 {
			return len(values) > 0, err
		}
	}
	return false, nil
}

// read returns the values at t on system, by key. A game's is its own when it sets one, else the emulator's: what
// the game runs with.
func read(home emulators.Home, t config.Target, system systems.ID) (map[string]config.Value, error) {
	c := configurable(t)
	emulator, err := c.ReadSettings(home, emulators.Place{System: system, Core: t.Core})
	if err != nil {
		return nil, err
	}
	var game map[string]string
	if t.Scope == config.ScopeGame {
		if game, err = c.ReadSettings(home, place(t, system)); err != nil {
			return nil, err
		}
	}
	supported := keys(Supported(emulatorOf(t)))
	out := make(map[string]config.Value, len(supported))
	for _, key := range supported {
		v := config.Value{Key: key, Value: emulator[key], Stored: emulator[config.StoredKey(key)]}
		if t.Scope == config.ScopeGame {
			v.From = config.SourceEmulator
			own, ok := game[key]
			stored, set := game[config.StoredKey(key)]
			if ok || set {
				v.Value, v.Stored, v.From = own, stored, config.SourceGame
			}
		}
		out[key] = v
	}
	return out, nil
}

// systemsOf returns the systems t is about: its own, or all of the emulator's. An emulator that runs none itself
// (RetroArch, whose cores do) holds its settings once, under no system.
func systemsOf(t config.Target) []systems.ID {
	if all := emulatorOf(t).Systems(); t.System == "" && len(all) > 0 {
		return all
	}
	return []systems.ID{t.System}
}

// entry returns the setting key offered at t for system.
func entry(t config.Target, key string, system systems.ID) (config.Setting, bool) {
	offered, _ := Offered(t)
	i := slices.IndexFunc(offered, func(s config.Setting) bool { return s.Key == key && covers(s, system) })
	if i < 0 {
		return config.Setting{}, false
	}
	return offered[i], true
}

func place(t config.Target, system systems.ID) emulators.Place {
	return emulators.Place{Game: t.Game, Path: t.Path, System: system, Core: t.Core}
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
	case t.Core != "" && t.Scope == config.ScopeEmulator && known(key):
		return errs.New(errs.CodeSettingUnsupported, errs.Params{"key": key, "emulator": t.ID, "core": t.Core},
			fmt.Sprintf("%s's core %s has no %s setting", e.Name(), t.Core, key))
	case slices.Contains(keys(Supported(e)), key):
		return errs.New(errs.CodeSettingScope, errs.Params{"key": key, "scope": t.Scope},
			fmt.Sprintf("%s cannot be set at the %s layer", key, t.Scope))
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
