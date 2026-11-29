package systemstest

import (
	"archive/zip"
	"bytes"
	"fmt"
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

// Firmware returns the files of a minimal Switch firmware dump: n NCAs, each name starting with prefix.
func Firmware(prefix string, n int) map[string]string {
	files := map[string]string{}
	for i := range n {
		files[fmt.Sprintf("%s%02d.nca", prefix, i)] = fmt.Sprint(i)
	}
	return files
}
