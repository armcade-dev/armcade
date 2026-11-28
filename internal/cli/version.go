package cli

import (
	"runtime/debug"

	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/spf13/cobra"
)

// version is set at build time: -ldflags "-X github.com/armcade-dev/armcade/internal/cli.version=v0.1.0".
var version = "dev"

// apiVersion is the CLI contract version (JSON shapes and error codes); bump it on incompatible changes.
const apiVersion = 1

// VersionInfo is the output of `armcade version`.
type VersionInfo struct {
	Version  string        `json:"version"`
	API      int           `json:"api"`
	Revision string        `json:"revision,omitempty"`
	Arch     platform.Arch `json:"arch"`
}

func (v VersionInfo) String() string {
	s := "armcade " + v.Version
	if v.Revision != "" && v.Revision != v.Version {
		s += " (" + v.Revision + ")"
	}
	return s + " " + string(v.Arch)
}

func newVersionCmd(env *Env) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the armcade version",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return env.Print(currentVersion(env.Arch))
		},
	}
}

func currentVersion(arch platform.Arch) VersionInfo {
	info := VersionInfo{Version: version, API: apiVersion, Arch: arch}
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, s := range build.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				info.Revision = s.Value[:7]
			}
		}
	}
	return info
}
