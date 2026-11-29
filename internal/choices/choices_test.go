package choices

import (
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/emulators"
	"github.com/armcade-dev/armcade/internal/paths"
	"github.com/armcade-dev/armcade/internal/platform"
	"github.com/armcade-dev/armcade/internal/systems"
)

const celeste = "switch:01002B30028F6000"

func TestPick(t *testing.T) {
	s := Store{Dirs: paths.Dirs{Config: filepath.Join(t.TempDir(), "config")}}
	arch := platform.Current()
	pick := func(identity string) Pick {
		t.Helper()
		p, ok, err := s.Pick(systems.SwitchID, identity, arch)
		if err != nil || !ok {
			t.Fatalf("got %+v, %v, %v", p, ok, err)
		}
		return p
	}

	if p := pick(celeste); p.Emulator != (emulators.Eden{}) || p.Source != FromDefault || p.Version != "" {
		t.Errorf("nothing chosen: %+v", p)
	}
	if err := s.UseForSystem(systems.SwitchID, emulators.Eden{}); err != nil {
		t.Fatal(err)
	}
	if p := pick(celeste); p.Source != FromSystem {
		t.Errorf("system default: %+v", p)
	}
	if err := s.UseForGame(celeste, Choice{Emulator: "eden", Version: "v0.3.0-nightly"}); err != nil {
		t.Fatal(err)
	}
	if p := pick(celeste); p.Source != FromGame || p.Version != "v0.3.0-nightly" {
		t.Errorf("game override: %+v", p)
	}
	if p := pick(""); p.Source != FromSystem {
		t.Errorf("a game without identity has no override: %+v", p)
	}
	if err := s.UseForGame(celeste, Choice{Emulator: "gone"}); err != nil {
		t.Fatal(err)
	}
	if p := pick(celeste); p.Source != FromSystem {
		t.Errorf("a choice that no longer fits is skipped: %+v", p)
	}
	if err := s.ForgetGame(celeste); err != nil {
		t.Fatal(err)
	}
	if p := pick(celeste); p.Source != FromSystem {
		t.Errorf("after forgetting: %+v", p)
	}
}
