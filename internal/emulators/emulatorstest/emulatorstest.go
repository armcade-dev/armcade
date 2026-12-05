// Package emulatorstest lets a test binary stand in for an emulator's AppImage: installed, it is extracted as a real
// one is, by running it with --appimage-extract.
package emulatorstest

import (
	"debug/elf"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/platform"
)

// ELF returns the header of an ELF shared object for arch: all a libretro core needs to pass for one.
func ELF(arch platform.Arch) []byte {
	machine := elf.EM_X86_64
	if arch == platform.ARM64 {
		machine = elf.EM_AARCH64
	}
	h := make([]byte, 64)
	copy(h, "\x7fELF\x02\x01\x01") // 64-bit, little-endian
	h[16], h[20] = byte(elf.ET_DYN), byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(h[18:], uint16(machine))
	return h
}

// Main runs the package's tests, unless the binary was started as an AppImage asked to extract itself: then it
// writes squashfs-root/AppRun (a copy of itself) and an icon behind .DirIcon, as AppImage runtimes extract, and
// exits.
func Main(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "--appimage-extract" {
		if err := extract("squashfs-root"); err != nil {
			_, _ = os.Stderr.WriteString(err.Error() + "\n")
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func extract(root string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	in, err := os.Open(self)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(filepath.Join(root, "AppRun"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "emulator.png"), []byte("png"), 0o644); err != nil {
		return err
	}
	return os.Symlink("emulator.png", filepath.Join(root, ".DirIcon"))
}
