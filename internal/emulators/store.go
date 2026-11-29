package emulators

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

const (
	schemaVersion = 1
	stagePattern  = ".install-*.AppImage"
)

// A version names a file: no separators, no leading dot, nothing that can climb out of the emulator's folder.
var validVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)

// Version is one installed build of an emulator.
type Version struct {
	Version     string        `json:"version"`
	Arch        platform.Arch `json:"arch"`
	SHA256      string        `json:"sha256"`
	Source      string        `json:"source"` // file path or URL it came from
	InstalledAt time.Time     `json:"installed_at"`
}

// Installed is what is installed of one emulator.
type Installed struct {
	Current  string    `json:"current"`
	Versions []Version `json:"versions"`
}

// CurrentVersion returns the record of the current version (nil when missing).
func (i Installed) CurrentVersion() *Version {
	for _, v := range i.Versions {
		if v.Version == i.Current {
			return &v
		}
	}
	return nil
}

type installedFile struct {
	SchemaVersion int                  `json:"schema_version"`
	Emulators     map[string]Installed `json:"emulators"`
}

// Store manages the installed emulator builds for one architecture.
type Store struct {
	Dirs paths.Dirs
	Arch platform.Arch
	Now  func() time.Time
}

// NewStore returns the store for arch, the device's architecture.
func NewStore(dirs paths.Dirs, arch platform.Arch) Store {
	return Store{Dirs: dirs, Arch: arch, Now: time.Now}
}

func (s Store) file() string { return filepath.Join(s.Dirs.State(), "emulators.json") }

func (s Store) dir(id string) string { return filepath.Join(s.Dirs.Emulators(), id) }

// Executable returns the path of a version's AppImage.
func (s Store) Executable(id, version string) string {
	return filepath.Join(s.dir(id), version+".AppImage")
}

// Installed returns what is installed of emulator id (found=false when nothing).
func (s Store) Installed(id string) (Installed, bool, error) {
	f, err := s.read()
	if err != nil {
		return Installed{}, false, err
	}
	inst, ok := f.Emulators[id]
	if !ok || inst.Current == "" {
		return Installed{}, false, nil
	}
	return inst, true, nil
}

// Status is one emulator and what is installed of it.
type Status struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Adapter   string        `json:"adapter"` // the program it is a build of: builds sharing one share its config
	Systems   []systems.ID  `json:"systems"`
	Installed bool          `json:"installed"`
	Current   *Version      `json:"current,omitempty"`
	Problems  []*errs.Error `json:"problems"` // filled by the caller: see package check
}

// Statuses reports each emulator of among, installed or not.
func (s Store) Statuses(among []Build) ([]Status, error) {
	f, err := s.read()
	if err != nil {
		return nil, err
	}
	out := make([]Status, 0, len(among))
	for _, b := range among {
		inst := f.Emulators[b.ID]
		out = append(out, Status{
			ID: b.ID, Name: b.Name, Adapter: b.Emulator.ID(), Systems: b.Emulator.Systems(),
			Installed: inst.Current != "", Current: inst.CurrentVersion(),
		})
	}
	return out, nil
}

// CurrentExecutable returns the AppImage of the emulator's current version, checking that it is still there.
func (s Store) CurrentExecutable(b Build) (string, error) {
	missing := errs.New(errs.EmulatorMissing, errs.Params{"emulator": b.ID}, b.Name+" is not installed")
	inst, ok, err := s.Installed(b.ID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", missing
	}
	exe := s.Executable(b.ID, inst.Current)
	if _, err := os.Stat(exe); errors.Is(err, fs.ErrNotExist) {
		return "", missing
	}
	return exe, nil
}

// InstallFile installs the AppImage at src as version of e and makes it current. An empty version becomes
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

	return s.Install(b, in, Version{Version: version, Source: src})
}

// CheckVersion refuses a version name that cannot name a file safely.
func CheckVersion(version string) error {
	if version != "" && !validVersion.MatchString(version) {
		return errs.UsageOf("invalid version name: " + version)
	}
	return nil
}

// Install reads an AppImage from r (a file, a download), checks it and makes it current as v, filling in its
// architecture, sha256 and install time; v.Version and v.Source come from the caller. It holds the emulator's
// lock throughout, so concurrent installs of one emulator queue up and leftovers of an interrupted install can
// be swept safely.
func (s Store) Install(b Build, r io.Reader, v Version) (Version, error) {
	if err := CheckVersion(v.Version); err != nil {
		return Version{}, err
	}
	if err := os.MkdirAll(s.dir(b.ID), 0o755); err != nil {
		return Version{}, err
	}
	err := s.locked(b.ID, func() error {
		var err error
		v, err = s.install(b, r, v)
		return err
	})
	return v, err
}

// install is Install under the emulator's lock.
func (s Store) install(b Build, r io.Reader, v Version) (Version, error) {
	s.sweep(b.ID)

	staged, sum, err := s.stage(b.ID, r)
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = os.Remove(staged) }() // no-op once renamed

	arch, err := s.checkArch(b, staged)
	if err != nil {
		return Version{}, err
	}
	v.Arch, v.SHA256, v.InstalledAt = arch, sum, s.Now().UTC()
	if v.Version == "" {
		v.Version = "local-" + sum[:12]
	}
	return v, s.commit(b.ID, staged, v)
}

