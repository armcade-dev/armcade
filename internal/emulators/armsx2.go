package emulators

import (
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/systems"
)

// ARMSX2 is the PlayStation 2 emulator for ARM (https://github.com/ARMSX2/ARMSX2), a PCSX2 fork, which keeps its
// files under $XDG_CONFIG_HOME/ARMSX2: PCSX2's program (pcsx2Program), with its own resolutions.
type ARMSX2 struct{}

var armsx2 = pcsx2Program{id: "armsx2", name: "ARMSX2", dir: "ARMSX2", scales: armsx2Scales}

// armsx2Scales are the internal resolutions ARMSX2 offers (GraphicsSettingsWidget::populateUpscaleMultipliers):
// quarter steps up to 3x, then half, then whole up to 8x; above that only with its extended multipliers.
var armsx2Scales = []string{
	"0.25", "0.5", "0.75", "1", "1.25", "1.5", "1.75", "2", "2.25", "2.5", "2.75", "3", "3.5", "4", "5", "6", "7", "8",
}

func (ARMSX2) ID() string                          { return armsx2.ID() }
func (ARMSX2) Name() string                        { return armsx2.Name() }
func (ARMSX2) Systems() []systems.ID               { return armsx2.Systems() }
func (ARMSX2) Command(r LaunchRequest) Command     { return armsx2.Command(r) }
func (ARMSX2) OpenCommand(r LaunchRequest) Command { return armsx2.OpenCommand(r) }
func (ARMSX2) BIOSCommand(r LaunchRequest) Command { return armsx2.BIOSCommand(r) }
func (ARMSX2) Prepare(home Home) error             { return armsx2.Prepare(home) }
func (ARMSX2) SystemFiles() []SystemFile           { return armsx2.SystemFiles() }
func (ARMSX2) InstalledSystemFiles(home Home) (map[string]string, error) {
	return armsx2.InstalledSystemFiles(home)
}
func (ARMSX2) InstallSystemFile(home Home, key, path string) error {
	return armsx2.InstallSystemFile(home, key, path)
}
func (ARMSX2) Settings() []config.Setting { return armsx2.Settings() }
func (ARMSX2) ReadSettings(home Home, at Place) (map[string]string, error) {
	return armsx2.ReadSettings(home, at)
}
func (ARMSX2) ApplySettings(home Home, at Place, values map[string]string) error {
	return armsx2.ApplySettings(home, at, values)
}
func (ARMSX2) SetAchievements(home Home, a Achievements) error {
	return armsx2.SetAchievements(home, a)
}
func (ARMSX2) ReadAchievements(home Home) (AchievementsState, error) {
	return armsx2.ReadAchievements(home)
}
func (ARMSX2) AddGameDirs(home Home, dirs []string) error { return armsx2.AddGameDirs(home, dirs) }
