package emulators

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

// ARMSX2 is the PlayStation 2 emulator for ARM (https://github.com/ARMSX2/ARMSX2), a PCSX2 fork. On Linux it keeps
// everything under $XDG_CONFIG_HOME/ARMSX2: its config in inis/PCSX2.ini, the BIOS in bios/ (its [Folders] Bios).
type ARMSX2 struct{}

func (ARMSX2) ID() string { return "armsx2" }

func (ARMSX2) Name() string { return "ARMSX2" }

func (ARMSX2) Systems() []systems.ID { return []systems.ID{systems.PS2ID} }

// Command starts the game without ARMSX2's window (-nogui), quitting when it stops (-batch), fullscreen.
func (ARMSX2) Command(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "-nogui", "-batch", "-fullscreen", "--", r.Game}}
}

// OpenCommand opens ARMSX2's window.
func (ARMSX2) OpenCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable}, Env: qtScale(r)}
}

// BIOSCommand boots the BIOS with no disc (-bios), into the PS2's menu, where its language, clock and screen are set;
// -batch quits ARMSX2 when the console is powered off.
func (ARMSX2) BIOSCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "-nogui", "-batch", "-fullscreen", "-bios"}}
}

func armsx2Root(home Home) string { return filepath.Join(home.Config, "ARMSX2") }

func armsx2INI(home Home) string { return filepath.Join(armsx2Root(home), "inis", "PCSX2.ini") }

// armsx2Config reads PCSX2.ini; a missing one reads empty.
func armsx2Config(home Home) (*ini.File, error) {
	data, err := os.ReadFile(armsx2INI(home))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return ini.Parse(data), nil
}

// armsx2SettingsVersion is the version of PCSX2.ini ARMSX2 reads (VMManager's SETTINGS_VERSION): a file without it
// is one ARMSX2 asks to reset to its defaults, losing what armcade wrote.
const armsx2SettingsVersion = "1"

// armsx2Unattended are the [UI] keys that keep ARMSX2's dialogs from popping up over a game launched from Steam,
// which no keyboard or mouse can answer: its first-run wizard, which opens even with -nogui -batch when a run of its
// own left it unfinished, and the confirmation of a shutdown asked by closing its window.
var armsx2Unattended = map[string]string{"SetupWizardIncomplete": "false", "ConfirmShutdown": "false"}

// editARMSX2 edits PCSX2.ini, marking it as ARMSX2's version, so a file armcade creates is one ARMSX2 loads as is,
// taking its defaults for what armcade did not write, and with armsx2Unattended.
func editARMSX2(home Home, edit func(*ini.File)) error {
	return editINI(armsx2INI(home), func(f *ini.File) {
		if _, ok := f.Get("UI", "SettingsVersion"); !ok {
			f.Set("UI", "SettingsVersion", armsx2SettingsVersion)
		}
		for _, key := range slices.Sorted(maps.Keys(armsx2Unattended)) {
			f.Set("UI", key, armsx2Unattended[key])
		}
		edit(f)
	})
}

// Prepare writes the [UI] keys of PCSX2.ini that keep ARMSX2's dialogs from popping up over a game.
func (ARMSX2) Prepare(home Home) error { return editARMSX2(home, func(*ini.File) {}) }

// armsx2BIOSDir is where ARMSX2 looks for BIOS files: its [Folders] Bios, relative to its root, "bios" by default.
func armsx2BIOSDir(home Home, f *ini.File) string {
	dir, _ := f.Get("Folders", "Bios")
	if dir == "" {
		dir = "bios"
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(armsx2Root(home), dir)
	}
	return dir
}

// SystemFiles: the console's BIOS.
func (ARMSX2) SystemFiles() []SystemFile {
	return []SystemFile{{Key: "bios", Required: true, Help: "a PS2 BIOS dumped from a console (SCPH-*.bin, 4 MB)"}}
}

