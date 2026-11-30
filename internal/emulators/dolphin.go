package emulators

import "github.com/armcade-dev/armcade/internal/systems"

// Dolphin is the GameCube and Wii emulator (https://dolphin-emu.org). On Linux it keeps its config in
// ~/.config/dolphin-emu and its data (per-game settings, the Wii NAND) in ~/.local/share/dolphin-emu, unless a
// ~/.dolphin-emu folder exists.
type Dolphin struct{}

func (Dolphin) ID() string { return "dolphin" }

func (Dolphin) Name() string { return "Dolphin" }

func (Dolphin) Systems() []systems.ID { return []systems.ID{systems.GameCubeID, systems.WiiID} }

// Command starts the game without Dolphin's window (-b), with overrides for this run only (-C, not saved in its
// config): fullscreen, and its analytics prompt already answered, so it never pops up over the game (analytics stay
// off, Dolphin's default).
func (Dolphin) Command(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "-b", "-C", "Dolphin.Display.Fullscreen=True",
		"-C", "Dolphin.Analytics.PermissionAsked=True", "-e", r.Game}}
}
