// Package emulators holds one adapter per emulator and the store of installed emulator builds.
package emulators

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/switchfs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Emulator is the adapter for one emulator program, shared by all its builds (see Build): what it runs, how to
// start it, and, through the interfaces it also implements, its settings and system files.
type Emulator interface {
	ID() string // "eden"
	Name() string
	Systems() []systems.ID
	// Command returns how to start a game. Pure: no I/O.
	Command(r LaunchRequest) Command
}

// FileGenerator is an emulator that makes files of its own from a game and can make them again: a prepared game's
// pack, with what its tool keeps to make the next one sooner. They are no part of the game, but go with it: games
// show lists them, games remove deletes them.
type FileGenerator interface {
	// GeneratedFiles returns where the files and folders it makes from game are, there or not; none for a game it
	// cannot tell apart from another (no identity) or does not read.
	GeneratedFiles(home Home, game systems.File) []string
}

// Openable is an emulator whose own interface a controller can drive, so it is opened with no game (emulators
// open): every one but Banana Native, whose launcher asks with dialogs no pad answers.
type Openable interface {
	// OpenCommand returns how to start the emulator's own interface, with no game (the request's Game and Core are
	// empty): where the user sets what armcade offers no setting for. Pure: no I/O.
	OpenCommand(r LaunchRequest) Command
}

// FormatReader is an emulator that reads only some of its systems' file formats. None declared: every format.
type FormatReader interface {
	Formats() []systems.Format
}

// GameChecker is an emulator a game needs something of its own for, besides its system's files (Banana Native: the
// game prepared on the device, and a host for it in the build).
type GameChecker interface {
	// GameProblems returns what stops game from running, reading home and the installed build exe is of; empty when
	// nothing does. exe is "" while the build is not installed: only what does not need it is reported. It only
	// reads.
	GameProblems(ctx context.Context, game systems.File, home Home, exe string) ([]*errs.Error, error)
}

// GameSupporter is an emulator that runs some games only and knows which (Banana Native: those it has a host for): a
// game it does not run goes to another emulator (choices.Store), unless it was chosen for that game.
type GameSupporter interface {
	// SupportsGame reports whether the installed build exe is of runs game. In doubt (a game not identified) it
	// does: GameProblems tells. It only reads, and little: a listing asks it of every game.
	SupportsGame(game systems.File, exe string) bool
}

// SaveCarrier is an emulator that names a game's save after the file it is given, so a multi-disc game's has one
// name played as its playlist and another as its first disc alone. CarrySave copies the save of other (the first
// disc of the set game is, or the set of the first disc it is: systems.SetTwin) to game's name when game has none,
// so the game keeps its memory card when it becomes one game and when it stops being so. The original stays.
type SaveCarrier interface {
	CarrySave(home Home, game, other string) error
}

// Preparer is an emulator whose config is written before each run (not to be confused with GamePreparer, which
// makes a game runnable, once): the keys that keep its dialogs, which no pad can answer (a first-run wizard, a
// confirmation to quit), from popping up over a game Steam launched; or files it reads the game's content from
// (PPSSPP's links to DLC). Prepare writes them while the emulator is not
// running, and only what changed.
type Preparer interface {
	Prepare(home Home) error
}

// GameDirs is an emulator whose own interface lists the games in folders kept in its config: opened with the
// library's, it shows the games armcade runs.
type GameDirs interface {
	// AddGameDirs adds dirs to the folders the emulator lists games from, after the user's, each once. It never
	// removes one: the list is the user's as much as armcade's.
	AddGameDirs(home Home, dirs []string) error
}

// GamePreparer is an emulator whose games must be prepared once before they run (Banana Native: a game's pack,
// made on the device from its file). Until then its GameChecker reports game_not_prepared. It only describes the
// work: package run executes it.
type GamePreparer interface {
	// Preparation describes how r's game is prepared, or says why it cannot be (game_unidentified,
	// game_name_invalid, game_unsupported). It starts nothing.
	Preparation(r PrepareRequest) (Preparation, error)
	// Prepared returns where game is once prepared: its pack's folder.
	Prepared(home Home, game systems.File) string
	// Rival reports whether a command line is a run of the tool that prepares, of any build: with armcade's own
	// stopped, one started outside armcade, which makes the same files (Preparation.Rival).
	Rival(args []string) bool
}

// ExtrasImporter is an emulator with no updates folder of its own that prepares some games with the updates and DLC
// found for them (PrepareRequest.Extras): those beside the game and in the updates folders of its system's other
// emulators.
type ExtrasImporter interface {
	ImportsExtras(game systems.File) bool
}

