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

// armsx2SettingsVersion is the version of PCSX2.ini ARMSX2 reads (VMManager's SETTINGS_VERSION): a file without it
// is one ARMSX2 asks to reset to its defaults, losing what armcade wrote.
const armsx2SettingsVersion = "1"

// armsx2Unattended are the [UI] keys that keep ARMSX2's dialogs from popping up over a game launched from Steam,
// which no keyboard or mouse can answer: its first-run wizard, which opens even with -nogui -batch when a run of its
// own left it unfinished, and the confirmation of a shutdown asked by closing its window.
var armsx2Unattended = map[string]string{"SetupWizardIncomplete": "false", "ConfirmShutdown": "false"}

// loadARMSX2 loads PCSX2.ini to edit it, marked as ARMSX2's version, so a file armcade creates is one ARMSX2 loads
// as is, taking its defaults for what armcade did not write, and with armsx2Unattended.
func loadARMSX2(home Home) (*ini.File, error) {
	f, err := ini.Load(armsx2INI(home))
	if err != nil {
		return nil, err
	}
	if _, ok := f.Get("UI", "SettingsVersion"); !ok {
		f.Set("UI", "SettingsVersion", armsx2SettingsVersion)
	}
	for _, key := range slices.Sorted(maps.Keys(armsx2Unattended)) {
		f.Set("UI", key, armsx2Unattended[key])
	}
	return f, nil
}

// Prepare writes the [UI] keys of PCSX2.ini that keep ARMSX2's dialogs from popping up over a game.
func (ARMSX2) Prepare(home Home) error {
	f, err := loadARMSX2(home)
	if err != nil {
		return err
	}
	return f.Save()
}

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
	f, err := ini.Load(armsx2INI(home))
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
	f, err := loadARMSX2(home)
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
	f.Set("Filenames", "BIOS", name)
	return f.Save()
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

// Settings: player 1's pad; the internal resolution, the aspect ratio and the widescreen patches, also per game.
func (ARMSX2) Settings() []config.Setting {
	scale := vocabulary(config.RenderScale)
	scale.Default, scale.Options = "1", armsx2Scales
	ratio := vocabulary(config.AspectRatio)
	ratio.Default = "auto"
	widescreen := vocabulary(config.Widescreen)
	widescreen.Default = "off"
	return []config.Setting{
		{Spec: vocabulary(config.Controller), Native: "PCSX2.ini [Pad1]"},
		{Spec: scale, Native: "PCSX2.ini [EmuCore/GS] upscale_multiplier"},
		{Spec: ratio, Native: "PCSX2.ini [EmuCore/GS] AspectRatio"},
		{Spec: widescreen, Native: "PCSX2.ini [EmuCore] EnableWideScreenPatches"},
	}
}

// ReadSettings reads PCSX2.ini, or a game's file (see pcsx2GameFiles), which holds only what the game sets over
// ARMSX2's.
func (ARMSX2) ReadSettings(home Home, at Place) (map[string]string, error) {
	f, err := ini.Load(armsx2INI(home))
	if err != nil {
		return nil, err
	}
	if at.Game != "" {
		return readPCSX2Game(pcsx2GameSettings(armsx2Root(home), f), at)
	}
	values := map[string]string{}
	if cross, _ := f.Get("Pad1", "Cross"); cross == armsx2Pad["Cross"] {
		values[config.Controller] = "steam"
	}
	readPCSX2Graphics(f, values)
	if raw, ok := f.Get("EmuCore", "EnableWideScreenPatches"); ok {
		readOption(values, config.Widescreen, raw, onOff)
	}
	return values, nil
}

// readPCSX2Graphics adds to values what f, a PCSX2.ini or a game's file, sets of the internal resolution and the
// aspect ratio. The multiplier is a float ARMSX2 may write as "2.000000".
func readPCSX2Graphics(f *ini.File, values map[string]string) {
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
}

// ApplySettings writes PCSX2.ini, or a game's file; an empty value removes the key, so ARMSX2's default applies, or
// for a game ARMSX2's value (for the pad, no binding: ARMSX2 writes none of its own, so pad 1 is unbound until
// mapped in ARMSX2).
func (ARMSX2) ApplySettings(home Home, at Place, values map[string]string) error {
	if at.Game != "" {
		f, err := ini.Load(armsx2INI(home))
		if err != nil {
			return err
		}
		return applyPCSX2Game(pcsx2GameSettings(armsx2Root(home), f), at, values)
	}
	f, err := loadARMSX2(home)
	if err != nil {
		return err
	}
	if pad, ok := values[config.Controller]; ok {
		f.Clear("Pad1") // player 1 is armcade's: no stale binding
		if pad != "" {
			for _, key := range slices.Sorted(maps.Keys(armsx2Pad)) {
				f.Set("Pad1", key, armsx2Pad[key])
			}
		}
	}
	applyPCSX2Graphics(f, values)
	if wide, ok := values[config.Widescreen]; ok {
		setOrDelete(f, "EmuCore", "EnableWideScreenPatches", onOff[wide])
	}
	return f.Save()
}

// applyPCSX2Graphics writes into f, a PCSX2.ini or a game's file, the internal resolution and the aspect ratio in
// values; an empty one removes its key.
func applyPCSX2Graphics(f *ini.File, values map[string]string) {
	if scale, ok := values[config.RenderScale]; ok {
		setOrDelete(f, "EmuCore/GS", "upscale_multiplier", scale)
	}
	if ratio, ok := values[config.AspectRatio]; ok {
		setOrDelete(f, "EmuCore/GS", "AspectRatio", armsx2AspectRatios[ratio])
	}
}

