package emulators

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Eden is the Nintendo Switch emulator (https://git.eden-emu.dev/eden-emu/eden).
type Eden struct{}

func (Eden) ID() string { return "eden" }

func (Eden) Name() string { return "Eden" }

func (Eden) Systems() []systems.ID { return []systems.ID{systems.SwitchID} }

// Formats: packages and cards, plain or compressed; no NUP file.
func (Eden) Formats() []systems.Format {
	return []systems.Format{systems.FormatNSP, systems.FormatNSZ, systems.FormatXCI, systems.FormatXCZ}
}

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

// OpenCommand opens Eden's window, in the environment its games run in.
func (Eden) OpenCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable}, Env: slices.Concat(Eden{}.Command(r).Env, qtScale(r))}
}

// edenUnattended are the [UI] keys of qt-config.ini that keep Eden's dialogs from popping up over a game: no
// confirmation to quit (Steam's exit closes the window; 2 is never ask) and no update check.
var edenUnattended = map[string]string{"confirmStop": "2", "check_for_updates": "false"}

// Prepare writes edenUnattended into qt-config.ini, creating it when Eden never ran: its config folder then exists,
// so Eden does not offer to migrate another emulator's data on its first start either.
func (Eden) Prepare(home Home) error {
	path, err := edenFile(home.Config, "")
	if err != nil {
		return err
	}
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(edenUnattended)) {
		f.Set("UI", key+`\default`, "false")
		f.Set("UI", key, edenUnattended[key])
	}
	return f.Save()
}

// SystemFiles: the console's keys and firmware; title keys only for games dumped without their ticket.
func (Eden) SystemFiles() []SystemFile {
	return []SystemFile{
		{Key: SwitchProdKeys, Required: true, Help: "prod.keys dumped from a Switch"},
		{Key: "firmware", Required: true, Help: "Switch firmware: a folder of NCA files, or a zip of one"},
		{Key: "title_keys", Help: "title.keys, for games dumped without their ticket"},
	}
}

// Where Eden reads its keys, under ~/.local/share/eden.
func edenKeys(userData string) string { return filepath.Join(userData, "eden", "keys") }

// edenDefaultNAND is Eden's NAND when its config sets none.
func edenDefaultNAND(userData string) string { return filepath.Join(userData, "eden", "nand") }

// edenNAND is the NAND Eden uses: [Data Storage] nand_directory of qt-config.ini, read as Eden does (quotes and
// doubled slashes dropped, src/frontend_common/config.cpp), when it is a folder; Eden ignores one that is not.
// Another tool may have pointed it at a shared folder.
func edenNAND(home Home) (string, error) {
	path, err := edenFile(home.Config, "")
	if err != nil {
		return "", err
	}
	f, err := ini.Load(path)
	if err != nil {
		return "", err
	}
	dir, _ := f.Get("Data%20Storage", "nand_directory")
	dir = strings.ReplaceAll(strings.ReplaceAll(dir, `"`, ""), "//", "/")
	if info, err := os.Stat(dir); dir != "" && err == nil && info.IsDir() {
		return filepath.Clean(dir), nil
	}
	return edenDefaultNAND(home.Data), nil
}

// edenFirmware is where a NAND keeps the system's NCAs.
func edenFirmware(nand string) string { return filepath.Join(nand, "system", "Contents", "registered") }

// edenKeyFiles are the names Eden reads each key file under.
var edenKeyFiles = map[string]string{SwitchProdKeys: "prod.keys", "title_keys": "title.keys"}

// InstalledSystemFiles returns the key files in Eden's keys folder and its firmware, when its NAND has one.
func (Eden) InstalledSystemFiles(home Home) (map[string]string, error) {
	userData := home.Data
	installed := make(map[string]string, len(edenKeyFiles)+1) // the keys and the firmware
	for key, name := range edenKeyFiles {
		path := filepath.Join(edenKeys(userData), name)
		_, err := os.Stat(path)
		switch {
		case err == nil:
			installed[key] = path
		case !errors.Is(err, fs.ErrNotExist):
			return nil, err
		}
	}
	nand, err := edenNAND(home)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(edenFirmware(nand))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return isNCA(e.Name()) }) {
		installed["firmware"] = edenFirmware(nand)
	}
	return installed, nil
}

// InstallSystemFile copies a key file into Eden's keys folder, under the name it reads, or a firmware's NCAs into
// its system NAND, replacing the firmware there.
func (Eden) InstallSystemFile(home Home, key, path string) error {
	userData := home.Data
	if name, ok := edenKeyFiles[key]; ok {
		if info, err := os.Stat(path); err == nil && !info.Mode().IsRegular() {
			return errs.New(errs.CodeInvalidFile, errs.Params{"key": key, "path": path}, key+" must be a file: "+path)
		}
		return copyFile(path, filepath.Join(edenKeys(userData), name))
	}
	if key == "firmware" {
		nand, err := edenNAND(home)
		if err != nil {
			return err
		}
		return replaceDir(edenFirmware(nand), func(dir string) error { return copyNCAs(path, dir) })
	}
	return fmt.Errorf("eden reads no %s", key)
}

// AddGameDirs: qt-config.ini's game folders, after the SD card and NANDs Eden lists first
// (qt_common/config/qt_config.cpp, ReadPathValues).
func (Eden) AddGameDirs(home Home, dirs []string) error {
	path, err := edenFile(home.Config, "")
	if err != nil {
		return err
	}
	return addQtGameDirs(path, []string{"SDMC", "UserNAND", "SysNAND"}, dirs)
}
