package emulators

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

const (
	appImageExt    = ".AppImage"
	stagePattern   = ".install-*" + appImageExt
	extractPattern = ".extract-*"
	entryPoint     = "AppRun"   // what an AppImage runs, at the root of what it holds
	dirIcon        = ".DirIcon" // its icon, there too: a file, or a link to one further in
)

// A version names a file: no separators, no leading dot, nothing that can climb out of the emulator's folder.
var validVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)

// Version is the installed version of an emulator.
type Version struct {
	Version     string    `json:"version"`
	InstalledAt time.Time `json:"installed_at"`
	Icon        string    `json:"icon,omitempty"` // the emulator's own icon file: its AppImage's or its Flatpak's
	packed      bool      // on disk as its AppImage: a mounted build's, or one an older armcade left, which Ready extracts
}

// Store manages the installed emulator builds for one architecture. Each build (eden, eden-nightly) has one version
// installed, which every game it runs uses: installing another replaces it. The disk is the only record: the version
// is emulators/<id>/<id>-<version>-<arch>/, the files of its AppImage, extracted so no FUSE mount can vanish under a
// running emulator (Steam's "Exit game" signals every process of the game, the AppImage's FUSE server too), named
// so a process list tells what runs; a current-<arch> symlink points at it. The architecture in both names lets a
// folder copied between a PC and a handheld serve each with its own builds. A build that only starts from its
// AppImage (catalog.RunTypeMounted) keeps the file instead, <id>-<version>-<arch>.AppImage, and runs it. An older armcade
// installed every build so and kept older versions beside the current one: Ready tidies that up.
type Store struct {
	Dirs paths.Dirs
	Arch platform.Arch
}

// NewStore returns the store for arch, the device's architecture.
func NewStore(dirs paths.Dirs, arch platform.Arch) Store {
	return Store{Dirs: dirs, Arch: arch}
}

func (s Store) dir(id string) string { return filepath.Join(s.Dirs.Emulators(), id) }

// Executable returns what runs a version: the AppRun of its extracted AppImage.
func (s Store) Executable(id, version string) string {
	return filepath.Join(s.versionDir(id, version), entryPoint)
}

func (s Store) versionName(id, version string) string {
	return id + "-" + version + "-" + string(s.Arch)
}

func (s Store) versionDir(id, version string) string {
	return filepath.Join(s.dir(id), s.versionName(id, version))
}

func (s Store) packedFile(id, version string) string { return s.versionDir(id, version) + appImageExt }

// version returns the version a folder (or, packed, an AppImage) of id for the store's arch is named after.
func (s Store) version(id, name string) (version string, packed, ok bool) {
	v, ok := strings.CutPrefix(name, id+"-")
	if !ok {
		return "", false, false
	}
	v, packed = strings.CutSuffix(v, appImageExt)
	v, ok = strings.CutSuffix(v, "-"+string(s.Arch))
	return v, packed, ok && v != ""
}

func (s Store) currentLink(id string) string {
	return filepath.Join(s.dir(id), "current-"+string(s.Arch))
}

// Installed returns the installed version of b (found=false when none). A mounted build found extracted, as an
// armcade that extracted every build left it, is not installed: its AppImage is gone, so it is installed again.
func (s Store) Installed(b Build) (Version, bool, error) {
	v, found, err := s.current(b.ID)
	if err != nil || !found || (b.Entry.Mounted() && !v.packed) {
		return Version{}, false, err
	}
	return v, true, nil
}

// current returns the version of emulator id on disk, in whichever form (found=false when none).
func (s Store) current(id string) (Version, bool, error) {
	target, err := os.Readlink(s.currentLink(id))
	if errors.Is(err, fs.ErrNotExist) {
		return Version{}, false, nil
	}
	if err != nil {
		return Version{}, false, err
	}
	version, packed, ok := s.version(id, target)
	if !ok {
		return Version{}, false, nil
	}
	path := s.versionDir(id, version)
	if packed {
		path = s.packedFile(id, version)
	} else if !exists(s.Executable(id, version)) {
		return Version{}, false, nil // its files are gone
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Version{}, false, nil
	}
	if err != nil {
		return Version{}, false, err
	}
	v := Version{Version: version, InstalledAt: info.ModTime().UTC(), packed: packed}
	if !packed {
		v.Icon = s.icon(id, version)
	}
	return v, true, nil
}

// icon returns the icon file of an extracted version, or "" when it has none. An emulator shows with its own icon
// this way, read from what the user installed, without armcade shipping anyone's logo.
func (s Store) icon(id, version string) string {
	return fileWithin(s.versionDir(id, version), dirIcon)
}

