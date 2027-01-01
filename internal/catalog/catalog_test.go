package catalog

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/platform"
)

func TestFilePatterns(t *testing.T) {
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
		{"banana-native", platform.ARM64, "BananaNative-r0.4.0-preview-community.4-community-aarch64.AppImage", true},
		{"banana-native", platform.ARM64, "BananaNative-r0.4.0-preview-community.4-community-aarch64.AppImage.zsync", false},
		{"peanuts-native", platform.ARM64, "PeanutsNative-0.2.3-1-r1-aarch64.AppImage", true},
		{"peanuts-native", platform.ARM64, "PeanutsNative-0.2.3-1-r1-aarch64.AppImage.sha256", false},
		{"peanuts-native", platform.ARM64, "PeanutsNative-0.2.3-1-r1-source.tar.xz", false},
		{"dolphin", platform.ARM64, "dolphin-2609b-arm64.AppImage", true},
		{"dolphin", platform.ARM64, "dolphin-2609b-aarch64.flatpak", false},
		{"dolphin-dev", platform.ARM64, "dolphin-master-2609-332-arm64.AppImage", true},
		{"dolphin-dev", platform.AMD64, "dolphin-master-2609-332-x64.AppImage", true},
		{"dolphin-dev", platform.AMD64, "dolphin-master-2609-332-x64.7z", false},
		{"rpcs3", platform.ARM64, "rpcs3-v0.0.44-20683-26c0f450_linux_aarch64.AppImage", true},
		{"rpcs3", platform.AMD64, "rpcs3-v0.0.44-20683-26c0f450_linux64.AppImage", true},
		{"rpcs3", platform.AMD64, "rpcs3-v0.0.44-20683-26c0f450_linux_aarch64.AppImage", false},
		{"azahar", platform.ARM64, "Azahar-d16299140-anylinux-aarch64.AppImage", true},
		{"azahar", platform.ARM64, "Azahar-d16299140-anylinux-aarch64.AppImage.zsync", false},
		{"azahar", platform.ARM64, "appinfo", false},
		{"azahar", platform.ARM64, "Azahar-RF-333d9c782-anylinux-aarch64.AppImage", false},
		{"azahar-rf", platform.ARM64, "Azahar-RF-333d9c782-anylinux-aarch64.AppImage", true},
		{"azahar-rf", platform.ARM64, "Azahar-RF-9fa3232b1-rc-anylinux-aarch64.AppImage", false},
		{"azahar-rf", platform.ARM64, "Azahar-RF-333d9c782-anylinux-aarch64.AppImage.sha256", false},
		{"azahar-rf", platform.ARM64, "Azahar-RF-333d9c782-anylinux-aarch64.AppImage.zsync", false},
		{"azahar-rf", platform.ARM64, "LICENSE.txt", false},
		{"azahar-rf-rc", platform.ARM64, "Azahar-RF-9fa3232b1-rc-anylinux-aarch64.AppImage", true},
		{"azahar-rf-rc", platform.ARM64, "Azahar-RF-333d9c782-anylinux-aarch64.AppImage", false},
		{"azahar-rf-rc", platform.ARM64, "Azahar-RF-9fa3232b1-rc-anylinux-aarch64.AppImage.zsync", false},
	}
	for _, tt := range tests {
		o, ok := c.Emulators[tt.emulator].Origin(tt.arch)
		if !ok {
			t.Errorf("%s: no origin for %s", tt.emulator, tt.arch)
			continue
		}
		if got := o.Files[tt.arch].MatchString(tt.name); got != tt.match {
			t.Errorf("%s %s %s: match = %v, want %v", tt.emulator, tt.arch, tt.name, got, tt.match)
		}
	}
}

