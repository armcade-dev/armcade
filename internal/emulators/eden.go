package emulators

import "github.com/armcade-dev/armcade/internal/systems"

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
