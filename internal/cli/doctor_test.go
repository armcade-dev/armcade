package cli

import (
	"testing"
	"testing/fstest"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

func doctor(t *testing.T, env *Env) doctorOutput {
	t.Helper()
	var out doctorOutput
	if err := jsonData(t, runEnv(t, env, nil, "--json", "doctor"), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDoctor(t *testing.T) {
	env := testEnv(testDirs(t))
	out := doctor(t, env)
	if out.OK || len(out.Systems) != len(systems.All()) || out.Systems[0].Emulator != "eden" || len(out.Device) != 0 {
		t.Errorf("nothing installed: %+v", out)
	}
	codes := map[errs.Code]bool{}
	for _, p := range out.Systems[0].Problems { // switch
		codes[p.Code] = true
	}
	if !codes[errs.CodeEmulatorMissing] || !codes[errs.CodeSystemFilesMissing] {
		t.Errorf("want the emulator and its system files missing: %+v", out.Systems[0].Problems)
	}
}

func TestDoctorChecksTheDevice(t *testing.T) {
	env := testEnv(testDirs(t))
	env.Device.Root = fstest.MapFS{} // no Vulkan driver
	env.FreeSpace = func(string) (uint64, error) { return 100 << 20, nil }
	out := doctor(t, env)
	if len(out.Device) != 2 || out.Device[0].Code != errs.CodeVulkanMissing || out.Device[1].Code != errs.CodeDiskLow {
		t.Errorf("got %+v", out.Device)
	}
}
