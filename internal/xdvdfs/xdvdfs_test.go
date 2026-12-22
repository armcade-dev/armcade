package xdvdfs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// after is a disc whose first bytes, up to at, are not r's: the DVD-Video partition before a whole disc's game.
type after struct {
	r  io.ReaderAt
	at int64
}

func (a after) ReadAt(p []byte, off int64) (int, error) {
	if off < a.at {
		clear(p)
		return len(p), nil
	}
	return a.r.ReadAt(p, off-a.at)
}

func TestFile(t *testing.T) {
	xiso := bytes.NewReader(systemstest.XISO("default.xbe", []byte("an executable")))
	for name, disc := range map[string]io.ReaderAt{
		"an xiso":                   xiso,
		"a whole disc":              after{xiso, 0x18300000},
		"a whole xbox 360 disc":     after{xiso, 0xFD90000},
		"a whole xbox 360 xgd3":     after{xiso, 0x2080000},
		"a disc by an older dumper": after{xiso, 0xFB20},
		"another by an older one":   after{xiso, 0x20600},
	} {
		im, err := Open(disc)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := fstest.TestFS(im, "default.xbe", "Media"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got, err := fs.ReadFile(im, "DEFAULT.XBE"); err != nil || string(got) != "an executable" {
			t.Errorf("%s: read %q, %v", name, got, err)
		}
		if _, err := im.Open("missing.txt"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: a missing file: %v", name, err)
		}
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
	img := systemstest.XISO("default.xbe", nil) // the root is its last sector
	if _, err := Open(eager{bytes.NewReader(img)}); err != nil {
		t.Error(err)
	}
}

func TestFileInAFolder(t *testing.T) {
	img := systemstest.XISO("default.xbe", []byte("an executable"))
	// Media's data is a directory of one file, which holds the start of the executable.
	media := make([]byte, 2048)
	binary.LittleEndian.PutUint32(media[4:], 34)
	binary.LittleEndian.PutUint32(media[8:], 2)
	media[13] = byte(copy(media[14:], "intro.xmv"))
	binary.LittleEndian.PutUint32(img[33*2048+4:], uint32(len(img)/2048))
	binary.LittleEndian.PutUint32(img[33*2048+8:], 2048)
	im, err := Open(bytes.NewReader(append(img, media...)))
	if err != nil {
		t.Fatal(err)
	}
	if err := fstest.TestFS(im, "default.xbe", "Media/intro.xmv"); err != nil {
		t.Error(err)
	}
	if got, err := fs.ReadFile(im, "media/INTRO.XMV"); err != nil || string(got) != "an" {
		t.Errorf("read %q, %v", got, err)
	}
}

// An entry that does not fit in the directory, by where it is or by its name's length, hides no other.
func TestFileIsFoundPastEntriesThatDoNotFit(t *testing.T) {
	const last = 2048 - 16 // an entry at the directory's end, with room for a name of two bytes
	for name, damage := range map[string]func(root []byte){
		"a subtree past the directory's end": func(root []byte) {
			binary.LittleEndian.PutUint16(root[2:], 0x4000) // Media's right subtree
		},
		"a name longer than the directory": func(root []byte) {
			binary.LittleEndian.PutUint16(root[2:], last/4)
			clear(root[last:])
			root[last+12], root[last+13] = 0x20, 0xFF
		},
	} {
		img := systemstest.XISO("default.xbe", []byte("an executable"))
		damage(img[33*2048 : 34*2048])
		im, err := Open(bytes.NewReader(img))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := im.Open("default.xbe"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOpenRefusesWhatIsNoImage(t *testing.T) {
	looped := systemstest.XISO("default.xbe", nil)
	root := looped[33*2048:]
	root[0], root[1], root[2], root[3] = 5, 0, 5, 0 // both subtrees of Media are the boot file's entry
	root[20], root[21], root[22], root[23] = 5, 0, 0, 0
	for name, data := range map[string][]byte{
		"empty":                     nil,
		"another disc":              systemstest.PS2Disc("SLUS_200.62"),
		"a cut descriptor":          systemstest.XISO("default.xbe", nil)[:32*2048+10],
		"a root larger than any is": largeRoot(),
	} {
		if _, err := Open(bytes.NewReader(data)); !errors.Is(err, ErrFormat) {
			t.Errorf("%s: %v", name, err)
		}
	}
	im, err := Open(bytes.NewReader(looped))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := im.Open("missing.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a tree that loops: %v", err)
	}
}

// largeRoot returns an image whose descriptor says its root directory is 16 MiB.
func largeRoot() []byte {
	img := systemstest.XISO("default.xbe", nil)
	binary.LittleEndian.PutUint32(img[32*2048+24:], 16<<20)
	return img
}

// A subtree that points into the padding filling a sector stands for the entry starting the next one, as Xenia reads
// it (GdfxPaddedEntryOrdinal): a root of two sectors whose second holds the boot file.
func TestFileIsFoundPastAPaddedSector(t *testing.T) {
	const sector, descriptor, root, data = 2048, 32, 33, 35
	img := make([]byte, (data+1)*sector)
	le := binary.LittleEndian
	copy(img[descriptor*sector:], "MICROSOFT*XBOX*MEDIA")
	le.PutUint32(img[descriptor*sector+20:], root)
	le.PutUint32(img[descriptor*sector+24:], 2*sector)
	dir := img[root*sector : (root+2)*sector]
	for i := range dir {
		dir[i] = 0xFF
	}
	entry := func(at int, right uint16, start, size uint32, attrs byte, name string) {
		e := dir[at:]
		le.PutUint16(e, 0)
		le.PutUint16(e[2:], right)
		le.PutUint32(e[4:], start)
		le.PutUint32(e[8:], size)
		e[12], e[13] = attrs, byte(len(name))
		copy(e[14:], name)
	}
	entry(0, 20/4, 0, 0, 0x10, "Media") // its right subtree is the padding after it
	entry(sector, 0, data, 13, 0x20, "default.xbe")
	copy(img[data*sector:], "an executable")
	im, err := Open(bytes.NewReader(img))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := fs.ReadFile(im, "default.xbe"); err != nil || string(got) != "an executable" {
		t.Errorf("read %q, %v", got, err)
	}
}
