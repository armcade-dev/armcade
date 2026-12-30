package emulators

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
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
	keys := func(core string) (all, required []string) {
		for _, f := range (RetroArch{}).CoreSystemFiles(core) {
			all = append(all, f.Key)
			if f.Required {
				required = append(required, f.Key)
			}
		}
		return all, required
	}
	for core, want := range map[string][2][]string{
		"swanstation":     {{"psx_bios"}, {"psx_bios"}},
		"pcsx_rearmed":    {{"psx_bios"}, nil}, // HLE BIOS
		"genesis_plus_gx": {{"segacd_bios_us", "segacd_bios_eu", "segacd_bios_jp"}, nil},
		"flycast":         {{"dc_bios"}, nil},
		"mednafen_saturn": {{"saturn_bios_jp", "saturn_bios_us_eu"}, {"saturn_bios_jp", "saturn_bios_us_eu"}},
		"yabasanshiro":    {{"saturn_bios_jp", "saturn_bios_us_eu"}, {"saturn_bios_jp", "saturn_bios_us_eu"}},
		"snes9x":          {nil, nil},
		"2048":            {nil, nil}, // recommended for nothing
	} {
		if all, required := keys(core); !slices.Equal(all, want[0]) || !slices.Equal(required, want[1]) {
			t.Errorf("%s: got %v (required %v), want %v (required %v)", core, all, required, want[0], want[1])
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
	missing := MissingCoreFiles(retroarch, "swanstation", map[string]string{"dc_bios": "/x"})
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
		if missing := MissingCoreFiles(retroarch, core, installed); missing != nil {
			t.Errorf("%q: %v", core, missing)
		}
	}
	saturn := []string{"saturn_bios_jp", "saturn_bios_us_eu"}
	for _, core := range []string{"mednafen_saturn", "yabasanshiro"} {
		missing := MissingCoreFiles(retroarch, core, map[string]string{"psx_bios": "/x"})
		if missing == nil || !slices.Equal(missing.Params["keys"].([]string), saturn) ||
			!reflect.DeepEqual(missing.Params["one_of"], [][]string{saturn}) {
			t.Errorf("%s without a BIOS: %+v", core, missing)
		}
		for _, key := range saturn { // either serves
			if missing := MissingCoreFiles(retroarch, core, map[string]string{key: "/x"}); missing != nil {
				t.Errorf("%s with %s alone: %v", core, key, missing)
			}
		}
	}
	if missing := MissingCoreFiles(retroarch, "swanstation", nil); missing.Params["one_of"] != nil {
		t.Errorf("a file required on its own is one of none: %+v", missing)
	}
	if MissingCoreFiles(Build{Emulator: DuckStation{}}, "swanstation", nil) != nil {
		t.Error("DuckStation loads no core")
	}
}
