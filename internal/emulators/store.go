package emulators

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

const (
	appImageExt  = ".AppImage"
	stagePattern = ".install-*" + appImageExt
)

// A version names a file: no separators, no leading dot, nothing that can climb out of the emulator's folder.
var validVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)

// Version is one installed build of an emulator.
type Version struct {
	Version     string    `json:"version"`
	InstalledAt time.Time `json:"installed_at"`
}

// Installed is what is installed of one emulator.
type Installed struct {
	Current  string    `json:"current"`
	Versions []Version `json:"versions"` // oldest first
}

// CurrentVersion returns the current version (nil when none).
func (i Installed) CurrentVersion() *Version {
	for _, v := range i.Versions {
		if v.Version == i.Current {
			return &v
		}
	}
	return nil
}

// Store manages the installed emulator builds for one architecture. The disk is the only record: each version is
// emulators/<id>/<id>-<version>-<arch>.AppImage, named so a process list tells what runs, and a current-<arch>
// symlink points at one, so nothing can disagree with what is there. The architecture in both names lets a folder
// copied between a PC and a handheld serve each with its own builds.
type Store struct {
	Dirs paths.Dirs
	Arch platform.Arch
}

// NewStore returns the store for arch, the device's architecture.
func NewStore(dirs paths.Dirs, arch platform.Arch) Store {
	return Store{Dirs: dirs, Arch: arch}
}

func (s Store) dir(id string) string { return filepath.Join(s.Dirs.Emulators(), id) }

// Executable returns the path of a version's AppImage.
func (s Store) Executable(id, version string) string {
	return filepath.Join(s.dir(id), s.fileName(id, version))
}

func (s Store) fileName(id, version string) string {
	return id + "-" + version + "-" + string(s.Arch) + appImageExt
}

// version returns the version an AppImage of id for the store's arch is named after.
func (s Store) version(id, name string) (string, bool) {
	v, ok := strings.CutPrefix(name, id+"-")
	if !ok {
		return "", false
	}
	v, ok = strings.CutSuffix(v, "-"+string(s.Arch)+appImageExt)
	return v, ok && v != ""
}

func (s Store) currentLink(id string) string {
	return filepath.Join(s.dir(id), "current-"+string(s.Arch))
}

// Installed returns what is installed of emulator id (found=false when it has no current version).
func (s Store) Installed(id string) (Installed, bool, error) {
	entries, err := os.ReadDir(s.dir(id))
	if errors.Is(err, fs.ErrNotExist) {
		return Installed{}, false, nil
	}
	if err != nil {
		return Installed{}, false, err
	}
	var inst Installed
	for _, e := range entries {
		version, ok := s.version(id, e.Name())
		if !ok || strings.HasPrefix(e.Name(), ".") || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return Installed{}, false, err
		}
		inst.Versions = append(inst.Versions, Version{Version: version, InstalledAt: info.ModTime().UTC()})
	}
	slices.SortFunc(inst.Versions, func(a, b Version) int {
		return cmp.Or(a.InstalledAt.Compare(b.InstalledAt), cmp.Compare(a.Version, b.Version))
	})
	if target, err := os.Readlink(s.currentLink(id)); err == nil {
		inst.Current, _ = s.version(id, target)
	}
	if inst.CurrentVersion() == nil {
		inst.Current = ""
	}
	return inst, inst.Current != "", nil
}

// Status is one emulator and what is installed of it.
type Status struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Adapter   string        `json:"adapter"` // the program it is a build of: builds sharing one share its config
	Systems   []systems.ID  `json:"systems"`
	Installed bool          `json:"installed"`
	Current   *Version      `json:"current,omitempty"`
	Versions  []Version     `json:"versions"` // every installed version, oldest first
	Problems  []*errs.Error `json:"problems"` // filled by the caller: see package check
}

// Statuses reports each emulator of among, installed or not.
func (s Store) Statuses(among []Build) ([]Status, error) {
	out := make([]Status, 0, len(among))
	for _, b := range among {
		inst, found, err := s.Installed(b.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, Status{
			ID: b.ID, Name: b.Name, Adapter: b.Emulator.ID(), Systems: b.Emulator.Systems(), Installed: found,
			Current: inst.CurrentVersion(), Versions: append([]Version{}, inst.Versions...),
		})
	}
	return out, nil
}

// CurrentExecutable returns the AppImage of the emulator's current version.
func (s Store) CurrentExecutable(b Build) (string, error) {
	inst, ok, err := s.Installed(b.ID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", NotInstalled(b)
	}
	return s.Executable(b.ID, inst.Current), nil
}

// NotInstalled is the emulator_missing error of b.
func NotInstalled(b Build) *errs.Error {
	return errs.New(errs.EmulatorMissing, errs.Params{"emulator": b.ID}, b.Name+" is not installed")
}

// InstallFile installs the AppImage at src as version of b and makes it current. An empty version becomes
// "local-<sha256 prefix>".
func (s Store) InstallFile(b Build, src, version string) (Version, error) {
	in, err := os.Open(src)
	if errors.Is(err, fs.ErrNotExist) {
		return Version{}, errs.NotFoundOf("file", src)
	}
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = in.Close() }()
	return s.Install(b, in, version, true)
}

