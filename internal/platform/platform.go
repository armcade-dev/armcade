// Package platform describes the machine armcade runs on. The CPU architecture is an axis of the whole tool:
// emulator builds, adapters and release binaries all depend on it.
package platform

import (
	"debug/elf"
	"errors"
	"fmt"
	"os"
	"runtime"
)

// Errors of ExecutableArch; a missing file is fs.ErrNotExist.
var (
	ErrNotExecutable   = errors.New("not an ELF executable")
	ErrUnsupportedArch = errors.New("unsupported CPU architecture")
)

// Arch is a CPU architecture, named as Linux and AppImages name it.
type Arch string

const (
	ARM64 Arch = "aarch64"
	AMD64 Arch = "x86_64"
)

// Supported lists the architectures armcade is built for.
func Supported() []Arch { return []Arch{ARM64, AMD64} }

// Current returns the architecture of the running binary ("" when it is not a supported one).
func Current() Arch {
	return goArch(runtime.GOARCH)
}

func goArch(goarch string) Arch {
	switch goarch {
	case "arm64":
		return ARM64
	case "amd64":
		return AMD64
	}
	return ""
}

// ExecutableArch returns the architecture of an ELF executable, such as an AppImage. For an ELF built for an
// architecture armcade does not support, it returns the ELF machine name (e.g. "EM_386") with ErrUnsupportedArch.
func ExecutableArch(path string) (Arch, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }() // read only
	f, err := elf.NewFile(file)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrNotExecutable, path)
	}
	switch f.Machine {
	case elf.EM_AARCH64:
		return ARM64, nil
	case elf.EM_X86_64:
		return AMD64, nil
	default:
		return Arch(f.Machine.String()), fmt.Errorf("%w %s: %s", ErrUnsupportedArch, f.Machine, path)
	}
}