// PrepareRequest is everything an adapter may need to describe a game's preparation.
type PrepareRequest struct {
	Executable string       // what runs the installed build (LaunchRequest.Executable)
	Game       systems.File // the game, recognised
	Home       Home         // where the emulator keeps its files
	Environ    []string     // the environment the adapter's tool starts from
	// Extras finds the game's updates and DLC in other files, each with its Version when its content or its name tells
	// it: looked for only when an adapter asks, as it opens the files beside the game. Nil for none.
	Extras func() ([]systems.File, error)
}

// Preparation is one run of an emulator's own tool that prepares a game, for run.Executor to execute.
type Preparation struct {
	Command              // Args, and Env: the tool's whole environment
	Name     string      // the emulator's, for messages
	Log      string      // the file the tool writes its progress to
	Logged   PrepareStep // the step it is at when its log starts
	Unlogged PrepareStep // the step it is at when it prints before its log starts ("" for none)
	PrepareFiles
	Room int64  // bytes needed free where Final goes
	Home string // the user's folder, which disk_low names
	// Conflicts tells a running executable the tool cannot run beside (game_running); nil for none.
	Conflicts func(exe string) bool
	// Rival tells, by its command line, a run of the tool that armcade did not start, which writes the same files
	// (prepare_busy, and none of them touched); nil for none.
	Rival func(args []string) bool
	// Progress returns a reader of the log's lines for this run: each line gives the progress it tells, if any.
	Progress func() func(line string) (PrepareProgress, bool)
	// Result is the error of the run that ended, nil for a game prepared: it may read the tool's files.
	Result func(PrepareOutcome) *errs.Error
}

// PrepareFiles is what a preparation's tool writes and how it puts it in place: what is needed to tidy up after one
// that stopped half way, even by another armcade later.
//
// The tool makes the new pack in a folder of its own beside Final, a stage: `lock`, which it holds locked (flock)
// for as long as it runs; `pack`, the new one; `old`, the Final there was, from when it makes room until everything
// in it that is not the tool's is in the new one; `done`, the same after that.
type PrepareFiles struct {
	Final  string `json:"final"`  // the pack
	Stages string `json:"stages"` // what the paths of its stages start with (<packs>/.<title ID>-prepare-)
}

// StageDirs returns the stages that are there.
func (f PrepareFiles) StageDirs() []string {
	if f.Stages == "" {
		return nil
	}
	dir, name := filepath.Split(f.Stages)
	entries, _ := os.ReadDir(dir) // no folder: no stages
	var found []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), name) {
			found = append(found, filepath.Join(dir, e.Name()))
		}
	}
	return found
}

// PrepareOutcome is how a preparation's tool ended.
type PrepareOutcome struct {
	Exit    error  // of the tool; nil for 0
	Logged  bool   // it wrote its log
	Printed bool   // it printed before that
	Stderr  string // the end of what it wrote there
}

// PrepareStep is what preparing a game is doing.
type PrepareStep string

// The steps of preparing a game, in order.
const (
	PrepareStepTools   PrepareStep = "tools"   // getting what preparing needs, on first use; no fraction
	PrepareStepImport  PrepareStep = "import"  // making the file the tool reads from a package or a card
	PrepareStepCode    PrepareStep = "code"    // rewriting the game's code
	PrepareStepExtract PrepareStep = "extract" // finding the shaders among the game's files
	PrepareStepShaders PrepareStep = "shaders" // translating them: most of the time
)

// prepareSteps are the steps in the order they happen.
var prepareSteps = []PrepareStep{PrepareStepTools, PrepareStepImport, PrepareStepCode, PrepareStepExtract, PrepareStepShaders}

// Before reports whether s comes before other.
func (s PrepareStep) Before(other PrepareStep) bool {
	return slices.Index(prepareSteps, s) < slices.Index(prepareSteps, other)
}

// PrepareProgress is how far preparing a game is: a step and how much of it is done, 0 to 1 (0 when unknown).
type PrepareProgress struct {
	Step     PrepareStep
	Fraction float64
}

// InstallDefaulter is an emulator whose first install brings settings of armcade's choosing (Azahar renders at 3x).
type InstallDefaulter interface {
	// InstallDefaults returns setting → value, for the emulator's scope, leaving out those the user chose in the
	// emulator's config: only keys it lacks or holds at the emulator's default.
	InstallDefaults(home Home) (map[string]string, error)
}

