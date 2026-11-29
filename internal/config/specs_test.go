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

func TestClosest(t *testing.T) {
	tests := []struct {
		key, value string
		options    []string
		want       string
		ok         bool
	}{
		{Language, "es-ES", []string{"en-US", "es-ES"}, "es-ES", true},
		{Language, "es-419", []string{"en-US", "es-ES"}, "es-ES", true},
		{Language, "th-TH", []string{"en-US", "es-ES"}, "", false},
		{Region, "korea", []string{"usa", "europe"}, "", false},
		{RenderScale, "3", []string{"1", "2", "3"}, "3", true},
		{UpdatesDir, "/sd/updates", nil, "/sd/updates", true},
	}
	for _, tt := range tests {
		if got, ok := Closest(tt.key, tt.value, tt.options); got != tt.want || ok != tt.ok {
			t.Errorf("%s %q among %v: got %q, %v; want %q, %v", tt.key, tt.value, tt.options, got, ok, tt.want, tt.ok)
		}
	}
}
