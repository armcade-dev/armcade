// Package catalog lists the emulators armcade installs, each a build of a program (eden, eden-nightly-gcc): the
// adapter that runs it, where its releases are published and, per CPU architecture, which file in them is the
// AppImage to install, and the emulator each system runs by default. Versions are not listed: they are
// read from upstream when installing. The catalog is data behind Source, embedded today and fetchable later; builds
// are never removed from it, as installed ones must keep finding their adapter.
package catalog

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/armcade-dev/armcade/internal/platform"
)

// SchemaVersion is the newest catalog format this armcade reads.
const SchemaVersion = 1

//go:embed catalog.json
var embedded []byte

// Catalog is every emulator armcade can download, by ID, and the one each system runs by default, per arch.
type Catalog struct {
	SchemaVersion int                                 `json:"schema_version"`
	Emulators     map[string]Entry                    `json:"emulators"`
	Defaults      map[string]map[platform.Arch]string `json:"defaults"` // system → arch → emulator ID
}

// Entry is one emulator: a build of a program, and how it gets on the device.
type Entry struct {
	Adapter string  `json:"adapter"` // the code that runs it: "eden" for every Eden build
	Name    string  `json:"name"`
	Install Install `json:"install"`
}

// Install is how a build gets on the device. Its Type says which of the other fields it reads.
type Install struct {
	Type InstallType `json:"type"`
	// Origins are where an AppImage's releases are published. Most builds have one; RPCS3 publishes each arch in
	// its own repository.
	Origins []Origin `json:"origins,omitempty"`
	// Run is how an AppImage runs: extracted (the default, ""), or RunTypeMounted.
	Run RunType `json:"run,omitempty"`
	// Commands are the names a system's package may give the program, the first found in PATH being the one used.
	// Data, not adapter code: distributions rename binaries more often than armcade ships.
	Commands []string `json:"commands,omitempty"`
	// AppID is a Flatpak's application ID ("org.DolphinEmu.dolphin-emu"), the name it is installed and run by.
	AppID string `json:"app_id,omitempty"`
}

// InstallType is a way a build gets on the device. A build of a type this armcade does not know is unavailable.
type InstallType string

// The install types this armcade knows.
const (
	// InstallTypeAppImage is a build armcade downloads from its releases as an AppImage.
	InstallTypeAppImage InstallType = "appimage"
	// InstallTypeSystem is a program the system installed (pacman, apt): armcade only finds and runs it.
	InstallTypeSystem InstallType = "system"
	// InstallTypeFlatpak is a Flatpak the user installed: armcade only finds and runs it.
	InstallTypeFlatpak InstallType = "flatpak"
)

// RunType is how a build's AppImage runs.
type RunType string

// RunTypeMounted is the RunType of a build that only starts from its AppImage, mounted by the AppImage's own
// runtime: DuckStation's official builds check they run from one. Every other build runs extracted, as Steam ending
// a game takes the mount away under an emulator still exiting.
const RunTypeMounted RunType = "mounted"

// Mounted tells whether the build runs from its AppImage instead of its extracted files.
func (e Entry) Mounted() bool { return e.Install.Run == RunTypeMounted }

// Origin is where a build's releases are published, and the file of each arch in them.
type Origin struct {
	Type  OriginType `json:"type"`            // forgejo, github or dolphin (its update service)
	URL   string     `json:"url,omitempty"`   // base URL: required for forgejo; github and dolphin default to their own
	Repo  string     `json:"repo,omitempty"`  // forgejo, github: "owner/name"
	Track string     `json:"track,omitempty"` // dolphin: "beta" (releases) or "dev"
	// Tags picks the github releases followed among a repository's (none: the one GitHub marks latest). A group
	// named version versions a build by what it captures of the tag, and the newest alone is offered.
	Tags *regexp.Regexp `json:"tags,omitempty"`
	// VersionFrom is what names a github build's version: its "tag" (the default); its release's "name", for a tag
	// that names none (RPCS3's "build-<commit>"); or when it was "published", for a tag moved to each new build
	// (DuckStation's "latest"). Only a tag-versioned build can be installed at an older version.
	VersionFrom VersionSource                    `json:"version_from,omitempty"`
	Files       map[platform.Arch]*regexp.Regexp `json:"files"` // the AppImage's file name, per arch
}

// Origin returns the origin publishing the build for arch. One this armcade cannot read (a newer type) is skipped,
// so a newer catalog's build is only unavailable.
func (e Entry) Origin(arch platform.Arch) (Origin, bool) {
	if e.Install.Type != InstallTypeAppImage {
		return Origin{}, false
	}
	for _, o := range e.Install.Origins {
		if o.Files[arch] != nil && o.readable() {
			return o, true
		}
	}
	return Origin{}, false
}

func (o Origin) readable() bool {
	switch o.Type {
	case OriginTypeForgejo, OriginTypeDolphin:
		return true
	case OriginTypeGitHub:
		switch o.VersionFrom {
		case "", VersionSourceTag, VersionSourceName, VersionSourcePublished:
			return true
		}
	}
	return false
}

// OriginType is the kind of service publishing a build's releases; package upstream reads each.
type OriginType string

// The origin types this armcade reads.
const (
	OriginTypeForgejo OriginType = "forgejo"
	OriginTypeGitHub  OriginType = "github"
	OriginTypeDolphin OriginType = "dolphin" // Dolphin's update service
)

// VersionSource is what names a github build's version (see Origin.VersionFrom).
type VersionSource string

// The version sources this armcade reads.
const (
	VersionSourceTag       VersionSource = "tag"
	VersionSourceName      VersionSource = "name"      // the release's name
	VersionSourcePublished VersionSource = "published" // when the release was published
)

// Source provides the catalog. Embedded is the one used today; a remote source can replace it without
// changing callers.
type Source interface {
	Load(ctx context.Context) (Catalog, error)
}

// Embedded is the catalog built into the binary.
type Embedded struct{}

// Load parses the embedded catalog.
func (Embedded) Load(context.Context) (Catalog, error) { return Parse(embedded) }

// Parse reads a catalog. Unknown fields are ignored so newer catalogs stay readable; a newer schema is not.
func Parse(data []byte) (Catalog, error) {
	var c Catalog
	if err := json.Unmarshal(data, &c); err != nil {
		return Catalog{}, fmt.Errorf("catalog: %w", err)
	}
	if c.SchemaVersion < 1 || c.SchemaVersion > SchemaVersion {
		return Catalog{}, fmt.Errorf("catalog: unsupported schema version %d", c.SchemaVersion)
	}
	return c, nil
}