// AchievementsUser is an emulator that signs in to RetroAchievements with the account armcade holds, which it
// writes into the emulator's config. The emulator submits achievements itself, under its own name: armcade only
// gives it the account.
type AchievementsUser interface {
	// SetAchievements signs the emulator in with a, enabling achievements; a zero a signs it out and disables them.
	SetAchievements(home Home, a Achievements) error
	// ReadAchievements returns the account the emulator holds and whether achievements and hardcore are on.
	ReadAchievements(home Home) (AchievementsState, error)
}

// Achievements is a RetroAchievements account: a user and its login token.
type Achievements struct{ User, Token string }

// AchievementsState is what an emulator holds of RetroAchievements.
type AchievementsState struct {
	Account  Achievements
	Enabled  bool
	Hardcore bool // hardcore mode, the emulator's own choice: armcade does not change it
}

// BIOSBooter is an emulator that boots a console's BIOS without a game: its own menu, where the console's settings
// are changed. The request's Game is empty.
type BIOSBooter interface {
	BIOSCommand(r LaunchRequest) Command
}

// GameDefaulter is an emulator some games run on with settings other than the emulator's, unless the game's own config
// sets them: Command passes them on the command line, as they are not the user's to find in it, unless its launcher
// knows them itself.
type GameDefaulter interface {
	GameDefaults(game string) map[string]string // game is its identity
}

// LaunchRequest is everything an adapter may need to build its command; new needs (settings, device info) are
// new fields, not new parameters.
type LaunchRequest struct {
	Executable string         // the emulator's AppImage; for a Flatpak build the flatpak command, which Build.Wrap replaces
	Game       string         // absolute path of the game file
	Format     systems.Format // the game file's (systems.File); "" for a system that gives none
	Identity   string         // the game's identity (systems.File): "switch:0100152000022000"; "" when unreadable
	Arch       platform.Arch
	Core       string // a frontend's: the file of the libretro core it loads
	Marker     string // a folder game's: the file in it that says what it is, as named on disk (systems.File)
	Home       Home   // where the emulator keeps its files
	// UIScale is how many of the screen's pixels a pixel of the emulator's own interface should take (device.Info);
	// 0 or 1 for none. Only for OpenCommand: a game draws to the screen's size.
	UIScale float64
	Environ []string // the environment the emulator inherits, "KEY=value"
	Adreno  uint32   // the chip ID of the device's Adreno GPU (device.Adreno); 0 for none
}

// qtScale returns the environment that makes a Qt interface draw at r's scale. Steam's session gives it no scale:
// on a handheld's dense screen it is too small to read or touch.
func qtScale(r LaunchRequest) []string {
	if r.UIScale <= 1 {
		return nil
	}
	return []string{"QT_SCALE_FACTOR=" + strconv.FormatFloat(r.UIScale, 'g', -1, 64)}
}

// Command is a process to exec.
type Command struct {
	Args []string // Args[0] is the executable; for a Flatpak build Build.Wrap replaces it
	Env  []string // "KEY=value" added to the caller's environment (a Preparation's: the whole environment)
}

// Every adapter implements the interfaces of what it does: a mismatch fails to build, not silently at run time.
var (
	_ Configurable     = Eden{}
	_ FormatReader     = Eden{}
	_ Openable         = Eden{}
	_ Preparer         = Eden{}
	_ SystemFilesUser  = Eden{}
	_ AchievementsUser = Dolphin{}
	_ Configurable     = Dolphin{}
	_ Openable         = Dolphin{}
	_ AchievementsUser = ARMSX2{}
	_ BIOSBooter       = ARMSX2{}
	_ Configurable     = ARMSX2{}
	_ Openable         = ARMSX2{}
	_ Preparer         = ARMSX2{}
	_ SystemFilesUser  = ARMSX2{}
	_ AchievementsUser = PCSX2{}
	_ BIOSBooter       = PCSX2{}
	_ Configurable     = PCSX2{}
	_ GameDirs         = PCSX2{}
	_ Openable         = PCSX2{}
	_ Preparer         = PCSX2{}
	_ SystemFilesUser  = PCSX2{}
	_ AchievementsUser = PPSSPP{}
	_ Configurable     = PPSSPP{}
	_ Openable         = PPSSPP{}
	_ Preparer         = PPSSPP{}
	_ AchievementsUser = DuckStation{}
	_ BIOSBooter       = DuckStation{}
	_ Configurable     = DuckStation{}
	_ Openable         = DuckStation{}
	_ Preparer         = DuckStation{}
	_ SystemFilesUser  = DuckStation{}
	_ Configurable     = RPCS3{}
	_ Openable         = RPCS3{}
	_ Preparer         = RPCS3{}
	_ SystemFileRunner = RPCS3{}
	_ Configurable     = MelonDS{}
	_ Openable         = MelonDS{}
	_ Preparer         = MelonDS{}
	_ Configurable     = Azahar{}
	_ InstallDefaulter = Azahar{}
	_ Openable         = Azahar{}
	_ Preparer         = Azahar{}
	_ AchievementsUser = RetroArch{}
	_ Configurable     = RetroArch{}
	_ CoreFilesUser    = RetroArch{}
	_ Frontend         = RetroArch{}
	_ Openable         = RetroArch{}
	_ Preparer         = RetroArch{}
	_ SaveCarrier      = RetroArch{}
	_ Configurable     = XeniaEdge{}
	_ GameDefaulter    = XeniaEdge{}
	_ Openable         = XeniaEdge{}
	_ Preparer         = XeniaEdge{}
	_ Configurable     = XendroidPlus{}
	_ GameDefaulter    = XendroidPlus{}
	_ GameDefaulter    = PeanutsNative{}
	_ Openable         = XendroidPlus{}
	_ Preparer         = XendroidPlus{}
	_ Configurable     = BananaNative{}
	_ FormatReader     = BananaNative{}
	_ GameChecker      = BananaNative{}
	_ GameSupporter    = BananaNative{}
	_ GamePreparer     = BananaNative{}
	_ Configurable     = PeanutsNative{}
	_ ExtrasImporter   = PeanutsNative{}
	_ FileGenerator    = PeanutsNative{}
	_ FormatReader     = PeanutsNative{}
	_ GameChecker      = PeanutsNative{}
	_ GameSupporter    = PeanutsNative{}
	_ GamePreparer     = PeanutsNative{}
	_ SystemFilesUser  = PeanutsNative{}
)

