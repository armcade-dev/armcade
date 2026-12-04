package state

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
)

type doc struct {
	Name string `json:"name"`
}

func TestWriteThenRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "doc.json")
	if err := Write(path, doc{"eden"}, 0o600); err != nil {
		t.Fatal(err)
	}
	var got doc
	found, err := Read(path, &got)
	if err != nil || !found || got.Name != "eden" {
		t.Fatalf("got %+v, found=%v, err=%v", got, found, err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("perm %v, want 0600", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
}

func TestReadMissing(t *testing.T) {
	got := doc{"unchanged"}
	found, err := Read(filepath.Join(t.TempDir(), "none.json"), &got)
	if err != nil || found || got.Name != "unchanged" {
		t.Errorf("got %+v, found=%v, err=%v", got, found, err)
	}
}

func TestReadCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path, &doc{}); errs.CodeOf(err) != errs.CodeStateCorrupt {
		t.Errorf("got %v, want %s", err, errs.CodeStateCorrupt)
	}
}
