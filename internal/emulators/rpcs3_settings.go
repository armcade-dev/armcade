package emulators

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/armcade-dev/armcade/internal/config"
	"github.com/armcade-dev/armcade/internal/state"
	"github.com/armcade-dev/armcade/internal/systems"
)

// rpcs3Languages are RPCS3's names of the PS3's system languages ([System] Language).
var rpcs3Languages = map[string]string{
	"ja": "Japanese", "en-US": "English (US)", "en-GB": "English (UK)", "fr-FR": "French", "es-ES": "Spanish",
	"de-DE": "German", "it-IT": "Italian", "nl-NL": "Dutch", "pt-PT": "Portuguese (Portugal)",
	"pt-BR": "Portuguese (Brazil)", "ru-RU": "Russian", "ko-KR": "Korean", "zh-TW": "Chinese (Traditional)",
	"zh-CN": "Chinese (Simplified)", "pl-PL": "Polish",
}

// rpcs3Regions are the console's license areas ([System] License Area); Australia shares Europe's (SCEE).
var rpcs3Regions = map[string]string{
	"japan": "SCEJ", "usa": "SCEA", "europe": "SCEE", "korea": "SCEK", "china": "SCH", "taiwan": "SCEH",
}

// rpcs3AspectRatios are the shapes RPCS3 draws the picture in ([Video] Aspect ratio).
var rpcs3AspectRatios = map[string]string{"4:3": "4:3", "16:9": "16:9"}

// rpcs3MaxScale bounds render_scale: RPCS3 takes more, but a handheld runs PS3 games at 1x already with effort.
const rpcs3MaxScale = 3.0

// rpcs3Pad is player 1 on Steam's virtual gamepad through evdev: RPCS3's SDL handler fails on aarch64 (its
// AppImage's SDL lacks the camera support RPCS3 initialises), evdev works (validated on the Odin 3).
var rpcs3Pad = [][2]string{
	{"Left Stick Left", "LX-"}, {"Left Stick Down", "LY+"}, {"Left Stick Right", "LX+"}, {"Left Stick Up", "LY-"},
	{"Right Stick Left", "RX-"}, {"Right Stick Down", "RY+"}, {"Right Stick Right", "RX+"},
	{"Right Stick Up", "RY-"}, {"Start", "Start"}, {"Select", "Select"}, {"PS Button", "Mode"}, {"Square", "X"},
	{"Cross", "A"}, {"Circle", "B"}, {"Triangle", "Y"}, {"Left", "Hat0 X-"}, {"Down", "Hat0 Y+"},
	{"Right", "Hat0 X+"}, {"Up", "Hat0 Y-"}, {"R1", "TR"}, {"R2", "RZ+"}, {"R3", "Thumb R"}, {"L1", "TL"},
	{"L2", "LZ+"}, {"L3", "Thumb L"},
}

const (
	rpcs3PadHandler = "Evdev"
	rpcs3PadDevice  = "Microsoft X-Box 360 pad 0" // Steam's virtual gamepad, as evdev names it
)

// rpcs3VSync are vsync's values as RPCS3 names them; its third, Adaptive, reads as stored.
var rpcs3VSync = map[string]string{"on": "Full", "off": "Disabled"}

// Settings: the controller and VSync, for RPCS3 only; the resolution, the picture's shape, the console's language and
// region, for RPCS3 or a game.
func (RPCS3) Settings() []config.Setting {
	scale := vocabulary(config.RenderScale)
	scale.Default = "1"
	scale.Options = slices.DeleteFunc(slices.Clone(scale.Options), func(o string) bool {
		f, err := strconv.ParseFloat(o, 64)
		return err != nil || f < 0.5 || f > rpcs3MaxScale || f*4 != float64(int(f*4))
	})
	only := func(key, def string, values map[string]string) config.Spec {
		spec := vocabulary(key)
		spec.Default = def
		spec.Options = slices.DeleteFunc(slices.Clone(spec.Options), func(o string) bool { return values[o] == "" })
		return spec
	}
	return []config.Setting{
		{Spec: vocabulary(config.Controller), Native: "input_configs/global/Default.yml Player 1 Input"},
		{Spec: scale, Native: "config.yml Video: Resolution Scale"},
		{Spec: only(config.AspectRatio, "16:9", rpcs3AspectRatios), Native: "config.yml Video: Aspect ratio"},
		{Spec: only(config.Language, "en-US", rpcs3Languages), Native: "config.yml System: Language"},
		{Spec: only(config.Region, "usa", rpcs3Regions), Native: "config.yml System: License Area"},
		{Spec: only(config.VSync, "off", rpcs3VSync), Native: "config.yml Video: VSync Mode"},
	}
}

