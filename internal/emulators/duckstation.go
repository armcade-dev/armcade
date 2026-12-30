package emulators

import (
	"bytes"
	"cmp"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/systems"
)

// DuckStation is the PlayStation emulator (https://www.duckstation.org). On Linux it keeps everything in
// ~/.local/share/duckstation (settings.ini, bios/, gamesettings/), or in $XDG_CONFIG_HOME/duckstation when that is
// set: armcade clears it for DuckStation, so it is always the former, except in the Flatpak, whose sandbox sets it
// (duckstationRoot). Its releases are CC BY-NC-ND: armcade downloads them unmodified from upstream and configures
// the copy on the device, as its user would.
type DuckStation struct{}

func (DuckStation) ID() string { return "duckstation" }

func (DuckStation) Name() string { return "DuckStation" }

func (DuckStation) Systems() []systems.ID { return []systems.ID{systems.PSXID} }

// Command starts the game without DuckStation's window (-nogui), fullscreen, quitting when it stops (-batch).
func (DuckStation) Command(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "-batch", "-nogui", "-fullscreen", "--", r.Game}, Env: duckstationEnv}
}

// OpenCommand opens DuckStation's window, on the data folder its games use.
func (DuckStation) OpenCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable}, Env: slices.Concat(duckstationEnv, qtScale(r))}
}

// BIOSCommand boots the BIOS with no disc (-bios): the PlayStation's own menu, its memory cards and CD player.
func (DuckStation) BIOSCommand(r LaunchRequest) Command {
	return Command{Args: []string{r.Executable, "-batch", "-nogui", "-fullscreen", "-bios"}, Env: duckstationEnv}
}

// duckstationEnv keeps DuckStation's data in ~/.local/share/duckstation, where armcade writes it: it moves to
// $XDG_CONFIG_HOME/duckstation whenever that is set to an absolute path. No effect in a Flatpak: see duckstationRoot.
var duckstationEnv = []string{"XDG_CONFIG_HOME="}

// duckstationRoot is DuckStation's data folder. A Flatpak's sandbox sets XDG_CONFIG_HOME whatever the caller passes,
// so its DuckStation reads its config folder instead.
func duckstationRoot(home Home) string {
	if home.Install == catalog.InstallTypeFlatpak {
		return filepath.Join(home.Config, "duckstation")
	}
	return filepath.Join(home.Data, "duckstation")
}

func duckstationINI(home Home) string { return filepath.Join(duckstationRoot(home), "settings.ini") }

// duckstationUnattended are the keys of settings.ini that keep DuckStation's dialogs from popping up over a game:
// its first-run wizard, its offer to add a launcher to the desktop (asked by its AppImage), its update check and its
// confirmation to power off.
var duckstationUnattended = map[[2]string]string{
	{"Main", "SetupWizardIncomplete"}: "false",
	{"Main", "NoDesktopFile"}:         "true",
	{"Main", "ConfirmPowerOff"}:       "false",
	{"AutoUpdater", "CheckAtStartup"}: "false",
}

// duckstationDiscs are the pad chords that change the disc of a multi-disc game (a playlist), on Steam's virtual
// pad: Select with R3 for the next disc, with L3 for the one before (the next alone stops at the last). The game
// runs without DuckStation's window, so there is no menu to do it from.
var duckstationDiscs = map[string]string{
	"SwitchToNextDisc":     "SDL-0/Back & SDL-0/RightStick",
	"SwitchToPreviousDisc": "SDL-0/Back & SDL-0/LeftStick",
}

// Prepare writes duckstationUnattended into settings.ini, creating it when DuckStation never ran: it loads a file
// with only these keys as is, taking its defaults for the rest. And duckstationDiscs, each unless the user bound
// that hotkey to something: here and not with the pad (controller steam), which an install made before never
// sets again.
func (DuckStation) Prepare(home Home) error {
	f, err := ini.Load(duckstationINI(home))
	if err != nil {
		return err
	}
	for _, k := range slices.SortedFunc(maps.Keys(duckstationUnattended), func(a, b [2]string) int {
		return strings.Compare(a[0]+a[1], b[0]+b[1])
	}) {
		f.Set(k[0], k[1], duckstationUnattended[k])
	}
	for _, key := range slices.Sorted(maps.Keys(duckstationDiscs)) {
		if _, bound := f.Get("Hotkeys", key); !bound {
			f.Set("Hotkeys", key, duckstationDiscs[key])
		}
	}
	return f.Save()
}

