package config

import (
	"path/filepath"
	"testing"
)

func TestNormalise(t *testing.T) {
	abs, _ := filepath.Abs("bios")
	path, _ := FindSpec(SystemFilesDir)
	language, _ := FindSpec(Language)
	tests := []struct {
		spec      Spec
		raw, want string
		ok        bool
	}{
		{path, "bios", abs, true},
		{path, "", "", false},
		{language, "es-ES", "es-ES", true},
		{language, "klingon", "klingon", false},
	}
	for _, tt := range tests {
		if got, ok := tt.spec.Normalise(tt.raw); ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("%s %q: got %q, %v", tt.spec.Key, tt.raw, got, ok)
		}
	}
}
