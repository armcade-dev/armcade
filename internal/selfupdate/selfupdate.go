// Package selfupdate decides what armcade's self update installs: whether a release is newer than the running
// binary, and the checksum a release publishes for its file. It does no I/O.
package selfupdate

import (
	"bufio"
	"bytes"
	"slices"
	"strconv"
	"strings"
)

// Newer says whether release (a tag, "v0.2.0") is newer than current, the running binary's version as git describe
// gave it at build time: "v0.1.0" for a release, "v0.1.0-3-gabc1234" for a build after one, which counts as newer
// than its tag. A version that is no release ("dev", a bare commit) is older than any.
func Newer(release, current string) bool {
	r, ok := parse(release)
	if !ok {
		return false
	}
	c, ok := parse(current)
	if !ok {
		return true
	}
	return slices.Compare(r[:], c[:]) > 0 // equal: the same release, or a build after it
}

// parse reads "vX.Y.Z" as its three numbers, ignoring what git describe appends ("-3-gabc1234", "-dirty").
func parse(v string) ([3]int, bool) {
	var out [3]int
	rest, ok := strings.CutPrefix(v, "v")
	if !ok {
		return out, false
	}
	core, _, _ := strings.Cut(rest, "-")
	parts := strings.Split(core, ".")
	if len(parts) != len(out) {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// Checksum returns the sha256 (hex) that sums, a SHA256SUMS file as sha256sum writes it, gives for name.
func Checksum(sums []byte, name string) (string, bool) {
	lines := bufio.NewScanner(bytes.NewReader(sums))
	for lines.Scan() {
		sum, file, ok := strings.Cut(lines.Text(), "  ")
		if !ok {
			sum, file, ok = strings.Cut(lines.Text(), " *") // binary mode
		}
		if ok && file == name && len(sum) == 64 {
			return strings.ToLower(sum), true
		}
	}
	return "", false
}