// CheckVersion refuses a version name that cannot name a file safely.
func CheckVersion(version string) error {
	if version != "" && !validVersion.MatchString(version) {
		return errs.New(errs.VersionInvalid, errs.Params{"version": version}, "invalid version name: "+version)
	}
	return nil
}

// Install reads an AppImage from r (a file, a download), checks it is one for the device and installs it as
// version ("local-<sha256 prefix>" when empty). It becomes current when current is set or the emulator has none
// yet; otherwise it is installed aside, for the games chosen to run it.
func (s Store) Install(b Build, r io.Reader, version string, current bool) (Version, error) {
	if err := CheckVersion(version); err != nil {
		return Version{}, err
	}
	if err := os.MkdirAll(s.dir(b.ID), 0o755); err != nil {
		return Version{}, err
	}
	s.sweep(b.ID)
	staged, sum, err := s.stage(b.ID, r)
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = os.Remove(staged) }() // no-op once renamed
	if err := s.checkArch(b, staged); err != nil {
		return Version{}, err
	}
	if version == "" {
		version = "local-" + sum[:12]
	}
	if err := os.Rename(staged, s.Executable(b.ID, version)); err != nil {
		return Version{}, err
	}
	_, has, err := s.Installed(b.ID)
	if err != nil {
		return Version{}, err
	}
	if has && !current {
		return Version{Version: version, InstalledAt: time.Now().UTC()}, state.SyncDir(s.dir(b.ID))
	}
	return s.Use(b, version)
}

// sweep removes staged files an interrupted install left behind.
func (s Store) sweep(id string) {
	leftovers, _ := filepath.Glob(filepath.Join(s.dir(id), stagePattern))
	for _, f := range leftovers {
		_ = os.Remove(f)
	}
}

// stage copies r next to its final place (same file system, so the rename is atomic) and hashes it. The file is
// read-only: an AppImage that updates itself in place would otherwise replace the version installed.
func (s Store) stage(id string, r io.Reader) (path, sum string, err error) {
	out, err := os.CreateTemp(s.dir(id), stagePattern)
	if err != nil {
		return "", "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), r)
	err = errors.Join(err, out.Chmod(0o555), out.Sync(), out.Close())
	if err != nil {
		_ = os.Remove(out.Name())
		return "", "", err
	}
	return out.Name(), hex.EncodeToString(h.Sum(nil)), nil
}

// checkArch maps the staged file's architecture to the store's errors.
func (s Store) checkArch(b Build, path string) error {
	arch, err := platform.ExecutableArch(path)
	switch {
	case errors.Is(err, platform.ErrNotExecutable):
		return errs.New(errs.InvalidFile, errs.Params{"emulator": b.ID}, "not an AppImage (ELF executable)")
	case err != nil && !errors.Is(err, platform.ErrUnsupportedArch):
		return err
	case arch != s.Arch:
		return errs.New(errs.ArchMismatch,
			errs.Params{"emulator": b.ID, "expected": s.Arch, "actual": arch},
			"the AppImage is for "+string(arch)+", this device is "+string(s.Arch))
	}
	return nil
}

// Use makes the installed version of b current.
func (s Store) Use(b Build, version string) (Version, error) {
	inst, _, err := s.Installed(b.ID)
	if err != nil {
		return Version{}, err
	}
	i := slices.IndexFunc(inst.Versions, func(v Version) bool { return v.Version == version })
	if i < 0 {
		return Version{}, versionNotFound(b, version)
	}
	return inst.Versions[i], s.link(b.ID, version)
}

// Remove deletes version of b, or every version when version is "". The current version only goes with all the
// others: alone, it would leave b installed without a current version.
func (s Store) Remove(b Build, version string) error {
	inst, found, err := s.Installed(b.ID)
	switch {
	case err != nil:
		return err
	case !found:
		return NotInstalled(b)
	case version == inst.Current:
		return errs.New(errs.VersionCurrent, errs.Params{"emulator": b.ID, "version": version},
			version+" is the current version of "+b.ID+": switch to another one first, or remove them all")
	case version != "" && !slices.ContainsFunc(inst.Versions, func(v Version) bool { return v.Version == version }):
		return versionNotFound(b, version)
	}
	for _, v := range inst.Versions {
		if version == "" || v.Version == version {
			if err := os.Remove(s.Executable(b.ID, v.Version)); err != nil {
				return err
			}
		}
	}
	if version == "" {
		return s.link(b.ID, "")
	}
	return state.SyncDir(s.dir(b.ID))
}

// link atomically points emulators/<id>/current-<arch> at a version; "" removes it.
func (s Store) link(id, version string) error {
	current := s.currentLink(id)
	if version == "" {
		if err := os.Remove(current); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return state.SyncDir(s.dir(id))
	}
	tmp := filepath.Join(s.dir(id), ".current.tmp")
	_ = os.Remove(tmp)
	if err := os.Symlink(s.fileName(id, version), tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, current); err != nil {
		return err
	}
	return state.SyncDir(s.dir(id))
}

func versionNotFound(b Build, version string) *errs.Error {
	return errs.New(errs.NotFound, errs.Params{"kind": "version", "emulator": b.ID, "id": version},
		b.Name+" "+version+" is not installed")
}
