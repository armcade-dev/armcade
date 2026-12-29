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
	// (SystemFile.Set). A core running several systems requires none: a Mega-CD BIOS is needed by Mega-CD games
	// only, and by its region.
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

// retroarchFiles are the system files of the cores armcade recommends, keyed by the system they are for.
var retroarchFiles = []retroarchFile{
	{SystemFile{Key: "psx_bios", Help: "a PlayStation BIOS dumped from a console (SCPH-*.bin, 512 KB), for " +
		"SwanStation, which needs one, and PCSX-ReARMed, which finds it only named scph5500.bin (Japan), " +
		"scph5501.bin (USA) or scph5502.bin (Europe)"}, "", psxBIOSSize, []string{"swanstation"}, systems.PSXID},
	{SystemFile{Key: "segacd_bios_us", Help: "a Sega CD BIOS (USA), for Sega CD games"}, "bios_CD_U.bin", 0, nil, systems.SegaCDID},
	{SystemFile{Key: "segacd_bios_eu", Help: "a Mega-CD BIOS (Europe), for Mega-CD games"}, "bios_CD_E.bin", 0, nil, systems.SegaCDID},
	{SystemFile{Key: "segacd_bios_jp", Help: "a Mega-CD BIOS (Japan), for Mega-CD games"}, "bios_CD_J.bin", 0, nil, systems.SegaCDID},
	{SystemFile{Key: "saturn_bios_jp", Set: saturnBIOSSet, Help: "a Saturn BIOS (Japan; sega_101.bin, 512 KB), " +
		"for Japanese Saturn games"}, "sega_101.bin", saturnBIOSSize, saturnCores, systems.SaturnID},
	{SystemFile{Key: "saturn_bios_us_eu", Set: saturnBIOSSet, Help: "a Saturn BIOS (USA and Europe; " +
		"mpr-17933.bin, 512 KB), for Saturn games of those regions"}, "mpr-17933.bin", saturnBIOSSize, saturnCores,
		systems.SaturnID},
	{SystemFile{Key: "dc_bios", Help: "a Dreamcast BIOS (dc_boot.bin, 2 MB): without it Flycast boots games " +
		"with its own, less compatible one"}, "dc/dc_boot.bin", 2 << 20, nil, systems.DreamcastID},
}

func retroarchSystem(home Home) string { return filepath.Join(retroarchRoot(home), "system") }

// SystemFiles: those of every core armcade recommends. None is required of RetroArch: each is of the cores in
// CoreSystemFiles.
func (RetroArch) SystemFiles() []SystemFile {
	out := make([]SystemFile, len(retroarchFiles))
	for i, f := range retroarchFiles {
		out[i] = f.SystemFile
	}
	return out
}

// CoreSystemFiles: those of the systems core is recommended for, required when it runs no game without them.
func (r RetroArch) CoreSystemFiles(core string) []SystemFile {
	var runs []systems.ID
	if i := slices.IndexFunc(r.Cores(), func(c Core) bool { return c.ID == core }); i >= 0 {
		runs = r.Cores()[i].Systems
	}
	var out []SystemFile
	for _, f := range retroarchFiles {
		if slices.Contains(runs, f.system) {
			file := f.SystemFile
			file.Required = slices.Contains(f.requiredBy, core)
			out = append(out, file)
		}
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