// fileWithin returns the regular file name names under dir, its links followed, or "" when there is none or a link
// leaves dir: the path is handed to whoever draws it.
func fileWithin(dir, name string) string {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	path, err := filepath.EvalSymlinks(filepath.Join(root, name))
	if err != nil {
		return ""
	}
	if rel, err := filepath.Rel(root, path); err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return path
}

// Status is one emulator and what is installed of it.
type Status struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Adapter string `json:"adapter"` // the program it is a build of
	// Builds of one adapter share its config, except a Flatpak build, which has its own. Install is who put it on the
	// device: armcade (appimage), the system or a Flatpak: the same program from different places.
	Install   catalog.InstallType `json:"install"`
	Systems   []systems.ID        `json:"systems"`
	Installed bool                `json:"installed"`
	// Openable: emulators open shows an interface a controller can drive (Openable).
	Openable bool          `json:"openable"`
	Current  *Version      `json:"current,omitempty"`
	Cores    []CoreStatus  `json:"cores,omitempty"` // a frontend's: filled by the caller, see CoreStore.Statuses
	Problems []*errs.Error `json:"problems"`        // filled by the caller: see package check
}

// CurrentExecutable returns what runs the emulator's installed version (see Ready): the AppRun of its extracted
// files, or the AppImage of a mounted build.
func (s Store) CurrentExecutable(b Build) (string, error) {
	v, ok, err := s.Installed(b)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", NotInstalled(b)
	}
	if b.Entry.Mounted() {
		return s.packedFile(b.ID, v.Version), nil
	}
	return s.Executable(b.ID, v.Version), nil
}

// NotInstalled is the emulator_missing error of b.
func NotInstalled(b Build) *errs.Error {
	return problemOf(b, errs.CodeEmulatorMissing, errs.Params{"emulator": b.ID}, b.Name+" is not installed")
}

// InstallFile installs the AppImage at src as version of b, replacing the installed one. An empty version becomes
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
	return s.Install(b, in, version)
}

// CheckVersion refuses a version name that cannot name a file safely.
func CheckVersion(version string) error {
	if version != "" && !validVersion.MatchString(version) {
		return errs.New(errs.CodeVersionInvalid, errs.Params{"version": version}, "invalid version name: "+version)
	}
	return nil
}

// Install reads an AppImage from r (a file, a download), checks it is one for the device and installs its files as
// version ("local-<sha256 prefix>" when empty), replacing the installed version: every game of b runs it.
func (s Store) Install(b Build, r io.Reader, version string) (Version, error) {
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
	defer func() { _ = os.Remove(staged) }() // gone already when kept: a mounted build's
	if err := s.checkArch(b, staged); err != nil {
		return Version{}, err
	}
	if version == "" {
		version = "local-" + sum[:12]
	}
	now := time.Now().UTC()
	name := s.versionName(b.ID, version)
	if b.Entry.Mounted() {
		name += appImageExt
		err = s.keep(b.ID, staged, version, now)
	} else {
		err = s.unpack(b, staged, version, now)
	}
	if err != nil {
		return Version{}, err
	}
	if err := s.link(b.ID, name); err != nil {
		return Version{}, err
	}
	return Version{Version: version, InstalledAt: now}, s.removeOthers(b.ID, name)
}

// keep moves the staged AppImage in place as version's file (replacing one there), dated at.
func (s Store) keep(id, staged, version string, at time.Time) error {
	final := s.packedFile(id, version)
	if err := os.Rename(staged, final); err != nil {
		return err
	}
	if err := os.Chtimes(final, at, at); err != nil {
		return err
	}
	return state.SyncDir(s.dir(id))
}

// sweep removes what an interrupted install left behind: staged AppImages and half-extracted folders.
func (s Store) sweep(id string) {
	staged, _ := filepath.Glob(filepath.Join(s.dir(id), stagePattern))
	extracting, _ := filepath.Glob(filepath.Join(s.dir(id), extractPattern))
	for _, f := range append(staged, extracting...) {
		_ = removeAll(f)
	}
}

// stage copies r into the emulator's folder and hashes it.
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
	return checkArch(s.Arch, path, "an AppImage", errs.Params{"emulator": b.ID})
}

// checkArch maps the architecture of the file at path, what (an AppImage, a core), to the errors of a file not for
// the device's arch, which carry params.
func checkArch(device platform.Arch, path, what string, params errs.Params) error {
	arch, err := platform.ExecutableArch(path)
	switch {
	case errors.Is(err, platform.ErrNotExecutable):
		return errs.New(errs.CodeInvalidFile, params, "not "+what+" (ELF executable)")
	case err != nil && !errors.Is(err, platform.ErrUnsupportedArch):
		return err
	case arch != device:
		params = maps.Clone(params)
		params["expected"], params["actual"] = device, arch
		return errs.New(errs.CodeArchMismatch, params, what+" is for "+string(arch)+", this device is "+string(device))
	}
	return nil
}

