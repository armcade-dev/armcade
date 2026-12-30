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

// pcsx2Program is PCSX2 (https://pcsx2.net) or its fork for ARM, ARMSX2: one program to armcade, the same files
// under a root of its own, $XDG_CONFIG_HOME/<dir>: its config in inis/PCSX2.ini, the BIOS in bios/ (its [Folders]
// Bios). Each has its adapter (PCSX2, ARMSX2), whose methods are these.
type pcsx2Program struct {
	id, name string
	dir      string   // its root, under $XDG_CONFIG_HOME
	scales   []string // the internal resolutions it offers
}

// PCSX2 is the PlayStation 2 emulator (https://pcsx2.net), on x86_64: its official AppImages keep its files under
// $XDG_CONFIG_HOME/PCSX2. ARMSX2, its fork for ARM, shares its program (pcsx2Program).
type PCSX2 struct{}

var pcsx2 = pcsx2Program{id: "pcsx2", name: "PCSX2", dir: "PCSX2", scales: pcsx2Scales}

// pcsx2Scales are the internal resolutions PCSX2 offers (GraphicsSettingsWidget::populateUpscaleMultipliers): whole
// steps up to 12x; above that only with its extended multipliers.
var pcsx2Scales = []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}

func (PCSX2) ID() string                          { return pcsx2.ID() }
func (PCSX2) Name() string                        { return pcsx2.Name() }
func (PCSX2) Systems() []systems.ID               { return pcsx2.Systems() }
func (PCSX2) Command(r LaunchRequest) Command     { return pcsx2.Command(r) }
func (PCSX2) OpenCommand(r LaunchRequest) Command { return pcsx2.OpenCommand(r) }
func (PCSX2) BIOSCommand(r LaunchRequest) Command { return pcsx2.BIOSCommand(r) }
func (PCSX2) Prepare(home Home) error             { return pcsx2.Prepare(home) }
func (PCSX2) SystemFiles() []SystemFile           { return pcsx2.SystemFiles() }
func (PCSX2) InstalledSystemFiles(home Home) (map[string]string, error) {
	return pcsx2.InstalledSystemFiles(home)
}
func (PCSX2) InstallSystemFile(home Home, key, path string) error {
	return pcsx2.InstallSystemFile(home, key, path)
}
func (PCSX2) Settings() []config.Setting { return pcsx2.Settings() }
func (PCSX2) ReadSettings(home Home, at Place) (map[string]string, error) {
	return pcsx2.ReadSettings(home, at)
}
func (PCSX2) ApplySettings(home Home, at Place, values map[string]string) error {
	return pcsx2.ApplySettings(home, at, values)
}
func (PCSX2) SetAchievements(home Home, a Achievements) error { return pcsx2.SetAchievements(home, a) }
func (PCSX2) ReadAchievements(home Home) (AchievementsState, error) {
	return pcsx2.ReadAchievements(home)
}
func (PCSX2) AddGameDirs(home Home, dirs []string) error { return pcsx2.AddGameDirs(home, dirs) }

func (p pcsx2Program) ID() string { return p.id }

func (p pcsx2Program) Name() string { return p.name }

func (p pcsx2Program) Systems() []systems.ID { return []systems.ID{systems.PS2ID} }

// Command starts the game without the program's window (-nogui), quitting when it stops (-batch), fullscreen.
func (p pcsx2Program) Command(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "-nogui", "-batch", "-fullscreen", "--", r.Game}}
}

// OpenCommand opens the program's window.
func (p pcsx2Program) OpenCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable}, Env: qtScale(r)}
}

// BIOSCommand boots the BIOS with no disc (-bios), into the PS2's menu, where its language, clock and screen are set;
// -batch quits the program when the console is powered off.
func (p pcsx2Program) BIOSCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "-nogui", "-batch", "-fullscreen", "-bios"}}
}

func (p pcsx2Program) root(home Home) string { return filepath.Join(home.Config, p.dir) }

func (p pcsx2Program) ini(home Home) string { return filepath.Join(p.root(home), "inis", "PCSX2.ini") }

// pcsx2SettingsVersion is the version of PCSX2.ini PCSX2 and ARMSX2 read (VMManager's SETTINGS_VERSION): a file
// without it is one they ask to reset to its defaults, losing what armcade wrote.
const pcsx2SettingsVersion = "1"

// pcsx2Unattended are the [UI] keys that keep the program's dialogs from popping up over a game launched from Steam,
// which no keyboard or mouse can answer: its first-run wizard, which opens even with -nogui -batch when a run of its
// own left it unfinished, and the confirmation of a shutdown asked by closing its window.
var pcsx2Unattended = map[string]string{"SetupWizardIncomplete": "false", "ConfirmShutdown": "false"}

