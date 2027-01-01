package emulators

import (
	"cmp"
	"path/filepath"
	"slices"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

// Build is an emulator as the user installs and picks it: one build of a program (eden, eden-nightly-gcc), run by
// that program's adapter. Builds of one program share everything the adapter handles: config, system files, saves;
// a Flatpak build keeps its own config and data.
type Build struct {
	ID       string
	Name     string
	Emulator Emulator // the adapter
	Entry    catalog.Entry
	// Path is where the system installed the program, for a system build (catalog.InstallTypeSystem); the flatpak
	// command for a Flatpak build.
	Path string
	// Flatpak is where the current commit of a Flatpak build is deployed (catalog.InstallTypeFlatpak); Path is then
	// the flatpak command.
	Flatpak *FlatpakDeploy
}

// problemOf returns a problem about b, with b's ID as its build param: the emulator param may name only the program,
// which other builds share. A program with no build installed (no ID) gives none.
func problemOf(b Build, code errs.Code, params errs.Params, message string) *errs.Error {
	if b.ID != "" {
		params["build"] = b.ID
	}
	return errs.New(code, params, message)
}

// Builds are the catalog's builds this armcade can run, and each system's default one.
type Builds struct {
	list     []Build // by ID
	defaults map[string]map[platform.Arch]string
}

// NewBuilds reads the builds of c. One whose adapter this armcade lacks is left out: a newer catalog may list
// emulators a newer armcade runs. So is a system build none of whose commands find.LookPath finds, and a Flatpak
// build with no deploy in find.Flatpaks or no flatpak command: they exist only while installed. A zero Finder finds
// none. A build of an install type armcade does not know is left out too.
func NewBuilds(c catalog.Catalog, find Finder) Builds {
	b := Builds{defaults: c.Defaults}
	for id, entry := range c.Emulators {
		e, ok := Find(entry.Adapter)
		if !ok {
			continue
		}
		x := Build{ID: id, Name: cmp.Or(entry.Name, id), Emulator: e, Entry: entry}
		switch entry.Install.Type {
		case catalog.InstallTypeAppImage: // armcade's own: always listed
		case catalog.InstallTypeSystem:
			if x.Path, ok = systemPath(entry.Install.Commands, find.LookPath); !ok {
				continue
			}
		case catalog.InstallTypeFlatpak:
			if x.Path, ok = systemPath([]string{flatpakCommand}, find.LookPath); !ok {
				continue
			}
			d, found := find.findFlatpak(entry.Install.AppID)
			if !found {
				continue
			}
			x.Flatpak = &d
		default: // a type this armcade does not know: unavailable
			continue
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

// Home returns where x keeps its config and data: base, armcade's, for any build but a Flatpak, whose sandbox points
// XDG_CONFIG_HOME and XDG_DATA_HOME at ~/.var/app/<app ID>/config and data, off base.User (the user's home, not XDG).
func (x Build) Home(base Home) Home {
	if x.Entry.Install.Type != catalog.InstallTypeFlatpak {
		return base
	}
	app := filepath.Join(base.User, ".var", "app", x.Entry.Install.AppID)
	return Home{Config: filepath.Join(app, "config"), Data: filepath.Join(app, "data"), User: base.User,
		MachineID: base.MachineID, Install: catalog.InstallTypeFlatpak}
}

// Managed tells whether armcade installs, updates and removes the build itself: only its AppImages.
func (x Build) Managed() bool { return x.Entry.Install.Type == catalog.InstallTypeAppImage }

// RunsOn tells whether the build is published for arch; what was installed outside armcade runs on the device it
// is on.
func (x Build) RunsOn(arch platform.Arch) bool {
	if !x.Managed() {
		return true
	}
	_, ok := x.Entry.Origin(arch)
	return ok
}

// Runs tells whether the build runs games of system.
func (x Build) Runs(system systems.ID) bool { return slices.Contains(x.Systems(), system) }

// Reads tells whether the build reads files of format f, of a system it runs: those its adapter declares
// (FormatReader), or every one when it declares none. "" is the format of a file whose system gives none
// (systems.File): any build that runs the system reads it. It never stands for "any format": with no file in mind,
// ask Builds.Default.
func (x Build) Reads(f systems.Format) bool {
	r, ok := x.Emulator.(FormatReader)
	return !ok || f == "" || slices.Contains(r.Formats(), f)
}

// Openable tells whether the build's own interface can be opened with no game: its adapter is Openable.
func (x Build) Openable() bool {
	_, ok := x.Emulator.(Openable)
	return ok
}

// HasUpdatesDir tells whether the build loads games' updates and DLC from a folder of the user's: its adapter takes
// it as config.UpdatesDir, as Eden does.
func (x Build) HasUpdatesDir() bool {
	c, ok := x.Emulator.(Configurable)
	return ok && slices.ContainsFunc(c.Settings(), func(s config.Setting) bool { return s.Key == config.UpdatesDir })
}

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

// Default returns the build that runs system's games on arch when nothing is chosen and no game in particular is
// meant (a BIOS, a listing of systems), whatever formats it reads: the one a system's choice replaces
// (docs/emulators.md). With a catalog default, the active build of its adapter, else the default itself, downloaded:
// a frontend never takes a system that has a default of another adapter. With none, one armcade installed, else one
// installed outside armcade (the system's, then a Flatpak), else the first available, downloaded. installed holds
// the IDs of the managed builds installed.
func (b Builds) Default(system systems.ID, arch platform.Arch, installed map[string]bool) (Build, bool) {
	return b.defaultAmong(system, arch, installed, func(x Build) bool { return x.RunsOn(arch) && x.Runs(system) })
}

// DefaultFor is Default for the game file game: among the builds that read its format (Build.Reads), so a file the
// system's default does not read goes to the first that does.
func (b Builds) DefaultFor(game systems.File, arch platform.Arch, installed map[string]bool) (Build, bool) {
	return b.DefaultAmong(game, arch, installed, func(Build) bool { return true })
}

// DefaultAmong is DefaultFor among the builds that fit too.
func (b Builds) DefaultAmong(game systems.File, arch platform.Arch, installed map[string]bool,
	fits func(Build) bool) (Build, bool) {
	return b.defaultAmong(game.System, arch, installed, func(x Build) bool {
		return x.RunsOn(arch) && x.Runs(game.System) && x.Reads(game.Format) && fits(x)
	})
}

// defaultAmong returns the default of system among the builds that fit, in Default's order.
func (b Builds) defaultAmong(system systems.ID, arch platform.Arch, installed map[string]bool,
	fits func(Build) bool) (Build, bool) {
	if d, ok := b.Find(b.defaults[string(system)][arch]); ok && fits(d) {
		if x, ok := b.Active(d.Emulator.ID(), installed); ok && fits(x) {
			return x, true
		}
		return d, true
	}
	for _, t := range []catalog.InstallType{catalog.InstallTypeAppImage, catalog.InstallTypeSystem,
		catalog.InstallTypeFlatpak} {
		for _, x := range b.list {
			if x.Entry.Install.Type == t && (!x.Managed() || installed[x.ID]) && fits(x) {
				return x, true
			}
		}
	}
	for _, x := range b.list {
		if fits(x) {
			return x, true
		}
	}
	return Build{}, false
}

// Stranded returns a format of system's files that x does not read though the system's default on arch does (Default):
// chosen for the whole system, x would leave those files to another emulator. ok is false when there is none, as for
// the default itself and for any system that gives no format.
func (b Builds) Stranded(x Build, system systems.ID, arch platform.Arch, installed map[string]bool) (f systems.Format, ok bool) {
	d, found := b.Default(system, arch, installed)
	if !found {
		return "", false
	}
	for _, f := range systems.FormatsOf(system) {
		if d.Reads(f) && !x.Reads(f) {
			return f, true
		}
	}
	return "", false
}

// Active returns the build of adapter that runs its games when none is chosen: one armcade installed (a catalog
// default first, then by ID), else the system's, else a Flatpak; none when none is installed or found. installed
// holds the IDs of the managed builds installed.
func (b Builds) Active(adapter string, installed map[string]bool) (Build, bool) {
	rank := func(x Build) int {
		switch {
		case x.Managed() && b.isDefault(x.ID):
			return 0
		case x.Managed():
			return 1
		case x.Entry.Install.Type == catalog.InstallTypeSystem:
			return 2
		}
		return 3 // a Flatpak
	}
	var (
		active Build
		ok     bool
	)
	for _, x := range b.list { // by ID: the first of a rank wins
		if x.Emulator.ID() != adapter || (x.Managed() && !installed[x.ID]) {
			continue
		}
		if !ok || rank(x) < rank(active) {
			active, ok = x, true
		}
	}
	return active, ok
}

// isDefault tells whether the catalog makes build id the default of a system, on any arch.
func (b Builds) isDefault(id string) bool {
	for _, byArch := range b.defaults {
		for _, d := range byArch {
			if d == id {
				return true
			}
		}
	}
	return false
}
