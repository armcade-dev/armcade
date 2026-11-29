// Package apply writes into emulators what armcade knows they need: for now, links to their system files. It is
// idempotent and runs whenever its inputs change (docs/architecture.md#writes-happen-when-things-change), never
// at run.
package apply

import (
	"github.com/armcade-dev/armcade/internal/check"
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
