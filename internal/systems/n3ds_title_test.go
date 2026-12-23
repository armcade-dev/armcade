package systems

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

const sun = 0x0004000000164800

func TestN3DSRecognisesUpdateAndDLCCIAs(t *testing.T) {
	for _, tc := range []struct {
		name     string
		id       uint64
		contents []systemstest.N3DSContent
		kind     Kind
	}{
		{"Pokemon Sun update.cia", 0x0004000E00164800, systemstest.N3DSUpdate(sun, true), KindUpdate},
		{"Pokemon Sun DLC.CIA", 0x0004008C00164800, systemstest.N3DSDLC(sun, 3), KindDLC},
	} {
		f, ok, err := matchN3DS(systemstest.N3DSCIA(tc.id, 2112, tc.contents), tc.name)
		if err != nil || !ok || f.Kind != tc.kind || f.Base != "n3ds:0004000000164800" ||
			f.Identity != identity(N3DSID, fmt.Sprintf("%016X", tc.id)) || f.Version == nil || *f.Version != 2112 {
			t.Errorf("%s: got %+v, %v, %v", tc.name, f, ok, err)
		}
	}
}

func TestN3DSRejectsGameCIAsAndLooseTitleContent(t *testing.T) {
	cut := systemstest.N3DSCIA(0x0004000E00164800, 0, systemstest.N3DSUpdate(sun, true))
	for name, tc := range map[string]struct {
		file string
		data []byte
	}{
		// Azahar installs a game's CIA; it does not boot one.
		"game cia":    {"a.cia", systemstest.N3DSCIA(sun, 0, []systemstest.N3DSContent{{Data: systemstest.NCCH(sun, true)}})},
		"cut short":   {"a.cia", cut[:len(cut)-1]},
		"not a cia":   {"a.cia", bytes.Repeat([]byte{0x20}, 0x3000)},
		"update ncch": {"a.cxi", systemstest.NCCH(0x0004000E00164800, true)},
		"dlc app":     {"00000001.app", systemstest.NCCH(0x0004008C00164800, true)},
	} {
		if f, ok, err := matchN3DS(tc.data, tc.file); ok || err != nil {
			t.Errorf("%s: got %+v, %v, %v", name, f, ok, err)
		}
	}
}

// writeTitle unpacks a CIA of the title into dir, as games copy does, and returns dir.
func writeTitle(t *testing.T, dir string, cia []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "title.cia")
	if err := os.WriteFile(path, cia, 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := N3DSUnpack(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data := f.Data
		if data == nil {
			data = cia[f.Offset : f.Offset+f.Size]
		}
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(f.Path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f.Path), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestN3DSUnpackLaysOutTheTitleAsAzaharInstallsIt(t *testing.T) {
	update := systemstest.N3DSUpdate(sun, true)
	dlc := systemstest.N3DSDLC(sun, 2)
	dlc[2].Absent = true // a DLC CIA may leave contents out
	for _, tc := range []struct {
		name string
		cia  []byte
		want []string
	}{
		{"update", systemstest.N3DSCIA(0x0004000E00164800, 2112, update),
			[]string{N3DSTMDMarker, "content/00000010.app", "content/00000011.app"}},
		{"dlc", systemstest.N3DSCIA(0x0004008C00164800, 16, dlc),
			[]string{N3DSTMDMarker, "content/00000000/00000010.app", "content/00000000/00000011.app"}},
	} {
		dir := writeTitle(t, t.TempDir(), tc.cia)
		for _, rel := range tc.want {
			if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
				t.Errorf("%s: %v", tc.name, err)
			}
		}
		app, err := os.ReadFile(filepath.Join(dir, tc.want[1]))
		if err != nil || !bytes.Equal(app[0x100:0x104], []byte("NCCH")) {
			t.Errorf("%s: the first content is not where it was in the CIA: %v", tc.name, err)
		}
		f, err := Recognise([]System{N3DS{}}, dir)
		if err != nil || f.Base != "n3ds:0004000000164800" || f.Marker == "" || N3DSEncrypted(dir) {
			t.Errorf("%s: the unpacked folder reads %+v, %v", tc.name, f, err)
		}
	}
}

func TestN3DSEncryptedCIAs(t *testing.T) {
	flagged := systemstest.N3DSUpdate(sun, true)
	flagged[0].Encrypted = true
	dir := t.TempDir()
	for _, tc := range []struct {
		name string
		data []byte
		want bool
	}{
		{"decrypted.cia", systemstest.N3DSCIA(0x0004000E00164800, 0, systemstest.N3DSUpdate(sun, true)), false},
		{"flagged.cia", systemstest.N3DSCIA(0x0004000E00164800, 0, flagged), true},
		// TMD flags cleared over content still encrypted: its NCCH tells.
		{"ncch.cia", systemstest.N3DSCIA(0x0004000E00164800, 0, systemstest.N3DSUpdate(sun, false)), true},
	} {
		path := filepath.Join(dir, tc.name)
		if err := os.WriteFile(path, tc.data, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := N3DSEncrypted(path); got != tc.want {
			t.Errorf("%s: encrypted %v, want %v", tc.name, got, tc.want)
		}
		if _, err := N3DSUnpack(path); tc.want != (errs.CodeOf(err) == errs.CodeGameEncrypted) {
			t.Errorf("%s: unpack gave %v", tc.name, err)
		}
	}
}

func TestN3DSEncryptedTitleFolder(t *testing.T) {
	dir := writeTitle(t, t.TempDir(), systemstest.N3DSCIA(0x0004000E00164800, 0, systemstest.N3DSUpdate(sun, true)))
	if err := os.WriteFile(filepath.Join(dir, "content/00000010.app"), systemstest.NCCH(sun, false), 0o600); err != nil {
		t.Fatal(err)
	}
	if !N3DSEncrypted(dir) {
		t.Error("a folder with an encrypted content reads decrypted")
	}
}

func TestN3DSNameKind(t *testing.T) {
	dir := writeTitle(t, filepath.Join(t.TempDir(), "Sun DLC"), systemstest.N3DSCIA(0x0004008C00164800, 0,
		systemstest.N3DSDLC(sun, 1)))
	for _, tc := range []struct {
		path, base string
		kind       Kind
	}{
		{"0004000E00164800 Pokemon Sun (v2.4.0).cia", "n3ds:0004000000164800", KindUpdate},
		{"Pokemon Sun [0004008c00164800].cia", "n3ds:0004000000164800", KindDLC},
		{"0004000000164800 Pokemon Sun.cia", "", KindGame},
		{"Pokemon Sun update.cia", "", KindGame}, // the name tells nothing: --long reads it
		{dir, "n3ds:0004000000164800", KindDLC},  // a folder's TMD is read
	} {
		if kind, base := N3DSNameKind(tc.path); kind != tc.kind || base != tc.base {
			t.Errorf("%s: got %s %q", tc.path, kind, base)
		}
	}
}

func TestN3DSTitleDir(t *testing.T) {
	if got := N3DSTitleDir("n3ds:0004000E00164800"); got != filepath.Join("0004000e", "00164800") {
		t.Errorf("got %q", got)
	}
	if got := N3DSTitleDir("switch:0100152000022800"); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestN3DSUnpackRefusesWhatIsNoCIA(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.cia")
	if err := os.WriteFile(path, make([]byte, 0x100), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := N3DSUnpack(path); errs.CodeOf(err) != errs.CodeGameUnknown {
		t.Errorf("got %v", err)
	}
	if _, err := N3DSUnpack(filepath.Join(t.TempDir(), "missing.cia")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("got %v", err)
	}
}