func TestAzaharRunsThe3DSOnARMOnly(t *testing.T) {
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if e := c.Emulators["azahar"]; e.Adapter != "azahar" {
		t.Errorf("azahar: adapter %q, want azahar", e.Adapter)
	}
	if _, ok := c.Emulators["azahar"].Origin(platform.AMD64); ok {
		t.Error("azahar: an x86_64 origin, want none")
	}
	if got := c.Defaults["n3ds"]; len(got) != 1 || got[platform.ARM64] != "azahar-rf" {
		t.Errorf("n3ds defaults = %v, want azahar-rf on aarch64 only", got)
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
		"bad pattern": {
			`{"schema_version": 1, "emulators": {"eden": {"install": {"origins": [{"files": {"aarch64": "("}}]}}}}`, false},
		"unknown install type": {`{"schema_version": 1, "emulators": {"eden": {"install": {"type": "snap"}}}}`, true},
		"not JSON":             {`<html>`, false},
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
	e := Entry{Install: Install{Type: InstallTypeAppImage, Origins: []Origin{
		{Type: "gitlab", Files: files(platform.ARM64)},                        // a type this armcade cannot read
		{Type: "github", VersionFrom: "commit", Files: files(platform.ARM64)}, // nor a version it cannot name
		{Type: "github", Repo: "arm", Files: files(platform.ARM64)},
		{Type: "github", Repo: "x86", VersionFrom: "name", Files: files(platform.AMD64)},
	}}}
	for arch, repo := range map[platform.Arch]string{platform.ARM64: "arm", platform.AMD64: "x86"} {
		if o, ok := e.Origin(arch); !ok || o.Repo != repo {
			t.Errorf("%s: got %+v, %v; want %s", arch, o, ok, repo)
		}
	}
	if o, ok := (Entry{Install: Install{Type: InstallTypeAppImage, Origins: e.Install.Origins[:2]}}).Origin(platform.ARM64); ok {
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
		for _, o := range e.Install.Origins {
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

func TestXbox360DefaultsToXendroidPlusOnARMOnly(t *testing.T) {
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for arch, want := range map[platform.Arch]string{platform.ARM64: "xendroid-plus", platform.AMD64: "xenia-edge"} {
		if got := c.Defaults["xbox360"][arch]; got != want {
			t.Errorf("%s: %s, want %s", arch, got, want)
		}
	}
}

func TestMelonDSRunsDSGamesOnARMOnly(t *testing.T) {
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := c.Emulators["melonds"]; !ok || e.Adapter != "melonds" {
		t.Fatalf("melonds: got %+v, %v", e, ok)
	}
	if d := c.Defaults["nds"]; d[platform.ARM64] != "melonds" || d[platform.AMD64] != "" {
		t.Errorf("nds defaults: got %v, want melonds on aarch64 only", d)
	}
	o, ok := c.Emulators["melonds"].Origin(platform.ARM64)
	if !ok || !o.Files[platform.ARM64].MatchString("melonDS-aarch64.AppImage") ||
		o.Files[platform.ARM64].MatchString("melonDS-aarch64.AppImage.zsync") {
		t.Errorf("melonds aarch64 origin: %+v, %v", o, ok)
	}
	if _, ok := c.Emulators["melonds"].Origin(platform.AMD64); ok {
		t.Error("melonds: an x86_64 origin")
	}
}

// DuckStation's official builds refuse to start outside their AppImage. One the system installed is not one of them.
func TestDuckStationsAppImagesRunMounted(t *testing.T) {
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for id, e := range c.Emulators {
		if want := e.Adapter == "duckstation" && e.Install.Type == InstallTypeAppImage; e.Mounted() != want {
			t.Errorf("%s: mounted = %v, want %v", id, e.Mounted(), want)
		}
	}
}

// A build says how it gets on the device with the fields of its install type, and no others.
func TestEmbeddedBuildsInstallAsTheirTypeSays(t *testing.T) {
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for id, e := range c.Emulators {
		i := e.Install
		switch i.Type {
		case InstallTypeAppImage:
			if len(i.Origins) == 0 || len(i.Commands) != 0 {
				t.Errorf("%s: an AppImage has origins and no commands: %+v", id, i)
			}
		case InstallTypeSystem:
			if len(i.Commands) == 0 || len(i.Origins) != 0 || i.Run != "" || !strings.HasSuffix(id, "-system") {
				t.Errorf("%s: a system build is named -system and has only commands: %+v", id, i)
			}
		case InstallTypeFlatpak:
			if i.AppID == "" || len(i.Origins) != 0 || len(i.Commands) != 0 || !strings.HasSuffix(id, "-flatpak") {
				t.Errorf("%s: a Flatpak build is named -flatpak and has only an app ID: %+v", id, i)
			}
		default:
			t.Errorf("%s: install type %q", id, i.Type)
		}
	}
}

// A wrong app ID is a Flatpak never found on a device: pin each embedded Flatpak entry.
func TestEmbeddedFlatpakBuilds(t *testing.T) {
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]Entry{
		"dolphin-flatpak": {Adapter: "dolphin", Name: "Dolphin (Flatpak)", Install: Install{AppID: "org.DolphinEmu.dolphin-emu"}},
		"ppsspp-flatpak":  {Adapter: "ppsspp", Name: "PPSSPP (Flatpak)", Install: Install{AppID: "org.ppsspp.PPSSPP"}},
		"melonds-flatpak": {Adapter: "melonds", Name: "melonDS (Flatpak)", Install: Install{AppID: "net.kuribo64.melonDS"}},
		"azahar-flatpak":  {Adapter: "azahar", Name: "Azahar (Flatpak)", Install: Install{AppID: "org.azahar_emu.Azahar"}},
		"eden-flatpak":    {Adapter: "eden", Name: "Eden (Flatpak)", Install: Install{AppID: "dev.eden_emu.eden"}},
		"duckstation-flatpak": {Adapter: "duckstation", Name: "DuckStation (Flatpak)",
			Install: Install{AppID: "org.duckstation.DuckStation"}},
	} {
		got := c.Emulators[id]
		if got.Adapter != want.Adapter || got.Name != want.Name || got.Install.AppID != want.Install.AppID ||
			got.Install.Type != InstallTypeFlatpak {
			t.Errorf("%s = %+v, want %+v", id, got, want)
		}
	}
}

func TestParseReadsAFlatpakBuild(t *testing.T) {
	c, err := Parse([]byte(`{"schema_version": 1, "emulators": {"dolphin-flatpak": {"adapter": "dolphin",
		"install": {"type": "flatpak", "app_id": "org.DolphinEmu.dolphin-emu"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	e := c.Emulators["dolphin-flatpak"]
	if e.Install.Type != InstallTypeFlatpak || e.Install.AppID != "org.DolphinEmu.dolphin-emu" {
		t.Errorf("install = %+v", e.Install)
	}
	if _, ok := e.Origin(platform.ARM64); ok {
		t.Error("a flatpak build has an origin")
	}
}

// The build IDs are what users' configs and games name: dropping or renaming one breaks them.
func TestBuildIDsAreStable(t *testing.T) {
	want, err := os.ReadFile("testdata/build-ids.txt")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Embedded{}.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(maps.Keys(c.Emulators))
	if strings.Join(got, "\n")+"\n" != string(want) {
		t.Errorf("build IDs = %v, want those of testdata/build-ids.txt", got)
	}
}
