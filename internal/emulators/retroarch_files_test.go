package emulators

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

func TestRetroArchsCoresShareItsSystemFolder(t *testing.T) {
	home := Home{Config: t.TempDir()}
	src := t.TempDir()
	file := func(name string, size int) string {
		path := filepath.Join(src, name)
		if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	system := filepath.Join(home.Config, "retroarch", "system")
	ra := RetroArch{}

	err := ra.InstallSystemFile(home, "psx_bios", file("SCPH-1001.BIN", 1000))
	if errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("a file of another size: %v", err)
	}
	if err := ra.InstallSystemFile(home, "psx_bios", file("scph5501.bin", psxBIOSSize)); err != nil {
		t.Fatal(err)
	}
	err = ra.InstallSystemFile(home, "saturn_bios_jp", file("sega_101.bin", 1000))
	if errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("a Saturn BIOS of another size: %v", err)
	}
	err = ra.InstallSystemFile(home, "psx_bios", file("sega_101.bin", psxBIOSSize))
	if errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("a file named as a Saturn BIOS, given as a PlayStation's: %v", err)
	}
	if err := ra.InstallSystemFile(home, "saturn_bios_us_eu", file("Saturn BIOS (USA).bin", saturnBIOSSize)); err != nil {
		t.Fatal(err)
	}
	if err := ra.InstallSystemFile(home, "dc_bios", file("dc_boot.bin", 2<<20)); err != nil {
		t.Fatal(err)
	}
	if err := ra.InstallSystemFile(home, "segacd_bios_eu", file("mpr-14088.bin", 128<<10)); err != nil {
		t.Fatal(err)
	}
	got, err := ra.InstalledSystemFiles(home)
	want := map[string]string{
		"psx_bios":          filepath.Join(system, "scph5501.bin"), // its own name: PCSX-ReARMed looks for it
		"dc_bios":           filepath.Join(system, "dc", "dc_boot.bin"),
		"segacd_bios_eu":    filepath.Join(system, "bios_CD_E.bin"),
		"saturn_bios_us_eu": filepath.Join(system, "mpr-17933.bin"),
	}
	if err != nil || len(got) != len(want) {
		t.Fatalf("installed %v, %v", got, err)
	}
	for key, path := range want {
		if got[key] != path {
			t.Errorf("%s at %s, want %s", key, got[key], path)
		}
	}
	if err := ra.InstallSystemFile(home, "bios", file("x", 1)); err == nil {
		t.Error("RetroArch's cores read no bios")
	}
}

func TestACoreReadsTheFilesOfItsSystems(t *testing.T) {
	segacd := []string{"segacd_bios_us", "segacd_bios_eu", "segacd_bios_jp"}
	saturn := []string{"saturn_bios_jp", "saturn_bios_us_eu"}
	for _, tt := range []struct {
		core          string
		system        systems.ID // "" for all the core runs
		all, required []string
		set           string       // of each file
		only          []systems.ID // the systems each file says it is for
	}{
		{core: "swanstation", all: []string{"psx_bios"}, required: []string{"psx_bios"}},
		{core: "swanstation", system: systems.PSXID, all: []string{"psx_bios"}, required: []string{"psx_bios"}},
		{core: "pcsx_rearmed", all: []string{"psx_bios"}}, // HLE BIOS
		{core: "flycast", all: []string{"dc_bios"}},
		{core: "flycast", system: systems.DreamcastID, all: []string{"dc_bios"}},
		{core: "mednafen_saturn", all: saturn, required: saturn, set: "saturn_bios"},
		{core: "yabasanshiro", system: systems.SaturnID, all: saturn, required: saturn, set: "saturn_bios"},
		// Needed for one of the core's systems: not of the core whatever it runs.
		{core: "genesis_plus_gx", all: segacd, only: []systems.ID{systems.SegaCDID}},
		{core: "genesis_plus_gx", system: systems.SegaCDID, all: segacd, required: segacd, set: "segacd_bios"},
		{core: "genesis_plus_gx_wide", system: systems.SegaCDID, all: segacd, required: segacd, set: "segacd_bios"},
		{core: "picodrive", system: systems.SegaCDID, all: segacd, required: segacd, set: "segacd_bios"},
		{core: "genesis_plus_gx", system: systems.MegaDriveID},
		{core: "picodrive", system: systems.Sega32XID},
		{core: "clownmdemu", all: segacd, only: []systems.ID{systems.SegaCDID}},
		{core: "clownmdemu", system: systems.SegaCDID, all: segacd}, // its own boot ROM
		{core: "snes9x"},
		{core: "2048"}, // recommended for nothing
		{core: "2048", system: systems.SegaCDID},
	} {
		var all, required []string
		for _, f := range (RetroArch{}).CoreSystemFiles(tt.core, tt.system) {
			all = append(all, f.Key)
			if f.Required {
				required = append(required, f.Key)
			}
			if f.Set != tt.set || !slices.Equal(f.Systems, tt.only) {
				t.Errorf("%s for %q: %s of set %q for %v, want %q for %v", tt.core, tt.system, f.Key, f.Set, f.Systems,
					tt.set, tt.only)
			}
		}
		if !slices.Equal(all, tt.all) || !slices.Equal(required, tt.required) {
			t.Errorf("%s for %q: got %v (required %v), want %v (required %v)", tt.core, tt.system, all, required, tt.all,
				tt.required)
		}
	}
}

