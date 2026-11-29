// Package apply writes armcade's settings into emulators' own configs. It is
// idempotent and runs whenever its inputs change (docs/architecture.md#writes-happen-when-things-change), never
// at run.
package apply

import (
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/settings"
)

// Settings writes the settings armcade holds a value for into each configurable emulator's own config, and resets
// the keys in reset (just unset) to the emulator's default when no other layer gives them a value. Keys armcade has
// no value for are left as the user set them in the emulator.
func Settings(cfg config.Store, dirs paths.Dirs, reset []string, among ...emulators.Emulator) error {
	for _, e := range among {
		c, ok := e.(emulators.Configurable)
		if !ok {
			continue
		}
		values, err := settings.Values(cfg, e)
		if err != nil {
			return err
		}
		for _, key := range reset {
			if _, ok := values[key]; !ok {
				values[key] = ""
			}
		}
		if err := c.ApplySettings(dirs.UserConfig, values); err != nil {
			return err
		}
	}
	return nil
}
