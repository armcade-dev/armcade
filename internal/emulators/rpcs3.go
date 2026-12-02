package emulators

import (
	"path/filepath"

	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/systems"
)

// RPCS3 is the PS3 emulator (https://rpcs3.net). Its config is ~/.config/rpcs3: config.yml, a game's own
// custom_configs/config_<TITLE_ID>.yml, and its UI's GuiConfigs/CurrentSettings.ini.
type RPCS3 struct{}

func (RPCS3) ID() string { return "rpcs3" }

func (RPCS3) Name() string { return "RPCS3" }

func (RPCS3) Systems() []systems.ID { return []systems.ID{systems.PS3ID} }

// Command boots the game, a disc folder or an ISO, fullscreen and without RPCS3's game list: closing the game quits
// RPCS3, back to Steam.
func (RPCS3) Command(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "--no-gui", "--fullscreen", r.Game}}
}

// rpcs3Unattended are the keys of CurrentSettings.ini that keep RPCS3's dialogs, which a pad cannot answer, from
// popping up over a game: its welcome, its firmware install notice, its boot and exit confirmations and its update
// check.
var rpcs3Unattended = [][3]string{
	{"main_window", "infoBoxEnabledWelcome", "false"},
	{"main_window", "infoBoxEnabledInstallPUP", "false"},
	{"main_window", "confirmationBoxExitGame", "false"},
	{"main_window", "confirmationBoxBootGame", "false"},
	{"Meta", "checkUpdateStart", "false"},
}

// Prepare turns RPCS3's dialogs off, keeping the rest of CurrentSettings.ini.
func (RPCS3) Prepare(home Home) error {
	return editINI(filepath.Join(home.Config, "rpcs3", "GuiConfigs", "CurrentSettings.ini"), func(f *ini.File) {
		for _, k := range rpcs3Unattended {
			f.Set(k[0], k[1], k[2])
		}
	})
}
