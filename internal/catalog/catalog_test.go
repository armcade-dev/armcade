package catalog

import (
	"testing"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/platform"
)

func TestEmbeddedCoversEveryEmulatorAndArch(t *testing.T) {
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range emulators.All() {
		entry, ok := c.Emulators[e.ID()]
		if !ok {
			t.Errorf("%s: no catalog entry", e.ID())
			continue
		}
		for _, arch := range platform.Supported() {
			if entry.Assets[arch] == nil {
				t.Errorf("%s: no asset for %s", e.ID(), arch)
			}
		}
	}
}

func TestEdenAssetPatterns(t *testing.T) {
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	assets := c.Emulators["eden"].Assets
	tests := []struct {
		arch  platform.Arch
		name  string
		match bool
	}{
		{platform.ARM64, "Eden-Linux-v0.2.1-aarch64-clang-pgo.AppImage", true},
		{platform.ARM64, "Eden-Linux-v0.2.0-rc1-aarch64-clang-pgo.AppImage", true},
		{platform.ARM64, "Eden-Linux-v0.2.1-aarch64-gcc-standard.AppImage", false},
		{platform.ARM64, "Eden-Linux-aarch64-clang-pgo.AppImage.zsync", false},
		{platform.ARM64, "Eden-Linux-v0.2.1-amd64-clang-pgo.AppImage", false},
		{platform.AMD64, "Eden-Linux-v0.2.1-amd64-clang-pgo.AppImage", true},
		{platform.AMD64, "Eden-Linux-v0.2.1-steamdeck-clang-pgo.AppImage", false},
	}
	for _, tt := range tests {
		if got := assets[tt.arch].MatchString(tt.name); got != tt.match {
			t.Errorf("%s %s: match = %v, want %v", tt.arch, tt.name, got, tt.match)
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
