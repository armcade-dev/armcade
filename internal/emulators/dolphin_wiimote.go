package emulators

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/ini"
	"github.com/armcade-dev/armcade/internal/state"
)

// dolphinWiiController is how Wii Remote 1 is held on Steam's pad and what is plugged into it, for the Wii only.
// Dolphin's own config has it as WiimoteNew.ini [Wiimote1]; a game's, as a profile of Dolphin's (Profiles/Wiimote)
// named in its GameSettings file ([Controls] WiimoteProfile1), which Dolphin loads over [Wiimote1] when the game
// starts (InputCommon/InputConfig.cpp).
const dolphinWiiController = "wii_controller"

// dolphinWiiLayouts are the layouts, by option. Each needs its own profile file: armcade writes it when missing
// and never again, so what the user adjusts in Dolphin's Controllers window and saves over it stays.
var dolphinWiiLayouts = map[string]dolphinWiiLayout{
	"nunchuk":          {"Armcade Nunchuk", wiimoteNunchuk(false)},
	"nunchuk_relative": {"Armcade Nunchuk Relative", wiimoteNunchuk(true)},
	"remote":           {"Armcade Remote", wiimoteUpright(false)},
	"remote_relative":  {"Armcade Remote Relative", wiimoteUpright(true)},
	"sideways":         {"Armcade Sideways", wiimoteSideways()},
	"classic":          {"Armcade Classic", wiimoteClassic()},
}

type dolphinWiiLayout struct {
	profile string
	binds   map[string]string
}

// dolphinWiiFirst is the layout Wii Remote 1 gets when armcade binds it to Steam's pad with none set yet.
const dolphinWiiFirst = "nunchuk"

func dolphinWiiSpec() config.Spec {
	return config.Spec{
		Key: dolphinWiiController, Kind: config.KindEnum, Scopes: []config.Scope{config.ScopeEmulator, config.ScopeGame},
		Options: []string{"nunchuk", "nunchuk_relative", "remote", "remote_relative", "sideways", "classic"},
		Default: dolphinWiiFirst,
		Help: "the Wii Remote on Steam's pad: pointed at the screen with a Nunchuk (nunchuk) or alone (remote), " +
			"held sideways, or a Classic Controller; _relative pointers stay where the right stick leaves them " +
			"(R3 recentres). Set for a game, the game sees no GameCube controller, which games such as Mario Kart " +
			"Wii take over the Wii Remote",
	}
}

// wiimotePointing is the Wii Remote pointed at the screen: A south, B the right trigger, 1/2 west/north, the
// pointer on the right stick, shaken with the right shoulder. A relative pointer moves while the stick is held and
// stays where it was left; R3 recentres it.
func wiimotePointing(relative bool) map[string]string {
	binds := map[string]string{
		"Buttons/A": padSouth, "Buttons/B": padRT, "Buttons/1": padX, "Buttons/2": padY,
		"Buttons/-": padBack, "Buttons/+": padStart, "Buttons/Home": padGuide,
		"D-Pad/Up": padDpadUp, "D-Pad/Down": padDpadDown, "D-Pad/Left": padDpadLeft, "D-Pad/Right": padDpadRight,
		"IR/Up": "`Axis 4-`", "IR/Down": "`Axis 4+`", "IR/Left": "`Axis 3-`", "IR/Right": "`Axis 3+`",
		"Shake/X": padRB, "Shake/Y": padRB, "Shake/Z": padRB,
	}
	if relative {
		binds["IR/Relative Input"] = "True"
		binds["IR/Recenter"] = padR3
	}
	return binds
}

// wiimoteNunchuk adds the Nunchuk: its stick on the left one, C/Z the left shoulder/trigger, shaken with L3.
func wiimoteNunchuk(relative bool) map[string]string {
	binds := wiimotePointing(relative)
	maps.Copy(binds, map[string]string{
		"Extension":        "Nunchuk",
		"Nunchuk/Stick/Up": "`Axis 1-`", "Nunchuk/Stick/Down": "`Axis 1+`", "Nunchuk/Stick/Left": "`Axis 0-`",
		"Nunchuk/Stick/Right": "`Axis 0+`",
		"Nunchuk/Buttons/C":   padLB, "Nunchuk/Buttons/Z": padLT,
		"Nunchuk/Shake/X": padL3, "Nunchuk/Shake/Y": padL3, "Nunchuk/Shake/Z": padL3,
	})
	return binds
}

