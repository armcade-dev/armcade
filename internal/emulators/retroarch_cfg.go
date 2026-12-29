package emulators

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/state"
)

// retroarchCfg is a RetroArch config file as lines: `key = "value"`, with no sections. It changes only the keys it
// is asked to and keeps every other line as it was. Package ini is not used: it writes `key=value`, where RetroArch
// writes spaces and quotes. A value cannot hold a quote: RetroArch has no escape for one.
type retroarchCfg struct {
	lines []string
}

func parseRetroarchCfg(data []byte) *retroarchCfg {
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return &retroarchCfg{}
	}
	return &retroarchCfg{lines: strings.Split(text, "\n")}
}

func (f *retroarchCfg) bytes() []byte {
	if len(f.lines) == 0 {
		return nil
	}
	return []byte(strings.Join(f.lines, "\n") + "\n")
}

// retroarchKeyValue reads a line: its key and its value, without the quotes.
func retroarchKeyValue(line string) (key, value string, ok bool) {
	l := strings.TrimSpace(line)
	if l == "" || l[0] == '#' {
		return "", "", false
	}
	key, value, ok = strings.Cut(l, "=")
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		value = value[1 : len(value)-1]
	}
	return strings.TrimSpace(key), value, ok
}

func (f *retroarchCfg) get(key string) (string, bool) {
	for _, l := range f.lines {
		if k, v, ok := retroarchKeyValue(l); ok && k == key {
			return v, true
		}
	}
	return "", false
}

// set gives key value: in place when the file holds the key, else on a new last line.
func (f *retroarchCfg) set(key, value string) {
	line := key + ` = "` + value + `"`
	for i, l := range f.lines {
		if k, _, ok := retroarchKeyValue(l); ok && k == key {
			f.lines[i] = line
			return
		}
	}
	f.lines = append(f.lines, line)
}

// pairs returns what f holds, sorted.
func (f *retroarchCfg) pairs() []string {
	var out []string
	for _, l := range f.lines {
		if k, v, ok := retroarchKeyValue(l); ok {
			out = append(out, k+"="+v)
		}
	}
	slices.Sort(out)
	return out
}

func (f *retroarchCfg) delete(key string) {
	kept := f.lines[:0]
	for _, l := range f.lines {
		if k, _, ok := retroarchKeyValue(l); !ok || k != key {
			kept = append(kept, l)
		}
	}
	f.lines = kept
}

// readRetroarchCfg reads the config at path; a missing one reads empty.
func readRetroarchCfg(path string) (*retroarchCfg, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return parseRetroarchCfg(data), nil
}

// editRetroarchCfg applies edit to the config at path and writes it only when it changed, for its user alone: it
// may hold the RetroAchievements token. A missing file is created only when edit leaves something in it.
func editRetroarchCfg(path string, edit func(*retroarchCfg)) error {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f := parseRetroarchCfg(data)
	edit(f)
	if out := f.bytes(); !bytes.Equal(out, data) {
		return state.WriteFile(path, out, 0o600)
	}
	return nil
}