// InstalledSystemFiles returns the BIOS ARMSX2 is set to boot, when it is there.
func (ARMSX2) InstalledSystemFiles(home Home) (map[string]string, error) {
	f, err := armsx2Config(home)
	if err != nil {
		return nil, err
	}
	installed := map[string]string{}
	if name, _ := f.Get("Filenames", "BIOS"); name != "" {
		path := filepath.Join(armsx2BIOSDir(home, f), name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			installed["bios"] = path
		}
	}
	return installed, nil
}

// armsx2MaxBIOS bounds what is read to check a BIOS: dumps are 4 MB, some 8.
const armsx2MaxBIOS = 32 << 20

// InstallSystemFile copies a BIOS into ARMSX2's BIOS folder, with the .nvm and .mec files dumped next to it (the
// console's settings and its MechaCon), and makes it the one ARMSX2 boots.
func (ARMSX2) InstallSystemFile(home Home, key, path string) error {
	if key != "bios" {
		return fmt.Errorf("armsx2 reads no %s", key)
	}
	if err := checkPS2BIOS(path); err != nil {
		return err
	}
	f, err := armsx2Config(home)
	if err != nil {
		return err
	}
	dir := armsx2BIOSDir(home, f)
	name := filepath.Base(path)
	if err := copyFile(path, filepath.Join(dir, name)); err != nil {
		return err
	}
	if err := copyCompanions(path, dir); err != nil {
		return err
	}
	return editARMSX2(home, func(f *ini.File) { f.Set("Filenames", "BIOS", name) })
}

