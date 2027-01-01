package emulators

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// PeanutsNative is the Nintendo Switch host Peanuts Native (https://github.com/igawa6/peanuts-native), a fork of
// Banana Native with more Switch games and none of the Switch 2, as the AppImage of
// https://github.com/armcade-dev/peanuts-native-linux: Banana Native's launcher (bananaProgram), with folders of its
// own, as neither plays the packs of the other.
type PeanutsNative struct{}

var peanutsNative = bananaProgram{id: "peanuts-native", name: "Peanuts Native", folder: "peanutsnative",
	games: "PeanutsNative", systems: []systems.ID{systems.SwitchID}, carriesPacker: true,
	formats:    []systems.Format{systems.FormatNUP, systems.FormatNSP, systems.FormatNSZ, systems.FormatXCI, systems.FormatXCZ},
	packerMark: "/peanutsnative/packer/src/scripts/", more: peanutsOptions}

// peanutsFixFlashing is the Android app's "Fix flashing": its launcher has Turnip empty the GPU's caches after every draw.
const peanutsFixFlashing = "fix_flashing"

// peanutsOptions: 2 is the Android app's value of its "Background pipelines", two threads.
var peanutsOptions = []bananaOption{
	{setting: config.AsyncShaders, name: "DM_VK_PSO_ASYNC", values: map[string]string{"on": "2", "off": "0"}, def: "on"},
	{setting: peanutsFixFlashing, name: "DM_VK_TU_FLUSHALL", values: map[string]string{"on": "1", "off": "0"}, def: "off",
		own: &config.Spec{
			Key: peanutsFixFlashing, Kind: config.KindEnum, Scopes: []config.Scope{config.ScopeEmulator, config.ScopeGame},
			Options: []string{"on", "off"},
			Help:    "for a game whose picture flashes white, black or green; slower, so best set for that game alone",
		}},
}

// peanutsGames are the games whose profile in the AppImage (game.tsv, recommend pso_async=off) turns background
// shaders off, as they draw wrong with them: its launcher does so unless the game's own file says otherwise.
var peanutsGames = map[string]map[string]string{
	"switch:0100149019460000": {config.AsyncShaders: "off"}, // Master Detective Archives: RAIN CODE
	"switch:01003DC0144B6000": {config.AsyncShaders: "off"}, // Outer Wilds
	"switch:01007C600EB42000": {config.AsyncShaders: "off"}, // No More Heroes 3
	"switch:0100C8E01DD16000": {config.AsyncShaders: "off"}, // Europa
	"switch:0100CC80140F8000": {config.AsyncShaders: "off"}, // TRIANGLE STRATEGY
}

func (PeanutsNative) ID() string                      { return peanutsNative.ID() }
func (PeanutsNative) Name() string                    { return peanutsNative.Name() }
func (PeanutsNative) Systems() []systems.ID           { return peanutsNative.Systems() }
func (PeanutsNative) Formats() []systems.Format       { return peanutsNative.Formats() }
func (PeanutsNative) Command(r LaunchRequest) Command { return peanutsNative.Command(r) }
func (PeanutsNative) Rival(args []string) bool        { return peanutsNative.Rival(args) }
func (PeanutsNative) Settings() []config.Setting      { return peanutsNative.Settings() }

// GameDefaults are applied by the launcher, not by Command.
func (PeanutsNative) GameDefaults(game string) map[string]string { return peanutsGames[game] }
func (PeanutsNative) SupportsGame(game systems.File, exe string) bool {
	return peanutsNative.SupportsGame(game, exe)
}
func (PeanutsNative) GameProblems(ctx context.Context, game systems.File, home Home, exe string) ([]*errs.Error, error) {
	return peanutsNative.GameProblems(ctx, game, home, exe)
}
func (PeanutsNative) Prepared(home Home, game systems.File) string {
	return peanutsNative.Prepared(home, game)
}
func (PeanutsNative) GeneratedFiles(home Home, game systems.File) []string {
	return peanutsNative.GeneratedFiles(home, game)
}
func (PeanutsNative) Preparation(r PrepareRequest) (Preparation, error) {
	return peanutsNative.Preparation(r)
}
func (PeanutsNative) ReadSettings(home Home, at Place) (map[string]string, error) {
	return peanutsNative.ReadSettings(home, at)
}

// ImportsExtras: of a package or a card. A NUP file is played as it is.
func (PeanutsNative) ImportsExtras(game systems.File) bool { return peanutsNative.imports(game.Format) }
func (PeanutsNative) SystemFiles() []SystemFile            { return peanutsNative.SystemFiles() }
func (PeanutsNative) InstalledSystemFiles(home Home) (map[string]string, error) {
	return peanutsNative.InstalledSystemFiles(home)
}
func (PeanutsNative) InstallSystemFile(home Home, key, path string) error {
	return peanutsNative.InstallSystemFile(home, key, path)
}
func (PeanutsNative) ApplySettings(home Home, at Place, values map[string]string) error {
	return peanutsNative.ApplySettings(home, at, values)
}

// gameVersion is a version of a game a build takes: its number, that of the update a file holds (0 without one),
// and the one the game shows ("2.1.0"), "v<number>" when it is not known.
type gameVersion struct {
	number int
	name   string
}

// gameVersions are the versions of the title id that the build exe belongs to takes, from its games.tsv: title ID,
// version numbers and the names of each, both by commas, and the game's name. None when the file or the title is not
// there, or its row does not read: then the version is not judged, and preparing tells.
func (b bananaProgram) gameVersions(exe, id string) []gameVersion {
	rows, _ := bananaRows(filepath.Join(filepath.Dir(exe), "usr", "share", b.folder, "games.tsv"), "\t")
	numbers, rest, _ := strings.Cut(rows[id], "\t")
	names, _, _ := strings.Cut(rest, "\t")
	shown := strings.Split(names, ",")
	var versions []gameVersion
	for i, text := range strings.Split(numbers, ",") {
		number, err := strconv.Atoi(text)
		if err != nil {
			return nil
		}
		v := gameVersion{number, "v" + text}
		if i < len(shown) && shown[i] != "" && shown[i] != "?" {
			v.name = shown[i]
		}
		versions = append(versions, v)
	}
	return versions
}

// versionUnsupported is the error of a game file whose version the build exe belongs to does not take; nil when it
// takes it, or cannot tell: the code of a game is rewritten by rules made for each version. A package does not tell its
// own: preparing does (bananaLogVersion).
func (b bananaProgram) versionUnsupported(game systems.File, exe, id string) *errs.Error {
	if !b.carriesPacker || game.Version == nil {
		return nil
	}
	versions, held := b.gameVersions(exe, id), bananaVersion(game)
	if len(versions) == 0 || runsVersion(versions, held) {
		return nil
	}
	return b.versionError(game.Path, id, held, versions)
}

func runsVersion(versions []gameVersion, number int) bool {
	return slices.ContainsFunc(versions, func(v gameVersion) bool { return v.number == number })
}

func (b bananaProgram) versionError(path, id string, held int, versions []gameVersion) *errs.Error {
	names := make([]string, len(versions))
	for i, v := range versions {
		names[i] = v.name
	}
	return errs.New(errs.CodeGameVersionUnsupported,
		errs.Params{"path": path, "title_id": id, "version": held, "versions": names},
		fmt.Sprintf("the installed %s runs version %s of this game, not v%d: %s", b.name, strings.Join(names, " or "),
			held, path))
}
