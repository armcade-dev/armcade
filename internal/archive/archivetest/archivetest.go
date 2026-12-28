// Package archivetest has 7z archives for tests: Go has nothing that writes them.
package archivetest

import (
	"embed"
	"testing"
)

//go:embed testdata/*.7z
var files embed.FS

// SevenZip returns testdata's archive name ("lzma2.7z"); what each holds is in testdata/README.md.
func SevenZip(t *testing.T, name string) []byte {
	t.Helper()
	data, err := files.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
