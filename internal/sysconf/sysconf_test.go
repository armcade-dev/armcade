package sysconf

import (
	"bytes"
	"errors"
	"testing"
)

func TestDefaultsRoundTrip(t *testing.T) {
	data, err := Defaults().Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != Size || string(data[:4]) != "SCv0" || string(data[Size-4:]) != "SCed" {
		t.Fatalf("bad framing: %q … %q", data[:4], data[Size-4:])
	}
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Entries) != 27 {
		t.Errorf("%d entries", len(f.Entries))
	}
	again, _ := f.Bytes()
	if !bytes.Equal(data, again) {
		t.Error("parse then write changes the file")
	}
}

func TestSetByteKeepsEveryOtherEntry(t *testing.T) {
	data, _ := Defaults().Bytes()
	f, _ := Parse(data)
	f.SetByte("IPL.LNG", 4)
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	g, _ := Parse(out)
	if lng, ok := g.Byte("IPL.LNG"); !ok || lng != 4 {
		t.Errorf("IPL.LNG = %d, %v", lng, ok)
	}
	if len(g.Entries) != len(f.Entries) || g.Entries[8].Name != "IPL.SADR" || len(g.Entries[8].Data) != 0x1008 {
		t.Errorf("the other entries changed: %d entries", len(g.Entries))
	}
}

func TestParseRejectsWhatIsNotASysconf(t *testing.T) {
	bad := make([]byte, Size)
	copy(bad, "SCv0\xff\xff")
	for name, data := range map[string][]byte{"short": []byte("SCv0"), "no magic": make([]byte, Size), "count": bad} {
		if _, err := Parse(data); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func FuzzParse(f *testing.F) {
	data, _ := Defaults().Bytes()
	f.Add(data)
	f.Fuzz(func(_ *testing.T, data []byte) {
		if g, err := Parse(data); err == nil {
			_, _ = g.Bytes() // entries that overlap in the input may not fit back: never a panic
		}
	})
}
