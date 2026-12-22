package systemstest_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/chd"
	"github.com/armcade-dev/armcade/internal/iso9660"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestAnISOHoldsFilesInNestedFolders(t *testing.T) {
	big := strings.Repeat("e", 5000) // more than a sector
	img := systemstest.ISO("PSP GAME", map[string]string{
		"UMD_DATA.BIN":              "umd",
		"PSP_GAME/PARAM.SFO":        "sfo",
		"PSP_GAME/SYSDIR/EBOOT.BIN": big,
	})
	im, err := iso9660.Open(bytes.NewReader(img))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"UMD_DATA.BIN": "umd", "PSP_GAME/PARAM.SFO": "sfo", "PSP_GAME/SYSDIR/EBOOT.BIN": big,
	} {
		got, err := fs.ReadFile(im, path)
		if err != nil || string(got) != want {
			t.Errorf("%s: %.20q, %v; want %.20q", path, got, err, want)
		}
	}
}

func TestEachTrackOfACDStartsPastThePaddingOfTheOneBefore(t *testing.T) {
	first := bytes.Repeat([]byte{1}, 5*2048) // five frames, padded to eight in the file
	second := bytes.Repeat([]byte{2}, 2048)
	img := systemstest.CDTracks([]systemstest.Track{
		{Type: "MODE1_RAW", Data: first},
		{Type: "MODE1_RAW", Data: second, Pregap: 2},
	})
	path := filepath.Join(t.TempDir(), "disc.chd")
	if err := os.WriteFile(path, img, 0o600); err != nil {
		t.Fatal(err)
	}
	disc, err := chd.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer disc.Close()
	// The disc reads its first track's data layout throughout: the second track's first sector is past the first
	// track's eight frames and its own two of pregap.
	for _, c := range []struct {
		sector int64
		want   []byte
	}{{0, first[:2048]}, {8 + 2, second}} {
		got := make([]byte, 2048)
		if _, err := disc.ReadAt(got, c.sector*2048); err != nil {
			t.Fatalf("sector %d: %v", c.sector, err)
		}
		if !bytes.Equal(got, c.want) {
			t.Errorf("sector %d starts %x, want %x", c.sector, got[:4], c.want[:4])
		}
	}
}
