package device

import (
	"slices"
	"testing"
	"testing/fstest"
)

const inputDevices = `I: Bus=0019 Vendor=0000 Product=0001 Version=0000
N: Name="Power Button"
H: Handlers=kbd event0

I: Bus=0003 Vendor=28de Product=11ff Version=0001
N: Name="Microsoft X-Box 360 pad 0"
H: Handlers=event5 js0

I: Bus=0018 Vendor=2f24 Product=0137 Version=0001
N: Name="AYN Odin3 Gamepad"
H: Handlers=js1 event6
`

func TestDetect(t *testing.T) {
	root := fstest.MapFS{
		"proc/bus/input/devices":                            {Data: []byte(inputDevices)},
		"sys/class/drm/card0-DSI-1/status":                  {Data: []byte("connected\n")},
		"sys/class/drm/card0-DSI-1/modes":                   {Data: []byte("1080x1920\n720x1280\n")},
		"sys/class/drm/card0-HDMI-A-1/status":               {Data: []byte("disconnected\n")},
		"usr/share/vulkan/icd.d/freedreno_icd.aarch64.json": {Data: []byte("{}")},
		"usr/share/vulkan/icd.d/lvp_icd.aarch64.json":       {Data: []byte("{}")},
	}
	env := map[string]string{"LANG": "es_ES.UTF-8"}
	info := Detect(Source{Root: root, Getenv: func(k string) string { return env[k] }, PageSize: 4096, Arch: "aarch64"})
	if info.PageSize != 4096 || info.Language != "es-ES" || info.Arch != "aarch64" {
		t.Errorf("got %+v", info)
	}
	if len(info.Controllers) != 2 || info.Controllers[0] != (Controller{"Microsoft X-Box 360 pad 0", "28de", "11ff"}) ||
		info.Controllers[1].Name != "AYN Odin3 Gamepad" {
		t.Errorf("controllers: %+v", info.Controllers)
	}
	if len(info.Screens) != 1 || info.Screens[0] != (Screen{"DSI-1", "1080x1920"}) {
		t.Errorf("screens: %+v", info.Screens)
	}
	if !slices.Equal(info.Vulkan, []string{"freedreno", "lvp"}) {
		t.Errorf("vulkan: %v", info.Vulkan)
	}
}

func TestLanguage(t *testing.T) {
	tests := map[string]map[string]string{
		"":       {},
		"en-US":  {"LANG": "en_US.UTF-8"},
		"fr-FR":  {"LC_ALL": "fr_FR@euro", "LANG": "en_US.UTF-8"},
		"pt-BR":  {"LC_MESSAGES": "pt_BR"},
		"no one": {"LANG": "C.UTF-8"},
	}
	for want, env := range tests {
		got := language(func(k string) string { return env[k] })
		if want == "no one" {
			want = ""
		}
		if got != want {
			t.Errorf("%v: got %q, want %q", env, got, want)
		}
	}
}

func TestDetectsNothingOnAnEmptyMachine(t *testing.T) {
	info := Detect(Source{Root: fstest.MapFS{}, Getenv: func(string) string { return "" }})
	if info.Controllers == nil || info.Screens == nil || info.Vulkan == nil ||
		len(info.Controllers)+len(info.Screens)+len(info.Vulkan) != 0 {
		t.Errorf("want empty lists, not null in JSON: %+v", info)
	}
}

func TestUIScaleMakesADesktopInterfaceReadableOnTheScreen(t *testing.T) {
	for mode, want := range map[string]float64{
		"1080x1920": 1.5, "1920x1080": 1.5, "1280x800": 1, "1280x720": 1, "2560x1440": 2, "1920x1200": 1.5,
		"640x480": 1, "": 1, "preferred": 1,
	} {
		if got := (Info{Screens: []Screen{{Name: "DSI-1", Mode: mode}}}).UIScale(); got != want {
			t.Errorf("%q: scale %v, want %v", mode, got, want)
		}
	}
	if got := (Info{}).UIScale(); got != 1 {
		t.Errorf("no screen: scale %v, want 1", got)
	}
	two := Info{Screens: []Screen{{Name: "DSI-1"}, {Name: "HDMI-A-1", Mode: "2560x1440"}}}
	if got := two.UIScale(); got != 2 {
		t.Errorf("a screen with no mode first: scale %v, want the next one's 2", got)
	}
}

func TestAdrenoReadsTheChipFromTheDeviceTree(t *testing.T) {
	for compatible, want := range map[string]uint32{
		"qcom,adreno-44050000\x00qcom,adreno\x00": 0x44050000,
		"arm,mali-valhall-csf\x00":                0,
		"qcom,adreno\x00":                         0,
	} {
		root := fstest.MapFS{"sys/bus/platform/devices/3d00000.gpu/of_node/compatible": {Data: []byte(compatible)}}
		if got := Adreno(root); got != want {
			t.Errorf("%q: %#x, want %#x", compatible, got, want)
		}
	}
	if got := Adreno(fstest.MapFS{}); got != 0 {
		t.Errorf("no GPU: %#x", got)
	}
}
