package settings

import (
	"testing"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/emulators"
)

// A game with a default of its own (Blur on Xenia Edge) shows what it runs with, until the user sets it.
func TestAGamesDefaultShowsUntilTheUserSetsIt(t *testing.T) {
	home := emulators.Home{Config: t.TempDir(), Data: t.TempDir()}
	blur := config.Target{Scope: config.ScopeGame, ID: "xenia-edge", System: "xbox360", Game: "xbox360:41560845"}
	check := func(when, value string, own bool) {
		t.Helper()
		v, err := Get(home, blur, config.AsyncShaders)
		if err != nil || v.Value != value || v.From != config.ScopeGame {
			t.Errorf("%s: %+v, %v; want %s from the game", when, v, err, value)
		}
		if got, err := Own(home, blur); err != nil || got != own {
			t.Errorf("%s: own settings %v, %v; want %v", when, got, err, own)
		}
	}
	check("untouched", "off", false)
	if _, err := Set(home, blur, config.AsyncShaders, "on"); err != nil {
		t.Fatal(err)
	}
	check("set", "on", true)
	if err := Unset(home, blur, config.AsyncShaders); err != nil {
		t.Fatal(err)
	}
	check("unset", "off", false)

	halo := blur
	halo.Game = "xbox360:4D5307E6"
	if v, err := Get(home, halo, config.AsyncShaders); err != nil || v.From != config.ScopeEmulator {
		t.Errorf("a game without defaults: %+v, %v", v, err)
	}
}
