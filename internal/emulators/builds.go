package emulators

import (
	"cmp"
	"slices"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Build is an emulator as the user installs and picks it: one build of a program (eden, eden-nightly-gcc), run by
// that program's adapter. Builds of one program share everything the adapter handles: config, system files, saves.
type Build struct {
	ID       string
	Name     string
	Emulator Emulator // the adapter
	Entry    catalog.Entry
	// Path is where the system installed the program, for a system build (catalog.InstallTypeSystem).
	Path string
}

// Builds are the catalog's builds this armcade can run, and each system's default one.
type Builds struct {
	list     []Build // by ID
	defaults map[string]map[platform.Arch]string
}

// NewBuilds reads the builds of c. One whose adapter this armcade lacks is left out: a newer catalog may list
// emulators a newer armcade runs. So is a system build none of whose commands lookPath (exec.LookPath; nil finds
// nothing) finds: it exists only while the system has it installed.
func NewBuilds(c catalog.Catalog, lookPath func(string) (string, error)) Builds {
	b := Builds{defaults: c.Defaults}
	for id, entry := range c.Emulators {
		e, ok := Find(entry.Adapter)
		if !ok {
			continue
		}
		x := Build{ID: id, Name: cmp.Or(entry.Name, id), Emulator: e, Entry: entry}
		if entry.Install.Type == catalog.InstallTypeSystem {
			if x.Path, ok = systemPath(entry.Install.Commands, lookPath); !ok {
				continue
			}
		}
		b.list = append(b.list, x)
	}
	slices.SortFunc(b.list, func(x, y Build) int { return cmp.Compare(x.ID, y.ID) })
	return b
}

// All returns every build.
func (b Builds) All() []Build { return b.list }

// Find returns the build named id.
func (b Builds) Find(id string) (Build, bool) {
	i := slices.IndexFunc(b.list, func(x Build) bool { return x.ID == id })
	if i < 0 {
		return Build{}, false
	}
	return b.list[i], true
}

// Available returns the builds that run on arch.
func (b Builds) Available(arch platform.Arch) []Build {
	return slices.DeleteFunc(slices.Clone(b.list), func(x Build) bool { return !x.RunsOn(arch) })
}

// RunsOn tells whether the build is published for arch; what the system installed runs on the device it is on.
func (x Build) RunsOn(arch platform.Arch) bool {
	if x.Path != "" {
		return true
	}
	_, ok := x.Entry.Origin(arch)
	return ok
}

// Runs tells whether the build runs games of system.
func (x Build) Runs(system systems.ID) bool { return slices.Contains(x.Systems(), system) }

// Systems returns the systems the build runs: its adapter's, and for a frontend those of the cores it recommends.
func (x Build) Systems() []systems.ID {
	out := slices.Clone(x.Emulator.Systems())
	f, ok := x.Emulator.(Frontend)
	if !ok {
		return out
	}
	for _, c := range f.Cores() {
		for _, s := range c.Systems {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// LoadsCores tells whether the build is of a frontend, which loads libretro cores.
func (x Build) LoadsCores() bool {
	_, ok := x.Emulator.(Frontend)
	return ok
}

// DefaultCore returns the core the build runs games of system with when none is chosen: the first its frontend
// recommends for it; "" for a build loading none, or none recommended.
func (x Build) DefaultCore(system systems.ID) string {
	f, ok := x.Emulator.(Frontend)
	if !ok {
		return ""
	}
	if cores := RecommendedCores(f, system); len(cores) > 0 {
		return cores[0].ID
	}
	return ""
}

// Default returns the build that runs games of system on arch when nothing else is chosen: one the system
// installed, as it is there already; else the catalog's, downloaded when missing; else the first available one that
// runs them.
func (b Builds) Default(system systems.ID, arch platform.Arch) (Build, bool) {
	for _, x := range b.list {
		if x.Path != "" && x.Runs(system) {
			return x, true
		}
	}
	if x, ok := b.Find(b.defaults[string(system)][arch]); ok && x.RunsOn(arch) && x.Runs(system) {
		return x, true
	}
	for _, x := range b.Available(arch) {
		if x.Runs(system) {
			return x, true
		}
	}
	return Build{}, false
}
