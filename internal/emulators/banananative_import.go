package emulators

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// What a bananaProgram does with packages and cards (.nsp, .xci and their compressed kinds): its AppImage makes a NUP
// file of one, with its updates and DLC, and the pack from that file, which the game then reads its data from.

// imports reports whether a game file of format is one the AppImage makes a NUP file of.
func (b bananaProgram) imports(format systems.Format) bool {
	return format != systems.FormatNUP && slices.Contains(b.formats, format)
}

// importedDir is where the AppImage puts the NUP files it makes.
func (b bananaProgram) importedDir(home Home) string {
	return filepath.Join(home.User, "Games", b.games)
}

// importedFile is the NUP file the game id was last prepared from, which the AppImage plays it with: it notes its path
// in <TITLE ID>.nup, beside its settings. "" for none.
func (b bananaProgram) importedFile(home Home, id string) string {
	data, err := os.ReadFile(filepath.Join(home.Config, b.folder, strings.ToUpper(id)+".nup"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// imported are the files the AppImage made of the packages of the game id, besides its pack: the NUP file, its icon and
// the note of what they were made from. Without that note the NUP file is one the user had: it is none of them.
func (b bananaProgram) imported(home Home, id string) []string {
	inputs := filepath.Join(b.packer(home), strings.ToUpper(id)+".inputs")
	file := b.importedFile(home, id)
	if !isFile(inputs) || filepath.Dir(file) != b.importedDir(home) {
		return nil
	}
	return []string{file, strings.TrimSuffix(file, filepath.Ext(file)) + ".png", inputs}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// importEnv is what tells the AppImage where the keys are, and where to put what it makes: where armcade looks for it,
// whatever its caller's environment says.
func (b bananaProgram) importEnv(home Home) []string {
	if len(b.SystemFiles()) == 0 {
		return nil
	}
	env := []string{"PN_NUP_DIR=" + b.importedDir(home), "PN_PACKS=" + filepath.Join(b.importedDir(home), "packs")}
	if keys := b.keys(home); keys != "" {
		env = append(env, "NX_KEYS="+keys)
	}
	return env
}

// importedWith returns the files with the updates and DLC of r's game, to import with it. The AppImage takes the
// newest update, so those of versions the build does not run are left out, when that is known. A NUP file is not for
// importing.
func (b bananaProgram) importedWith(r PrepareRequest, id string) ([]string, error) {
	if r.Extras == nil {
		return nil, nil
	}
	extras, err := r.Extras()
	if err != nil {
		return nil, err
	}
	versions := b.gameVersions(r.Executable, id)
	var paths []string
	dlc := map[string]bool{} // by identity: a copy in another folder is the same one
	for _, x := range extras {
		switch {
		case !b.imports(x.Format), x.Kind == systems.KindDLC && dlc[x.Identity]:
			continue
		case x.Kind == systems.KindDLC:
			dlc[x.Identity] = true
		case x.Version != nil && len(versions) > 0 && !runsVersion(versions, *x.Version):
			continue
		}
		paths = append(paths, x.Path)
	}
	return paths, nil
}

// importRoom is the room the NUP file made of files needs: about what they hold, which compressed ones are up to half
// of.
func importRoom(files []string) int64 {
	var room int64
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil {
			continue // the import tells
		}
		size := info.Size()
		if ext := strings.ToLower(filepath.Ext(path)); ext == ".nsz" || ext == ".xcz" {
			size *= 2
		}
		room += size
	}
	return room
}

// bananaLogImport finds how much of the NUP file is made in the lines the importer writes over each other:
// "[   0.3s] update/327680/romfs      21 / 5074 MiB".
var bananaLogImport = regexp.MustCompile(`^\s*\[\s*[0-9.]+s\].*\s(\d+) / (\d+) MiB`)

// bananaLogRewriting is in the log's first lines of the packer, once the NUP file is made ("  main: rewriting /…").
const bananaLogRewriting = ": rewriting "

// bananaLogVersion finds the version of the game the files hold in what the AppImage says of one it does not run. It
// looks before importing, so this takes seconds.
var bananaLogVersion = regexp.MustCompile(`has no build for update v(\d+)`)

// SystemFiles: prod.keys, for packages and cards. Not required, as a NUP file needs none: a game that does says so
// (keysMissing).
func (b bananaProgram) SystemFiles() []SystemFile {
	if !slices.ContainsFunc(b.formats, b.imports) {
		return nil
	}
	return []SystemFile{{Key: SwitchProdKeys,
		Help: "prod.keys dumped from a Switch, to prepare games from .nsp and .xci files"}}
}

// ownKeys is where armcade puts the prod.keys it is given for the program.
func (b bananaProgram) ownKeys(home Home) string {
	return filepath.Join(home.Data, b.folder, "keys", "prod.keys")
}

// keys is the prod.keys the program is given: its own, Eden's, so the user gives them once, or the one where the
// AppImage and other tools look for it. "" for none.
func (b bananaProgram) keys(home Home) string {
	for _, path := range []string{b.ownKeys(home), filepath.Join(edenKeys(home.Data), edenKeyFiles[SwitchProdKeys]),
		filepath.Join(home.User, ".switch", "prod.keys")} {
		if isFile(path) {
			return path
		}
	}
	return ""
}

// InstalledSystemFiles returns the prod.keys it is given.
func (b bananaProgram) InstalledSystemFiles(home Home) (map[string]string, error) {
	installed := map[string]string{}
	if keys := b.keys(home); keys != "" {
		installed[SwitchProdKeys] = keys
	}
	return installed, nil
}

// InstallSystemFile copies a prod.keys to a folder of the program's, which wins over Eden's.
func (b bananaProgram) InstallSystemFile(home Home, key, path string) error {
	if key != SwitchProdKeys {
		return fmt.Errorf("%s reads no %s", b.name, key)
	}
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil && !info.Mode().IsRegular() {
		return errs.New(errs.CodeInvalidFile, errs.Params{"key": key, "path": path}, key+" must be a file: "+path)
	}
	return copyFile(path, b.ownKeys(home))
}

// keysMissing is the system_files_missing of a game to be imported without prod.keys; nil for any other.
func (b bananaProgram) keysMissing(game systems.File, home Home) *errs.Error {
	if !b.imports(game.Format) || b.keys(home) != "" {
		return nil
	}
	return errs.New(errs.CodeSystemFilesMissing,
		errs.Params{"emulator": b.id, "build": b.id, "keys": []string{SwitchProdKeys}},
		b.name+" needs system files to prepare this game: "+SwitchProdKeys+": "+game.Path)
}
