package catalog

import (
	"regexp"
	"testing"

	"github.com/armcade-dev/armcade/internal/platform"
)

func TestEdenAssetPatterns(t *testing.T) {
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		emulator string
		arch     platform.Arch
		name     string
		match    bool
	}{
		{"eden", platform.ARM64, "Eden-Linux-v0.2.1-aarch64-clang-pgo.AppImage", true},
		{"eden", platform.ARM64, "Eden-Linux-v0.2.0-rc1-aarch64-clang-pgo.AppImage", true},
		{"eden", platform.ARM64, "Eden-Linux-v0.2.1-aarch64-gcc-standard.AppImage", false},
		{"eden", platform.ARM64, "Eden-Linux-aarch64-clang-pgo.AppImage.zsync", false},
		{"eden", platform.ARM64, "Eden-Linux-v0.2.1-amd64-clang-pgo.AppImage", false},
		{"eden", platform.AMD64, "Eden-Linux-v0.2.1-amd64-clang-pgo.AppImage", true},
		{"eden", platform.AMD64, "Eden-Linux-v0.2.1-steamdeck-clang-pgo.AppImage", false},
		{"eden-gcc", platform.ARM64, "Eden-Linux-v0.2.1-aarch64-gcc-standard.AppImage", true},
		{"eden-gcc", platform.ARM64, "Eden-Linux-v0.2.1-aarch64-clang-pgo.AppImage", false},
		{"eden-nightly-gcc", platform.ARM64, "Eden-Linux-ef22d01ad2-aarch64-gcc-standard.AppImage", true},
		{"eden-nightly-gcc", platform.ARM64, "Eden-Linux-aarch64-gcc-standard.AppImage", false}, // unversioned copy
		{"eden-nightly", platform.AMD64, "Eden-Linux-ef22d01ad2-amd64-clang-pgo.AppImage", true},
		{"dolphin", platform.ARM64, "dolphin-2609b-arm64.AppImage", true},
		{"dolphin", platform.ARM64, "dolphin-2609b-aarch64.flatpak", false},
		{"dolphin-dev", platform.ARM64, "dolphin-master-2609-332-arm64.AppImage", true},
		{"dolphin-dev", platform.AMD64, "dolphin-master-2609-332-x64.AppImage", true},
		{"dolphin-dev", platform.AMD64, "dolphin-master-2609-332-x64.7z", false},
	}
	for _, tt := range tests {
		if got := c.Emulators[tt.emulator].Origins[0].Files[tt.arch].MatchString(tt.name); got != tt.match {
			t.Errorf("%s %s %s: match = %v, want %v", tt.emulator, tt.arch, tt.name, got, tt.match)
		}
	}
}

func TestParse(t *testing.T) {
	tests := map[string]struct {
		data string
		ok   bool
	}{
		"unknown fields ignored": {`{"schema_version": 1, "emulators": {}, "mirrors": []}`, true},
		"newer schema":           {`{"schema_version": 2, "emulators": {}}`, false},
		"no schema":              {`{"emulators": {}}`, false},
		"bad pattern":            {`{"schema_version": 1, "emulators": {"eden": {"origins": [{"files": {"aarch64": "("}}]}}}`, false},
		"not JSON":               {`<html>`, false},
	}
	for name, tt := range tests {
		if _, err := Parse([]byte(tt.data)); (err == nil) != tt.ok {
			t.Errorf("%s: err = %v, want ok %v", name, err, tt.ok)
		}
	}
}

func TestOriginOfAnArch(t *testing.T) {
	files := func(arch platform.Arch) map[platform.Arch]*regexp.Regexp {
		return map[platform.Arch]*regexp.Regexp{arch: regexp.MustCompile("x")}
	}
	e := Entry{Origins: []Origin{
		{Type: "gitlab", Files: files(platform.ARM64)},                        // a type this armcade cannot read
		{Type: "github", VersionFrom: "commit", Files: files(platform.ARM64)}, // nor a version it cannot name
		{Type: "github", Repo: "arm", Files: files(platform.ARM64)},
		{Type: "github", Repo: "x86", VersionFrom: "name", Files: files(platform.AMD64)},
	}}
	for arch, repo := range map[platform.Arch]string{platform.ARM64: "arm", platform.AMD64: "x86"} {
		if o, ok := e.Origin(arch); !ok || o.Repo != repo {
			t.Errorf("%s: got %+v, %v; want %s", arch, o, ok, repo)
		}
	}
	if o, ok := (Entry{Origins: e.Origins[:2]}).Origin(platform.ARM64); ok {
		t.Errorf("unreadable origins: got %+v", o)
	}
}

func TestEmbeddedBuildsHaveOneOriginPerArch(t *testing.T) {
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for id, e := range c.Emulators {
		seen := map[platform.Arch]bool{}
		for _, o := range e.Origins {
			if !o.readable() {
				t.Errorf("%s: origin %+v cannot be read", id, o)
			}
			for arch := range o.Files {
				if seen[arch] {
					t.Errorf("%s: two origins for %s", id, arch)
				}
				seen[arch] = true
			}
		}
	}
}
