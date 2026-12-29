package emulators

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// retroarchFile is a system file libretro cores read from RetroArch's system/ folder, which every core shares: one
// installed for a core is there for all.
type retroarchFile struct {
	SystemFile
	// name is where the cores look for it under system/, as their .info files say. Empty, the file keeps its own
	// name and is found by size: a PlayStation BIOS, which SwanStation finds by its content whatever its name.
	name string
	size int64 // a file of another size is not this one; 0 checks none
	// requiredBy are the cores that run no game of the file's system without it, or without one of its set
	// (SystemFile.Set). Their games of other systems need none: see requires.
	requiredBy []string
	system     systems.ID // the system it is of: the cores running it read it
}

// A Saturn BIOS: its size, and the set its regions' files make (SystemFile.Set).
const (
	saturnBIOSSize = 512 << 10
	saturnBIOSSet  = "saturn_bios"
)

// saturnCores load no game without a Saturn BIOS: Beetle Saturn wants the one of the game's region, which armcade
// does not read; YabaSanshiro takes any. So one is required, whichever.
var saturnCores = []string{"mednafen_saturn", "yabasanshiro"}

// segacdBIOSSet is the set the Mega-CD BIOSes of its regions make.
const segacdBIOSSet = "segacd_bios"

// segacdCores load no Mega-CD game without the BIOS of its region, which armcade does not read: one is required,
// whichever. PicoDrive also reads older names (us_scd2_9306.bin, or zipped), which armcade does not look for: a BIOS
// put there by hand under one is missing until files add. ClownMDEmu has a boot ROM of its own.
var segacdCores = []string{"genesis_plus_gx", "genesis_plus_gx_wide", "picodrive"}

// retroarchFiles are the system files of the cores armcade recommends, keyed by the system they are for.
var retroarchFiles = []retroarchFile{
	{SystemFile{Key: "psx_bios", Help: "a PlayStation BIOS dumped from a console (SCPH-*.bin, 512 KB), for " +
		"SwanStation, which needs one, and PCSX-ReARMed, which finds it only named scph5500.bin (Japan), " +
		"scph5501.bin (USA) or scph5502.bin (Europe)"}, "", psxBIOSSize, []string{"swanstation"}, systems.PSXID},
	{SystemFile{Key: "segacd_bios_us", Set: segacdBIOSSet, Help: "a Sega CD BIOS (USA), for Sega CD games"},
		"bios_CD_U.bin", 0, segacdCores, systems.SegaCDID},
	{SystemFile{Key: "segacd_bios_eu", Set: segacdBIOSSet, Help: "a Mega-CD BIOS (Europe), for Mega-CD games"},
		"bios_CD_E.bin", 0, segacdCores, systems.SegaCDID},
	{SystemFile{Key: "segacd_bios_jp", Set: segacdBIOSSet, Help: "a Mega-CD BIOS (Japan), for Mega-CD games"},
		"bios_CD_J.bin", 0, segacdCores, systems.SegaCDID},
	{SystemFile{Key: "saturn_bios_jp", Set: saturnBIOSSet, Help: "a Saturn BIOS (Japan; sega_101.bin, 512 KB), " +
		"for Japanese Saturn games"}, "sega_101.bin", saturnBIOSSize, saturnCores, systems.SaturnID},
	{SystemFile{Key: "saturn_bios_us_eu", Set: saturnBIOSSet, Help: "a Saturn BIOS (USA and Europe; " +
		"mpr-17933.bin, 512 KB), for Saturn games of those regions"}, "mpr-17933.bin", saturnBIOSSize, saturnCores,
		systems.SaturnID},
	{SystemFile{Key: "dc_bios", Help: "a Dreamcast BIOS (dc_boot.bin, 2 MB): without it Flycast boots games " +
		"with its own, less compatible one"}, "dc/dc_boot.bin", 2 << 20, nil, systems.DreamcastID},
}

func retroarchSystem(home Home) string { return filepath.Join(retroarchRoot(home), "system") }

