package emulators

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
	"github.com/armcade-dev/armcade/internal/upstream"
)

// Core is a libretro core a frontend loads, and the systems armcade recommends it for.
type Core struct {
	ID      string       `json:"id"` // its file's name without _libretro.so: "snes9x"
	Name    string       `json:"name"`
	Systems []systems.ID `json:"systems"`
	// Arches are the only ones the buildbot builds it for, when it skips some (bsnes-hd: x86_64); empty for all.
	Arches []platform.Arch `json:"arches,omitempty"`
	// Origin is where its builds come from when not the buildbot: the releases of its own project (hakuX-lr), read
	// as an emulator's. Its files name the arches it is built for.
	Origin *catalog.Origin `json:"origin,omitempty"`
	// Library is the name the core gives itself (its library_name), after which RetroArch names its folders, when
	// the corename of its .info is another: read from RetroArch's log of a run.
	Library string `json:"library,omitempty"`
	// NoPlaylists says it loads no .m3u (ClownMDEmu): a disc set runs as its first disc alone.
	NoPlaylists bool `json:"no_playlists,omitempty"`
}

// BuiltFor says whether c is built for arch: by its own origin, else by the buildbot.
func (c Core) BuiltFor(arch platform.Arch) bool {
	if c.Origin != nil {
		return c.Origin.Files[arch] != nil
	}
	return len(c.Arches) == 0 || slices.Contains(c.Arches, arch)
}

// RecommendedCores returns the cores f recommends for system, best first: the first is the system's default.
func RecommendedCores(f Frontend, system systems.ID) []Core {
	var out []Core
	for _, c := range f.Cores() {
		if slices.Contains(c.Systems, system) {
			out = append(out, c)
		}
	}
	return out
}

// LaunchedFile returns the file of game that e is handed to run it with core: the game's own (a disc set's
// playlist), or the first disc of a set for a core that loads no playlist (Core.NoPlaylists).
func LaunchedFile(e Emulator, core string, game systems.File) string {
	f, ok := e.(Frontend)
	if len(game.Discs) > 0 && ok &&
		slices.ContainsFunc(f.Cores(), func(c Core) bool { return c.ID == core && c.NoPlaylists }) {
		return game.Discs[0].Path
	}
	return game.Path
}

// A frontend's cores are kept in its CoresDir, in <core>-<version>-<arch>/<core>_libretro.so: one version of each,
// its folder named so a process list tells which, the file keeping its buildbot name, by which RetroArch finds the
// core's .info. Their version is the date the buildbot built them, or the one its own project releases it as
// ("0.39.1"), which has no hyphen: a core's name may.
const (
	coreSuffix       = "_libretro.so"
	coreInfoSuffix   = "_libretro.info"
	coreVersionShape = `\d{4}-\d\d-\d\d|\d+(?:\.\d+)+`
)

