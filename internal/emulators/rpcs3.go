package emulators

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/armcade-dev/armcade/internal/errs"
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

// OpenCommand opens RPCS3's window.
func (RPCS3) OpenCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable}, Env: qtScale(r)}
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
	f, err := ini.Load(filepath.Join(home.Config, "rpcs3", "GuiConfigs", "CurrentSettings.ini"))
	if err != nil {
		return err
	}
	for _, k := range rpcs3Unattended {
		f.Set(k[0], k[1], k[2])
	}
	return f.Save()
}

// SystemFiles: the PS3 firmware, which RPCS3 needs to boot any game.
func (RPCS3) SystemFiles() []SystemFile {
	return []SystemFile{{Key: "firmware", Required: true,
		Help: "the PS3 system software update, PS3UPDAT.PUP, as Sony publishes it"}}
}

// rpcs3Flash is where RPCS3 keeps the installed firmware; version.txt in it names its version.
func rpcs3Flash(home Home) string { return filepath.Join(home.Config, "rpcs3", "dev_flash") }

func rpcs3FirmwareVersion(home Home) string {
	return filepath.Join(rpcs3Flash(home), "vsh", "etc", "version.txt")
}

// InstalledSystemFiles gives the firmware's folder once RPCS3 has installed one.
func (RPCS3) InstalledSystemFiles(home Home) (map[string]string, error) {
	if _, err := os.Stat(rpcs3FirmwareVersion(home)); err != nil {
		return map[string]string{}, nil //nolint:nilerr // no firmware yet
	}
	return map[string]string{"firmware": rpcs3Flash(home)}, nil
}

// InstallSystemFile is never called: RPCS3 installs its firmware itself (InstallSystemFileWith).
func (RPCS3) InstallSystemFile(Home, string, string) error {
	return errors.New("rpcs3: the firmware is installed by running RPCS3")
}

// rpcs3InstallTimeout bounds a firmware install: it takes seconds, and a hung RPCS3 must not hold the caller.
const rpcs3InstallTimeout = 5 * time.Minute

// InstallSystemFileWith installs the firmware with exe: RPCS3 with --headless --installfw extracts it without any
// window (Qt's offscreen platform: no display is needed, so it works from the plugin's backend), in seconds; its
// PPU modules compile on the first game's boot. RPCS3 exits 143 whether it installed or not, so success is a new
// version.txt.
func (r RPCS3) InstallSystemFileWith(ctx context.Context, home Home, exe, key, path string) error {
	invalid := errs.New(errs.CodeInvalidFile, errs.Params{"key": key, "path": path},
		path+" is not a PS3 firmware update RPCS3 installs")
	if magic, err := readMagic(path, 5); err != nil || string(magic) != "SCEUF" {
		return invalid
	}
	before, hadBefore := changed(rpcs3FirmwareVersion(home))
	ctx, cancel := context.WithTimeout(ctx, rpcs3InstallTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--headless", "--installfw", path)
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return key == "LD_LIBRARY_PATH" || key == "LD_PRELOAD" || key == "QT_QPA_PLATFORM" || key == "XDG_CONFIG_HOME"
	}), "QT_QPA_PLATFORM=offscreen", "XDG_CONFIG_HOME="+home.Config)
	_ = cmd.Run() // its exit code says nothing: version.txt does
	if ctx.Err() != nil {
		return errs.New(errs.CodeCancelled, nil, "cancelled")
	}
	// Written by this run: a version.txt already there, untouched, names the firmware installed before. Its change
	// time tells, not its modification time: RPCS3 extracts files with the times the PUP holds.
	after, has := changed(rpcs3FirmwareVersion(home))
	if !has || (hadBefore && after.Equal(before)) {
		return invalid
	}
	return nil
}

// changed returns when the file at path last changed (its ctime, which only the kernel sets), and whether it exists.
func changed(path string) (time.Time, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, false
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctim.Sec, st.Ctim.Nsec), true
	}
	return info.ModTime(), true
}

// readMagic returns the first n bytes of the file at path.
func readMagic(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read only
	b := make([]byte, n)
	_, err = io.ReadFull(f, b)
	return b, err
}
