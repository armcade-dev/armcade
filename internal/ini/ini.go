// Package ini edits emulators' INI files in place: it changes only the keys it is asked to and keeps every other
// line (unmanaged keys, comments, blank lines) where it was. Keys and values are raw text: encoding them is the
// caller's (Qt, for one, writes "Paths\gamedirs\1\path" and quotes some values).
package ini

import (
	"iter"
	"strings"
)

// File is an INI file as lines.
type File struct {
	lines []string
}

// Parse reads data. Any text parses: lines that are neither sections nor keys are kept as they are.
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

// Get returns the value of key in section.
func (f *File) Get(section, key string) (string, bool) {
	for i := range f.keys(section) {
		if k, v, _ := keyValue(f.lines[i]); k == key {
			return v, true
		}
	}
	return "", false
}

// Set gives key in section value: in place when the key exists, else after the section's last key, adding the
// section at the end of the file when it is missing.
func (f *File) Set(section, key, value string) {
	line := key + "=" + value
	last := -1
	for i := range f.keys(section) {
		if k, _, _ := keyValue(f.lines[i]); k == key {
			f.lines[i] = line
			return
		}
		last = i
	}
	if last < 0 {
		last = f.header(section)
	}
	f.lines = append(f.lines[:last+1], append([]string{line}, f.lines[last+1:]...)...)
}

// DeleteFunc removes the keys of section that match.
func (f *File) DeleteFunc(section string, match func(key string) bool) {
	drop := map[int]bool{}
	for i := range f.keys(section) {
		if k, _, _ := keyValue(f.lines[i]); match(k) {
			drop[i] = true
		}
	}
	kept := f.lines[:0]
	for i, l := range f.lines {
		if !drop[i] {
			kept = append(kept, l)
		}
	}
	f.lines = kept
}

// keys yields the index of every key line in section.
func (f *File) keys(section string) iter.Seq[int] {
	return func(yield func(int) bool) {
		in := false
		for i, l := range f.lines {
			if name, ok := sectionName(l); ok {
				in = name == section
				continue
			}
			if _, _, ok := keyValue(l); in && ok && !yield(i) {
				return
			}
		}
	}
}

// header returns the line of section's header, appending the section when the file has none.
func (f *File) header(section string) int {
	for i, l := range f.lines {
		if name, ok := sectionName(l); ok && name == section {
			return i
		}
	}
	if n := len(f.lines); n > 0 && strings.TrimSpace(f.lines[n-1]) != "" {
		f.lines = append(f.lines, "")
	}
	f.lines = append(f.lines, "["+section+"]")
	return len(f.lines) - 1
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
