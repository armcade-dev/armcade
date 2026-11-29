// Package apply writes into emulators what armcade knows they need: for now, links to their system files. It is
// idempotent and runs whenever its inputs change (docs/architecture.md#writes-happen-when-things-change), never
// at run.
package apply

import (
	"github.com/armcade-dev/armcade/internal/check"
	"github.com/armcade-dev/armcade/internal/emulators"
)

// SystemFiles links the system files c finds for each emulator where that emulator reads them.
func SystemFiles(c *check.Checker, userData string, among ...emulators.Emulator) error {
	for _, e := range among {
		linker, ok := e.(emulators.SystemFilesLinker)
		if !ok {
			continue
		}
		files, err := c.SystemFiles(e)
		if err != nil {
			return err
		}
		if err := linker.LinkSystemFiles(userData, files); err != nil {
			return err
		}
	}
	return nil
}
