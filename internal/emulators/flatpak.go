package emulators

import (
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/platform"
)

// FlatpakRoot is a Flatpak installation: the folder holding app/<app ID>/, the user's or the system's.
type FlatpakRoot struct {
	Dir    string
	System bool
}

// FlatpakDeploy is where a Flatpak's current commit is deployed.
type FlatpakDeploy struct {
	Root   FlatpakRoot
	Arch   platform.Arch
	Branch string
	Commit string
	Dir    string // <root>/app/<app ID>/<arch>/<branch>/<commit>
}

// Finder looks for the builds the user installed outside armcade.
type Finder struct {
	LookPath func(string) (string, error) // exec.LookPath; nil finds no system or Flatpak build
	Flatpaks []FlatpakRoot                // by priority: the first holding an app wins
	Arch     platform.Arch                // the device's: a Flatpak deployed for another is not found
}

// flatpakCommand is the program that runs a Flatpak.
const flatpakCommand = "flatpak"

// findFlatpak returns the deploy of the app appID in the first root that has one built for f.Arch.
func (f Finder) findFlatpak(appID string) (FlatpakDeploy, bool) {
	for _, root := range f.Flatpaks {
		if d, ok := deployedFlatpak(root, appID, f.Arch); ok {
			return d, true
		}
	}
	return FlatpakDeploy{}, false
}

// deployedFlatpak follows root/app/<appID>/current (to <arch>/<branch>) and its active (to <commit>), the way
// Flatpak does. Not found when either is missing, the commit holds no files, or it is not built for arch.
func deployedFlatpak(root FlatpakRoot, appID string, arch platform.Arch) (FlatpakDeploy, bool) {
	appDir := filepath.Join(root.Dir, "app", appID)
	current, err := os.Readlink(filepath.Join(appDir, "current"))
	if err != nil {
		return FlatpakDeploy{}, false
	}
	branch := filepath.Base(current)
	deployArch := platform.Arch(filepath.Base(filepath.Dir(current)))
	if arch == "" || deployArch != arch {
		return FlatpakDeploy{}, false
	}
	branchDir := filepath.Join(appDir, string(deployArch), branch)
	active, err := os.Readlink(filepath.Join(branchDir, "active"))
	if err != nil {
		return FlatpakDeploy{}, false
	}
	commit := filepath.Base(active)
	dir := filepath.Join(branchDir, commit)
	if info, err := os.Stat(filepath.Join(dir, "files")); err != nil || !info.IsDir() {
		return FlatpakDeploy{}, false
	}
	return FlatpakDeploy{Root: root, Arch: deployArch, Branch: branch, Commit: commit, Dir: dir}, true
}

// Flatpak finds the builds installed as Flatpaks. It installs nothing: flatpak does.
type Flatpak struct{}

// Installed returns b as deployed: its newest release as the version, the deploy's time as the date.
func (Flatpak) Installed(b Build) (Version, bool, error) {
	if b.Flatpak == nil {
		return Version{}, false, nil
	}
	info, err := os.Stat(b.Flatpak.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return Version{}, false, nil
	}
	if err != nil {
		return Version{}, false, err
	}
	// OSTree zeroes the times of what a commit holds: the folder's is when it was deployed.
	return Version{Version: flatpakVersion(b), InstalledAt: info.ModTime().UTC(), Icon: flatpakIcon(b)}, true, nil
}

// flatpakIcon returns the icon the app exports to the desktop: its scalable one, else its largest PNG; "" when none.
func flatpakIcon(b Build) string {
	icons, app := filepath.Join("export", "share", "icons", "hicolor"), b.Entry.Install.AppID
	if icon := fileWithin(b.Flatpak.Dir, filepath.Join(icons, "scalable", "apps", app+".svg")); icon != "" {
		return icon
	}
	sizes, _ := os.ReadDir(filepath.Join(b.Flatpak.Dir, icons)) // <n>x<n> folders; none when unreadable
	best, largest := "", 0
	for _, size := range sizes {
		w, h, _ := strings.Cut(size.Name(), "x")
		n, err := strconv.Atoi(w)
		if err != nil || w != h || n <= largest {
			continue
		}
		if icon := fileWithin(b.Flatpak.Dir, filepath.Join(icons, size.Name(), "apps", app+".png")); icon != "" {
			best, largest = icon, n
		}
	}
	return best
}

// CurrentExecutable returns the flatpak command, which runs b.
func (f Flatpak) CurrentExecutable(b Build) (string, error) {
	_, ok, err := f.Installed(b)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", NotInstalled(b)
	}
	return b.Path, nil
}

// flatpakVersion is the newest release the app's metainfo (or appdata) lists, else the commit's first 12 characters.
func flatpakVersion(b Build) string {
	appID := b.Entry.Install.AppID
	for _, name := range []string{
		filepath.Join("metainfo", appID+".metainfo.xml"), filepath.Join("appdata", appID+".appdata.xml"),
	} {
		if v := releaseVersion(filepath.Join(b.Flatpak.Dir, "files", "share", name)); v != "" {
			return v
		}
	}
	return b.Flatpak.Commit[:min(12, len(b.Flatpak.Commit))]
}

// releaseVersion returns the first release of an AppStream file, newest first; "" when unreadable or none.
func releaseVersion(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var c struct {
		Releases []struct {
			Version string `xml:"version,attr"`
		} `xml:"releases>release"`
	}
	if xml.Unmarshal(data, &c) != nil || len(c.Releases) == 0 {
		return ""
	}
	return c.Releases[0].Version
}

// filesystemPath escapes dir for --filesystem, which reads `\` as its escape character and `:` as the mode separator.
func filesystemPath(dir string) string {
	return strings.NewReplacer(`\`, `\\`, ":", `\:`).Replace(dir)
}

// Wrap runs cmd through flatpak run when x is a Flatpak, replacing cmd.Args[0], the executable the adapter was given,
// and exposing the folders of expose readable but not writable to the sandbox; any other build's cmd is returned unchanged. The
// environment is not wrapped: flatpak run passes the caller's on, so cmd.Env stays for the caller to merge.
func (x Build) Wrap(cmd Command, expose ...string) Command {
	d := x.Flatpak
	if d == nil {
		return cmd
	}
	installation := "--user"
	if d.Root.System {
		installation = "--system"
	}
	args := []string{x.Path, "run", installation, "--arch=" + string(d.Arch), "--branch=" + d.Branch}
	for _, dir := range expose {
		args = append(args, "--filesystem="+filesystemPath(dir)+":ro")
	}
	args = append(args, x.Entry.Install.AppID)
	return Command{Args: append(args, cmd.Args[1:]...), Env: cmd.Env}
}
