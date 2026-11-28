package platform

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestGoArch(t *testing.T) {
	tests := map[string]Arch{"arm64": ARM64, "amd64": AMD64, "riscv64": ""}
	for in, want := range tests {
		if got := goArch(in); got != want {
			t.Errorf("goArch(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExecutableArchOfTestBinary(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	got, err := ExecutableArch(self)
	if err != nil || got != Current() {
		t.Errorf("got %q, %v; want %q", got, err, Current())
	}
}

func TestExecutableArchErrors(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake.AppImage")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	// A 32-bit x86 ELF header: valid ELF, unsupported machine.
	i386 := filepath.Join(dir, "i386.AppImage")
	header := make([]byte, 52)
	copy(header, "\x7fELF\x01\x01\x01")
	header[16], header[18] = 2, 3 // ET_EXEC, EM_386
	header[20] = 1                // EV_CURRENT
	if err := os.WriteFile(i386, header, 0o700); err != nil {
		t.Fatal(err)
	}

	tests := map[string]error{
		filepath.Join(dir, "missing"): fs.ErrNotExist,
		script:                        ErrNotExecutable,
		i386:                          ErrUnsupportedArch,
	}
	for path, want := range tests {
		if _, err := ExecutableArch(path); !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", filepath.Base(path), err, want)
		}
	}
	if arch, _ := ExecutableArch(i386); arch != "EM_386" {
		t.Errorf("unsupported arch reported as %q, want EM_386", arch)
	}
}
