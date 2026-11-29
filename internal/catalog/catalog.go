// Package catalog says where each emulator's builds come from: the upstream project that publishes releases and,
// per CPU architecture, which release asset is the AppImage to install. Versions are not listed: they are read
// from upstream when installing. The catalog is data behind Source, embedded today and fetchable later.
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

// Catalog is every emulator armcade can download, by emulator ID.
type Catalog struct {
	SchemaVersion int              `json:"schema_version"`
	Emulators     map[string]Entry `json:"emulators"`
}

// Entry is where one emulator's builds come from.
type Entry struct {
	Upstream Upstream                         `json:"upstream"`
	Assets   map[platform.Arch]*regexp.Regexp `json:"assets"` // release asset name of the AppImage per arch
}

// Upstream is the project publishing an emulator's releases.
type Upstream struct {
	Type string `json:"type"` // forge software: "forgejo"
	URL  string `json:"url"`  // forge base URL
	Repo string `json:"repo"` // "owner/name"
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
