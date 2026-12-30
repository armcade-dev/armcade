// Package device detects what armcade adapts to on the machine it runs on: the kernel's memory page size (some
// emulator builds exist per page size), the system language, the controllers, the screens and the Vulkan drivers.
package device

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/platform"
)

// Info is the detected device.
type Info struct {
	Arch        platform.Arch `json:"arch"`
	PageSize    int           `json:"page_size"`          // bytes
	Language    string        `json:"language,omitempty"` // BCP 47 ("es-ES"), from the locale
	Controllers []Controller  `json:"controllers"`
	Screens     []Screen      `json:"screens"`
	Vulkan      []string      `json:"vulkan"` // installed Vulkan drivers (ICD manifests); emulators need one
}

// Controller is a game controller the kernel sees as a joystick.
type Controller struct {
	Name    string `json:"name"`
	Vendor  string `json:"vendor"`  // USB vendor ID, hex ("28de": Valve, whose virtual pad Steam gives its games)
	Product string `json:"product"` // USB product ID, hex
}

// Screen is a connected display output.
type Screen struct {
	Name string `json:"name"`           // the DRM connector ("eDP-1", "HDMI-A-1")
	Mode string `json:"mode,omitempty"` // its preferred mode ("1920x1080")
}

// uiLines is the height an interface is laid out for: Steam's own, on a handheld.
const uiLines = 720

// UIScale returns how many of the screen's pixels a pixel of a desktop interface should take to be read on it: 1.5
// on a 1080-line handheld, in quarters, never under 1. Such interfaces assume a monitor, where pixels are over
// twice as large. It goes by the first screen with a mode, the device's own; 1 when there is none.
func (i Info) UIScale() float64 {
	for _, s := range i.Screens {
		var w, h int
		if n, _ := fmt.Sscanf(s.Mode, "%dx%d", &w, &h); n != 2 {
			continue
		}
		return max(1, float64(min(w, h)*4/uiLines)/4) // a portrait panel (1080x1920) is shown rotated
	}
	return 1
}

// Source is where detection reads from: the root file system, the environment and the page size, injected so tests
// fake a device.
type Source struct {
	Root     fs.FS // "/"
	Getenv   func(string) string
	PageSize int
	Arch     platform.Arch
}

// Detect reads the device. What cannot be read is left empty: detection never fails.
func Detect(src Source) Info {
	return Info{
		Arch: src.Arch, PageSize: src.PageSize, Language: language(src.Getenv),
		Controllers: controllers(src.Root), Screens: screens(src.Root), Vulkan: vulkanDrivers(src.Root),
	}
}

// vulkanDrivers returns the Vulkan drivers installed system-wide, by the name of their ICD manifest ("freedreno",
// "radeon"). Emulator AppImages bring the Vulkan loader, not the driver for the GPU.
func vulkanDrivers(root fs.FS) []string {
	out := []string{}
	for _, dir := range []string{"usr/share/vulkan/icd.d", "etc/vulkan/icd.d", "usr/local/share/vulkan/icd.d"} {
		manifests, _ := fs.Glob(root, dir+"/*.json")
		for _, m := range manifests {
			name, _, _ := strings.Cut(path.Base(m), "_icd") // freedreno_icd.aarch64.json → freedreno
			name = strings.TrimSuffix(name, ".json")
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

// Adreno returns the chip ID of the Qualcomm GPU, 0xGGMMmmpp (generation, major, minor, patch: 0x44050000 is an
// Adreno 830), from the kernel's device tree ("qcom,adreno-44050000"); 0 when there is none.
func Adreno(root fs.FS) uint32 {
	nodes, _ := fs.Glob(root, "sys/bus/platform/devices/*.gpu/of_node/compatible")
	for _, node := range nodes {
		data, err := fs.ReadFile(root, node)
		if err != nil {
			continue
		}
		for name := range strings.SplitSeq(string(data), "\x00") {
			if chip, ok := strings.CutPrefix(name, "qcom,adreno-"); ok {
				if id, err := strconv.ParseUint(chip, 16, 32); err == nil {
					return uint32(id)
				}
			}
		}
	}
	return 0
}

// language returns the locale's language as BCP 47: "es_ES.UTF-8" → "es-ES". The C and POSIX locales have none.
func language(getenv func(string) string) string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		locale := getenv(name)
		if locale == "" {
			continue
		}
		locale, _, _ = strings.Cut(locale, ".") // the encoding
		locale, _, _ = strings.Cut(locale, "@") // a modifier
		if locale == "C" || locale == "POSIX" {
			return ""
		}
		return strings.ReplaceAll(locale, "_", "-")
	}
	return ""
}

// controllers reads /proc/bus/input/devices, one block per input device, keeping those with a joystick handler.
func controllers(root fs.FS) []Controller {
	out := []Controller{}
	data, err := fs.ReadFile(root, "proc/bus/input/devices")
	if err != nil {
		return out
	}
	for block := range strings.SplitSeq(string(data), "\n\n") {
		var c Controller
		joystick := false
		s := bufio.NewScanner(strings.NewReader(block))
		for s.Scan() {
			line := s.Text()
			switch {
			case strings.HasPrefix(line, "N: Name="):
				c.Name = strings.Trim(strings.TrimPrefix(line, "N: Name="), `"`)
			case strings.HasPrefix(line, "I: "):
				for field := range strings.FieldsSeq(line[3:]) {
					key, value, _ := strings.Cut(field, "=")
					switch key {
					case "Vendor":
						c.Vendor = value
					case "Product":
						c.Product = value
					}
				}
			case strings.HasPrefix(line, "H: Handlers="):
				joystick = slices.ContainsFunc(strings.Fields(strings.TrimPrefix(line, "H: Handlers=")),
					func(h string) bool { return strings.HasPrefix(h, "js") })
			}
		}
		if joystick {
			out = append(out, c)
		}
	}
	return out
}

// screens reads the DRM connectors under /sys/class/drm, keeping the connected ones.
func screens(root fs.FS) []Screen {
	out := []Screen{}
	connectors, _ := fs.Glob(root, "sys/class/drm/card*-*")
	for _, dir := range connectors {
		status, err := fs.ReadFile(root, path.Join(dir, "status"))
		if err != nil || strings.TrimSpace(string(status)) != "connected" {
			continue
		}
		_, name, _ := strings.Cut(path.Base(dir), "-") // card0-eDP-1 → eDP-1
		screen := Screen{Name: name}
		if modes, err := fs.ReadFile(root, path.Join(dir, "modes")); err == nil {
			first, _, _ := bytes.Cut(modes, []byte("\n"))
			screen.Mode = string(first)
		}
		out = append(out, screen)
	}
	return out
}
