package emulators

import (
	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/systems"
)

// XendroidPlus is the Xbox 360 emulator Xendroid+ (https://github.com/phforner0/Xendroid-Plus), an Android fork of
// Xenia Edge tuned for Adreno GPUs, built for Linux: Xenia Edge's program (xeniaProgram). Its root is its own, though
// its config is named as Edge's: each drops the settings it does not know from the file, and they differ in the values
// of some (readback_resolve). The content folder is Edge's, unless its config sets one: both read the same profiles and
// saves, so a game goes on where it was left with the other.
type XendroidPlus struct{}

var xendroidPlus = xeniaProgram{id: "xendroid-plus", name: "Xendroid+", folder: "Xendroid-Plus", contentOf: &xeniaEdge,
	games: map[string]map[string]string{
		"xbox360:41560845": {config.AsyncShaders: "off"}, // Blur: noise over the picture, as on Xenia Edge
	},
	fps60: map[string][]xeniaBytePatch{
		"xbox360:41560845": { // Blur: 60 fps on the Odin 3, the GPU at 72 %
			{hash: "47FCF886E8A8AFE8", address: 0x822544c7, value: 1},
			{hash: "A9C00C97C7BFE65F", address: 0x82254447, value: 1}, // with title update 2: not tried
		},
	}}

func (XendroidPlus) ID() string                          { return xendroidPlus.ID() }
func (XendroidPlus) Name() string                        { return xendroidPlus.Name() }
func (XendroidPlus) Systems() []systems.ID               { return xendroidPlus.Systems() }
func (XendroidPlus) Command(r LaunchRequest) Command     { return xendroidPlus.Command(r) }
func (XendroidPlus) OpenCommand(r LaunchRequest) Command { return xendroidPlus.OpenCommand(r) }
func (XendroidPlus) Prepare(home Home) error             { return xendroidPlus.Prepare(home) }
func (XendroidPlus) GameDefaults(game string) map[string]string {
	return xendroidPlus.GameDefaults(game)
}
func (XendroidPlus) Settings() []config.Setting { return xendroidPlus.Settings() }
func (XendroidPlus) ReadSettings(home Home, at Place) (map[string]string, error) {
	return xendroidPlus.ReadSettings(home, at)
}
func (XendroidPlus) ApplySettings(home Home, at Place, values map[string]string) error {
	return xendroidPlus.ApplySettings(home, at, values)
}
