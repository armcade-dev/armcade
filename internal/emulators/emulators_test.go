package emulators

import (
	"slices"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"

	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

func TestEveryEmulatorHasAUniqueIDAndASystem(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range All() {
		if e.ID() == "" || seen[e.ID()] || len(e.Systems()) == 0 {
			t.Errorf("emulator %q: empty or duplicate ID, or no systems", e.ID())
		}
		seen[e.ID()] = true
	}
}

func TestEverySystemHasAnEmulatorOnEveryArch(t *testing.T) {
	for _, arch := range platform.Supported() {
		for _, s := range systems.All() {
			if _, ok := ForSystem(s.ID(), arch); !ok {
				t.Errorf("no emulator for system %q on %s", s.ID(), arch)
			}
		}
	}
}

func TestEdenCommandKeepsThePathAsOneArgument(t *testing.T) {
	game := "/run/media/armada/SD/ROMs/switch/Luigi's Mansion 3 (Europe) [v1.0].nsp"
	for _, arch := range platform.Supported() {
		cmd := Eden{}.Command(LaunchRequest{Executable: "/data/eden.AppImage", Game: game, Arch: arch})
		want := []string{"/data/eden.AppImage", "-f", "-g", game}
		if !slices.Equal(cmd.Args, want) || !slices.Contains(cmd.Env, "VK_LOADER_DRIVERS_DISABLE=*lvp*") ||
			!slices.Contains(cmd.Env, "DISABLE_AUTO_UPDATES=1") {
			t.Errorf("%s: got %+v", arch, cmd)
		}
	}
}

func TestMissingSystemFiles(t *testing.T) {
	keys := systems.SystemFile{Kind: systems.SwitchProdKeys, Path: "/sd/prod.keys"}
	firmware := systems.SystemFile{Kind: systems.SwitchFirmware, Path: "/sd/firmware"}
	tests := map[string]struct {
		found []systems.SystemFile
		want  []systems.FileKind
	}{
		"nothing":      {nil, []systems.FileKind{systems.SwitchProdKeys, systems.SwitchFirmware}},
		"keys only":    {[]systems.SystemFile{keys}, []systems.FileKind{systems.SwitchFirmware}},
		"all required": {[]systems.SystemFile{keys, firmware}, nil},
	}
	for name, tt := range tests {
		problem := MissingSystemFiles(Eden{}, tt.found)
		if tt.want == nil {
			if problem != nil {
				t.Errorf("%s: got %v, want no problem", name, problem)
			}
			continue
		}
		if problem == nil || problem.Code != errs.SystemFilesMissing ||
			!slices.Equal(problem.Params["kinds"].([]systems.FileKind), tt.want) {
			t.Errorf("%s: got %+v, want missing %v", name, problem, tt.want)
		}
	}
}