var (
	// A core's ID names a file: "snes9x", "mesen-s", "mupen64plus_next".
	validCore    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_+-]{0,63}$`)
	validCoreVer = regexp.MustCompile(`^(?:` + coreVersionShape + `)$`)
	coreFolder   = regexp.MustCompile(`^(.+)-(` + coreVersionShape + `)-([a-z0-9_]+)$`)
)

// CoreFile is the file a core is: "snes9x_libretro.so".
func CoreFile(core string) string { return core + coreSuffix }

// CheckCore refuses a core ID that cannot name a file.
func CheckCore(core string) error {
	if !validCore.MatchString(core) {
		return errs.UsageOf("invalid core name: " + core)
	}
	return nil
}

// InstalledCore is a core on disk and its version.
type InstalledCore struct {
	ID          string    `json:"id"`
	Version     string    `json:"version"`
	InstalledAt time.Time `json:"installed_at"`
}

// CoreStatus is a core a frontend offers: one it recommends, with the systems it is recommended for, or one
// installed, and its installed version.
type CoreStatus struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Systems   []systems.ID `json:"systems,omitempty"`
	Installed string       `json:"installed,omitempty"`
}

// Statuses returns the cores the store's frontend recommends and the buildbot builds for the store's arch, in its order
// (a system's best first), then the other ones installed, by ID. Nothing is asked online.
func (s CoreStore) Statuses() ([]CoreStatus, error) {
	installed, err := s.List()
	if err != nil {
		return nil, err
	}
	version := func(id string) string {
		i := slices.IndexFunc(installed, func(c InstalledCore) bool { return c.ID == id })
		if i < 0 {
			return ""
		}
		return installed[i].Version
	}
	var out []CoreStatus
	for _, c := range s.Frontend.Cores() {
		if !c.BuiltFor(s.Arch) && version(c.ID) == "" {
			continue
		}
		out = append(out, CoreStatus{ID: c.ID, Name: c.Name, Systems: c.Systems, Installed: version(c.ID)})
	}
	for _, c := range installed {
		if !slices.ContainsFunc(out, func(o CoreStatus) bool { return o.ID == c.ID }) {
			out = append(out, CoreStatus{ID: c.ID, Name: c.ID, Installed: c.Version})
		}
	}
	return out, nil
}

// CoreMissing is the core_missing error of core, which b's frontend loads.
func CoreMissing(b Build, core string) *errs.Error {
	return problemOf(b, errs.CodeCoreMissing, errs.Params{"emulator": b.Emulator.ID(), "core": core},
		b.Emulator.Name()+"'s core "+core+" is not installed")
}

// CoreStore holds the cores of a frontend built for Arch: the program's, whichever of its builds loads them.
type CoreStore struct {
	Frontend Frontend
	Dir      string
	Arch     platform.Arch
}

// CoresOf returns the store of f's cores for arch.
func CoresOf(f Frontend, home Home, arch platform.Arch) CoreStore {
	return CoreStore{Frontend: f, Dir: f.CoresDir(home), Arch: arch}
}

func (s CoreStore) dir(core, version string) string {
	return filepath.Join(s.Dir, core+"-"+version+"-"+string(s.Arch))
}

// List returns the cores installed, by ID.
func (s CoreStore) List() ([]InstalledCore, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []InstalledCore{}, nil
	}
	if err != nil {
		return nil, err
	}
	byID := map[string]InstalledCore{}
	for _, e := range entries {
		m := coreFolder.FindStringSubmatch(e.Name())
		if m == nil || m[3] != string(s.Arch) {
			continue
		}
		core, version := m[1], m[2]
		info, err := os.Stat(filepath.Join(s.Dir, e.Name(), CoreFile(core)))
		if err != nil || !info.Mode().IsRegular() {
			continue // half there: what an install left
		}
		if had, ok := byID[core]; !ok || upstream.Newer(version, had.Version) {
			byID[core] = InstalledCore{ID: core, Version: version, InstalledAt: info.ModTime().UTC()}
		}
	}
	cores := make([]InstalledCore, 0, len(byID))
	for _, c := range byID {
		cores = append(cores, c)
	}
	slices.SortFunc(cores, func(x, y InstalledCore) int { return cmp.Compare(x.ID, y.ID) })
	return cores, nil
}

// Find returns the installed version of core (found=false when none).
func (s CoreStore) Find(core string) (InstalledCore, bool, error) {
	cores, err := s.List()
	if err != nil {
		return InstalledCore{}, false, err
	}
	i := slices.IndexFunc(cores, func(c InstalledCore) bool { return c.ID == core })
	if i < 0 {
		return InstalledCore{}, false, nil
	}
	return cores[i], true, nil
}

// Path returns the file of the installed core (found=false when none).
func (s CoreStore) Path(core string) (string, bool, error) {
	c, ok, err := s.Find(core)
	if err != nil || !ok {
		return "", false, err
	}
	return filepath.Join(s.dir(core, c.Version), CoreFile(core)), true, nil
}

// Install unpacks the archive read from r as core's version, replacing the one installed: the buildbot's zip, or a
// gzipped tar of its own project, of which only the core's file and its .info are taken, wherever they lie. It must
// hold the core's file, built for the store's arch.
func (s CoreStore) Install(core string, r io.Reader, version string) (InstalledCore, error) {
	if err := CheckCore(core); err != nil {
		return InstalledCore{}, err
	}
	if !validCoreVer.MatchString(version) {
		return InstalledCore{}, errs.New(errs.CodeVersionInvalid, errs.Params{"version": version},
			"invalid core version: "+version)
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return InstalledCore{}, err
	}
	staged, err := stageFile(s.Dir, r)
	if err != nil {
		return InstalledCore{}, err
	}
	defer func() { _ = os.Remove(staged) }()
	params := errs.Params{"emulator": s.Frontend.ID(), "core": core}
	err = replaceDir(s.dir(core, version), func(dir string) error {
		unpack := unzip
		if gzipped(staged) {
			unpack = func(src, dst string) error { return untarNamed(src, dst, CoreFile(core), core+coreInfoSuffix) }
		}
		if err := unpack(staged, dir); errors.Is(err, errZip) || errors.Is(err, errTar) {
			return errs.New(errs.CodeInvalidFile, params, err.Error())
		} else if err != nil {
			return err
		}
		file := filepath.Join(dir, CoreFile(core))
		if !exists(file) {
			return errs.New(errs.CodeInvalidFile, params, "the archive holds no "+CoreFile(core))
		}
		if err := checkArch(s.Arch, file, "a libretro core", params); err != nil {
			return err
		}
		now := time.Now()
		return os.Chtimes(file, now, now) // when it was installed, not built
	})
	if err != nil {
		return InstalledCore{}, err
	}
	if err := s.remove(func(id, v string) bool { return id == core && v != version }); err != nil {
		return InstalledCore{}, err
	}
	c, _, err := s.Find(core)
	return c, err
}

// remove deletes the core folders for the store's arch that drop says to, by core and version.
func (s CoreStore) remove(drop func(core, version string) bool) error {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		m := coreFolder.FindStringSubmatch(e.Name())
		if m == nil || m[3] != string(s.Arch) || strings.HasPrefix(e.Name(), ".") || !drop(m[1], m[2]) {
			continue
		}
		if err := removeAll(filepath.Join(s.Dir, e.Name())); err != nil {
			return err
		}
	}
	return state.SyncDir(s.Dir)
}