// wiimoteUpright is the Wii Remote alone, pointed at the screen, tilted with the left stick, which nothing else uses.
func wiimoteUpright(relative bool) map[string]string {
	binds := wiimotePointing(relative)
	maps.Copy(binds, map[string]string{
		"Extension":    "None",
		"Tilt/Forward": "`Axis 1-`", "Tilt/Backward": "`Axis 1+`", "Tilt/Left": "`Axis 0-`", "Tilt/Right": "`Axis 0+`",
	})
	return binds
}

// wiimoteSideways is the Wii Remote held sideways, as a NES pad: 2 south and 1 west (its right and left buttons),
// A east, B north, the D-pad on the pad's and on the left stick (Dolphin turns it to match the screen), shaken with
// the right shoulder and tilted, to steer, with the right stick. No pointer: sideways games do not use it.
func wiimoteSideways() map[string]string {
	return map[string]string{
		"Extension": "None", "Options/Sideways Wiimote": "True",
		"Buttons/2": padSouth, "Buttons/1": padX, "Buttons/A": padEast, "Buttons/B": padY,
		"Buttons/-": padBack, "Buttons/+": padStart, "Buttons/Home": padGuide,
		"D-Pad/Up": padDpadUp + " | `Axis 1-`", "D-Pad/Down": padDpadDown + " | `Axis 1+`",
		"D-Pad/Left": padDpadLeft + " | `Axis 0-`", "D-Pad/Right": padDpadRight + " | `Axis 0+`",
		"Shake/X": padRB, "Shake/Y": padRB, "Shake/Z": padRB,
		"Tilt/Forward": "`Axis 4-`", "Tilt/Backward": "`Axis 4+`", "Tilt/Left": "`Axis 3-`", "Tilt/Right": "`Axis 3+`",
	}
}

// wiimoteClassic is a Classic Controller, by position as on a SNES pad: A east, B south, X north, Y west, its
// analog L/R on the triggers and ZL/ZR on the shoulders, as on the original controller.
func wiimoteClassic() map[string]string {
	return map[string]string{
		"Extension":         "Classic",
		"Classic/Buttons/A": padEast, "Classic/Buttons/B": padSouth, "Classic/Buttons/X": padY,
		"Classic/Buttons/Y": padX, "Classic/Buttons/ZL": padLB, "Classic/Buttons/ZR": padRB,
		"Classic/Buttons/-": padBack, "Classic/Buttons/+": padStart, "Classic/Buttons/Home": padGuide,
		"Classic/Triggers/L": padLT, "Classic/Triggers/R": padRT,
		"Classic/Triggers/L-Analog": padLT, "Classic/Triggers/R-Analog": padRT,
		"Classic/D-Pad/Up": padDpadUp, "Classic/D-Pad/Down": padDpadDown,
		"Classic/D-Pad/Left": padDpadLeft, "Classic/D-Pad/Right": padDpadRight,
		"Classic/Left Stick/Up": "`Axis 1-`", "Classic/Left Stick/Down": "`Axis 1+`",
		"Classic/Left Stick/Left": "`Axis 0-`", "Classic/Left Stick/Right": "`Axis 0+`",
		"Classic/Right Stick/Up": "`Axis 4-`", "Classic/Right Stick/Down": "`Axis 4+`",
		"Classic/Right Stick/Left": "`Axis 3-`", "Classic/Right Stick/Right": "`Axis 3+`",
	}
}

// wiiLayoutOf tells the layout a Wii Remote section holds from what Dolphin makes of it (its extension, whether
// it is sideways, whether its pointer is relative), not from each binding, so one the user moved still reads as
// its layout. An extension armcade has no layout for is returned as stored, with false.
func wiiLayoutOf(f *ini.File, section string) (string, bool) {
	ext, _ := f.Get(section, "Extension")
	sideways, _ := f.Get(section, "Options/Sideways Wiimote")
	relative, _ := f.Get(section, "IR/Relative Input")
	var layout string
	switch ext {
	case "Nunchuk":
		layout = "nunchuk"
	case "Classic":
		return "classic", true
	case "", "None":
		if strings.EqualFold(sideways, "true") {
			return "sideways", true
		}
		layout = "remote"
	default:
		return ext, false
	}
	if strings.EqualFold(relative, "true") {
		layout += "_relative"
	}
	return layout, true
}

