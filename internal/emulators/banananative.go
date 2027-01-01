package emulators

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/nup"
	"github.com/armcade-dev/armcade/internal/systems"
)

// BananaNative is the Nintendo Switch and Switch 2 host Banana Native, as the AppImage of
// https://git.eden-emu.dev/endSly/BananaNative-AppImage. It runs no game as it comes: a game is prepared once, on the
// device, into a pack (rewritten code and translated shaders), and a build runs only the games it has a host for.
type BananaNative struct{}

// bananaProgram is a program this package runs as Banana Native: itself, or a fork whose AppImage has its launcher.
type bananaProgram struct {
	id, name string
	folder   string // its settings, its data and its files in the AppImage: ~/.config, ~/.local/share, usr/share
	games    string // in ~/Games, where its packs are
	systems  []systems.ID
	// formats are the files it takes. One that is not a NUP file is a package or a card, which its AppImage imports: it
	// makes a NUP file of it, with the user's prod.keys, when it prepares the game (packages).
	formats []systems.Format
	// consoleFiles: the launcher also reads a settings file of each console (<system>.env).
	consoleFiles bool
	// carriesPacker: the AppImage has all that preparing needs, and lists the versions of each game it takes
	// (gameVersions). Otherwise its first prepare downloads tools, and a game's version is not told.
	carriesPacker bool
	// packerMark is what the command line of its packer, of any build, has in it (Rival).
	packerMark string
	more       []bananaOption // its settings besides bananaOptions
}

var bananaNative = bananaProgram{id: "banana-native", name: "Banana Native", folder: "banananative",
	games: "BananaNative", systems: []systems.ID{systems.SwitchID, systems.Switch2ID},
	formats: []systems.Format{systems.FormatNUP}, consoleFiles: true,
	// as its launcher looks for one running (pgrep -f) before it starts another
	packerMark: "scripts/pack_android.py"}

func (BananaNative) ID() string                      { return bananaNative.ID() }
func (BananaNative) Name() string                    { return bananaNative.Name() }
func (BananaNative) Systems() []systems.ID           { return bananaNative.Systems() }
func (BananaNative) Formats() []systems.Format       { return bananaNative.Formats() }
func (BananaNative) Command(r LaunchRequest) Command { return bananaNative.Command(r) }
func (BananaNative) Rival(args []string) bool        { return bananaNative.Rival(args) }
func (BananaNative) Settings() []config.Setting      { return bananaNative.Settings() }
func (BananaNative) SupportsGame(game systems.File, exe string) bool {
	return bananaNative.SupportsGame(game, exe)
}
func (BananaNative) GameProblems(ctx context.Context, game systems.File, home Home, exe string) ([]*errs.Error, error) {
	return bananaNative.GameProblems(ctx, game, home, exe)
}
func (BananaNative) Prepared(home Home, game systems.File) string {
	return bananaNative.Prepared(home, game)
}
func (BananaNative) GeneratedFiles(home Home, game systems.File) []string {
	return bananaNative.GeneratedFiles(home, game)
}
func (BananaNative) Preparation(r PrepareRequest) (Preparation, error) {
	return bananaNative.Preparation(r)
}
func (BananaNative) ReadSettings(home Home, at Place) (map[string]string, error) {
	return bananaNative.ReadSettings(home, at)
}
func (BananaNative) ApplySettings(home Home, at Place, values map[string]string) error {
	return bananaNative.ApplySettings(home, at, values)
}

func (b bananaProgram) ID() string { return b.id }

func (b bananaProgram) Name() string { return b.name }

func (b bananaProgram) Systems() []systems.ID { return slices.Clone(b.systems) }

func (b bananaProgram) Formats() []systems.Format { return slices.Clone(b.formats) }

// pack is the pack of the game with identity ("switch2:0400…"), and the game's title ID: the folder the
// AppImage prepares it into, ~/Games/<games>/packs/<TITLE ID>. It is the only place armcade looks for a pack:
// one the AppImage's own picker finds elsewhere (removable media, a folder added by hand) is not seen. A game
// without identity has none: the title ID is then "".
func (b bananaProgram) pack(home Home, identity string) (pack, titleID string) {
	_, titleID, _ = systems.SplitIdentity(identity)
	return filepath.Join(home.User, "Games", b.games, "packs", titleID), titleID
}

// bananaEnv is what the AppImage's AppRun reads of the AppImage runtime, which does not start it when it runs
// extracted: where its files are, and what to start again (it writes it into the menu entries it makes). Set so the
// ones of an AppImage armcade may be started from never reach it.
func bananaEnv(r LaunchRequest) []string {
	return []string{"APPDIR=" + filepath.Dir(r.Executable), "APPIMAGE=" + r.Executable}
}

// Command starts the game on its pack, with the game file: the AppImage picks the host by the title ID the pack
// names, and reads its settings itself. A package or a card is not given: the AppImage knows the NUP file it made of it
// (importedFile). GameProblems stops a game without either before.
func (b bananaProgram) Command(r LaunchRequest) Command {
	pack, _ := b.pack(r.Home, r.Identity)
	args := []string{r.Executable, pack}
	if !b.imports(r.Format) {
		args = append(args, r.Game)
	}
	return Command{Args: args, Env: bananaEnv(r)}
}

