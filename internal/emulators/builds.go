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
}

// Builds are the catalog's builds this armcade can run, and each system's default one.
type Builds struct {
	list     []Build // by ID
	defaults map[string]map[platform.Arch]string
}

// NewBuilds reads the builds of c. One whose adapter this armcade lacks is left out: a newer catalog may list
// emulators a newer armcade runs.
func NewBuilds(c catalog.Catalog) Builds {
	b := Builds{defaults: c.Defaults}
	for id, entry := range c.Emulators {
		if e, ok := Find(entry.Adapter); ok {
			b.list = append(b.list, Build{ID: id, Name: cmp.Or(entry.Name, id), Emulator: e, Entry: entry})
		}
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

// Available returns the builds published for arch.
func (b Builds) Available(arch platform.Arch) []Build {
	return slices.DeleteFunc(slices.Clone(b.list), func(x Build) bool { return !x.RunsOn(arch) })
}

// RunsOn tells whether the build is published for arch.
func (x Build) RunsOn(arch platform.Arch) bool {
	_, ok := x.Entry.Origin(arch)
	return ok
}

// Runs tells whether the build runs games of system.
func (x Build) Runs(system systems.ID) bool { return slices.Contains(x.Emulator.Systems(), system) }

// Default returns the build that runs games of system on arch when nothing else is chosen: the catalog's, else the
// first available one that runs them.
func (b Builds) Default(system systems.ID, arch platform.Arch) (Build, bool) {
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
