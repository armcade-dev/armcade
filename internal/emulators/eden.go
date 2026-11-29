package emulators

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/armcade-dev/armcade/internal/systems"
)

// Eden is the Nintendo Switch emulator (https://git.eden-emu.dev/eden-emu/eden).
type Eden struct{}

func (Eden) ID() string { return "eden" }

func (Eden) Name() string { return "Eden" }

func (Eden) Systems() []systems.ID { return []systems.ID{systems.SwitchID} }

// Command starts the game fullscreen (-f) without the game list (-g).
func (Eden) Command(r LaunchRequest) Command {
	return Command{
		Args: []string{r.Executable, "-f", "-g", r.Game},
		Env: []string{
			// Its bundled Mesa otherwise picks llvmpipe (software rendering) over the GPU driver.
			"VK_LOADER_DRIVERS_DISABLE=*lvp*",
			// Its AppImage otherwise updates itself in place, replacing the version armcade installed.
			"DISABLE_AUTO_UPDATES=1",
		},
	}
}

// Requirements: the console's keys and firmware; title keys only for some dumps.
func (Eden) Requirements() []Requirement {
	return []Requirement{
		{Kind: systems.SwitchProdKeys},
		{Kind: systems.SwitchFirmware},
		{Kind: systems.SwitchTitleKeys, Optional: true},
	}
}

// LinkSystemFiles links the keys into ~/.local/share/eden/keys and the firmware NCAs into Eden's NAND, where it
// looks for an installed firmware.
func (Eden) LinkSystemFiles(userData string, files []systems.SystemFile) error {
	root := filepath.Join(userData, "eden")
	keys := filepath.Join(root, "keys")
	if err := linkFile(filepath.Join(keys, "prod.keys"), firstOf(files, systems.SwitchProdKeys)); err != nil {
		return err
	}
	if err := linkFile(filepath.Join(keys, "title.keys"), firstOf(files, systems.SwitchTitleKeys)); err != nil {
		return err
	}
	ncas, err := ncaFiles(firstOf(files, systems.SwitchFirmware))
	if err != nil {
		return err
	}
	return linkDir(filepath.Join(root, "nand", "system", "Contents", "registered"), ncas)
}

// ncaFiles returns the NCA files of a firmware folder ("" holds none).
func ncaFiles(dir string) ([]string, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var ncas []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(e.Name()), ".nca") {
			ncas = append(ncas, filepath.Join(dir, e.Name()))
		}
	}
	return ncas, nil
}
