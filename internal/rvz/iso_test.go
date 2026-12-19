package rvz

import (
	"bytes"
	"errors"
	"io"
	"os"
	"testing"
)

// TestMatchesDolphin reads an RVZ image against the ISO Dolphin converts it to (dolphin-tool convert -f iso), byte
// for byte. It runs only when given both: RVZ_IMAGE and RVZ_ISO.
func TestMatchesDolphin(t *testing.T) {
	image, iso := os.Getenv("RVZ_IMAGE"), os.Getenv("RVZ_ISO")
	if image == "" || iso == "" {
		t.Skip("RVZ_IMAGE and RVZ_ISO not set")
	}
	f, err := os.Open(image)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	want, err := os.Open(iso)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = want.Close() }()
	img, err := Open(f)
	if err != nil {
		t.Fatal(err)
	}
	st, err := want.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if img.Size() != st.Size() {
		t.Fatalf("size %d, want %d", img.Size(), st.Size())
	}
	const step = 1 << 20
	got, exp := make([]byte, step), make([]byte, step)
	for off := int64(0); off < img.Size(); off += step {
		n, err := img.ReadAt(got, off)
		if err != nil && !errors.Is(err, io.EOF) {
			t.Fatalf("read at %#x: %v", off, err)
		}
		if _, err := want.ReadAt(exp[:n], off); err != nil && !errors.Is(err, io.EOF) {
			t.Fatal(err)
		}
		if !bytes.Equal(got[:n], exp[:n]) {
			for i := range n {
				if got[i] != exp[i] {
					t.Fatalf("differs at %#x", off+int64(i))
				}
			}
		}
	}
}