// unpack extracts the AppImage at appImage into version's folder (replacing one there), dated at. The files are extracted aside and moved in place at the end: a version's folder is
// always complete.
func (s Store) unpack(b Build, appImage, version string, at time.Time) error {
	work, err := os.MkdirTemp(s.dir(b.ID), extractPattern)
	if err != nil {
		return err
	}
	defer func() { _ = removeAll(work) }() // with the files a replaced version had
	root, err := extract(appImage, work)
	if err != nil {
		return errs.New(errs.CodeInvalidFile, errs.Params{"emulator": b.ID}, "cannot extract the AppImage: "+err.Error())
	}
	final := s.versionDir(b.ID, version)
	if err := os.Rename(final, filepath.Join(work, "replaced")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(root, final); err != nil {
		return err
	}
	if err := os.Chtimes(final, at, at); err != nil { // its install date, for Installed's order
		return err
	}
	return state.SyncDir(s.dir(b.ID))
}

// Variables of the caller that must not reach an AppImage extracting itself: Steam's overlay and runtime, and
// whatever would make it run instead.
var extractDropped = []string{"LD_PRELOAD", "LD_LIBRARY_PATH", "APPIMAGE_EXTRACT_AND_RUN"}

// extract runs the AppImage at appImage with --appimage-extract in dir, as both AppImage runtimes (the type 2 one and
// uruntime) offer, and returns the folder it wrote: the one holding AppRun.
func extract(appImage, dir string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.Command(appImage, "--appimage-extract")
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return slices.Contains(extractDropped, key)
	})
	cmd.Stdout = io.Discard // the type 2 runtime lists every file
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if root := filepath.Join(dir, e.Name()); e.IsDir() && exists(filepath.Join(root, entryPoint)) {
			return root, nil
		}
	}
	return "", errors.New("no " + entryPoint + " in what it extracted")
}

// Ready makes b's installed version ready to run and leaves it alone on disk: what an older armcade installed is
// tidied up, the AppImage of a build that runs extracted is extracted (once) and the versions kept beside the current
// one deleted.
func (s Store) Ready(b Build) error {
	v, found, err := s.current(b.ID)
	if err != nil || !found {
		return err
	}
	name := s.versionName(b.ID, v.Version)
	switch {
	case b.Entry.Mounted() && v.packed:
		name += appImageExt
	case b.Entry.Mounted():
		return nil // extracted: not installed, the install that follows clears it
	case v.packed:
		packed := s.packedFile(b.ID, v.Version)
		if err := s.unpack(b, packed, v.Version, v.InstalledAt); err != nil {
			return err
		}
		if err := s.link(b.ID, name); err != nil {
			return err
		}
	}
	return s.removeOthers(b.ID, name)
}

// Remove deletes b's version on disk, in whichever form; its games' saves and settings stay.
func (s Store) Remove(b Build) error {
	_, found, err := s.current(b.ID)
	if err != nil {
		return err
	}
	if !found {
		return NotInstalled(b)
	}
	if err := s.link(b.ID, ""); err != nil {
		return err
	}
	return s.removeOthers(b.ID, "")
}

// removeOthers deletes every version of id on disk for the store's arch, extracted or an AppImage, but the one
// named keep ("" for all of them). A game still running one keeps the files it opened; installing while it runs is the user's call.
func (s Store) removeOthers(id, keep string) error {
	entries, err := os.ReadDir(s.dir(id))
	if err != nil {
		return err
	}
	for _, e := range entries {
		_, _, ok := s.version(id, e.Name())
		if !ok || strings.HasPrefix(e.Name(), ".") || e.Name() == keep {
			continue
		}
		if err := removeAll(filepath.Join(s.dir(id), e.Name())); err != nil {
			return err
		}
	}
	return state.SyncDir(s.dir(id))
}

// removeAll deletes path and everything under it, read-only folders included (an AppImage may hold some).
func removeAll(path string) error {
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700) // before WalkDir reads it; symlinks are never followed
		}
		return nil
	})
	return os.RemoveAll(path)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// link atomically points emulators/<id>/current-<arch> at name, a version's folder or AppImage; "" removes it.
func (s Store) link(id, name string) error {
	current := s.currentLink(id)
	if name == "" {
		if err := os.Remove(current); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return state.SyncDir(s.dir(id))
	}
	tmp := filepath.Join(s.dir(id), ".current.tmp")
	_ = os.Remove(tmp)
	if err := os.Symlink(name, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, current); err != nil {
		return err
	}
	return state.SyncDir(s.dir(id))
}
