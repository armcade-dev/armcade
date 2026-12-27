// Package ini edits emulators' INI files in place: it changes only the keys it is asked to and keeps every other
// line (unmanaged keys, comments, blank lines) where it was; setting a key changes its value only. Keys and values are
// raw text: encoding them is the caller's (Qt, for one, writes "Paths\gamedirs\1\path" and quotes some values).
package ini

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"iter"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/armcade-dev/armcade/internal/state"
)

// File is an INI file as lines, indexed by section and key. The zero File is an empty file; only one from Load can
// be saved.
type File struct {
	path   string      // where Load read it, and Save writes it
	perm   fs.FileMode // the file's mode, kept by Save
	data   []byte      // the content as loaded or last saved, so an unchanged file is never written
	bom    bool        // it starts with a UTF-8 byte order mark, kept: PPSSPP writes one
	head   []string    // the lines before the first section, which hold no key
	blocks []*block    // the sections, in file order
	index  map[string][]*block
}

// block is a section's lines, its header first. A name may repeat in a file: its sections read as one.
type block struct {
	lines []string
	keys  map[string]int // the line of each key; its first, when the key repeats
	last  int            // the line of the last key, the header's (0) when none
}

// Load reads the file at path; a missing file loads empty, and Save creates it.
func Load(path string) (*File, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &File{path: path, perm: 0o644}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	f := Parse(data)
	f.path, f.perm, f.data = path, info.Mode().Perm(), data
	return f, nil
}

// bom is the UTF-8 byte order mark.
const bom = "\xEF\xBB\xBF"

// Parse reads data. Any text parses: lines that are neither sections nor keys are kept as they are.
func Parse(data []byte) *File {
	f := &File{}
	data, f.bom = bytes.CutPrefix(data, []byte(bom))
	if len(data) == 0 {
		return f
	}
	var b *block
	for line := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
		if _, ok := sectionName(line); ok {
			b = f.addBlock(line)
			continue
		}
		if b == nil {
			f.head = append(f.head, line)
			continue
		}
		b.lines = append(b.lines, line)
	}
	for _, b := range f.blocks {
		b.reindex()
	}
	return f
}

// Save writes the file back where Load read it, only when it changed.
func (f *File) Save() error {
	if f.path == "" {
		return errors.New("ini: save of a file not loaded from a path")
	}
	out := f.Bytes()
	if bytes.Equal(out, f.data) {
		return nil
	}
	if err := state.WriteFile(f.path, out, f.perm); err != nil {
		return err
	}
	f.data = out
	return nil
}

// Bytes returns the file's content.
func (f *File) Bytes() []byte {
	n := len(bom)
	for l := range f.lines() {
		n += len(l) + 1
	}
	out := make([]byte, 0, n)
	if f.bom {
		out = append(out, bom...)
	}
	for l := range f.lines() {
		out = append(append(out, l...), '\n')
	}
	return out
}

// Get returns the value of key in section.
func (f *File) Get(section, key string) (string, bool) {
	for _, b := range f.index[section] {
		if i, ok := b.keys[key]; ok {
			_, v, _ := keyValue(b.lines[i])
			return v, true
		}
	}
	return "", false
}

// Set gives key in section value: in place when the key exists, else after the section's last key, adding the
// section at the end of the file when it is missing.
func (f *File) Set(section, key, value string) {
	for _, b := range f.index[section] {
		if i, ok := b.keys[key]; ok {
			b.lines[i] = withValue(b.lines[i], value)
			return
		}
	}
	line := key + "=" + value
	b := f.keyed(section)
	at := b.last + 1 // past every key: no indexed line moves
	b.lines = slices.Insert(b.lines, at, line)
	if _, ok := sectionName(line); ok { // the key reads as a section's header: it starts one
		f.reparse()
		return
	}
	b.note(at)
}