// Banana Native is not Openable: with no game its launcher asks for one, and for the folders of its packs, with
// zenity dialogs no pad answers.

// GameProblems: game_not_prepared for a game whose pack (pack) is not complete (pack.tsv is written last), is
// not this game's (its title_id is missing or another's), was made from an older version of the game than the file's
// newest update, or holds shaders of another version than the installed build plays (stale); game_unsupported
// when the installed build has no host it can run for the title the pack names, which is how the AppImage picks one,
// not by the folder's name. Without a pack of its own, the host asked for is the game's: preparing it for a build
// that cannot run it is no use.
func (b bananaProgram) GameProblems(_ context.Context, game systems.File, home Home, exe string) ([]*errs.Error, error) {
	pack, id := b.pack(home, game.Identity)
	rows, found := bananaRows(filepath.Join(pack, "pack.tsv"), "\t")
	notPrepared := func(why string) *errs.Error {
		return errs.New(errs.CodeGameNotPrepared, errs.Params{"path": game.Path, "pack": pack}, why+": "+game.Path)
	}
	var problems []*errs.Error
	packed := rows["title_id"]
	switch {
	case !found:
		problems = append(problems, notPrepared("the game is not prepared for "+b.name+" (no pack.tsv in "+pack+")"))
	case id == "" || !strings.EqualFold(packed, id):
		problems = append(problems,
			notPrepared(fmt.Sprintf("the pack in %s is not this game's (its pack.tsv names title_id %q)", pack, packed)))
	default:
		id = packed // as the pack writes it: the host's name is taken from there
		if stale := b.stale(rows, game, exe); stale != "" {
			problems = append(problems, notPrepared("the pack in "+pack+" is out of date ("+stale+")"))
		} else if b.imports(game.Format) && !isFile(b.importedFile(home, id)) {
			problems = append(problems, notPrepared("the game file made with the pack in "+pack+" is not there"))
		}
	}
	if len(problems) > 0 { // preparing it is what needs the keys
		if missing := b.keysMissing(game, home); missing != nil {
			problems = append([]*errs.Error{missing}, problems...)
		}
	}
	if exe == "" || id == "" {
		return problems, nil
	}
	if wrong := b.versionUnsupported(game, exe, id); wrong != nil {
		return []*errs.Error{wrong}, nil // preparing it is no use
	}
	if !bananaHost(exe, id) {
		problems = append(problems, b.unsupported(game.Path, id))
	}
	return problems, nil
}

// bananaShaders finds the version of the shader library a pack holds in its pack.tsv's shaders row
// ("shaders/v-20511c5d0b50/dmsh_vk.lib").
var bananaShaders = regexp.MustCompile(`(?:^|/)v-([0-9a-f]+)/`)

// bananaVersion is the version the packer writes for game's file: its newest update's, 0 without one, whatever
// version its base carries. A file that cannot be read keeps the version it was recognised with.
func bananaVersion(game systems.File) int {
	f, err := os.Open(game.Path)
	if err != nil {
		return *game.Version
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return *game.Version
	}
	packages, err := nup.Read(f, info.Size())
	if err != nil {
		return *game.Version
	}
	var version uint32
	for _, p := range packages {
		if p.Kind == nup.KindUpdate {
			version = max(version, p.Version)
		}
	}
	return int(version)
}

// stale says why a pack, by its pack.tsv's rows, is out of date for the game and for the build installed at
// exe ("" for none, which is not judged), or "" when it is not. A pack is made from one version of the game (its
// version row, as bananaVersion reads it from a file) and with the shaders of one version of the translator (its
// shaders row), which a build plays only when it is its own (the chain row of its usr/share/<folder>/source).
// Only what both sides name is compared, and a pack of a newer version than that is none out of date: the packer
// also takes the updates in the files beside the game's. The AppImage's launcher also keeps a library of an older
// version it knows to look the same; armcade asks to prepare again instead, which costs minutes and is always right.
func (b bananaProgram) stale(pack map[string]string, game systems.File, exe string) string {
	if made, err := strconv.Atoi(pack["version"]); err == nil && game.Version != nil && made < *game.Version {
		if held := bananaVersion(game); made < held {
			return fmt.Sprintf("made from version %d of the game, the file holds %d", made, held)
		}
	}
	shaders := bananaShaders.FindStringSubmatch(pack["shaders"])
	if exe == "" || shaders == nil {
		return ""
	}
	source, _ := bananaRows(filepath.Join(filepath.Dir(exe), "usr", "share", b.folder, "source"), " ")
	if chain := source["chain"]; chain != "" && chain != shaders[1] {
		return "its shaders are version " + shaders[1] + ", the installed " + b.name + " plays " + chain
	}
	return ""
}

// bananaRows reads a file of rows of a key, sep and a value (a pack's pack.tsv, an AppImage's source): each key's
// first value. found is false when the file cannot be read, there or not: a pack whose pack.tsv is out of reach is
// no pack to run, and that is a problem of its game alone, never an error that ends the listing it is asked in.
func bananaRows(path, sep string) (rows map[string]string, found bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	rows = map[string]string{}
	for line := range strings.Lines(string(data)) {
		key, value, ok := strings.Cut(strings.TrimRight(line, "\r\n"), sep)
		if _, seen := rows[key]; ok && !seen {
			rows[key] = value
		}
	}
	return rows, true
}
