package paths

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// HoldsMount reports whether something is mounted in the folder dir, at any depth: deleting the folder would delete
// what is on it. Where the system does not say what is mounted, nothing is.
func HoldsMount(dir string) bool {
	at, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return false
	}
	for line := range strings.Lines(string(mounts)) {
		if f := strings.Fields(line); len(f) > 4 && strings.HasPrefix(unescapeMount(f[4]), at+"/") {
			return true
		}
	}
	return false
}

// unescapeMount undoes how mountinfo writes a path: a space, a tab, a newline and a backslash as \ and three octal
// digits.
func unescapeMount(path string) string {
	var out strings.Builder
	for i := 0; i < len(path); i++ {
		if path[i] == '\\' && i+3 < len(path) {
			if c, err := strconv.ParseUint(path[i+1:i+4], 8, 8); err == nil {
				out.WriteByte(byte(c))
				i += 3
				continue
			}
		}
		out.WriteByte(path[i])
	}
	return out.String()
}
