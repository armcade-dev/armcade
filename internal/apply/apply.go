// Package apply writes into emulators what armcade knows they need: links to their system files and the folder
// of game updates they load. It is
// idempotent and runs whenever its inputs change (docs/architecture.md#writes-happen-when-things-change), never
// at run.
package apply

import (
	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/paths"
)

// SystemFiles links the system files c finds for each emulator where that emulator reads them. Archives are
// extracted first, once each, under dirs.SystemFiles().
func SystemFiles(c *check.Checker, dirs paths.Dirs, among ...emulators.Emulator) error {
	for _, e := range among {
		linker, ok := e.(emulators.SystemFilesLinker)
		if !ok {
			continue
		}
		files, err := c.SystemFiles(e)
		if err != nil {
			return err
		}
		if files, err = unpack(files, dirs.SystemFiles()); err != nil {
			return err
		}
		if err := linker.LinkSystemFiles(dirs.UserData, files); err != nil {
			return err
		}
	}
	return nil
}

// Updates points each emulator that loads game updates and DLC at its updates.dir.
func Updates(cfg config.Store, dirs paths.Dirs, among ...emulators.Emulator) error {
	for _, e := range among {
		loader, ok := e.(emulators.UpdatesLoader)
		if !ok {
			continue
		}
		dir, err := cfg.Get(config.EmulatorTarget(e.ID()), config.UpdatesDir)
		if err != nil {
			return err
		}
		if err := loader.SetUpdatesDir(dirs.UserConfig, dir.Value); err != nil {
			return err
		}
	}
	return nil
}