// rpcs3ConfigFile returns config.yml, or the custom config of game ("ps3:BLUS30187"), read over config.yml.
func rpcs3ConfigFile(home Home, game string) (string, error) {
	dir := filepath.Join(home.Config, "rpcs3")
	if game == "" {
		return filepath.Join(dir, "config.yml"), nil
	}
	id, ok := strings.CutPrefix(game, string(systems.PS3ID)+":")
	if !ok || id == "" || strings.ContainsAny(id, `/\.`) {
		return "", fmt.Errorf("rpcs3: %q is not a PS3 game", game)
	}
	return filepath.Join(dir, "custom_configs", "config_"+id+".yml"), nil
}

func rpcs3PadFile(home Home) string {
	return filepath.Join(home.Config, "rpcs3", "input_configs", "global", "Default.yml")
}

// ReadSettings reads config.yml, or a game's custom config, which holds only what the game sets over RPCS3's.
func (RPCS3) ReadSettings(home Home, at Place) (map[string]string, error) {
	path, err := rpcs3ConfigFile(home, at.Game)
	if err != nil {
		return nil, err
	}
	doc, err := readYAML(path)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	if raw, ok := yamlGet(doc, "Video", "Resolution Scale"); ok {
		if pct, err := strconv.Atoi(raw); err == nil && pct%25 == 0 && pct >= 50 && float64(pct) <= rpcs3MaxScale*100 {
			values[config.RenderScale] = strconv.FormatFloat(float64(pct)/100, 'f', -1, 64)
		} else {
			values[config.StoredKey(config.RenderScale)] = raw
		}
	}
	for _, s := range []struct {
		key, section, native string
		values               map[string]string
	}{
		{config.AspectRatio, "Video", "Aspect ratio", rpcs3AspectRatios},
		{config.Language, "System", "Language", rpcs3Languages},
		{config.Region, "System", "License Area", rpcs3Regions},
		{config.VSync, "Video", "VSync Mode", rpcs3VSync},
	} {
		if raw, ok := yamlGet(doc, s.section, s.native); ok {
			readOption(values, s.key, raw, s.values)
		}
	}
	if at.Game == "" {
		pads, err := readYAML(rpcs3PadFile(home))
		if err != nil {
			return nil, err
		}
		handler, _ := yamlGet(pads, "Player 1 Input", "Handler")
		device, _ := yamlGet(pads, "Player 1 Input", "Device")
		if handler == rpcs3PadHandler && device == rpcs3PadDevice {
			values[config.Controller] = "steam"
		}
	}
	return values, nil
}