// pcsx2WidescreenPatch is the named patch a game's widescreen is (Patch.cpp, WS_PATCH_NAME). Per game PCSX2 turns it
// on or off in the lists [Patches] Enable and Disable, which wins over PCSX2.ini's EnableWideScreenPatches; that key
// is PCSX2.ini's alone, dropped from a game's file (Pcsx2Config::ClearInvalidPerGameConfiguration).
const pcsx2WidescreenPatch = "Widescreen 16:9"

// pcsx2GameSettings is the folder PCSX2, and ARMSX2 with it, reads games' settings from: its [Folders] GameSettings,
// relative to its root, "gamesettings" by default (Pcsx2Config.cpp, EmuFolders::LoadConfig).
func pcsx2GameSettings(root string, f *ini.File) string {
	dir, _ := f.Get("Folders", "GameSettings")
	if dir == "" {
		dir = "gamesettings"
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	return dir
}

// pcsx2Serial returns the serial of game, a PS2 game's identity ("ps2:SLUS-20062").
func pcsx2Serial(game string) (string, error) {
	serial, ok := strings.CutPrefix(game, string(systems.PS2ID)+":")
	if !ok || !psxSerial.MatchString(serial) {
		return "", fmt.Errorf("%q is not a PS2 game", game)
	}
	return serial, nil
}

// pcsx2GameFile returns the file of the game at in dir, <serial>_<CRC>.ini (VMManager::GetGameSettingsPath), the CRC
// being its disc's boot ELF's: the disc, at.Path, must be at hand.
func pcsx2GameFile(dir string, at Place) (string, error) {
	serial, err := pcsx2Serial(at.Game)
	if err != nil {
		return "", err
	}
	if at.Path == "" {
		return "", fmt.Errorf("the settings of %s are named after its disc, which was not given", at.Game)
	}
	crc, ok, err := systems.PS2BootCRC(at.Path)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("%s is not a PS2 disc", at.Path)
	}
	return filepath.Join(dir, fmt.Sprintf("%s_%08X.ini", serial, crc)), nil
}

// pcsx2GameFiles returns the files of the game at in dir: its disc's own when at.Path is set (pcsx2GameFile), else
// every one of its serial, which revisions of a game share, without reading a disc (a library listed).
func pcsx2GameFiles(dir string, at Place) ([]string, error) {
	if at.Path != "" {
		path, err := pcsx2GameFile(dir, at)
		return []string{path}, err
	}
	serial, err := pcsx2Serial(at.Game)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if name := e.Name(); strings.HasPrefix(name, serial+"_") && strings.HasSuffix(name, ".ini") {
			files = append(files, filepath.Join(dir, name))
		}
	}
	return files, nil
}

// readPCSX2Game returns what the game at sets in its files in dir.
func readPCSX2Game(dir string, at Place) (map[string]string, error) {
	files, err := pcsx2GameFiles(dir, at)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	for _, path := range files {
		f, err := ini.Load(path)
		if err != nil {
			return nil, err
		}
		readPCSX2Graphics(f, values)
		switch {
		case slices.Contains(f.Values("Patches", "Enable"), pcsx2WidescreenPatch):
			values[config.Widescreen] = "on"
		case slices.Contains(f.Values("Patches", "Disable"), pcsx2WidescreenPatch):
			values[config.Widescreen] = "off"
		}
	}
	return values, nil
}

// applyPCSX2Game writes values into the file of the game at in dir.
func applyPCSX2Game(dir string, at Place, values map[string]string) error {
	path, err := pcsx2GameFile(dir, at)
	if err != nil {
		return err
	}
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	applyPCSX2Graphics(f, values)
	if wide, ok := values[config.Widescreen]; ok {
		f.Remove("Patches", "Enable", pcsx2WidescreenPatch)
		f.Remove("Patches", "Disable", pcsx2WidescreenPatch)
		switch wide {
		case "on":
			f.Add("Patches", "Enable", pcsx2WidescreenPatch)
		case "off":
			f.Add("Patches", "Disable", pcsx2WidescreenPatch)
		}
	}
	return f.Save()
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
	secrets, err := ini.Load(armsx2Secrets(home))
	if err != nil {
		return err
	}
	setOrDelete(secrets, "Achievements", "Token", a.Token)
	if err := secrets.Save(); err != nil {
		return err
	}
	f, err := loadARMSX2(home)
	if err != nil {
		return err
	}
	f.Delete("Achievements", "Token", "LoginTimestamp")
	setOrDelete(f, "Achievements", "Username", a.User)
	f.Set("Achievements", "Enabled", strconv.FormatBool(a.User != ""))
	return f.Save()
}

// ReadAchievements reads the account from PCSX2.ini and secrets.ini; a token still in PCSX2.ini counts.
func (ARMSX2) ReadAchievements(home Home) (AchievementsState, error) {
	f, err := ini.Load(armsx2INI(home))
	if err != nil {
		return AchievementsState{}, err
	}
	secrets, err := ini.Load(armsx2Secrets(home))
	if err != nil {
		return AchievementsState{}, err
	}
	var s AchievementsState
	s.Account.User, _ = f.Get("Achievements", "Username")
	if s.Account.Token, _ = secrets.Get("Achievements", "Token"); s.Account.Token == "" {
		s.Account.Token, _ = f.Get("Achievements", "Token")
	}
	enabled, _ := f.Get("Achievements", "Enabled")
	hardcore, _ := f.Get("Achievements", "ChallengeMode")
	s.Enabled, s.Hardcore = strings.EqualFold(enabled, "true"), strings.EqualFold(hardcore, "true")
	return s, nil
}

// AddGameDirs: PCSX2.ini's [GameList] RecursivePaths (see addRecursivePaths).
func (ARMSX2) AddGameDirs(home Home, dirs []string) error {
	return addRecursivePaths(armsx2INI(home), dirs)
}
