package emulators

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/armcade-dev/armcade/internal/errs"
)

// bananaHost reports whether the build that exe belongs to has a host it can run for the title id, as the AppImage
// asks ([ -x ]).
func bananaHost(exe, id string) (bool, error) {
	host, err := os.Stat(filepath.Join(filepath.Dir(exe), "usr", "bin", "nxhost_"+id))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return host.Mode()&0o111 != 0, nil
}

func bananaUnsupported(path, id string) *errs.Error {
	return errs.New(errs.CodeGameUnsupported, errs.Params{"path": path, "title_id": id},
		"the installed Banana Native runs no game "+id+": "+path)
}
