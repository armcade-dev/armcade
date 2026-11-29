package emulators

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/state"
)

// Configurable is an emulator whose own config armcade writes from settings. Applying is idempotent and touches
// only the keys in values: a key given empty is reset to the emulator's default, a key left out stays as the user
// set it in the emulator.
type Configurable interface {
	ApplySettings(userConfig string, values map[string]string) error
}

// edenContentDirs is the Qt array of folders Eden loads updates and DLC from ([UI] in qt-config.ini). Armcade owns
// it: folders added in Eden's own UI are replaced.
const edenContentDirs = `Paths\external_content_dirs`

// ApplySettings writes values into Eden's qt-config.ini. Eden rewrites its config when it exits, so a change made
// while it runs is lost until the next apply.
func (Eden) ApplySettings(userConfig string, values map[string]string) error {
	path := filepath.Join(userConfig, "eden", "qt-config.ini")
	return editINI(path, func(f *ini.File) {
		if dir, ok := values[config.UpdatesDir]; ok {
			setContentDir(f, dir)
		}
	})
}

// setContentDir makes dir Eden's only external content folder; "" leaves none.
func setContentDir(f *ini.File, dir string) {
	f.DeleteFunc("UI", func(k string) bool { return strings.HasPrefix(k, edenContentDirs+`\`) })
	n := 0
	if dir != "" {
		n = 1
		f.Set("UI", edenContentDirs+`\1\path`, qtString(dir))
	}
	f.Set("UI", edenContentDirs+`\size`, strconv.Itoa(n))
}

// editINI applies edit to the INI file at path (created when missing) and writes it only when it changed.
func editINI(path string, edit func(*ini.File)) error {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	perm := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	f := ini.Parse(data)
	edit(f)
	if out := f.Bytes(); !bytes.Equal(out, data) {
		return state.WriteFile(path, out, perm)
	}
	return nil
}

// qtString encodes s as a QSettings INI string value: quoted, so commas (a list otherwise), semicolons and
// non-ASCII text read back as written.
func qtString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
