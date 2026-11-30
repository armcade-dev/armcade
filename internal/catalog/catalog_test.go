package catalog

import (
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
		if got := c.Emulators[tt.emulator].Assets[tt.arch].MatchString(tt.name); got != tt.match {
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
		"bad pattern":            {`{"schema_version": 1, "emulators": {"eden": {"assets": {"aarch64": "("}}}}`, false},
		"not JSON":               {`<html>`, false},
	}
	for name, tt := range tests {
		if _, err := Parse([]byte(tt.data)); (err == nil) != tt.ok {
			t.Errorf("%s: err = %v, want ok %v", name, err, tt.ok)
		}
	}
}
