package cso_test

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/armcade-dev/armcade/internal/cso"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

func TestReadsTheISOItHolds(t *testing.T) {
	iso := systemstest.PS2Disc("SLUS_200.62") // stored and deflated blocks
	im, err := cso.Open(bytes.NewReader(systemstest.CSO(iso)))
	if err != nil {
		t.Fatal(err)
	}
	if im.Size() != int64(len(iso)) {
		t.Fatalf("size %d, want %d", im.Size(), len(iso))
	}
	got := make([]byte, len(iso))
	if _, err := im.ReadAt(got, 0); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, iso) {
		t.Error("the image read differs from the ISO")
	}
	part := make([]byte, 3000) // across blocks
	if _, err := im.ReadAt(part, 16*2048-100); err != nil || !bytes.Equal(part, iso[16*2048-100:16*2048+2900]) {
		t.Errorf("a read across blocks: %v", err)
	}
	if _, err := im.ReadAt(part, int64(len(iso))-10); !errors.Is(err, io.EOF) {
		t.Errorf("a read past the end: %v, want EOF", err)
	}
}

func TestRefusesWhatIsNotACSO(t *testing.T) {
	bad := systemstest.CSO(make([]byte, 4096))
	bad[16] = 3 // a block size that is not a power of two
	for name, data := range map[string][]byte{
		"an iso":         systemstest.PS2Disc("SLUS_200.62"),
		"too short":      []byte("CISO"),
		"bad block size": bad,
	} {
		if _, err := cso.Open(bytes.NewReader(data)); !errors.Is(err, cso.ErrFormat) {
			t.Errorf("%s: got %v, want ErrFormat", name, err)
		}
	}
}
