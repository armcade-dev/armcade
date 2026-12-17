package rahash_test

import (
	"archive/zip"
	"bytes"
	"io"
	"math/rand"
	"sync/atomic"
	"testing"

	"github.com/armcade-dev/armcade/internal/rahash"
)

// zipOf returns the single entry name holding data, deflated, in an archive read through r.
func zipOf(t *testing.T, name string, data []byte, wrap func(io.ReaderAt) io.ReaderAt) *zip.File {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	e, err := w.Create(name) // Create deflates
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	var r io.ReaderAt = bytes.NewReader(buf.Bytes())
	if wrap != nil {
		r = wrap(r)
	}
	zr, err := zip.NewReader(r, int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return zr.File[0]
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(1)).Read(b)
	return b
}

func TestAZipEntryReadsAtAnyOffset(t *testing.T) {
	data := randomBytes(0x10000)
	r, size := rahash.ZipEntry(zipOf(t, "g.bin", data, nil))
	if size != int64(len(data)) {
		t.Fatalf("size %d, want %d", size, len(data))
	}
	reads := []struct{ off, n int64 }{
		{0, 16}, {0x100, 0x200}, {0x8000, 64}, // forward
		{0x10, 32}, {0, 0x10000}, // backwards (reopen), the whole entry
		{0x10000 - 100, 100}, // the tail
	}
	for _, c := range reads {
		got := make([]byte, c.n)
		n, err := r.ReadAt(got, c.off)
		if err != nil && (err != io.EOF || n != len(got)) {
			t.Fatalf("ReadAt(%d, %#x): %v", c.n, c.off, err)
		}
		if !bytes.Equal(got, data[c.off:c.off+c.n]) {
			t.Errorf("ReadAt(%d, %#x) returned other bytes", c.n, c.off)
		}
	}
	if n, err := r.ReadAt(make([]byte, 8), 0x10000-4); n != 4 || err != io.EOF {
		t.Errorf("read across the end: %d, %v, want 4, EOF", n, err)
	}
	if n, err := r.ReadAt(make([]byte, 8), 0x10000); n != 0 || err != io.EOF {
		t.Errorf("read at the end: %d, %v, want 0, EOF", n, err)
	}
}

type countingReaderAt struct {
	r    io.ReaderAt
	read atomic.Int64
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.r.ReadAt(p, off)
	c.read.Add(int64(n))
	return n, err
}

func TestAZipEntryInflatesOnlyWhatIsRead(t *testing.T) {
	var counter *countingReaderAt
	f := zipOf(t, "g.nds", randomBytes(8<<20), func(r io.ReaderAt) io.ReaderAt {
		counter = &countingReaderAt{r: r}
		return counter
	})
	r, _ := rahash.ZipEntry(f)
	counter.read.Store(0) // opening the archive read its directory
	if _, err := r.ReadAt(make([]byte, 512), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ReadAt(make([]byte, 0xA00), 0x2000); err != nil {
		t.Fatal(err)
	}
	if got := counter.read.Load(); got >= 1<<20 {
		t.Errorf("read %d archive bytes for 3 KiB of an 8 MiB entry, want < 1 MiB", got)
	}
}

// ndsDump is a DS dump of 0x4000 bytes: arm9 at 0x200 (0x1000 bytes), arm7 at 0x1200 (0x800), icon at 0x2000.
func ndsDump() []byte {
	d := randomBytes(0x4000)
	put := func(at int, v uint32) {
		d[at], d[at+1], d[at+2], d[at+3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
	}
	put(0x20, 0x200)
	put(0x2C, 0x1000)
	put(0x30, 0x1200)
	put(0x3C, 0x800)
	put(0x68, 0x2000)
	return d
}

func TestAZippedNDSHashesAsTheBareFile(t *testing.T) {
	dump := ndsDump()
	want, err := rahash.Hash(18, write(t, "g.nds", dump))
	if err != nil {
		t.Fatal(err)
	}
	r, size := rahash.ZipEntry(zipOf(t, "g.nds", dump, nil))
	got, err := rahash.HashReader(18, "g.nds", r, size)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("zipped hash %s, file %s", got, want)
	}
}
