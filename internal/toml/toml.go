// Package toml edits the TOML configs of melonDS and Xenia in place: it changes only the keys it is asked to and keeps
// every other line (unmanaged keys, comments, blank lines) where it was. It reads what they write only: one-line
// `key = value`, with a comment after it (Xenia's descriptions), `[a.b]` headers, `#` comments and blank lines.
// Setting a key changes its value only: its spacing and comment stay. Multi-line values, inline tables and
// `[[arrays of tables]]` are kept as opaque lines and never edited. Values are raw TOML literals: quoting them is the
// caller's (see Quote).
package toml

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

// File is a TOML file as tables of lines, indexed by table and key. The zero File is an empty file; only one from
// Load can be saved.
type File struct {
	path   string      // where Load read it, and Save writes it
	perm   fs.FileMode // the file's mode, kept by Save
	data   []byte      // the content as loaded or last saved, so an unchanged file is never written
	blocks []*block    // the tables, in file order, the root first
	index  map[string][]*block
}

// block is a table's lines, its header first but for the root's. An `[[array]]` starts a table no name indexes:
// armcade never edits its keys.
type block struct {
	lines []string
	start int            // the first line past the header: 0 for the root, else 1
	keys  map[string]int // the line of each key; its first, when the key repeats
	end   int            // past the last non-blank line: where a new key goes, after a multi-line value too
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

// Parse reads data. Any text parses: lines that are neither headers nor keys are kept as they are.
func Parse(data []byte) *File {
	f := &File{}
	b := f.root()
	if len(data) > 0 {
		for line := range strings.SplitSeq(strings.TrimSuffix(string(data), "\n"), "\n") {
			if isTableLine(line) {
				b = f.addBlock(line)
				continue
			}
			b.lines = append(b.lines, line)
		}
	}
	for _, b := range f.blocks {
		b.reindex()
	}
	return f
}

// Save writes the file back where Load read it, only when it changed.
func (f *File) Save() error {
	if f.path == "" {
		return errors.New("toml: save of a file not loaded from a path")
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
	n := 0
	for l := range f.lines() {
		n += len(l) + 1
	}
	out := make([]byte, 0, n)
	for l := range f.lines() {
		out = append(append(out, l...), '\n')
	}
	return out
}

// Get returns the raw value of key in table; table "" is the root, before the first header.
func (f *File) Get(table, key string) (string, bool) {
	for _, b := range f.index[table] {
		if i, ok := b.keys[key]; ok {
			_, v, _ := keyValue(b.lines[i])
			return v, true
		}
	}
	return "", false
}

// Set gives key in table the raw value: in place when the key exists, else after the table's last non-blank line,
// which also lands it after a multi-line value ending the table. A missing table is added at the end of the file.
func (f *File) Set(table, key, value string) {
	f.root()
	for _, b := range f.index[table] {
		if i, ok := b.keys[key]; ok {
			b.lines[i] = withValue(b.lines[i], value)
			return
		}
	}
	line := key + " = " + value
	b := f.keyed(table)
	at := b.end // past every key: no indexed line moves
	b.lines = slices.Insert(b.lines, at, line)
	if isTableLine(line) { // the key reads as a table's header: it starts one
		f.reparse()
		return
	}
	b.note(at)
}

// Delete removes keys from table, the first of each when one repeats.
func (f *File) Delete(table string, keys ...string) {
	for _, key := range keys {
		for _, b := range f.index[table] {
			if i, ok := b.keys[key]; ok {
				b.lines = slices.Delete(b.lines, i, i+1)
				b.reindex()
				break
			}
		}
	}
}

// root returns the root table, adding it to a zero File.
func (f *File) root() *block {
	if len(f.blocks) == 0 {
		b := &block{}
		b.reindex()
		f.blocks, f.index = []*block{b}, map[string][]*block{"": {b}}
	}
	return f.blocks[0]
}

// keyed returns the table of that name new keys go to: the first, else a new one at the end of the file.
func (f *File) keyed(name string) *block {
	if same := f.index[name]; len(same) > 0 {
		return same[0]
	}
	if last := f.blocks[len(f.blocks)-1]; len(f.blocks) > 1 || len(last.lines) > 0 {
		last.lines = append(last.lines, "") // a blank line between tables
	}
	b := f.addBlock("[" + name + "]")
	b.reindex()
	return b
}

// addBlock appends a table, indexed under the name its header reads as; an `[[array]]` under none.
func (f *File) addBlock(header string) *block {
	b := &block{lines: []string{header}, start: 1}
	f.blocks = append(f.blocks, b)
	if name, ok := tableName(header); ok {
		f.index[name] = append(f.index[name], b)
	}
	return b
}

// reparse rebuilds the file's tables and index from its lines.
func (f *File) reparse() {
	g := Parse(f.Bytes())
	f.blocks, f.index = g.blocks, g.index
}

// lines yields every line of the file.
func (f *File) lines() iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, b := range f.blocks {
			for _, l := range b.lines {
				if !yield(l) {
					return
				}
			}
		}
	}
}