// ApplySettings writes config.yml, or a game's custom config; an empty value removes the key, so RPCS3's default
// applies, or for a game RPCS3's value. The controller goes to the global pad profile; reset, player 1 is
// removed, and RPCS3 writes its own default back.
func (RPCS3) ApplySettings(home Home, at Place, values map[string]string) error {
	path, err := rpcs3ConfigFile(home, at.Game)
	if err != nil {
		return err
	}
	err = editYAML(path, func(doc *yaml.Node) {
		if scale, ok := values[config.RenderScale]; ok {
			pct := ""
			if f, err := strconv.ParseFloat(scale, 64); err == nil {
				pct = strconv.Itoa(int(f*100 + 0.5))
			}
			yamlSet(doc, "Video", "Resolution Scale", pct)
		}
		if ratio, ok := values[config.AspectRatio]; ok {
			yamlSet(doc, "Video", "Aspect ratio", rpcs3AspectRatios[ratio])
		}
		if language, ok := values[config.Language]; ok {
			yamlSet(doc, "System", "Language", rpcs3Languages[language])
		}
		if region, ok := values[config.Region]; ok {
			yamlSet(doc, "System", "License Area", rpcs3Regions[region])
		}
		if vsync, ok := values[config.VSync]; ok {
			yamlSet(doc, "Video", "VSync Mode", rpcs3VSync[vsync])
		}
	})
	if err != nil {
		return err
	}
	pad, ok := values[config.Controller]
	if !ok || at.Game != "" {
		return nil
	}
	return editYAML(rpcs3PadFile(home), func(doc *yaml.Node) {
		root := yamlRoot(doc)
		yamlDelete(root, "Player 1 Input") // player 1 is armcade's: no stale binding of another handler
		if pad == "" {
			return
		}
		yamlSet(doc, "Player 1 Input", "Handler", rpcs3PadHandler)
		yamlSet(doc, "Player 1 Input", "Device", rpcs3PadDevice)
		for _, kv := range rpcs3Pad {
			yamlSetIn(yamlSection(yamlSection(root, "Player 1 Input"), "Config"), kv[0], kv[1])
		}
	})
}

// readYAML parses the YAML file at path; a missing or empty one is an empty document.
func readYAML(path string) (*yaml.Node, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	doc := &yaml.Node{}
	if err := yaml.Unmarshal(data, doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return doc, nil
}

// editYAML applies edit to the YAML file at path, created when missing, and writes it back only when it changed.
// Working on nodes keeps the keys armcade does not know, and their order.
func editYAML(path string, edit func(doc *yaml.Node)) error {
	doc, err := readYAML(path)
	if err != nil {
		return err
	}
	data, _ := os.ReadFile(path)
	edit(doc)
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	if bytes.Equal(out.Bytes(), data) {
		return nil
	}
	return state.WriteFile(path, out.Bytes(), 0o644)
}

// yamlRoot returns doc's top mapping, making doc one when it is empty.
func yamlRoot(doc *yaml.Node) *yaml.Node {
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		*doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	return doc.Content[0]
}

// yamlValue returns the value of key in the mapping m, or nil.
func yamlValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// yamlSection returns the mapping under key in m, adding an empty one at the end when there is none.
func yamlSection(m *yaml.Node, key string) *yaml.Node {
	if v := yamlValue(m, key); v != nil && v.Kind == yaml.MappingNode {
		return v
	}
	yamlDelete(m, key)
	v := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
	return v
}

func yamlGet(doc *yaml.Node, section, key string) (string, bool) {
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return "", false
	}
	v := yamlValue(yamlValue(doc.Content[0], section), key)
	if v == nil || v.Kind != yaml.ScalarNode {
		return "", false
	}
	return v.Value, true
}

// yamlSet sets section's key to value, or removes it when value is "".
func yamlSet(doc *yaml.Node, section, key, value string) {
	root := yamlRoot(doc)
	if value == "" {
		yamlDelete(yamlValue(root, section), key)
		return
	}
	yamlSetIn(yamlSection(root, section), key, value)
}

// yamlSetIn sets key to the scalar value in the mapping m, in place when it is there, else at the end.
func yamlSetIn(m *yaml.Node, key, value string) {
	tag := "!!str"
	if _, err := strconv.Atoi(value); err == nil {
		tag = "!!int"
	}
	if v := yamlValue(m, key); v != nil {
		*v = yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
		return
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
		&yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value})
}

// yamlDelete removes key from the mapping m.
func yamlDelete(m *yaml.Node, key string) {
	if m == nil || m.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = slices.Delete(m.Content, i, i+2)
			return
		}
	}
}