// Keys returns the keys of section, each once, in file order.
func (f *File) Keys(section string) []string {
	var keys []string
	for _, b := range f.index[section] {
		for _, l := range b.lines[1:] {
			if k, _, ok := keyValue(l); ok && !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	return keys
}

// Values returns every value of key in section, in file order: a list, as PCSX2 and DuckStation write one, the key
// repeated.
func (f *File) Values(section, key string) []string {
	var values []string
	for _, b := range f.index[section] {
		for _, l := range b.lines[1:] {
			if k, v, ok := keyValue(l); ok && k == key {
				values = append(values, v)
			}
		}
	}
	return values
}

// Add adds value to the list key holds in section (see Values): after its last line, else where Set adds a key.
func (f *File) Add(section, key, value string) {
	line := key + "=" + value
	for _, b := range slices.Backward(f.index[section]) {
		for i := len(b.lines) - 1; i > 0; i-- {
			if k, _, ok := keyValue(b.lines[i]); ok && k == key {
				b.lines = slices.Insert(b.lines, i+1, line)
				b.reindex()
				return
			}
		}
	}
	b := f.keyed(section)
	b.lines = slices.Insert(b.lines, b.last+1, line)
	b.reindex()
}

// Remove takes value out of the list key holds in section (see Values): every line of key with that value.
func (f *File) Remove(section, key, value string) {
	for _, b := range f.index[section] {
		kept := slices.DeleteFunc(b.lines[1:], func(l string) bool { // past the header
			k, v, ok := keyValue(l)
			return ok && k == key && v == value
		})
		if n := 1 + len(kept); n != len(b.lines) {
			b.lines = b.lines[:n]
			b.reindex()
		}
	}
}

// reparse rebuilds the file's sections and index from its lines.
func (f *File) reparse() {
	g := Parse(f.Bytes())
	f.head, f.blocks, f.index = g.head, g.blocks, g.index
}

// Delete removes keys from section.
func (f *File) Delete(section string, keys ...string) {
	f.DeleteFunc(section, func(k string) bool { return slices.Contains(keys, k) })
}

// Clear removes every key of section, keeping its header and comments.
func (f *File) Clear(section string) {
	f.DeleteFunc(section, func(string) bool { return true })
}

// DeleteFunc removes the keys of section that match.
func (f *File) DeleteFunc(section string, match func(key string) bool) {
	for _, b := range f.index[section] {
		kept := slices.DeleteFunc(b.lines[1:], func(l string) bool { // past the header
			k, _, ok := keyValue(l)
			return ok && match(k)
		})
		if n := 1 + len(kept); n != len(b.lines) {
			b.lines = b.lines[:n]
			b.reindex()
		}
	}
}

// keyed returns the section of that name new keys go to: the last one holding a key, else the first, else a new
// one at the end of the file.
func (f *File) keyed(name string) *block {
	same := f.index[name]
	for _, b := range slices.Backward(same) {
		if b.last > 0 {
			return b
		}
	}
	if len(same) > 0 {
		return same[0]
	}
	if last, ok := f.lastLine(); ok && strings.TrimSpace(last) != "" {
		f.appendLine("") // a blank line between sections
	}
	b := f.addBlock("[" + name + "]")
	b.reindex()
	return b
}

// addBlock appends a section, indexed under the name its header reads as.
func (f *File) addBlock(header string) *block {
	b := &block{lines: []string{header}}
	f.blocks = append(f.blocks, b)
	if name, ok := sectionName(header); ok {
		if f.index == nil {
			f.index = map[string][]*block{}
		}
		f.index[name] = append(f.index[name], b)
	}
	return b
}

// lines yields every line of the file.
func (f *File) lines() iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, l := range f.head {
			if !yield(l) {
				return
			}
		}
		for _, b := range f.blocks {
			for _, l := range b.lines {
				if !yield(l) {
					return
				}
			}
		}
	}
}

// lastLine returns the file's last line.
func (f *File) lastLine() (string, bool) {
	lines := f.head
	if n := len(f.blocks); n > 0 {
		lines = f.blocks[n-1].lines
	}
	if len(lines) == 0 {
		return "", false
	}
	return lines[len(lines)-1], true
}

// appendLine adds a line at the end of the file; past a section's last key, it is no key.
func (f *File) appendLine(line string) {
	if n := len(f.blocks); n > 0 {
		b := f.blocks[n-1]
		b.lines = append(b.lines, line)
		return
	}
	f.head = append(f.head, line)
}

// reindex rebuilds the section's index from its lines.
func (b *block) reindex() {
	b.keys, b.last = map[string]int{}, 0
	for i := 1; i < len(b.lines); i++ {
		b.note(i)
	}
}

// note indexes line i, past every line indexed so far, under the key it holds, if any: what reindex would.
func (b *block) note(i int) {
	k, _, ok := keyValue(b.lines[i])
	if !ok {
		return
	}
	if _, seen := b.keys[k]; !seen {
		b.keys[k] = i
	}
	b.last = i
}

// withValue returns key line l with value in place of its own, keeping the rest: indentation, the key as written,
// the spacing around "=" and the line's ending.
func withValue(l, value string) string {
	eq := strings.IndexByte(l, '=')
	rest := strings.TrimLeftFunc(l[eq+1:], unicode.IsSpace)
	start := len(l) - len(rest)
	_, old, _ := keyValue(l)
	return l[:start] + value + l[start+len(old):]
}

func sectionName(line string) (string, bool) {
	l := strings.TrimSpace(line)
	if len(l) < 2 || l[0] != '[' || l[len(l)-1] != ']' {
		return "", false
	}
	return l[1 : len(l)-1], true
}

func keyValue(line string) (key, value string, ok bool) {
	l := strings.TrimSpace(line)
	if l == "" || l[0] == ';' || l[0] == '#' {
		return "", "", false
	}
	key, value, ok = strings.Cut(l, "=")
	return strings.TrimSpace(key), strings.TrimSpace(value), ok
}