// All returns every adapter.
func All() []Emulator {
	return []Emulator{Eden{}, Dolphin{}, ARMSX2{}, PCSX2{}, PPSSPP{}, DuckStation{}, RPCS3{}, MelonDS{}, Azahar{},
		XeniaEdge{}, XendroidPlus{}, BananaNative{}, PeanutsNative{}, RetroArch{}}
}

// Find returns the adapter with id.
func Find(id string) (Emulator, bool) {
	for _, e := range All() {
		if e.ID() == id {
			return e, true
		}
	}
	return nil, false
}

// SystemFile is a system file (BIOS, keys, firmware) an emulator reads, named by the key the user installs it with:
// the user says what each file is, so armcade never guesses it from a name or its content.
type SystemFile struct {
	Key      string `json:"key"`
	Required bool   `json:"required"`
	// Set names the files any of which serves ("saturn_bios": a Saturn BIOS of either region): Required of them
	// means that one of the set is, not each. "" for a file on its own.
	Set string `json:"set,omitempty"`
	// Systems are the only ones it is for, of those asked about; empty when it is for all of them.
	Systems []systems.ID `json:"systems,omitempty"`
	Help    string       `json:"help"` // what to give it: a file, a folder, a zip
}

// SystemFilesUser is an emulator that reads system files from folders of its own: armcade copies the user's dumps
// there, so they keep working when the originals move or their card is out.
type SystemFilesUser interface {
	// SystemFiles returns the files it reads.
	SystemFiles() []SystemFile
	// InstalledSystemFiles returns where it reads each installed file, by key.
	InstalledSystemFiles(home Home) (map[string]string, error)
	// InstallSystemFile copies the file or folder at path where it reads key, replacing what is there.
	InstallSystemFile(home Home, key, path string) error
}

// CoreFilesUser is a frontend whose cores read system files from its folders: which a core cannot run without
// depends on the core (SwanStation needs a PlayStation BIOS, PCSX-ReARMed does not) and on the system it runs
// (Genesis Plus GX needs a Mega-CD BIOS for Mega-CD games alone), so none is Required of the frontend itself.
type CoreFilesUser interface {
	SystemFilesUser
	// CoreSystemFiles returns the files core reads for system, Required when it runs none of its games without them;
	// with no system (""), those it reads for any, Required when it runs no game at all without them.
	CoreSystemFiles(core string, system systems.ID) []SystemFile
}

// SystemFileRunner is a SystemFilesUser that installs its files by running itself (RPCS3 installs the PS3 firmware
// it is given): armcade hands it the executable of an installed build instead of calling InstallSystemFile.
type SystemFileRunner interface {
	SystemFilesUser
	InstallSystemFileWith(ctx context.Context, home Home, exe, key, path string) error
}

// SwitchProdKeys is the system file key Switch emulators read prod.keys under.
const SwitchProdKeys = "prod_keys"

