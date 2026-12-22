package iso9660_test

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/armcade-dev/armcade/internal/iso9660"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestImage(t *testing.T) {
	im, err := iso9660.Open(bytes.NewReader(systemstest.ISO("PSP GAME", map[string]string{
		"UMD_DATA.BIN": "ULUS-10041", "PSP_GAME/PARAM.SFO": "an sfo", "PSP_GAME/SYSDIR/EBOOT.BIN": ""})))
	if err != nil || im.SystemID != "PSP GAME" {
		t.Fatalf("got %+v, %v", im, err)
	}
	if err := fstest.TestFS(im, "UMD_DATA.BIN", "PSP_GAME/PARAM.SFO", "PSP_GAME/SYSDIR/EBOOT.BIN"); err != nil {
		t.Error(err)
	}
	if data, err := fs.ReadFile(im, "psp_game/param.sfo"); err != nil || string(data) != "an sfo" {
		t.Errorf("another case: got %q, %v", data, err)
	}
}

// eager gives io.EOF with the image's last bytes, as an io.ReaderAt may.
type eager struct{ *bytes.Reader }

func (r eager) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.Reader.ReadAt(p, off)
	if err == nil && off+int64(n) == r.Size() {
		err = io.EOF
	}
	return n, err
}

func TestAReadThatEndsWithTheImage(t *testing.T) {
	img := systemstest.ISO("PLAYSTATION", map[string]string{"EMPTY": ""})[:19*2048] // the root is its last sector
	im, err := iso9660.Open(eager{bytes.NewReader(img)})
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := fs.ReadDir(im, "."); err != nil || len(entries) != 1 {
		t.Errorf("got %v, %v", entries, err)
	}
}

func TestOpenRejectsWhatIsNotAnISO(t *testing.T) {
	for name, data := range map[string][]byte{"empty": nil, "zeros": make([]byte, 40000),
		"a gamecube disc": systemstest.Disc("GALE01", false)} {
		if _, err := iso9660.Open(bytes.NewReader(data)); !errors.Is(err, iso9660.ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzImage(f *testing.F) {
	f.Add(systemstest.PS2Disc("SLUS_200.62"))
	f.Fuzz(func(t *testing.T, data []byte) {
		im, err := iso9660.Open(bytes.NewReader(data))
		if err != nil {
			return
		}
		file, err := im.Open("SYSTEM.CNF")
		if err == nil {
			_, err = file.Read(make([]byte, 1<<16))
		}
		var pathErr *fs.PathError // a directory read as a file, too
		if err != nil && !errors.As(err, &pathErr) && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("an in-memory reader cannot fail: %v", err)
		}
	})
}