// copyCompanions copies the files dumped next to a BIOS under its name: its .nvm and .mec, whatever their case.
// Each is listed once from the folder, so a case-insensitive file system (exFAT) does not copy one twice.
func copyCompanions(bios, dir string) error {
	entries, err := os.ReadDir(filepath.Dir(bios))
	if err != nil {
		return err
	}
	stem := strings.TrimSuffix(filepath.Base(bios), filepath.Ext(bios))
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		companion := strings.EqualFold(ext, ".nvm") || strings.EqualFold(ext, ".mec")
		if !companion || !strings.EqualFold(strings.TrimSuffix(e.Name(), ext), stem) {
			continue
		}
		if err := copyFile(filepath.Join(filepath.Dir(bios), e.Name()), filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// checkPS2BIOS refuses what is not a PS2 BIOS: one holds a ROMDIR whose first entry is RESET, as PCSX2 checks.
func checkPS2BIOS(path string) error {
	invalid := errs.New(errs.CodeInvalidFile, errs.Params{"key": "bios", "path": path}, "not a PS2 BIOS: "+path)
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read only
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > armsx2MaxBIOS {
		return invalid
	}
	head := make([]byte, 64<<10)
	n, err := io.ReadFull(in, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return err
	}
	if !bytes.Contains(head[:n], []byte("RESET\x00")) {
		return invalid
	}
	return nil
}

// armsx2Pad is pad 1 on Steam's virtual gamepad, as ARMSX2's own automatic mapping writes it for an SDL gamepad
// (SDLInputSource::GetGenericBindingMapping). It binds by SDL player index, not by name: Steam hides the physical
// pads from the games it launches, so player 0 is its virtual one on every handheld.
var armsx2Pad = map[string]string{
	"Type": "DualShock2",
	"Up":   "SDL-0/DPadUp", "Down": "SDL-0/DPadDown", "Left": "SDL-0/DPadLeft", "Right": "SDL-0/DPadRight",
	"Cross": "SDL-0/FaceSouth", "Circle": "SDL-0/FaceEast", "Square": "SDL-0/FaceWest", "Triangle": "SDL-0/FaceNorth",
	"Select": "SDL-0/Back", "Start": "SDL-0/Start", "Analog": "SDL-0/Guide",
	"L1": "SDL-0/LeftShoulder", "R1": "SDL-0/RightShoulder", "L2": "SDL-0/+LeftTrigger", "R2": "SDL-0/+RightTrigger",
	"L3": "SDL-0/LeftStick", "R3": "SDL-0/RightStick",
	"LUp": "SDL-0/-LeftY", "LDown": "SDL-0/+LeftY", "LLeft": "SDL-0/-LeftX", "LRight": "SDL-0/+LeftX",
	"RUp": "SDL-0/-RightY", "RDown": "SDL-0/+RightY", "RLeft": "SDL-0/-RightX", "RRight": "SDL-0/+RightX",
	"LargeMotor": "SDL-0/LargeMotor", "SmallMotor": "SDL-0/SmallMotor",
}

// armsx2Scales are the internal resolutions ARMSX2 offers (GraphicsSettingsWidget::populateUpscaleMultipliers):
// quarter steps up to 3x, then half, then whole up to 8x; above that only with its extended multipliers.
var armsx2Scales = []string{
	"0.25", "0.5", "0.75", "1", "1.25", "1.5", "1.75", "2", "2.25", "2.5", "2.75", "3", "3.5", "4", "5", "6", "7", "8",
}

// armsx2AspectRatios are aspect_ratio's values as ARMSX2 names them (GSOptions::AspectRatioNames). Its auto is
// 4:3, or 3:2 for progressive games, and the patch's ratio with a widescreen patch.
var armsx2AspectRatios = map[string]string{"auto": "Auto 4:3/3:2", "4:3": "4:3", "16:9": "16:9", "stretch": "Stretch"}

// Settings: player 1's pad, the internal resolution and the aspect ratio, for ARMSX2 only (its per-game files are
// named after the game's ELF CRC).
func (ARMSX2) Settings() []config.Setting {
	scale := vocabulary(config.RenderScale)
	scale.Default, scale.Scopes, scale.Options = "1", []config.Scope{config.ScopeEmulator}, armsx2Scales
	ratio := vocabulary(config.AspectRatio)
	ratio.Default, ratio.Scopes = "auto", []config.Scope{config.ScopeEmulator}
	widescreen := vocabulary(config.Widescreen)
	widescreen.Default, widescreen.Scopes = "off", []config.Scope{config.ScopeEmulator}
	return []config.Setting{
		{Spec: vocabulary(config.Controller), Native: "PCSX2.ini [Pad1]"},
		{Spec: scale, Native: "PCSX2.ini [EmuCore/GS] upscale_multiplier"},
		{Spec: ratio, Native: "PCSX2.ini [EmuCore/GS] AspectRatio"},
		{Spec: widescreen, Native: "PCSX2.ini [EmuCore] EnableWideScreenPatches"},
	}
}

// ReadSettings reads PCSX2.ini; the multiplier is a float ARMSX2 may write as "2.000000".
func (ARMSX2) ReadSettings(home Home, at Place) (map[string]string, error) {
	values := map[string]string{}
	if at.Game != "" {
		return values, nil
	}
	f, err := armsx2Config(home)
	if err != nil {
		return nil, err
	}
	if cross, _ := f.Get("Pad1", "Cross"); cross == armsx2Pad["Cross"] {
		values[config.Controller] = "steam"
	}
	if raw, ok := f.Get("EmuCore/GS", "upscale_multiplier"); ok {
		scale := raw
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			scale = strconv.FormatFloat(v, 'f', -1, 64) // a float in any form: 2, 2.0
		}
		if slices.Contains(armsx2Scales, scale) {
			values[config.RenderScale] = scale
		} else {
			values[config.StoredKey(config.RenderScale)] = raw
		}
	}
	if raw, ok := f.Get("EmuCore/GS", "AspectRatio"); ok {
		readOption(values, config.AspectRatio, raw, armsx2AspectRatios)
	}
	if raw, ok := f.Get("EmuCore", "EnableWideScreenPatches"); ok {
		readOption(values, config.Widescreen, raw, onOff)
	}
	return values, nil
}

// ApplySettings writes PCSX2.ini; an empty value removes the key, so ARMSX2's default applies (for the pad, no
// binding: ARMSX2 writes none of its own, so pad 1 is unbound until mapped in ARMSX2).
func (ARMSX2) ApplySettings(home Home, _ Place, values map[string]string) error {
	return editARMSX2(home, func(f *ini.File) {
		if pad, ok := values[config.Controller]; ok {
			f.DeleteFunc("Pad1", func(string) bool { return true }) // player 1 is armcade's: no stale binding
			if pad != "" {
				for _, key := range slices.Sorted(maps.Keys(armsx2Pad)) {
					f.Set("Pad1", key, armsx2Pad[key])
				}
			}
		}
		if scale, ok := values[config.RenderScale]; ok {
			if scale == "" {
				f.DeleteFunc("EmuCore/GS", func(k string) bool { return k == "upscale_multiplier" })
			} else {
				f.Set("EmuCore/GS", "upscale_multiplier", scale)
			}
		}
		if ratio, ok := values[config.AspectRatio]; ok {
			setOrDelete(f, "EmuCore/GS", "AspectRatio", armsx2AspectRatios[ratio])
		}
		if wide, ok := values[config.Widescreen]; ok {
			setOrDelete(f, "EmuCore", "EnableWideScreenPatches", onOff[wide])
		}
	})
}

// armsx2Secrets is where ARMSX2 keeps its RetroAchievements token, out of PCSX2.ini (a token found in PCSX2.ini is
// moved there by ARMSX2 itself).
func armsx2Secrets(home Home) string { return filepath.Join(armsx2Root(home), "inis", "secrets.ini") }

// SetAchievements writes the account into PCSX2.ini ([Achievements] Username, Enabled) and secrets.ini (Token).
// Hardcore ([Achievements] ChallengeMode) is left as it is.
func (ARMSX2) SetAchievements(home Home, a Achievements) error {
	if _, err := os.Stat(armsx2Secrets(home)); errors.Is(err, fs.ErrNotExist) {
		if err := state.WriteFile(armsx2Secrets(home), nil, 0o600); err != nil { // the token's file: the user's only
			return err
		}
	}
	err := editINI(armsx2Secrets(home), func(f *ini.File) {
		if a.Token == "" {
			f.DeleteFunc("Achievements", func(k string) bool { return k == "Token" })
			return
		}
		f.Set("Achievements", "Token", a.Token)
	})
	if err != nil {
		return err
	}
	return editARMSX2(home, func(f *ini.File) {
		f.DeleteFunc("Achievements", func(k string) bool { return k == "Token" || k == "LoginTimestamp" })
		if a.User == "" {
			f.DeleteFunc("Achievements", func(k string) bool { return k == "Username" })
			f.Set("Achievements", "Enabled", "false")
			return
		}
		f.Set("Achievements", "Username", a.User)
		f.Set("Achievements", "Enabled", "true")
	})
}

// ReadAchievements reads the account from PCSX2.ini and secrets.ini; a token still in PCSX2.ini counts.
func (ARMSX2) ReadAchievements(home Home) (AchievementsState, error) {
	f, err := armsx2Config(home)
	if err != nil {
		return AchievementsState{}, err
	}
	data, err := os.ReadFile(armsx2Secrets(home))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return AchievementsState{}, err
	}
	var s AchievementsState
	s.Account.User, _ = f.Get("Achievements", "Username")
	if s.Account.Token, _ = ini.Parse(data).Get("Achievements", "Token"); s.Account.Token == "" {
		s.Account.Token, _ = f.Get("Achievements", "Token")
	}
	enabled, _ := f.Get("Achievements", "Enabled")
	hardcore, _ := f.Get("Achievements", "ChallengeMode")
	s.Enabled, s.Hardcore = strings.EqualFold(enabled, "true"), strings.EqualFold(hardcore, "true")
	return s, nil
}
