package systemstest

import (
	"archive/zip"
	"bytes"
	"maps"
	"slices"
)

// Zip returns a zip archive holding files (name → content), in name order.
func Zip(files map[string]string) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f, _ := w.Create(name) // writing to memory cannot fail
		_, _ = f.Write([]byte(files[name]))
	}
	_ = w.Close()
	return b.Bytes()
}
