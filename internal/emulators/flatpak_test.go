package emulators

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/platform"
)

const dolphinApp = "org.DolphinEmu.dolphin-emu"

var withFlatpakDolphin = catalog.Catalog{Emulators: map[string]catalog.Entry{
	"dolphin-flatpak": {Adapter: "dolphin", Name: "Dolphin (Flatpak)", Install: catalog.Install{
		Type: catalog.InstallTypeFlatpak, AppID: dolphinApp}},
}}

func mkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// deploy lays out a Flatpak as flatpak does: current -> <arch>/<branch>, whose active -> <commit>, holding files/.
// It returns the commit's folder.
func deploy(t *testing.T, root, arch, branch, commit string) string {
	t.Helper()
	app := filepath.Join(root, "app", dolphinApp)
	dir := filepath.Join(app, arch, branch, commit)
	mkdirAll(t, filepath.Join(dir, "files"))
	symlink(t, commit, filepath.Join(app, arch, branch, "active"))
	symlink(t, filepath.Join(arch, branch), filepath.Join(app, "current"))
	return dir
}

func flatpakCommandFound(string) (string, error) { return "/usr/bin/flatpak", nil }

func TestFlatpakBuildIsFoundByItsDeploy(t *testing.T) {
	user, system := t.TempDir(), t.TempDir()
	userDir := deploy(t, user, "aarch64", "stable", "abc123")
	systemDir := deploy(t, system, "aarch64", "stable", "def456")
	find := func(arch platform.Arch, roots ...FlatpakRoot) (Build, bool) {
		return NewBuilds(withFlatpakDolphin, Finder{LookPath: flatpakCommandFound, Flatpaks: roots, Arch: arch}).
			Find("dolphin-flatpak")
	}
	userRoot, systemRoot := FlatpakRoot{Dir: user}, FlatpakRoot{Dir: system, System: true}

	b, ok := find(platform.ARM64, userRoot)
	if !ok || b.Path != "/usr/bin/flatpak" || b.Flatpak == nil || b.Flatpak.Branch != "stable" ||
		b.Flatpak.Commit != "abc123" || b.Flatpak.Dir != userDir || b.Flatpak.Arch != platform.ARM64 || b.Flatpak.Root.System {
		t.Fatalf("got %+v, %v", b, ok)
	}
	if b.Managed() || !b.RunsOn(platform.AMD64) {
		t.Errorf("a Flatpak is unmanaged and runs wherever it is installed: %+v", b)
	}

	if b, ok = find(platform.ARM64, systemRoot); !ok || !b.Flatpak.Root.System || b.Flatpak.Dir != systemDir {
		t.Errorf("only in the system root: %+v, %v", b, ok)
	}
	if b, ok = find(platform.ARM64, userRoot, systemRoot); !ok || b.Flatpak.Dir != userDir {
		t.Errorf("in both roots: %+v, %v; want the user's", b, ok)
	}

	if _, ok = find(platform.AMD64, userRoot); ok {
		t.Error("found a build for aarch64 on x86_64")
	}
	if _, ok = find("", userRoot); ok {
		t.Error("found with no device arch")
	}
	if _, ok = NewBuilds(withFlatpakDolphin, Finder{Flatpaks: []FlatpakRoot{userRoot}, Arch: platform.ARM64}).
		Find("dolphin-flatpak"); ok {
		t.Error("found with no flatpak command")
	}
	if _, ok = find(platform.ARM64); ok {
		t.Error("found with no roots")
	}
}

func TestFlatpakBuildNeedsAnActiveDeployWithFiles(t *testing.T) {
	find := func(root string) bool {
		_, ok := NewBuilds(withFlatpakDolphin, Finder{LookPath: flatpakCommandFound,
			Flatpaks: []FlatpakRoot{{Dir: root}}, Arch: platform.ARM64}).Find("dolphin-flatpak")
		return ok
	}
	empty := t.TempDir()
	if find(empty) {
		t.Error("found in an empty root")
	}

	noCurrent := t.TempDir()
	mkdirAll(t, filepath.Join(noCurrent, "app", dolphinApp, "aarch64", "stable", "abc123", "files"))
	if find(noCurrent) {
		t.Error("found with no current")
	}

	noActive := t.TempDir()
	app := filepath.Join(noActive, "app", dolphinApp)
	mkdirAll(t, filepath.Join(app, "aarch64", "stable", "abc123", "files"))
	symlink(t, "aarch64/stable", filepath.Join(app, "current"))
	if find(noActive) {
		t.Error("found with no active")
	}

	noFiles := t.TempDir()
	deploy(t, noFiles, "aarch64", "stable", "abc123")
	if err := os.Remove(filepath.Join(noFiles, "app", dolphinApp, "aarch64", "stable", "abc123", "files")); err != nil {
		t.Fatal(err)
	}
	if find(noFiles) {
		t.Error("found with a commit holding no files")
	}
}

