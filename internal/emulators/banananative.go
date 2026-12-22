package emulators

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// BananaNative is the Nintendo Switch and Switch 2 host Banana Native, as the AppImage of
// https://git.eden-emu.dev/endSly/BananaNative-AppImage. It runs no game as it comes: a game is prepared once, on the
// device, into a pack (rewritten code and translated shaders), and a build runs only the games it has a host for.
type BananaNative struct{}

func (BananaNative) ID() string { return "banana-native" }

func (BananaNative) Name() string { return "Banana Native" }

func (BananaNative) Systems() []systems.ID { return []systems.ID{systems.SwitchID, systems.Switch2ID} }

// Formats: NUP files alone.
func (BananaNative) Formats() []systems.Format { return []systems.Format{systems.FormatNUP} }

// bananaPack is the pack of the game with identity ("switch2:0400…"), and the game's title ID: the folder the
// AppImage prepares it into, ~/Games/BananaNative/packs/<TITLE ID>. It is the only place armcade looks for a pack:
// one the AppImage's own picker finds elsewhere (removable media, a folder added by hand) is not seen. A game
// without identity has none: the title ID is then "".
func bananaPack(home Home, identity string) (pack, titleID string) {
	_, titleID, _ = systems.SplitIdentity(identity)
	return filepath.Join(home.User, "Games", "BananaNative", "packs", titleID), titleID
}

// bananaEnv is what the AppImage's AppRun reads of the AppImage runtime, which does not start it when it runs
// extracted: where its files are, and what to start again (it writes it into the menu entries it makes). Set so the
// ones of an AppImage armcade may be started from never reach it.
func bananaEnv(r LaunchRequest) []string {
	return []string{"APPDIR=" + filepath.Dir(r.Executable), "APPIMAGE=" + r.Executable}
}

// Command starts the game on its pack, with the game file: the AppImage picks the host by the title ID the pack
// names. GameProblems stops a game without a pack before.
func (BananaNative) Command(r LaunchRequest) Command {
	pack, _ := bananaPack(r.Home, r.Identity)
	return Command{Args: []string{r.Executable, pack, r.Game}, Env: bananaEnv(r)}
}

// Banana Native is not Openable: with no game its launcher asks for one, and for the folders of its packs, with
// zenity dialogs no pad answers.

// GameProblems: game_not_prepared for a game whose pack (bananaPack) is not complete (pack.tsv is written last),
// is not this game's (its title_id is missing or another's), was made from another version of the game than the
// file holds, or holds shaders of another version than the installed build plays (bananaStale); game_unsupported
// when the installed build has no host it can run for the title the pack names, which is how the AppImage picks
// one, not by the folder's name. Without a pack of its own, the host asked for is the game's: preparing it for a
// build that cannot run it is no use.
func (BananaNative) GameProblems(_ context.Context, game systems.File, home Home, exe string) ([]*errs.Error, error) {
	pack, id := bananaPack(home, game.Identity)
	rows, found, err := bananaRows(filepath.Join(pack, "pack.tsv"), "\t")
	if err != nil {
		return nil, err
	}
	notPrepared := func(why string) *errs.Error {
		return errs.New(errs.CodeGameNotPrepared, errs.Params{"path": game.Path, "pack": pack}, why+": "+game.Path)
	}
	var problems []*errs.Error
	packed := rows["title_id"]
	switch {
	case !found:
		problems = append(problems, notPrepared("the game is not prepared for Banana Native (no pack.tsv in "+pack+")"))
	case id == "" || !strings.EqualFold(packed, id):
		problems = append(problems,
			notPrepared(fmt.Sprintf("the pack in %s is not this game's (its pack.tsv names title_id %q)", pack, packed)))
	default:
		id = packed // as the pack writes it: the host's name is taken from there
		stale, err := bananaStale(rows, game, exe)
		if err != nil {
			return nil, err
		}
		if stale != "" {
			problems = append(problems, notPrepared("the pack in "+pack+" is out of date ("+stale+")"))
		}
	}
	if exe == "" || id == "" {
		return problems, nil
	}
	ok, err := bananaHost(exe, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		problems = append(problems, bananaUnsupported(game.Path, id))
	}
	return problems, nil
}

// bananaShaders finds the version of the shader library a pack holds in its pack.tsv's shaders row
// ("shaders/v-20511c5d0b50/dmsh_vk.lib").
var bananaShaders = regexp.MustCompile(`(?:^|/)v-([0-9a-f]+)/`)

// bananaStale says why a pack, by its pack.tsv's rows, is out of date for the game and for the build installed at
// exe ("" for none, which is not judged), or "" when it is not. A pack is made from one version of the game (its
// version row, the one a NUP file holds) and with the shaders of one version of the translator (its shaders row),
// which a build plays only when it is its own (the chain row of its usr/share/banananative/source). Only what both
// sides name is compared, and a pack of a newer version than the file's is none out of date: the packer also takes
// the updates in the files beside the game's. The AppImage's launcher also keeps a library of an older version it knows to look the
// same; armcade asks to prepare again instead, which costs minutes and is always right.
func bananaStale(pack map[string]string, game systems.File, exe string) (string, error) {
	if made, err := strconv.Atoi(pack["version"]); err == nil && game.Version != nil && made < *game.Version {
		return fmt.Sprintf("made from version %d of the game, the file holds %d", made, *game.Version), nil
	}
	shaders := bananaShaders.FindStringSubmatch(pack["shaders"])
	if exe == "" || shaders == nil {
		return "", nil
	}
	source, _, err := bananaRows(filepath.Join(filepath.Dir(exe), "usr", "share", "banananative", "source"), " ")
	if err != nil {
		return "", err
	}
	if chain := source["chain"]; chain != "" && chain != shaders[1] {
		return "its shaders are version " + shaders[1] + ", the installed Banana Native plays " + chain, nil
	}
	return "", nil
}

// bananaRows reads a file of rows of a key, sep and a value (a pack's pack.tsv, an AppImage's source): each key's
// first value. found is false when there is no such file.
func bananaRows(path, sep string) (rows map[string]string, found bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	rows = map[string]string{}
	for line := range strings.Lines(string(data)) {
		key, value, ok := strings.Cut(strings.TrimRight(line, "\r\n"), sep)
		if _, seen := rows[key]; ok && !seen {
			rows[key] = value
		}
	}
	return rows, true, nil
}
