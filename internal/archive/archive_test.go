package archive_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/archive"
	"github.com/armcade-dev/armcade/internal/archive/archivetest"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

const ndsName = "Mario Kart DS (Europe).nds"

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// read opens the archive holding data, named name, and reads its file whole.
func read(t *testing.T, name string, data []byte) (file string, content []byte, err error) {
	t.Helper()
	f, err := archive.Open(write(t, name, data))
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = f.Close() }()
	rc, err := f.Open()
	if err != nil {
		return f.Name, nil, err
	}
	defer func() { _ = rc.Close() }()
	content, err = io.ReadAll(rc)
	if err == nil && int64(len(content)) != f.Size {
		t.Errorf("%s: size %d, read %d bytes", name, f.Size, len(content))
	}
	return f.Name, content, err
}

func TestTheOnlyFileOfAnArchiveIsRead(t *testing.T) {
	nds := systemstest.NDSHeader("AMCP", "MARIOKARTDS", 0)
	sfc := append(make([]byte, 512), bytes.Repeat([]byte{0xA5}, 0x8000)...)
	cases := []struct {
		name string
		data []byte
		file string
		want []byte
	}{
		{"g.zip", systemstest.Zip(map[string]string{"roms/": "", "roms/g.nds": string(nds)}), "roms/g.nds", nds},
		{"lzma2.7z", archivetest.SevenZip(t, "lzma2.7z"), ndsName, nds},
		{"LZMA.7Z", archivetest.SevenZip(t, "lzma.7z"), ndsName, nds},
		{"copy.7z", archivetest.SevenZip(t, "copy.7z"), ndsName, nds},
		{"rom-and-empty.7z", archivetest.SevenZip(t, "rom-and-empty.7z"), ndsName, nds},
		{"folder.7z", archivetest.SevenZip(t, "folder.7z"), "roms/game.sfc", sfc},
	}
	for _, c := range cases {
		file, got, err := read(t, c.name, c.data)
		if err != nil || file != c.file || !bytes.Equal(got, c.want) {
			t.Errorf("%s: %q, %d bytes, %v; want %q, %d bytes", c.name, file, len(got), err, c.file, len(c.want))
		}
	}
}

func TestAnArchiveOfSeveralFilesOrNoneIsNotOneGame(t *testing.T) {
	for name, data := range map[string][]byte{
		"two.7z":    archivetest.SevenZip(t, "two.7z"),
		"empty.7z":  archivetest.SevenZip(t, "emptyfile.7z"),
		"two.zip":   systemstest.Zip(map[string]string{"a.nds": "a", "b.nds": "b"}),
		"empty.zip": systemstest.Zip(nil),
	} {
		if _, _, err := read(t, name, data); !errors.Is(err, archive.ErrNotOneFile) {
			t.Errorf("%s: %v, want ErrNotOneFile", name, err)
		}
	}
}

func TestAnUnreadableSevenZipIsAnError(t *testing.T) {
	good := archivetest.SevenZip(t, "lzma2.7z")
	flipped := archivetest.SevenZip(t, "copy.7z") // uncompressed: only the checksum can tell
	flipped[32+0x100] ^= 0xFF                     // the ROM follows the 32-byte signature header
	for name, data := range map[string][]byte{
		"not a 7z":        []byte("not a 7z"),
		"truncated":       good[:len(good)/2],
		"flipped byte":    flipped,
		"ppmd":            archivetest.SevenZip(t, "ppmd.7z"),
		"bzip2":           archivetest.SevenZip(t, "bzip2.7z"),
		"deflate":         archivetest.SevenZip(t, "deflate.7z"),
		"encrypted":       archivetest.SevenZip(t, "encrypted.7z"),
		"encrypted names": archivetest.SevenZip(t, "encrypted-names.7z"),
	} {
		if _, _, err := read(t, "g.7z", data); err == nil {
			t.Errorf("%s: read without an error", name)
		}
	}
}
