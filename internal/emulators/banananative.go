package emulators

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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

// GameProblems: game_not_prepared for a game whose pack (bananaPack) is not complete (pack.tsv is written last) or
// is not this game's (its title_id is missing or another's); game_unsupported when the installed build has no host
// it can run for the title the pack names, which is how the AppImage picks one, not by the folder's name. Without
// a pack of its own, the host asked for is the game's: preparing it for a build that cannot run it is no use.
func (BananaNative) GameProblems(_ context.Context, game systems.File, home Home, exe string) ([]*errs.Error, error) {
	pack, id := bananaPack(home, game.Identity)
	packed, found, err := bananaPackTitle(filepath.Join(pack, "pack.tsv"))
	if err != nil {
		return nil, err
	}
	var problems []*errs.Error
	switch {
	case !found:
		problems = append(problems, errs.New(errs.CodeGameNotPrepared, errs.Params{"path": game.Path, "pack": pack},
			"the game is not prepared for Banana Native (no pack.tsv in "+pack+"): "+game.Path))
	case id == "" || !strings.EqualFold(packed, id):
		problems = append(problems, errs.New(errs.CodeGameNotPrepared, errs.Params{"path": game.Path, "pack": pack},
			fmt.Sprintf("the pack in %s is not this game's (its pack.tsv names title_id %q): %s", pack, packed, game.Path)))
	default:
		id = packed // as the pack writes it: the host's name is taken from there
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

// bananaPackTitle returns the title ID the pack.tsv at path names: the value of its first title_id row, of rows of
// a key, a tab and a value. found is false when there is no such file; a file without the row names "".
func bananaPackTitle(path string) (titleID string, found bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	for line := range strings.Lines(string(data)) {
		if key, value, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "\t"); ok && key == "title_id" {
			return value, true, nil
		}
	}
	return "", true, nil
}
