package emulators

import (
	"os"
	"path/filepath"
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
	if err := ra.InstallSystemFile(home, "dc_bios", file("dc_boot.bin", 2<<20)); err != nil {
		t.Fatal(err)
	}
	if err := ra.InstallSystemFile(home, "segacd_bios_eu", file("mpr-14088.bin", 128<<10)); err != nil {
		t.Fatal(err)
	}
	got, err := ra.InstalledSystemFiles(home)
	want := map[string]string{
		"psx_bios":       filepath.Join(system, "scph5501.bin"), // its own name: PCSX-ReARMed looks for it
		"dc_bios":        filepath.Join(system, "dc", "dc_boot.bin"),
		"segacd_bios_eu": filepath.Join(system, "bios_CD_E.bin"),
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

func TestRetroArchsCoresRequireTheirOwnFiles(t *testing.T) {
	for _, f := range (RetroArch{}).SystemFiles() {
		if f.Required {
			t.Errorf("%s required of RetroArch itself, whatever core it loads", f.Key)
		}
	}
	if MissingSystemFiles(RetroArch{}, nil) != nil {
		t.Error("RetroArch alone needs no file")
	}
	missing := MissingCoreFiles(RetroArch{}, "swanstation", map[string]string{"dc_bios": "/x"})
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
		if missing := MissingCoreFiles(RetroArch{}, core, installed); missing != nil {
			t.Errorf("%q: %v", core, missing)
		}
	}
	if MissingCoreFiles(DuckStation{}, "swanstation", nil) != nil {
		t.Error("DuckStation loads no core")
	}
}