// requires reports whether core, which runs the systems runs, runs no game of system without f; with no system
// (""), whatever the game: a core running others too runs those.
func (f retroarchFile) requires(core string, runs []systems.ID, system systems.ID) bool {
	return slices.Contains(f.requiredBy, core) && (system == f.system || system == "" && len(runs) == 1)
}

// SystemFiles: those of every core armcade recommends, each with its system. None is required of RetroArch: each is
// of the cores in CoreSystemFiles.
func (r RetroArch) SystemFiles() []SystemFile {
	out := make([]SystemFile, len(retroarchFiles))
	for i, f := range retroarchFiles {
		out[i] = f.SystemFile
		out[i].Systems = []systems.ID{f.system}
		// The search over every core only keeps what files list gave before it took a system: a set is told here
		// when a core requires it whatever it runs (Saturn's), not when it does for one system (Mega-CD's).
		if !slices.ContainsFunc(r.Cores(), func(c Core) bool { return f.requires(c.ID, c.Systems, "") }) {
			out[i].Set = ""
		}
	}
	return out
}

// CoreSystemFiles: those of the systems core is recommended for, or of system alone.
func (r RetroArch) CoreSystemFiles(core string, system systems.ID) []SystemFile {
	var runs []systems.ID
	if i := slices.IndexFunc(r.Cores(), func(c Core) bool { return c.ID == core }); i >= 0 {
		runs = r.Cores()[i].Systems
	}
	var out []SystemFile
	for _, f := range retroarchFiles {
		if !slices.Contains(runs, f.system) || system != "" && system != f.system {
			continue
		}
		file := f.SystemFile
		if file.Required = f.requires(core, runs, system); !file.Required {
			file.Set = "" // it says how a file is required
		}
		if system == "" && len(runs) > 1 {
			file.Systems = []systems.ID{f.system}
		}
		out = append(out, file)
	}
	return out
}

// InstalledSystemFiles returns where the cores read each file installed in RetroArch's system/ folder.
func (RetroArch) InstalledSystemFiles(home Home) (map[string]string, error) {
	installed := make(map[string]string, len(retroarchFiles))
	for _, f := range retroarchFiles {
		path, err := f.find(retroarchSystem(home))
		if err != nil {
			return nil, err
		}
		if path != "" {
			installed[f.Key] = path
		}
	}
	return installed, nil
}

// find returns the file installed in dir, or "" when there is none.
func (f retroarchFile) find(dir string) (string, error) {
	if f.name != "" {
		path := filepath.Join(dir, filepath.FromSlash(f.name))
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return "", nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && info.Size() == f.size &&
			!hasFixedName(e.Name()) {
			return filepath.Join(dir, e.Name()), nil
		}
	}
	return "", nil
}

// hasFixedName reports whether name is one the cores look a file up by: such a file is never the one found by
// size (a Saturn BIOS is as big as a PlayStation's).
func hasFixedName(name string) bool {
	return slices.ContainsFunc(retroarchFiles, func(f retroarchFile) bool { return f.name == name })
}

// InstallSystemFile copies the file at path into RetroArch's system/ folder, where the cores read key: under the
// name they look for, or its own.
func (RetroArch) InstallSystemFile(home Home, key, path string) error {
	i := slices.IndexFunc(retroarchFiles, func(f retroarchFile) bool { return f.Key == key })
	if i < 0 {
		return fmt.Errorf("retroarch reads no %s", key)
	}
	f := retroarchFiles[i]
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || (f.size != 0 && info.Size() != f.size) {
		return errs.New(errs.CodeInvalidFile, errs.Params{"key": key, "path": path},
			fmt.Sprintf("not the %s RetroArch's cores read: %s", key, path))
	}
	name := filepath.FromSlash(f.name)
	if name == "" {
		name = filepath.Base(path)
	}
	// A file kept under its own name must not take the name of another: it would be read as that one.
	if f.name == "" && hasFixedName(name) {
		return errs.New(errs.CodeInvalidFile, errs.Params{"key": key, "path": path},
			fmt.Sprintf("%s is the name of another system file, not a %s: %s", name, key, path))
	}
	return copyFile(path, filepath.Join(retroarchSystem(home), name))
}
