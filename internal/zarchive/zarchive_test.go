package zarchive

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"testing"
)

// archive returns a ZArchive of one file, name, whose data starts at offset 100 and spans stored blocks.
func archive(name string, data []byte) []byte {
	be := binary.BigEndian
	all := append(make([]byte, 100), data...)
	all = append(all, make([]byte, -len(all)&(blockSize-1))...)
	records := make([]byte, (len(all)/blockSize+recordBlocks-1)/recordBlocks*recordSize)
	for i := range len(all) / blockSize {
		record := records[i/recordBlocks*recordSize:]
		if i%recordBlocks == 0 {
			be.PutUint64(record, uint64(i*blockSize))
		}
		be.PutUint16(record[8+2*(i%recordBlocks):], blockSize-1)
	}
	names := append([]byte{0, byte(len(name))}, name...)
	tree := make([]byte, 2*entrySize)
	be.PutUint32(tree[4:], 1)
	be.PutUint32(tree[8:], 1)
	be.PutUint32(tree[16:], entryFile|1)
	be.PutUint32(tree[20:], 100)
	be.PutUint32(tree[24:], uint32(len(data)))
	out, footer := []byte{}, make([]byte, footerSize)
	for i, s := range [][]byte{all, records, names, tree} {
		be.PutUint64(footer[16*i:], uint64(len(out)))
		be.PutUint64(footer[16*i+8:], uint64(len(s)))
		out = append(out, s...)
	}
	be.PutUint64(footer[footerSize-16:], uint64(len(out)+footerSize))
	be.PutUint32(footer[footerSize-8:], version1)
	be.PutUint32(footer[footerSize-4:], magic)
	return append(out, footer...)
}

func TestFileReadsAcrossBlocksAndRecords(t *testing.T) {
	data := make([]byte, 17*blockSize+5) // past the first offset record
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range data {
		data[i] = byte(rng.Uint32())
	}
	zar := archive("Default.xex", data)
	a, err := Open(bytes.NewReader(zar), int64(len(zar)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := a.File("default.xex")
	if err != nil || f == nil {
		t.Fatalf("file %v, %v", f, err)
	}
	for _, r := range [][2]int{{0, 10}, {blockSize - 110, 50}, {16*blockSize - 200, 300}, {0, len(data)}} {
		got := make([]byte, r[1])
		if n, err := f.ReadAt(got, int64(r[0])); err != nil || n != r[1] || !bytes.Equal(got, data[r[0]:r[0]+r[1]]) {
			t.Errorf("read %d at %d: %d bytes, %v", r[1], r[0], n, err)
		}
	}
	if n, err := f.ReadAt(make([]byte, 10), int64(len(data)-4)); n != 4 || !errors.Is(err, io.EOF) {
		t.Errorf("past the end: %d, %v", n, err)
	}
	if f, err := a.File("other.xex"); f != nil || err != nil {
		t.Errorf("a missing file: %v, %v", f, err)
	}
}

func TestOpenRefusesOtherFiles(t *testing.T) {
	zar := archive("a", []byte("x"))
	for name, b := range map[string][]byte{"empty": nil, "cut": zar[:len(zar)-1], "short": zar[len(zar)-200:]} {
		if _, err := Open(bytes.NewReader(b), int64(len(b))); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
