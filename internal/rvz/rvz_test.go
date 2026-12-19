package rvz

import (
	"bytes"
	"errors"
	"io"
	"os"
	"testing"
)

func open(t *testing.T, path string) *Image {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	img, err := Open(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestReadsTheISOItHolds(t *testing.T) {
	want := fixtureISO()
	for _, name := range []string{"zstd.rvz", "none.rvz"} {
		t.Run(name, func(t *testing.T) {
			img := open(t, "testdata/"+name)
			if img.Size() != int64(len(want)) {
				t.Fatalf("size %d, want %d", img.Size(), len(want))
			}
			got := make([]byte, len(want))
			if _, err := img.ReadAt(got, 0); err != nil {
				t.Fatal(err)
			}
			if i := firstDifference(got, want); i >= 0 {
				t.Fatalf("differs at %#x", i)
			}
			// Reads that start inside a group, and cross groups, after the cache holds another one.
			for _, at := range []int64{0x7FF0, 0x100123, 0x2FFFF0, 0x1F, 0x3FFFFF} {
				p := make([]byte, 0x9000)
				n, err := img.ReadAt(p, at)
				if err != nil && (!errors.Is(err, io.EOF) || at+int64(n) != img.Size()) {
					t.Fatalf("at %#x: %v", at, err)
				}
				if !bytes.Equal(p[:n], want[at:at+int64(n)]) {
					t.Fatalf("at %#x: wrong bytes", at)
				}
			}
		})
	}
}

func TestFixturesPackTheirPadding(t *testing.T) {
	for _, name := range []string{"zstd.rvz", "none.rvz"} {
		packed := false
		for _, g := range open(t, "testdata/"+name).groups {
			packed = packed || g.packed != 0
		}
		if !packed {
			t.Errorf("%s: no packed group, so the padding generator is untested", name)
		}
	}
}

func TestRefusesWhatIsNotAnRVZ(t *testing.T) {
	for name, data := range map[string][]byte{
		"empty": nil,
		"iso":   fixtureISO()[:0x200],
		"short": []byte("RVZ\x01"),
	} {
		if _, err := Open(bytes.NewReader(data)); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: %v, want ErrFormat", name, err)
		}
	}
}

func TestOtherCompressionsAreNotSupported(t *testing.T) {
	data, err := os.ReadFile("testdata/zstd.rvz")
	if err != nil {
		t.Fatal(err)
	}
	data[fileHeadSize+7] = 3 // LZMA
	if _, err := Open(bytes.NewReader(data)); !errors.Is(err, ErrCompression) {
		t.Fatalf("%v, want ErrCompression", err)
	}
}

func firstDifference(a, b []byte) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return i
		}
	}
	if len(a) != len(b) {
		return min(len(a), len(b))
	}
	return -1
}