func TestFlatpakVersion(t *testing.T) {
	const metainfo = `<component><releases>
  <release version="2609b" date="2026-11-08"/>
  <release version="2609a" date="2026-10-01"/>
</releases></component>`
	tests := map[string]struct {
		file, content string // under files/share
		want          string
	}{
		"metainfo":    {"metainfo/" + dolphinApp + ".metainfo.xml", metainfo, "2609b"},
		"appdata":     {"appdata/" + dolphinApp + ".appdata.xml", metainfo, "2609b"},
		"neither":     {"", "", "0123456789ab"},
		"bad XML":     {"metainfo/" + dolphinApp + ".metainfo.xml", "<component><releases>", "0123456789ab"},
		"no releases": {"metainfo/" + dolphinApp + ".metainfo.xml", "<component/>", "0123456789ab"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dir := deploy(t, root, "aarch64", "stable", "0123456789abcdef")
			if tt.file != "" {
				path := filepath.Join(dir, "files", "share", tt.file)
				mkdirAll(t, filepath.Dir(path))
				if err := os.WriteFile(path, []byte(tt.content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			installedAt := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
			if err := os.Chtimes(dir, installedAt, installedAt); err != nil {
				t.Fatal(err)
			}
			b, ok := NewBuilds(withFlatpakDolphin, Finder{LookPath: flatpakCommandFound,
				Flatpaks: []FlatpakRoot{{Dir: root}}, Arch: platform.ARM64}).Find("dolphin-flatpak")
			if !ok {
				t.Fatal("not found")
			}
			installations := NewInstallations(Store{})
			v, found, err := installations.Installed(b)
			if err != nil || !found || v.Version != tt.want || !v.InstalledAt.Equal(installedAt) {
				t.Errorf("got %+v, %v, %v; want version %q at %v", v, found, err, tt.want, installedAt)
			}
			if exe, err := installations.CurrentExecutable(b); err != nil || exe != "/usr/bin/flatpak" {
				t.Errorf("executable %q, %v", exe, err)
			}
		})
	}
}

func TestFlatpakIcon(t *testing.T) {
	const icons = "export/share/icons/hicolor"
	png := func(size string) string { return icons + "/" + size + "/apps/" + dolphinApp + ".png" }
	svg, png256, png96, png48 := icons+"/scalable/apps/"+dolphinApp+".svg", png("256x256"), png("96x96"), png("48x48")
	tests := map[string]struct {
		files   []string // under the deploy
		link    string   // svg, a link to this, relative to its folder
		outside bool     // svg, a link to a file out of the deploy
		want    string   // under the deploy; "" for none
	}{
		"scalable first":   {files: []string{png256, svg}, want: svg},
		"largest PNG":      {files: []string{png48, png256, png96}, want: png256},
		"any size":         {files: []string{png48, png96}, want: png96},
		"not a size":       {files: []string{png("symbolic"), png("32x64")}},
		"another app's":    {files: []string{icons + "/scalable/apps/org.other.App.svg"}},
		"none":             {},
		"link inside":      {files: []string{png256}, link: "../../256x256/apps/" + dolphinApp + ".png", want: png256},
		"link out of it":   {files: []string{png96}, outside: true, want: png96},
		"folder, not file": {files: []string{svg + "/x"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			dir := deploy(t, root, "aarch64", "stable", "abc123")
			if err := os.WriteFile(filepath.Join(root, "outside.svg"), []byte("<svg/>"), 0o644); err != nil {
				t.Fatal(err)
			}
			for _, f := range tt.files {
				mkdirAll(t, filepath.Dir(filepath.Join(dir, f)))
				if err := os.WriteFile(filepath.Join(dir, f), []byte("icon"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if tt.outside {
				tt.link = filepath.Join(root, "outside.svg")
			}
			if tt.link != "" {
				mkdirAll(t, filepath.Dir(filepath.Join(dir, svg)))
				symlink(t, tt.link, filepath.Join(dir, svg))
			}
			b, ok := NewBuilds(withFlatpakDolphin, Finder{LookPath: flatpakCommandFound,
				Flatpaks: []FlatpakRoot{{Dir: root}}, Arch: platform.ARM64}).Find("dolphin-flatpak")
			if !ok {
				t.Fatal("not found")
			}
			v, _, err := NewInstallations(Store{}).Installed(b)
			want := ""
			if tt.want != "" {
				want, _ = filepath.EvalSymlinks(filepath.Join(dir, tt.want))
			}
			if err != nil || v.Icon != want {
				t.Errorf("icon %q, %v; want %q", v.Icon, err, want)
			}
		})
	}
}

func TestInstallationsOfAFlatpakThatWasRemoved(t *testing.T) {
	root := t.TempDir()
	dir := deploy(t, root, "aarch64", "stable", "abc123")
	b, _ := NewBuilds(withFlatpakDolphin, Finder{LookPath: flatpakCommandFound,
		Flatpaks: []FlatpakRoot{{Dir: root}}, Arch: platform.ARM64}).Find("dolphin-flatpak")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	installations := NewInstallations(Store{})
	if _, found, err := installations.Installed(b); err != nil || found {
		t.Errorf("found %v, %v after removal", found, err)
	}
	if _, err := installations.CurrentExecutable(b); err == nil {
		t.Error("an executable for a removed Flatpak")
	}
}

// A Flatpak keeps its config and data where its sandbox points XDG_CONFIG_HOME and XDG_DATA_HOME: ~/.var/app/<app
// ID>, off the user's home; any other build keeps them in armcade's.
func TestFlatpakBuildHasItsOwnHome(t *testing.T) {
	c := catalog.Catalog{Emulators: map[string]catalog.Entry{
		"dolphin":         {Adapter: "dolphin", Install: catalog.Install{Type: catalog.InstallTypeAppImage}},
		"dolphin-flatpak": withFlatpakDolphin.Emulators["dolphin-flatpak"],
	}}
	root := t.TempDir()
	deploy(t, root, "aarch64", "stable", "abc123")
	builds := NewBuilds(c, Finder{LookPath: flatpakCommandFound, Flatpaks: []FlatpakRoot{{Dir: root}},
		Arch: platform.ARM64})
	base := Home{Config: "/home/u/.config", Data: "/home/u/.local/share", User: "/home/u", MachineID: "/etc/machine-id"}

	flatpak, _ := builds.Find("dolphin-flatpak")
	app := "/home/u/.var/app/" + dolphinApp
	want := Home{Config: app + "/config", Data: app + "/data", User: base.User, MachineID: base.MachineID,
		Install: catalog.InstallTypeFlatpak}
	if got := flatpak.Home(base); got != want {
		t.Errorf("dolphin-flatpak: %+v, want %+v", got, want)
	}
	dolphin, _ := builds.Find("dolphin")
	if got := dolphin.Home(base); got != base {
		t.Errorf("dolphin: %+v, want armcade's %+v", got, base)
	}
}

func TestFlatpakWrapsTheAdapterCommand(t *testing.T) {
	root := t.TempDir()
	deploy(t, root, "aarch64", "stable", "abc123")
	b, ok := NewBuilds(withFlatpakDolphin, Finder{LookPath: flatpakCommandFound,
		Flatpaks: []FlatpakRoot{{Dir: root, System: true}}, Arch: platform.ARM64}).Find("dolphin-flatpak")
	if !ok {
		t.Fatal("Flatpak not found")
	}
	cmd := Command{Args: []string{"", "-b", "-e", "/run/media/sd/Games/Mario.rvz"}, Env: []string{"A=1"}}
	got := b.Wrap(cmd, "/run/media/sd/Games")
	want := []string{"/usr/bin/flatpak", "run", "--system", "--arch=aarch64", "--branch=stable",
		"--filesystem=/run/media/sd/Games:ro", dolphinApp, "-b", "-e", "/run/media/sd/Games/Mario.rvz"}
	if !slices.Equal(got.Args, want) || !slices.Equal(got.Env, []string{"A=1"}) {
		t.Errorf("got %+v, want args %q and A=1 kept", got, want)
	}
	if got := b.Wrap(cmd); slices.ContainsFunc(got.Args, func(a string) bool { return strings.HasPrefix(a, "--filesystem") }) {
		t.Errorf("nothing exposed, yet %q", got.Args)
	}
	if got := b.Wrap(cmd, "/tmp/armcade test:dir"); !slices.Contains(got.Args, `--filesystem=/tmp/armcade test\:dir:ro`) {
		t.Errorf("a colon is escaped: %q", got.Args)
	}
	for dir, want := range map[string]string{
		`/tmp/a\b`:   `--filesystem=/tmp/a\\b:ro`,
		`/tmp/a\b:c`: `--filesystem=/tmp/a\\b\:c:ro`,
	} {
		if got := b.Wrap(cmd, dir); !slices.Contains(got.Args, want) {
			t.Errorf("a backslash is escaped before a colon: %q, want %q", got.Args, want)
		}
	}
	b.Flatpak.Root.System = false
	if got := b.Wrap(cmd); got.Args[2] != "--user" {
		t.Errorf("a user installation: %q", got.Args)
	}
	other := Build{Path: "/usr/bin/dolphin-emu"}
	if got := other.Wrap(cmd, "/x"); !slices.Equal(got.Args, cmd.Args) {
		t.Errorf("a build that is not a Flatpak changed: %q", got.Args)
	}
}