// readDolphinWii reads the layout of Wii Remote 1 when it is on Steam's pad, or the profile a game names.
func readDolphinWii(home Home, at Place, values map[string]string) error {
	if at.Game != "" {
		path, err := dolphinGameSettings(home, at.Game)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if name, ok := ini.Parse(data).Get("Controls", "WiimoteProfile1"); ok {
			profiles := make(map[string]string, len(dolphinWiiLayouts))
			for option, l := range dolphinWiiLayouts {
				profiles[option] = l.profile
			}
			readOption(values, dolphinWiiController, name, profiles)
		}
		return nil
	}
	f, err := readDolphinWiimote(home)
	if err != nil {
		return err
	}
	if device, _ := f.Get(dolphinWiimoteSection, "Device"); device != dolphinSteamPad {
		return nil
	}
	if layout, ok := wiiLayoutOf(f, dolphinWiimoteSection); ok {
		values[dolphinWiiController] = layout
	} else {
		values[config.StoredKey(dolphinWiiController)] = layout
	}
	return nil
}

// applyDolphinWii lays out Wii Remote 1 on Steam's pad, binding it there if it was not ("" is the first layout, the
// setting's default), or has a game load its layout's profile ("" has it follow Dolphin's). A game with its own
// layout also has GameCube port 1 unplugged ([Controls] PadType0, SIDEVICE_NONE): it is bound to the same pad, so
// every press reaches the game twice, and games that take a GameCube controller (Mario Kart Wii, Smash Bros. Brawl)
// take it over the layout chosen. Dolphin's own config cannot do the same: its port 1 is the GameCube games' too.
func applyDolphinWii(home Home, at Place, layout string) error {
	if at.Game == "" {
		return setDolphinWiimote(home, cmp.Or(layout, dolphinWiiFirst))
	}
	path, err := dolphinGameSettings(home, at.Game)
	if err != nil {
		return err
	}
	if layout == "" {
		return editINI(path, func(f *ini.File) {
			// The port is plugged back only when armcade unplugged it: with one of its profiles.
			name, _ := f.Get("Controls", "WiimoteProfile1")
			pad, _ := f.Get("Controls", "PadType0")
			ours := pad == "0" && slices.ContainsFunc(slices.Collect(maps.Values(dolphinWiiLayouts)),
				func(l dolphinWiiLayout) bool { return l.profile == name })
			f.DeleteFunc("Controls", func(k string) bool { return k == "WiimoteProfile1" || (ours && k == "PadType0") })
		})
	}
	l := dolphinWiiLayouts[layout]
	if err := writeDolphinWiiProfile(home, l.profile, l.binds); err != nil {
		return err
	}
	return editINI(path, func(f *ini.File) {
		f.Set("Controls", "WiimoteProfile1", l.profile)
		f.Set("Controls", "PadType0", "0")
	})
}

// writeDolphinWiiProfile writes a layout as a profile of Dolphin's when there is none by that name.
func writeDolphinWiiProfile(home Home, name string, binds map[string]string) error {
	path := filepath.Join(home.Config, "dolphin-emu", "Profiles", "Wiimote", name+".ini")
	if _, err := os.Stat(path); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f := ini.Parse(nil)
	f.Set("Profile", "Device", dolphinSteamPad)
	for _, key := range slices.Sorted(maps.Keys(binds)) {
		f.Set("Profile", key, binds[key])
	}
	return state.WriteFile(path, f.Bytes(), 0o644)
}

const dolphinWiimoteSection = "Wiimote1"

func dolphinWiimoteFile(home Home) string {
	return filepath.Join(home.Config, "dolphin-emu", "WiimoteNew.ini")
}

func readDolphinWiimote(home Home) (*ini.File, error) {
	data, err := os.ReadFile(dolphinWiimoteFile(home))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return ini.Parse(data), nil
}

// setDolphinWiimote binds Wii Remote 1, emulated, to Steam's pad in layout, replacing its bindings.
func setDolphinWiimote(home Home, layout string) error {
	return editINI(dolphinWiimoteFile(home), func(f *ini.File) {
		f.DeleteFunc(dolphinWiimoteSection, func(string) bool { return true })
		f.Set(dolphinWiimoteSection, "Device", dolphinSteamPad)
		f.Set(dolphinWiimoteSection, "Source", "1")
		binds := dolphinWiiLayouts[layout].binds
		for _, key := range slices.Sorted(maps.Keys(binds)) {
			f.Set(dolphinWiimoteSection, key, binds[key])
		}
	})
}