// RetroArch runs every system, so each of its files says which it is for; a set, where a core needs one of it
// whatever it runs.
func TestRetroArchsFilesSayTheirSystem(t *testing.T) {
	sets := map[string]string{"saturn_bios_jp": "saturn_bios", "saturn_bios_us_eu": "saturn_bios"}
	want := map[string]systems.ID{"psx_bios": systems.PSXID, "segacd_bios_us": systems.SegaCDID,
		"segacd_bios_eu": systems.SegaCDID, "segacd_bios_jp": systems.SegaCDID, "saturn_bios_jp": systems.SaturnID,
		"saturn_bios_us_eu": systems.SaturnID, "dc_bios": systems.DreamcastID}
	files := (RetroArch{}).SystemFiles()
	if len(files) != len(want) {
		t.Errorf("got %d files, want %d", len(files), len(want))
	}
	for _, f := range files {
		if !slices.Equal(f.Systems, []systems.ID{want[f.Key]}) || f.Set != sets[f.Key] {
			t.Errorf("%s: for %v, of set %q", f.Key, f.Systems, f.Set)
		}
	}
}

func TestAMegaCDBIOSIsMissingForMegaCDAlone(t *testing.T) {
	retroarch := Build{ID: "retroarch", Emulator: RetroArch{}}
	keys := []string{"segacd_bios_us", "segacd_bios_eu", "segacd_bios_jp"}
	missing := MissingCoreFiles(retroarch, "genesis_plus_gx", systems.SegaCDID, nil)
	if missing == nil || !slices.Equal(missing.Params["keys"].([]string), keys) ||
		!reflect.DeepEqual(missing.Params["one_of"], [][]string{keys}) || missing.Params["core"] != "genesis_plus_gx" ||
		missing.Params["build"] != "retroarch" {
		t.Errorf("Mega-CD without a BIOS: %+v", missing)
	}
	for _, key := range keys { // any serves
		if missing := MissingCoreFiles(retroarch, "genesis_plus_gx", systems.SegaCDID, map[string]string{key: "/x"}); missing != nil {
			t.Errorf("Mega-CD with %s alone: %v", key, missing)
		}
	}
	for _, system := range []systems.ID{systems.MegaDriveID, ""} {
		if missing := MissingCoreFiles(retroarch, "genesis_plus_gx", system, nil); missing != nil {
			t.Errorf("%q: %v", system, missing)
		}
	}
}

func TestRetroArchsCoresRequireTheirOwnFiles(t *testing.T) {
	for _, f := range (RetroArch{}).SystemFiles() {
		if f.Required {
			t.Errorf("%s required of RetroArch itself, whatever core it loads", f.Key)
		}
	}
	retroarch := Build{ID: "retroarch", Emulator: RetroArch{}}
	if MissingSystemFiles(retroarch, nil) != nil {
		t.Error("RetroArch alone needs no file")
	}
	missing := MissingCoreFiles(retroarch, "swanstation", systems.PSXID, map[string]string{"dc_bios": "/x"})
	if missing == nil || missing.Code != errs.CodeSystemFilesMissing || missing.Params["core"] != "swanstation" ||
		!slices.Equal(missing.Params["keys"].([]string), []string{"psx_bios"}) {
		t.Errorf("swanstation without a BIOS: %+v", missing)
	}
	for core, installed := range map[string]map[string]string{
		"swanstation":  {"psx_bios": "/x"},
		"pcsx_rearmed": nil, // HLE BIOS
		"flycast":      nil, // its own BIOS
		"":             nil, // no core
	} {
		if missing := MissingCoreFiles(retroarch, core, "", installed); missing != nil {
			t.Errorf("%q: %v", core, missing)
		}
	}
	saturn := []string{"saturn_bios_jp", "saturn_bios_us_eu"}
	for _, core := range []string{"mednafen_saturn", "yabasanshiro"} {
		missing := MissingCoreFiles(retroarch, core, "", map[string]string{"psx_bios": "/x"})
		if missing == nil || !slices.Equal(missing.Params["keys"].([]string), saturn) ||
			!reflect.DeepEqual(missing.Params["one_of"], [][]string{saturn}) {
			t.Errorf("%s without a BIOS: %+v", core, missing)
		}
		for _, key := range saturn { // either serves
			if missing := MissingCoreFiles(retroarch, core, "", map[string]string{key: "/x"}); missing != nil {
				t.Errorf("%s with %s alone: %v", core, key, missing)
			}
		}
	}
	if missing := MissingCoreFiles(retroarch, "swanstation", systems.PSXID, nil); missing.Params["one_of"] != nil {
		t.Errorf("a file required on its own is one of none: %+v", missing)
	}
	if MissingCoreFiles(Build{Emulator: DuckStation{}}, "swanstation", systems.PSXID, nil) != nil {
		t.Error("DuckStation loads no core")
	}
}