// SystemFiles: the console's BIOS. DuckStation picks one of its BIOS folder for each game's region by itself.
func (DuckStation) SystemFiles() []SystemFile {
	return []SystemFile{{Key: "bios", Required: true,
		Help: "a PlayStation BIOS dumped from a console (SCPH-*.bin, 512 KB); one per region the games need"}}
}

// psxBIOSSize is a PlayStation BIOS's size.
const psxBIOSSize = 512 << 10

// duckstationBIOSDir is where DuckStation looks for BIOS files: its [BIOS] SearchDirectory, relative to its data
// folder, "bios" when empty (EmuFolders::LoadConfig). Another tool may have pointed it at a shared folder.
func duckstationBIOSDir(home Home) (string, error) {
	f, err := ini.Load(duckstationINI(home))
	if err != nil {
		return "", err
	}
	dir, _ := f.Get("BIOS", "SearchDirectory")
	if dir == "" {
		dir = "bios"
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(duckstationRoot(home), dir)
	}
	return dir, nil
}

// InstalledSystemFiles returns a BIOS of DuckStation's BIOS folder: any file a PlayStation BIOS's size.
func (DuckStation) InstalledSystemFiles(home Home) (map[string]string, error) {
	dir, err := duckstationBIOSDir(home)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	installed := map[string]string{}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && info.Size() == psxBIOSSize {
			installed["bios"] = filepath.Join(dir, e.Name())
			break
		}
	}
	return installed, nil
}