// reindex rebuilds the table's index from its lines.
func (b *block) reindex() {
	b.keys, b.end = map[string]int{}, b.start
	for i := b.start; i < len(b.lines); i++ {
		b.note(i)
	}
}

// note indexes line i, past every line indexed so far: under the key it holds, if any, and as the table's end
// when not blank. It is what reindex would.
func (b *block) note(i int) {
	if strings.TrimSpace(b.lines[i]) == "" {
		return
	}
	b.end = i + 1
	if k, _, ok := keyValue(b.lines[i]); ok {
		if _, seen := b.keys[k]; !seen {
			b.keys[k] = i
		}
	}
}

// Quote returns s as a TOML basic string.
func Quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// Unquote returns the string a raw value holds: a basic string's text, its escapes of a backslash and a quote
// undone (what Quote writes, and Xenia's paths), or a literal string's; any other value as it is.
func Unquote(v string) string {
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return v[1 : len(v)-1]
	}
	if len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' {
		return v
	}
	return strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(v[1 : len(v)-1])
}

// isTableLine reports whether l starts a table, `[[array]]` ones included.
func isTableLine(l string) bool {
	return strings.HasPrefix(strings.TrimSpace(l), "[")
}

// tableName returns the name of a `[table]` line without its whitespace; `[[array]]` lines are not headers.
func tableName(line string) (string, bool) {
	l := strings.TrimSpace(line)
	if len(l) < 2 || l[0] != '[' || l[1] == '[' {
		return "", false
	}
	end := strings.IndexByte(l, ']')
	if end < 0 {
		return "", false
	}
	if rest := strings.TrimSpace(l[end+1:]); rest != "" && rest[0] != '#' {
		return "", false
	}
	return strings.Join(strings.Fields(l[1:end]), ""), true
}

// withValue returns key line l with value in place of its own, keeping the rest: indentation, the key as written,
// the spacing around "=", its comment and the line's ending.
func withValue(l, value string) string {
	eq := strings.IndexByte(l, '=')
	rest := strings.TrimLeftFunc(l[eq+1:], unicode.IsSpace)
	start := len(l) - len(rest)
	_, old, _ := keyValue(l)
	return l[:start] + value + l[start+len(old):]
}

func keyValue(line string) (key, value string, ok bool) {
	l := strings.TrimSpace(line)
	if l == "" || l[0] == '#' {
		return "", "", false
	}
	key, value, ok = strings.Cut(l, "=")
	return strings.TrimSpace(key), strings.TrimSpace(withoutComment(value)), ok
}

// withoutComment returns value up to a `#` that starts a comment: one outside a basic ("…", with escapes) or literal
// ('…') string.
func withoutComment(value string) string {
	var quote byte
	for i := 0; i < len(value); i++ {
		switch c := value[i]; {
		case quote == '"' && c == '\\':
			i++
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case quote == 0 && c == '#':
			return value[:i]
		}
	}
	return value
}
