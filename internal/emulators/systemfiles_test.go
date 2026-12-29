package emulators

import (
	"reflect"
	"testing"
)

func TestMissingFilesTakesOneOfASet(t *testing.T) {
	lone := SystemFile{Key: "keys", Required: true}
	extra := SystemFile{Key: "fonts"}
	jp := SystemFile{Key: "bios_jp", Required: true, Set: "bios"}
	us := SystemFile{Key: "bios_us", Required: true, Set: "bios"}
	old := SystemFile{Key: "bios_old", Set: "bios"} // of the set, asked of nobody
	a, b := SystemFile{Key: "rom_a", Required: true, Set: "rom"}, SystemFile{Key: "rom_b", Required: true, Set: "rom"}
	for name, tt := range map[string]struct {
		files     []SystemFile
		installed []string
		keys      []string
		oneOf     [][]string
	}{
		"nothing required":            {[]SystemFile{extra, old}, nil, nil, nil},
		"a file on its own":           {[]SystemFile{lone, extra}, nil, []string{"keys"}, nil},
		"a set":                       {[]SystemFile{jp, us}, nil, []string{"bios_jp", "bios_us"}, [][]string{{"bios_jp", "bios_us"}}},
		"a set with one there":        {[]SystemFile{jp, us}, []string{"bios_us"}, nil, nil},
		"a set served by an optional": {[]SystemFile{jp, us, old}, []string{"bios_old"}, nil, nil},
		"a file and a set":            {[]SystemFile{jp, lone, us}, nil, []string{"bios_jp", "keys", "bios_us"}, [][]string{{"bios_jp", "bios_us"}}},
		"two sets, one served": {[]SystemFile{jp, a, us, b}, []string{"bios_jp"}, []string{"rom_a", "rom_b"},
			[][]string{{"rom_a", "rom_b"}}},
		"two sets": {[]SystemFile{jp, a, us, b}, nil, []string{"bios_jp", "rom_a", "bios_us", "rom_b"},
			[][]string{{"bios_jp", "bios_us"}, {"rom_a", "rom_b"}}},
	} {
		installed := make(map[string]string, len(tt.installed))
		for _, key := range tt.installed {
			installed[key] = "/x"
		}
		keys, oneOf := missingFiles(tt.files, installed)
		if !reflect.DeepEqual(keys, tt.keys) || !reflect.DeepEqual(oneOf, tt.oneOf) {
			t.Errorf("%s: missing %v, one of %v; want %v, %v", name, keys, oneOf, tt.keys, tt.oneOf)
		}
	}
}

func TestSystemFilesMissingSaysWhichOneIsEnough(t *testing.T) {
	files := []SystemFile{{Key: "keys", Required: true}, {Key: "bios_jp", Required: true, Set: "bios"},
		{Key: "bios_us", Required: true, Set: "bios"}}
	missing := systemFilesMissing(Build{Emulator: RetroArch{}}, "", files, nil)
	if want := "RetroArch needs system files: keys; one of bios_jp, bios_us"; missing.Message != want {
		t.Errorf("message %q, want %q", missing.Message, want)
	}
	if systemFilesMissing(Build{Emulator: RetroArch{}}, "", files, map[string]string{"keys": "/x", "bios_us": "/x"}) != nil {
		t.Error("nothing missing is a problem")
	}
}