// InstallSystemFile copies a BIOS into DuckStation's BIOS folder, next to the ones there (one per region).
func (DuckStation) InstallSystemFile(home Home, key, path string) error {
	if key != "bios" {
		return fmt.Errorf("duckstation reads no %s", key)
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != psxBIOSSize {
		return errs.New(errs.CodeInvalidFile, errs.Params{"key": "bios", "path": path}, "not a PlayStation BIOS: "+path)
	}
	dir, err := duckstationBIOSDir(home)
	if err != nil {
		return err
	}
	return copyFile(path, filepath.Join(dir, filepath.Base(path)))
}

// duckstationScales are the internal resolutions DuckStation offers, 1x to 16x; its 0 (auto, the window's size) is
// not a multiple.
var duckstationScales = func() map[string]string {
	m := make(map[string]string, 16)
	for i := range 16 {
		n := strconv.Itoa(i + 1)
		m[n] = n
	}
	return m
}()

// duckstationPad is pad 1 on Steam's virtual gamepad, as DuckStation's automatic mapping binds an SDL gamepad
// (SDLInputSource::GetGenericBindingMapping): by SDL player index, which is Steam's pad in a game Steam launched.
var duckstationPad = map[string]string{
	"Type": "AnalogController",
	"Up":   "SDL-0/DPadUp", "Down": "SDL-0/DPadDown", "Left": "SDL-0/DPadLeft", "Right": "SDL-0/DPadRight",
	"Cross": "SDL-0/A", "Circle": "SDL-0/B", "Square": "SDL-0/X", "Triangle": "SDL-0/Y",
	"Select": "SDL-0/Back", "Start": "SDL-0/Start", "Analog": "SDL-0/Guide",
	"L1": "SDL-0/LeftShoulder", "R1": "SDL-0/RightShoulder", "L2": "SDL-0/+LeftTrigger", "R2": "SDL-0/+RightTrigger",
	"L3": "SDL-0/LeftStick", "R3": "SDL-0/RightStick",
	"LUp": "SDL-0/-LeftY", "LDown": "SDL-0/+LeftY", "LLeft": "SDL-0/-LeftX", "LRight": "SDL-0/+LeftX",
	"RUp": "SDL-0/-RightY", "RDown": "SDL-0/+RightY", "RLeft": "SDL-0/-RightX", "RRight": "SDL-0/+RightX",
	"LargeMotor": "SDL-0/LargeMotor", "SmallMotor": "SDL-0/SmallMotor",
}

// duckstationAspectRatios are aspect_ratio's values as DuckStation names them (Settings::ParseDisplayAspectRatio).
var duckstationAspectRatios = map[string]string{
	"auto": "Auto (Game Native)", "4:3": "4:3", "16:9": "16:9", "stretch": "Stretch To Fill",
}

// Settings: player 1's pad and VSync, for DuckStation; the internal resolution, the aspect ratio and the widescreen
// hack, also for a game (gamesettings/<serial>.ini).
func (DuckStation) Settings() []config.Setting {
	scale := vocabulary(config.RenderScale)
	scale.Default = "1"
	scale.Options = slices.DeleteFunc(slices.Clone(scale.Options), func(o string) bool {
		_, ok := duckstationScales[o]
		return !ok
	})
	ratio := vocabulary(config.AspectRatio)
	ratio.Default = "auto"
	widescreen := vocabulary(config.Widescreen)
	widescreen.Default = "off"
	vsync := vocabulary(config.VSync)
	vsync.Default = "off"
	return []config.Setting{
		{Spec: vocabulary(config.Controller), Native: "settings.ini [Pad1]"},
		{Spec: scale, Native: "settings.ini [GPU] ResolutionScale"},
		{Spec: ratio, Native: "settings.ini [Display] AspectRatio"},
		{Spec: widescreen, Native: "settings.ini [GPU] WidescreenHack"},
		{Spec: vsync, Native: "settings.ini [Display] VSync"},
	}
}

// psxSerial is how a PlayStation game is named in its identity and its settings file ("SCUS-94426").
var psxSerial = regexp.MustCompile(`^[A-Z]{4}-\d{5}$`)

// duckstationFile returns settings.ini, or the file of game ("psx:SCUS-94426") when it is not "".
func duckstationFile(home Home, game string) (string, error) {
	if game == "" {
		return duckstationINI(home), nil
	}
	serial, ok := strings.CutPrefix(game, string(systems.PSXID)+":")
	if !ok || !psxSerial.MatchString(serial) {
		return "", fmt.Errorf("duckstation: %q is not a PlayStation game", game)
	}
	return filepath.Join(duckstationRoot(home), "gamesettings", serial+".ini"), nil
}

// ReadSettings reads settings.ini, or a game's file, which holds only what the game sets over DuckStation's.
func (DuckStation) ReadSettings(home Home, at Place) (map[string]string, error) {
	path, err := duckstationFile(home, at.Game)
	if err != nil {
		return nil, err
	}
	f, err := ini.Load(path)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	if at.Game == "" {
		if cross, _ := f.Get("Pad1", "Cross"); cross == duckstationPad["Cross"] {
			values[config.Controller] = "steam"
		}
		if raw, ok := f.Get("Display", "VSync"); ok {
			readOption(values, config.VSync, raw, onOff)
		}
	}
	if raw, ok := f.Get("GPU", "ResolutionScale"); ok && duckstationScales[raw] != "" {
		values[config.RenderScale] = raw
	} else if ok {
		values[config.StoredKey(config.RenderScale)] = raw
	}
	if raw, ok := f.Get("Display", "AspectRatio"); ok {
		readOption(values, config.AspectRatio, raw, duckstationAspectRatios)
	}
	if raw, ok := f.Get("GPU", "WidescreenHack"); ok {
		readOption(values, config.Widescreen, raw, onOff)
	}
	return values, nil
}

// ApplySettings writes settings.ini, or a game's file; an empty value removes the key, so DuckStation's default
// applies, or for a game DuckStation's value (for the pad, no binding: DuckStation's own keyboard defaults are
// written only when it first runs).
func (DuckStation) ApplySettings(home Home, at Place, values map[string]string) error {
	path, err := duckstationFile(home, at.Game)
	if err != nil {
		return err
	}
	f, err := ini.Load(path)
	if err != nil {
		return err
	}
	if pad, ok := values[config.Controller]; ok && at.Game == "" {
		f.Clear("Pad1") // player 1 is armcade's: no stale binding
		if pad != "" {
			for _, key := range slices.Sorted(maps.Keys(duckstationPad)) {
				f.Set("Pad1", key, duckstationPad[key])
			}
		}
	}
	if scale, ok := values[config.RenderScale]; ok {
		setOrDelete(f, "GPU", "ResolutionScale", scale)
	}
	if ratio, ok := values[config.AspectRatio]; ok {
		setOrDelete(f, "Display", "AspectRatio", duckstationAspectRatios[ratio])
	}
	if wide, ok := values[config.Widescreen]; ok {
		setOrDelete(f, "GPU", "WidescreenHack", onOff[wide])
	}
	if vsync, ok := values[config.VSync]; ok && at.Game == "" {
		setOrDelete(f, "Display", "VSync", onOff[vsync])
	}
	return f.Save()
}

// duckstationTokenKey returns the key DuckStation encrypts user's RetroAchievements token with: the SHA-256 of the
// machine's ID file and the user, hashed 100 times more (src/core/achievements.cpp, GetLoginEncryptionKey). A
// token is therefore readable on this machine only.
func duckstationTokenKey(home Home, user string) ([sha256.Size]byte, error) {
	path := cmp.Or(home.MachineID, "/etc/machine-id")
	id, err := os.ReadFile(path)
	if err != nil {
		return [sha256.Size]byte{}, fmt.Errorf("duckstation: the machine ID its token is encrypted with: %w", err)
	}
	key := sha256.Sum256(append(id, user...))
	for range 100 {
		key = sha256.Sum256(key[:])
	}
	return key, nil
}

// duckstationTokenCipher returns the AES-128 block and the CBC vector of key: its first and second halves.
func duckstationTokenCipher(key [sha256.Size]byte) (cipher.Block, []byte) {
	block, _ := aes.NewCipher(key[:aes.BlockSize]) // a 16-byte key is always valid
	return block, key[aes.BlockSize:]
}

// encryptDuckStationToken returns token as DuckStation stores it: padded with zeros, AES-128-CBC, base64.
func encryptDuckStationToken(key [sha256.Size]byte, token string) string {
	data := make([]byte, (len(token)+aes.BlockSize-1)/aes.BlockSize*aes.BlockSize)
	copy(data, token)
	block, iv := duckstationTokenCipher(key)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(data, data)
	return base64.StdEncoding.EncodeToString(data)
}

// decryptDuckStationToken returns the token stored holds, or "" when it is not one DuckStation would read.
func decryptDuckStationToken(key [sha256.Size]byte, stored string) string {
	data, err := base64.StdEncoding.DecodeString(stored)
	if err != nil || len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return ""
	}
	block, iv := duckstationTokenCipher(key)
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(data, data)
	if end := bytes.IndexByte(data, 0); end >= 0 {
		data = data[:end]
	}
	return string(data)
}