// sweep removes staged files an interrupted install left behind. Callers hold the emulator's lock.
func (s Store) sweep(id string) {
	leftovers, _ := filepath.Glob(filepath.Join(s.dir(id), stagePattern))
	for _, f := range leftovers {
		_ = os.Remove(f)
	}
}

// stage copies r next to its final place (same file system, so the rename is atomic) and hashes it. The file is
// read-only: an AppImage that updates itself in place would otherwise replace the version recorded.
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
func (s Store) checkArch(b Build, path string) (platform.Arch, error) {
	arch, err := platform.ExecutableArch(path)
	switch {
	case errors.Is(err, platform.ErrNotExecutable):
		return "", errs.New(errs.InvalidFile, errs.Params{"emulator": b.ID}, "not an AppImage (ELF executable)")
	case err != nil && !errors.Is(err, platform.ErrUnsupportedArch):
		return "", err
	case arch != s.Arch:
		return "", errs.New(errs.ArchMismatch,
			errs.Params{"emulator": b.ID, "expected": s.Arch, "actual": arch},
			"the AppImage is for "+string(arch)+", this device is "+string(s.Arch))
	}
	return arch, nil
}

// commit moves the staged file into place and records v as current. Callers hold the emulator's lock.
func (s Store) commit(id, staged string, v Version) error {
	return s.change(id, func(inst *Installed) error {
		if err := os.Rename(staged, s.Executable(id, v.Version)); err != nil {
			return err
		}
		inst.Versions = slices.DeleteFunc(inst.Versions, func(x Version) bool { return x.Version == v.Version })
		inst.Versions = append(inst.Versions, v)
		inst.Current = v.Version
		return nil
	})
}

// Use makes the installed version of e current.
func (s Store) Use(b Build, version string) (Version, error) {
	var used Version
	err := s.locked(b.ID, func() error {
		return s.change(b.ID, func(inst *Installed) error {
			i := slices.IndexFunc(inst.Versions, func(v Version) bool { return v.Version == version })
			if i < 0 || !exists(s.Executable(b.ID, version)) {
				return errs.NotFoundOf("version", b.ID+" "+version)
			}
			inst.Current, used = version, inst.Versions[i]
			return nil
		})
	})
	return used, err
}

// Remove deletes version of e, or every version when version is "". The current version only goes with all the
// others: alone, it would leave e installed without a current version.
func (s Store) Remove(b Build, version string) error {
	return s.locked(b.ID, func() error {
		return s.change(b.ID, func(inst *Installed) error {
			switch {
			case inst.Current == "":
				return errs.New(errs.EmulatorMissing, errs.Params{"emulator": b.ID}, b.Name+" is not installed")
			case version == "":
				*inst = Installed{}
			case version == inst.Current:
				return errs.UsageOf(version + " is the current version of " + b.ID +
					": switch to another one first, or remove them all")
			default:
				n := len(inst.Versions)
				inst.Versions = slices.DeleteFunc(inst.Versions, func(v Version) bool { return v.Version == version })
				if len(inst.Versions) == n {
					return errs.NotFoundOf("version", b.ID+" "+version)
				}
			}
			return nil
		})
	})
}

// locked runs fn holding the lock of emulator id's folder: installs, switches and removals of one emulator queue
// up.
func (s Store) locked(id string, fn func() error) error {
	unlock, err := state.Lock(s.dir(id))
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

// change applies edit to emulator id's record under the state lock, writes the state, then makes the files match
// it: the current link points at the current version and AppImages of versions no longer recorded are deleted.
// State is read and validated before edit runs, so a state that cannot be written leaves the files untouched.
// Callers hold the emulator's lock.
func (s Store) change(id string, edit func(inst *Installed) error) error {
	unlock, err := state.Lock(s.Dirs.State())
	if err != nil {
		return err
	}
	defer unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	inst := f.Emulators[id]
	before := slices.Clone(inst.Versions)
	if err := edit(&inst); err != nil {
		return err
	}
	if inst.Current == "" {
		delete(f.Emulators, id)
	} else {
		f.Emulators[id] = inst
	}
	if err := state.Write(s.file(), f, 0o600); err != nil {
		return err
	}
	for _, v := range before {
		if !slices.ContainsFunc(inst.Versions, func(x Version) bool { return x.Version == v.Version }) {
			if err := os.Remove(s.Executable(id, v.Version)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return s.link(id, inst.Current)
}

// link atomically points emulators/<id>/current at a version, for people and other frontends; "" removes it.
func (s Store) link(id, version string) error {
	current := filepath.Join(s.dir(id), "current")
	if version == "" {
		if err := os.Remove(current); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return state.SyncDir(s.dir(id))
	}
	tmp := filepath.Join(s.dir(id), ".current.tmp")
	_ = os.Remove(tmp)
	if err := os.Symlink(version+".AppImage", tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, current); err != nil {
		return err
	}
	return state.SyncDir(s.dir(id))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s Store) read() (installedFile, error) {
	f := installedFile{SchemaVersion: schemaVersion}
	if _, err := state.Read(s.file(), &f); err != nil {
		return installedFile{}, err
	}
	if f.SchemaVersion > schemaVersion {
		return installedFile{}, errs.New(errs.StateNewer, errs.Params{"file": s.file()},
			"state written by a newer armcade: "+s.file())
	}
	if f.Emulators == nil {
		f.Emulators = map[string]Installed{}
	}
	return f, nil
}