// load loads PCSX2.ini to edit it, marked as the program's version, so a file armcade creates is one it loads as
// is, taking its defaults for what armcade did not write, and with pcsx2Unattended.
func (p pcsx2Program) load(home Home) (*ini.File, error) {
	f, err := ini.Load(p.ini(home))
	if err != nil {
		return nil, err
	}
	if _, ok := f.Get("UI", "SettingsVersion"); !ok {
		f.Set("UI", "SettingsVersion", pcsx2SettingsVersion)
	}
	for _, key := range slices.Sorted(maps.Keys(pcsx2Unattended)) {
		f.Set("UI", key, pcsx2Unattended[key])
	}
	return f, nil
}

// Prepare writes the [UI] keys of PCSX2.ini that keep the program's dialogs from popping up over a game.
func (p pcsx2Program) Prepare(home Home) error {
	f, err := p.load(home)
	if err != nil {
		return err
	}
	return f.Save()
}

// biosDir is where the program looks for BIOS files: its [Folders] Bios, relative to its root, "bios" by default.
func (p pcsx2Program) biosDir(home Home, f *ini.File) string {
	dir, _ := f.Get("Folders", "Bios")
	if dir == "" {
		dir = "bios"
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(p.root(home), dir)
	}
	return dir
}

// SystemFiles: the console's BIOS.
func (p pcsx2Program) SystemFiles() []SystemFile {
	return []SystemFile{{Key: "bios", Required: true, Help: "a PS2 BIOS dumped from a console (SCPH-*.bin, 4 MB)"}}
}

// InstalledSystemFiles returns the BIOS the program is set to boot, when it is there.
func (p pcsx2Program) InstalledSystemFiles(home Home) (map[string]string, error) {
	f, err := ini.Load(p.ini(home))
	if err != nil {
		return nil, err
	}
	installed := map[string]string{}
	if name, _ := f.Get("Filenames", "BIOS"); name != "" {
		path := filepath.Join(p.biosDir(home, f), name)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			installed["bios"] = path
		}
	}
	return installed, nil
}

// pcsx2MaxBIOS bounds what is read to check a BIOS: dumps are 4 MB, some 8.
const pcsx2MaxBIOS = 32 << 20

