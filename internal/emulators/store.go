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
	Systems   []systems.ID  `json:"systems"`
	Installed bool          `json:"installed"`
	Current   *Version      `json:"current,omitempty"`
	Problems  []*errs.Error `json:"problems"` // filled by the caller: see package check
}

// Statuses reports each emulator of among, installed or not.
func (s Store) Statuses(among []Emulator) ([]Status, error) {
	f, err := s.read()
	if err != nil {
		return nil, err
	}
	out := make([]Status, 0, len(among))
	for _, e := range among {
		inst := f.Emulators[e.ID()]
		out = append(out, Status{
			ID: e.ID(), Name: e.Name(), Systems: e.Systems(),
			Installed: inst.Current != "", Current: inst.CurrentVersion(),
		})
	}
	return out, nil
}

// CurrentExecutable returns the AppImage of the emulator's current version, checking that it is still there.
func (s Store) CurrentExecutable(e Emulator) (string, error) {
	missing := errs.New(errs.EmulatorMissing, errs.Params{"emulator": e.ID()}, e.Name()+" is not installed")
	inst, ok, err := s.Installed(e.ID())
	if err != nil {
		return "", err
	}
	if !ok {
		return "", missing
	}
	exe := s.Executable(e.ID(), inst.Current)
	if _, err := os.Stat(exe); errors.Is(err, fs.ErrNotExist) {
		return "", missing
	}
	return exe, nil
}

// InstallFile installs the AppImage at src as version of e and makes it current. An empty version becomes
// "local-<sha256 prefix>".
func (s Store) InstallFile(e Emulator, src, version string) (Version, error) {
	in, err := os.Open(src)
	if errors.Is(err, fs.ErrNotExist) {
		return Version{}, errs.NotFoundOf("file", src)
	}
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = in.Close() }()

	return s.Install(e, in, Version{Version: version, Source: src})
}

func checkVersion(version string) error {
	if version != "" && !validVersion.MatchString(version) {
		return errs.UsageOf("invalid version name: " + version)
	}
	return nil
}

// Install reads an AppImage from r (a file, a download), checks it and makes it current as v, filling in its
// architecture, sha256 and install time; v.Version and v.Source come from the caller. It holds the emulator's
// lock throughout, so concurrent installs of one emulator queue up and leftovers of an interrupted install can
// be swept safely.
func (s Store) Install(e Emulator, r io.Reader, v Version) (Version, error) {
	if err := checkVersion(v.Version); err != nil {
		return Version{}, err
	}
	if err := os.MkdirAll(s.dir(e.ID()), 0o755); err != nil {
		return Version{}, err
	}
	unlock, err := state.Lock(s.dir(e.ID()))
	if err != nil {
		return Version{}, err
	}
	defer unlock()
	s.sweep(e.ID())

	staged, sum, err := s.stage(e.ID(), r)
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = os.Remove(staged) }() // no-op once renamed

	arch, err := s.checkArch(e, staged)
	if err != nil {
		return Version{}, err
	}
	v.Arch, v.SHA256, v.InstalledAt = arch, sum, s.Now().UTC()
	if v.Version == "" {
		v.Version = "local-" + sum[:12]
	}
	return v, s.commit(e.ID(), staged, v)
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
func (s Store) checkArch(e Emulator, path string) (platform.Arch, error) {
	arch, err := platform.ExecutableArch(path)
	switch {
	case errors.Is(err, platform.ErrNotExecutable):
		return "", errs.New(errs.InvalidFile, errs.Params{"emulator": e.ID()}, "not an AppImage (ELF executable)")
	case err != nil && !errors.Is(err, platform.ErrUnsupportedArch):
		return "", err
	case arch != s.Arch:
		return "", errs.New(errs.ArchMismatch,
			errs.Params{"emulator": e.ID(), "expected": s.Arch, "actual": arch},
			"the AppImage is for "+string(arch)+", this device is "+string(s.Arch))
	}
	return arch, nil
}

// commit moves the staged file into place and records v as current. State is read and validated before any
// file is replaced, so a state that cannot be written leaves the installed AppImages untouched.
func (s Store) commit(id, staged string, v Version) error {
	unlock, err := state.Lock(s.Dirs.State())
	if err != nil {
		return err
	}
	defer unlock()
	f, err := s.read()
	if err != nil {
		return err
	}
	if err := os.Rename(staged, s.Executable(id, v.Version)); err != nil {
		return err
	}
	inst := f.Emulators[id]
	inst.Versions = slices.DeleteFunc(inst.Versions, func(x Version) bool { return x.Version == v.Version })
	inst.Versions = append(inst.Versions, v)
	inst.Current = v.Version
	f.Emulators[id] = inst
	if err := state.Write(s.file(), f, 0o600); err != nil {
		return err
	}
	return s.link(id, v.Version)
}

// link atomically points emulators/<id>/current at a version, for people and other frontends.
func (s Store) link(id, version string) error {
	tmp := filepath.Join(s.dir(id), ".current.tmp")
	_ = os.Remove(tmp)
	if err := os.Symlink(version+".AppImage", tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(s.dir(id), "current")); err != nil {
		return err
	}
	return state.SyncDir(s.dir(id))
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