// SystemKeys returns the console keys installed for the emulators, so games can be identified by content: the
// Switch header key from the first prod.keys found, looking in homes in order. A missing or unreadable file only
// leaves a key out.
func SystemKeys(homes ...Home) systems.Keys {
	var keys systems.Keys
	for _, home := range homes {
		if k, ok := switchHeaderKey(home); ok {
			keys.SwitchHeader = &k
			return keys
		}
	}
	return keys
}

// switchHeaderKey returns the header key of the first prod.keys the Switch emulators have in home.
func switchHeaderKey(home Home) (switchfs.HeaderKey, bool) {
	for _, e := range All() {
		user, ok := e.(SystemFilesUser)
		if !ok || !slices.Contains(e.Systems(), systems.SwitchID) {
			continue
		}
		installed, err := user.InstalledSystemFiles(home)
		if err != nil || installed[SwitchProdKeys] == "" {
			continue
		}
		data, err := os.ReadFile(installed[SwitchProdKeys])
		if err != nil {
			continue
		}
		if k, ok := switchfs.ParseHeaderKey(data); ok {
			return k, true
		}
	}
	return switchfs.HeaderKey{}, false
}

// MissingSystemFiles returns a system_files_missing problem when installed lacks a file b requires, else nil.
func MissingSystemFiles(b Build, installed map[string]string) *errs.Error {
	user, ok := b.Emulator.(SystemFilesUser)
	if !ok {
		return nil
	}
	return systemFilesMissing(b, "", user.SystemFiles(), installed)
}

// MissingCoreFiles returns a system_files_missing problem, with the core in its params, when installed lacks a
// file b's core requires for system's games (for any game, with no system), else nil.
func MissingCoreFiles(b Build, core string, system systems.ID, installed map[string]string) *errs.Error {
	user, ok := b.Emulator.(CoreFilesUser)
	if !ok || core == "" {
		return nil
	}
	return systemFilesMissing(b, core, user.CoreSystemFiles(core, system), installed)
}

// systemFilesMissing returns the system_files_missing problem of b, or of its core when one is given, for the
// files of files that installed lacks; nil when it lacks none. Its keys are every file missing; one_of, the sets
// among them, one file of each being enough.
func systemFilesMissing(b Build, core string, files []SystemFile, installed map[string]string) *errs.Error {
	keys, oneOf := missingFiles(files, installed)
	if len(keys) == 0 {
		return nil
	}
	e := b.Emulator
	params, who := errs.Params{"emulator": e.ID(), "keys": keys}, e.Name()
	if core != "" {
		params["core"], who = core, e.Name()+"'s core "+core
	}
	if len(oneOf) > 0 {
		params["one_of"] = oneOf
	}
	return problemOf(b, errs.CodeSystemFilesMissing, params,
		fmt.Sprintf("%s needs system files: %s", who, missingText(keys, oneOf)))
}

// missingText lists missing keys for a message: those needed each, then each set's ("keys; one of bios_jp,
// bios_us").
func missingText(keys []string, oneOf [][]string) string {
	each := slices.DeleteFunc(slices.Clone(keys), func(key string) bool {
		return slices.ContainsFunc(oneOf, func(set []string) bool { return slices.Contains(set, key) })
	})
	parts := make([]string, 0, 1+len(oneOf))
	if len(each) > 0 {
		parts = append(parts, strings.Join(each, ", "))
	}
	for _, set := range oneOf {
		parts = append(parts, "one of "+strings.Join(set, ", "))
	}
	return strings.Join(parts, "; ")
}

// MissingKeys returns the keys of the files of files that installed lacks: the required ones that are not there,
// but those of a set (SystemFile.Set) another file of which is.
func MissingKeys(files []SystemFile, installed map[string]string) []string {
	keys, _ := missingFiles(files, installed)
	return keys
}

// missingFiles returns the keys MissingKeys does, and those among them that are sets, each with its keys: one
// file of each is enough.
func missingFiles(files []SystemFile, installed map[string]string) (keys []string, oneOf [][]string) {
	served := make(map[string]bool, len(files)) // the sets with a file installed
	for _, f := range files {
		if f.Set != "" && installed[f.Key] != "" {
			served[f.Set] = true
		}
	}
	at := make(map[string]int, len(files)) // a missing set's place in oneOf
	for _, f := range files {
		if !f.Required || installed[f.Key] != "" || served[f.Set] {
			continue
		}
		keys = append(keys, f.Key)
		if f.Set == "" {
			continue
		}
		i, ok := at[f.Set]
		if !ok {
			i, oneOf = len(oneOf), append(oneOf, nil)
			at[f.Set] = i
		}
		oneOf[i] = append(oneOf[i], f.Key)
	}
	return keys, oneOf
}
