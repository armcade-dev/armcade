// Package catalog lists the emulators armcade installs, each a build of a program (eden, eden-nightly-gcc): the
// adapter that runs it, the upstream project that publishes its releases and, per CPU architecture, which release
// asset is the AppImage to install, and the emulator each system runs by default. Versions are not listed: they are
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

// Entry is one emulator: a build of a program, and where its releases come from.
type Entry struct {
	Adapter  string                           `json:"adapter"` // the code that runs it: "eden" for every Eden build
	Name     string                           `json:"name"`
	Upstream Upstream                         `json:"upstream"`
	Assets   map[platform.Arch]*regexp.Regexp `json:"assets"` // release asset name of the AppImage per arch
}

// Upstream is the project publishing an emulator's releases.
type Upstream struct {
	Type  string         `json:"type"`            // how its releases are read: "forgejo", "github", or "dolphin" (its update service)
	URL   string         `json:"url"`             // base URL (github: its API, https://api.github.com)
	Repo  string         `json:"repo,omitempty"`  // forgejo, github: "owner/name"
	Track string         `json:"track,omitempty"` // dolphin: "beta" (releases) or "dev"
	Tags  *regexp.Regexp `json:"tags,omitempty"`  // github: the tags of the releases followed (none: GitHub's latest)
	// Rolling is for a github tag moved to each new build ("latest", "preview"): a build's version is when it was
	// published, and only the newest is offered.
	Rolling bool `json:"rolling,omitempty"`
	// Named is for github releases whose tag names no version but whose name does (RPCS3: "build-<commit>",
	// "0.0.44-20683"): a build's version is its release's name, and only the newest is offered.
	Named bool `json:"named,omitempty"`
}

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