// InstallSystemFile copies a BIOS into the program's BIOS folder, with the .nvm and .mec files dumped next to it
// (the console's settings and its MechaCon), and makes it the one the program boots.
func (p pcsx2Program) InstallSystemFile(home Home, key, path string) error {
	if key != "bios" {
		return fmt.Errorf("%s reads no %s", p.id, key)
	}
	if err := checkPS2BIOS(path); err != nil {
		return err
	}
	f, err := p.load(home)
	if err != nil {
		return err
	}
	dir := p.biosDir(home, f)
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
	if !info.Mode().IsRegular() || info.Size() > pcsx2MaxBIOS {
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

// pcsx2Pad is pad 1 on Steam's virtual gamepad, as the program's own automatic mapping writes it for an SDL gamepad
// (SDLInputSource::GetGenericBindingMapping). It binds by SDL player index, not by name: Steam hides the physical
// pads from the games it launches, so player 0 is its virtual one on every handheld.
var pcsx2Pad = map[string]string{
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

// pcsx2AspectRatios are aspect_ratio's values as PCSX2 and ARMSX2 name them (GSOptions::AspectRatioNames). Its auto is
// 4:3, or 3:2 for progressive games, and the patch's ratio with a widescreen patch.
var pcsx2AspectRatios = map[string]string{"auto": "Auto 4:3/3:2", "4:3": "4:3", "16:9": "16:9", "stretch": "Stretch"}

// Settings: player 1's pad and VSync; the internal resolution, the aspect ratio and the widescreen patches, also per
// game.
func (p pcsx2Program) Settings() []config.Setting {
	scale := vocabulary(config.RenderScale)
	scale.Default, scale.Options = "1", p.scales
	ratio := vocabulary(config.AspectRatio)
	ratio.Default = "auto"
	widescreen := vocabulary(config.Widescreen)
	widescreen.Default = "off"
	vsync := vocabulary(config.VSync)
	vsync.Default = "off"
	return []config.Setting{
		{Spec: vocabulary(config.Controller), Native: "PCSX2.ini [Pad1]"},
		{Spec: scale, Native: "PCSX2.ini [EmuCore/GS] upscale_multiplier"},
		{Spec: ratio, Native: "PCSX2.ini [EmuCore/GS] AspectRatio"},
		{Spec: widescreen, Native: "PCSX2.ini [EmuCore] EnableWideScreenPatches"},
		{Spec: vsync, Native: "PCSX2.ini [EmuCore/GS] VsyncEnable"},
	}
}

// ReadSettings reads PCSX2.ini, or a game's file (see pcsx2GameFiles), which holds only what the game sets over the
// program's.
func (p pcsx2Program) ReadSettings(home Home, at Place) (map[string]string, error) {
	f, err := ini.Load(p.ini(home))
	if err != nil {
		return nil, err
	}
	if at.Game != "" {
		return p.readGame(pcsx2GameSettings(p.root(home), f), at)
	}
	values := map[string]string{}
	if cross, _ := f.Get("Pad1", "Cross"); cross == pcsx2Pad["Cross"] {
		values[config.Controller] = "steam"
	}
	p.readGraphics(f, values)
	if raw, ok := f.Get("EmuCore", "EnableWideScreenPatches"); ok {
		readOption(values, config.Widescreen, raw, onOff)
	}
	if raw, ok := f.Get("EmuCore/GS", "VsyncEnable"); ok {
		readOption(values, config.VSync, raw, onOff)
	}
	return values, nil
}

// readGraphics adds to values what f, a PCSX2.ini or a game's file, sets of the internal resolution and the aspect
// ratio. The multiplier is a float the program may write as "2.000000".
func (p pcsx2Program) readGraphics(f *ini.File, values map[string]string) {
	if raw, ok := f.Get("EmuCore/GS", "upscale_multiplier"); ok {
		scale := raw
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			scale = strconv.FormatFloat(v, 'f', -1, 64) // a float in any form: 2, 2.0
		}
		if slices.Contains(p.scales, scale) {
			values[config.RenderScale] = scale
		} else {
			values[config.StoredKey(config.RenderScale)] = raw
		}
	}
	if raw, ok := f.Get("EmuCore/GS", "AspectRatio"); ok {
		readOption(values, config.AspectRatio, raw, pcsx2AspectRatios)
	}
}

// ApplySettings writes PCSX2.ini, or a game's file; an empty value removes the key, so the program's default
// applies, or for a game the program's value (for the pad, no binding: neither writes one of its own, so pad 1 is
// unbound until mapped in the program).
func (p pcsx2Program) ApplySettings(home Home, at Place, values map[string]string) error {
	if at.Game != "" {
		f, err := ini.Load(p.ini(home))
		if err != nil {
			return err
		}
		return applyPCSX2Game(pcsx2GameSettings(p.root(home), f), at, values)
	}
	f, err := p.load(home)
	if err != nil {
		return err
	}
	if pad, ok := values[config.Controller]; ok {
		f.Clear("Pad1") // player 1 is armcade's: no stale binding
		if pad != "" {
			for _, key := range slices.Sorted(maps.Keys(pcsx2Pad)) {
				f.Set("Pad1", key, pcsx2Pad[key])
			}
		}
	}
	applyPCSX2Graphics(f, values)
	if wide, ok := values[config.Widescreen]; ok {
		setOrDelete(f, "EmuCore", "EnableWideScreenPatches", onOff[wide])
	}
	if vsync, ok := values[config.VSync]; ok {
		setOrDelete(f, "EmuCore/GS", "VsyncEnable", onOff[vsync])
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
		setOrDelete(f, "EmuCore/GS", "AspectRatio", pcsx2AspectRatios[ratio])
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

// readGame returns what the game at sets in its files in dir.
func (p pcsx2Program) readGame(dir string, at Place) (map[string]string, error) {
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
		p.readGraphics(f, values)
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

// secrets is where the program keeps its RetroAchievements token, out of PCSX2.ini (a token found in PCSX2.ini is
// moved there by the program itself).
func (p pcsx2Program) secrets(home Home) string {
	return filepath.Join(p.root(home), "inis", "secrets.ini")
}

// SetAchievements writes the account into PCSX2.ini ([Achievements] Username, Enabled) and secrets.ini (Token).
// Hardcore ([Achievements] ChallengeMode) is left as it is.
func (p pcsx2Program) SetAchievements(home Home, a Achievements) error {
	if _, err := os.Stat(p.secrets(home)); errors.Is(err, fs.ErrNotExist) {
		if err := state.WriteFile(p.secrets(home), nil, 0o600); err != nil { // the token's file: the user's only
			return err
		}
	}
	secrets, err := ini.Load(p.secrets(home))
	if err != nil {
		return err
	}
	setOrDelete(secrets, "Achievements", "Token", a.Token)
	if err := secrets.Save(); err != nil {
		return err
	}
	f, err := p.load(home)
	if err != nil {
		return err
	}
	f.Delete("Achievements", "Token", "LoginTimestamp")
	setOrDelete(f, "Achievements", "Username", a.User)
	f.Set("Achievements", "Enabled", strconv.FormatBool(a.User != ""))
	return f.Save()
}

// ReadAchievements reads the account from PCSX2.ini and secrets.ini; a token still in PCSX2.ini counts.
func (p pcsx2Program) ReadAchievements(home Home) (AchievementsState, error) {
	f, err := ini.Load(p.ini(home))
	if err != nil {
		return AchievementsState{}, err
	}
	secrets, err := ini.Load(p.secrets(home))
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
func (p pcsx2Program) AddGameDirs(home Home, dirs []string) error {
	return addRecursivePaths(p.ini(home), dirs)
}
