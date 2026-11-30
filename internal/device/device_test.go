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
