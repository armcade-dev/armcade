package emulators

import (
	"errors"
	"io"
	"iter"
	"os"
	"path/filepath"

	"github.com/armcade-dev/armcade/internal/errs"
)

// Frontend is an emulator that runs games through the libretro cores it loads (RetroArch). What its releases lack
// comes from the libretro buildbot, and is the program's: kept in its own folders, shared by all its builds, the
// ones armcade installs and the system's.
type Frontend interface {
	Emulator
	// Resources returns the zips it reads files from, each with the folder it is unpacked into.
	Resources(home Home) []Resource
	// Cores returns the cores armcade recommends, best first (RecommendedCores). Any other core the buildbot
	// publishes can be chosen too.
	Cores() []Core
	// CoresDir returns where its cores are installed (CoreStore).
	CoresDir(home Home) string
}

// Resource is a zip on the libretro buildbot (its menu assets, the cores' info) a frontend reads unpacked.
type Resource struct {
	Name string // "assets"
	Path string // on the buildbot: "assets/frontend/assets.zip"
	Dir  string // where it is unpacked
}

// MissingResources yields the resources of f that are not on disk, each checked as it is reached. One that is there is
// never downloaded again: the buildbot regenerates them daily (RetroArch's assets, over 100 MB), and following that
// would download them on every update.
func MissingResources(f Frontend, home Home) iter.Seq[Resource] {
	return func(yield func(Resource) bool) {
		for _, r := range f.Resources(home) {
			if !exists(r.Dir) && !yield(r) {
				return
			}
		}
	}
}

// InstallResource unpacks the zip read from r into res.Dir, replacing what is there once it is whole.
func InstallResource(res Resource, r io.Reader) error {
	parent := filepath.Dir(res.Dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	staged, err := stageFile(parent, r)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(staged) }()
	err = replaceDir(res.Dir, func(dir string) error { return unzip(staged, dir) })
	if errors.Is(err, errZip) {
		return errs.New(errs.CodeInvalidFile, errs.Params{"resource": res.Name}, err.Error())
	}
	return err
}
