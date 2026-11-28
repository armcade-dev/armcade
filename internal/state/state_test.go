package state

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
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
	if _, err := Read(path, &doc{}); err == nil {
		t.Error("want an error for a corrupt file")
	}
}

// tryLock attempts the lock through a separate file descriptor without blocking.
func tryLock(t *testing.T, dir string) bool {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil
}

func TestLockIsExclusive(t *testing.T) {
	dir := t.TempDir()
	unlock, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if tryLock(t, dir) {
		t.Fatal("lock taken twice")
	}
	unlock()
	if !tryLock(t, dir) {
		t.Fatal("lock not released")
	}
}