// SetAchievements writes the account into settings.ini: [Cheevos] Username, Enabled and Token, encrypted as
// DuckStation does. Hardcore ([Cheevos] ChallengeMode) is left as it is.
func (DuckStation) SetAchievements(home Home, a Achievements) error {
	var token string
	if a.User != "" {
		key, err := duckstationTokenKey(home, a.User)
		if err != nil {
			return err
		}
		token = encryptDuckStationToken(key, a.Token)
	}
	f, err := ini.Load(duckstationINI(home))
	if err != nil {
		return err
	}
	if a.User == "" {
		f.Delete("Cheevos", "Username", "Token", "AvatarURL", "LoginTimestamp")
		f.Set("Cheevos", "Enabled", "false")
	} else {
		f.Set("Cheevos", "Username", a.User)
		f.Set("Cheevos", "Token", token)
		f.Set("Cheevos", "Enabled", "true")
	}
	return f.Save()
}

// ReadAchievements reads the account from settings.ini, decrypting its token.
func (DuckStation) ReadAchievements(home Home) (AchievementsState, error) {
	f, err := ini.Load(duckstationINI(home))
	if err != nil {
		return AchievementsState{}, err
	}
	var s AchievementsState
	s.Account.User, _ = f.Get("Cheevos", "Username")
	if stored, _ := f.Get("Cheevos", "Token"); s.Account.User != "" && stored != "" {
		key, err := duckstationTokenKey(home, s.Account.User)
		if err != nil {
			return AchievementsState{}, err
		}
		s.Account.Token = decryptDuckStationToken(key, stored)
	}
	enabled, _ := f.Get("Cheevos", "Enabled")
	hardcore, _ := f.Get("Cheevos", "ChallengeMode")
	s.Enabled, s.Hardcore = strings.EqualFold(enabled, "true"), strings.EqualFold(hardcore, "true")
	return s, nil
}

// AddGameDirs: settings.ini's [GameList] RecursivePaths (see addRecursivePaths).
func (DuckStation) AddGameDirs(home Home, dirs []string) error {
	return addRecursivePaths(duckstationINI(home), dirs)
}
