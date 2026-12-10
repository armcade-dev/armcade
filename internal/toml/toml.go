// Package toml edits the TOML configs of melonDS and Xenia in place: it changes only the keys it is asked to and keeps
// every other line (unmanaged keys, comments, blank lines) where it was. It reads what they write only: one-line
// `key = value`, with a comment after it (Xenia's descriptions), `[a.b]` headers, `#` comments and blank lines. Setting
// a key rewrites its line, its comment dropped. Multi-line values, inline tables and `[[arrays of tables]]` are kept as
// opaque lines and never edited. Values are raw TOML literals: quoting them is the caller's (see Quote).
package toml

import "strings"

// File is a TOML file as lines.
type File struct {
	lines []string
}

// Parse reads data. Any text parses: lines that are neither headers nor keys are kept as they are.
func Parse(data []byte) *File {
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return &File{}
	}
	return &File{lines: strings.Split(text, "\n")}
}

// Bytes returns the file's content.
func (f *File) Bytes() []byte {
	if len(f.lines) == 0 {
		return nil
	}
	return []byte(strings.Join(f.lines, "\n") + "\n")
}

// Get returns the raw value of key in table; table "" is the root, before the first header.
func (f *File) Get(table, key string) (string, bool) {
	for _, i := range f.keys(table) {
		if k, v, _ := keyValue(f.lines[i]); k == key {
			return v, true
		}
	}
	return "", false
}

// Set gives key in table the raw value: in place when the key exists, else after the table's last non-blank line,
// which also lands it after a multi-line value ending the table. A missing table is added at the end of the file.
func (f *File) Set(table, key, value string) {
	line := key + " = " + value
	for _, i := range f.keys(table) {
		if k, _, _ := keyValue(f.lines[i]); k == key {
			f.lines[i] = line
			return
		}
	}
	start := 0
	if table != "" {
		h := f.header(table)
		if h < 0 {
			if len(f.lines) > 0 {
				f.lines = append(f.lines, "")
			}
			f.lines = append(f.lines, "["+table+"]", line)
			return
		}
		start = h + 1
	}
	at := start
	for i := start; i < len(f.lines) && !isTableLine(f.lines[i]); i++ {
		if strings.TrimSpace(f.lines[i]) != "" {
			at = i + 1
		}
	}
	f.lines = append(f.lines[:at], append([]string{line}, f.lines[at:]...)...)
}

// Delete removes key from table.
func (f *File) Delete(table, key string) {
	for _, i := range f.keys(table) {
		if k, _, _ := keyValue(f.lines[i]); k == key {
			f.lines = append(f.lines[:i], f.lines[i+1:]...)
			return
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

// keys returns the index of every key line in table.
func (f *File) keys(table string) []int {
	var idx []int
	in := table == ""
	for i, l := range f.lines {
		if isTableLine(l) {
			name, ok := header(l)
			in = ok && name == table
			continue
		}
		if _, _, ok := keyValue(l); in && ok {
			idx = append(idx, i)
		}
	}
	return idx
}

// header returns the line of table's header, or -1.
func (f *File) header(table string) int {
	for i, l := range f.lines {
		if name, ok := header(l); ok && name == table {
			return i
		}
	}
	return -1
}

// isTableLine reports whether l starts a table, `[[array]]` ones included.
func isTableLine(l string) bool {
	return strings.HasPrefix(strings.TrimSpace(l), "[")
}

// header returns the name of a `[table]` line without its whitespace; `[[array]]` lines are not headers.
func header(line string) (string, bool) {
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
