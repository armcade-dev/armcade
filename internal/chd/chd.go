// Package chd reads CHD disc images (MAME's compressed format, the usual one for PS2, PSP, PS1 and Dreamcast dumps)
// through libchdr, vendored in libchdr/ and built with cgo. A disc opens as an io.ReaderAt of its 2048-byte data
// sectors, so a file system reader (package iso9660) works on it as on a plain ISO. It knows nothing of armcade.
package chd

// #cgo CFLAGS: -O2 -I${SRCDIR}/libchdr/include -I${SRCDIR}/libchdr/deps/miniz-3.1.1
// #cgo CFLAGS: -DWANT_RAW_DATA_SECTOR=1 -DWANT_SUBCODE=1 -DVERIFY_BLOCK_CRC=1
// #cgo CFLAGS: -Wno-unused-function -Wno-unused-variable -Wno-unused-but-set-variable
// #include <stdlib.h>
// #include <libchdr/chd.h>
import "C"

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unsafe"
)

// ErrFormat is returned when the file is not a CHD armcade can read: not one at all, a delta needing its parent, or
// not a disc.
var ErrFormat = errors.New("chd: not a readable CHD disc image")

const sectorSize = 2048

// Disc is an open CHD disc image. It is not safe for concurrent use.
type Disc struct {
	f          *C.chd_file
	hunkBytes  int64
	unitBytes  int64
	dataOffset int64 // where a sector's 2048 bytes of data start in its unit
	firstUnit  int64 // units before the first data sector (a pregap stored in the image)
	hunk       []byte
	hunkNum    int64 // the hunk in hunk, -1 for none
}

// Open opens the CHD at path. Close it when done.
func Open(path string) (*Disc, error) {
	f, err := open(path)
	if err != nil {
		return nil, err
	}
	header := C.chd_get_header(f)
	d := &Disc{f: f, hunkBytes: int64(header.hunkbytes), unitBytes: int64(header.unitbytes), hunkNum: -1}
	if err := d.layout(); err != nil {
		d.Close()
		return nil, err
	}
	d.hunk = make([]byte, d.hunkBytes)
	return d, nil
}

// IsGDROM reports whether the CHD at path is a GD-ROM, a Dreamcast disc: one whose tracks GD-ROM metadata
// describes. Open refuses those, as a GD-ROM's game is not in its first track. A file that is no CHD is none.
func IsGDROM(path string) (bool, error) {
	f, err := open(path)
	if errors.Is(err, ErrFormat) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	d := &Disc{f: f}
	defer d.Close()
	for _, tag := range []C.uint32_t{C.GDROM_TRACK_METADATA_TAG, C.GDROM_OLD_METADATA_TAG} {
		if _, ok := d.metadata(tag); ok {
			return true, nil
		}
	}
	return false, nil
}

// open opens the CHD at path with libchdr.
func open(path string) (*C.chd_file, error) {
	if err := checkMagic(path); err != nil {
		return nil, err
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var f *C.chd_file
	//nolint:gocritic // dupSubExpr is about cgo's generated wrapper for this call, not this line
	if err := C.chd_open(cpath, C.CHD_OPEN_READ, nil, &f); failed(err) {
		return nil, openError(err)
	}
	return f, nil
}

// checkMagic tells a file that is not a CHD (ErrFormat) from one libchdr fails to read (an I/O error), which
// libchdr reports alike for a file shorter than its header.
func checkMagic(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() // read only
	magic := make([]byte, 8)
	if _, err := io.ReadFull(f, magic); errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		(err == nil && string(magic) != "MComprHD") {
		return ErrFormat
	} else if err != nil {
		return err
	}
	return nil
}

// failed tells whether a libchdr call failed.
func failed(err C.chd_error) bool { return err != C.CHDERR_NONE }

func openError(err C.chd_error) error {
	switch err {
	case C.CHDERR_FILE_NOT_FOUND, C.CHDERR_READ_ERROR, C.CHDERR_OUT_OF_MEMORY:
		return fmt.Errorf("chd: %s", C.GoString(C.chd_error_string(err)))
	}
	return ErrFormat
}

// layout reads where the data sectors are: a DVD's units are sectors; a CD's are 2448-byte frames (2352 of sector,
// 96 of subcode) whose data sits at an offset given by its first track's type.
func (d *Disc) layout() error {
	if d.hunkBytes <= 0 || d.unitBytes <= 0 || d.hunkBytes%d.unitBytes != 0 {
		return ErrFormat
	}
	if _, ok := d.metadata(C.DVD_METADATA_TAG); ok {
		if d.unitBytes != sectorSize {
			return ErrFormat
		}
		return nil
	}
	track, ok := d.metadata(C.CDROM_TRACK_METADATA2_TAG)
	if !ok {
		if track, ok = d.metadata(C.CDROM_TRACK_METADATA_TAG); !ok {
			return ErrFormat // a hard disk or a laserdisc, not a disc of sectors
		}
	}
	fields := map[string]string{}
	for f := range strings.FieldsSeq(track) {
		if k, v, ok := strings.Cut(f, ":"); ok {
			fields[k] = v
		}
	}
	offsets := map[string]int64{"MODE1": 0, "MODE1_RAW": 16, "MODE2": 8, "MODE2_FORM1": 0, "MODE2_RAW": 24}
	off, ok := offsets[fields["TYPE"]]
	if !ok || d.unitBytes < off+sectorSize {
		return ErrFormat // an audio track first, or a type not known
	}
	d.dataOffset = off
	if strings.HasPrefix(fields["PGTYPE"], "V") { // the pregap is in the image, before the track's first sector
		var pregap int64
		_, _ = fmt.Sscan(fields["PREGAP"], &pregap)
		d.firstUnit = pregap
	}
	return nil
}

// metadata returns the first metadata entry of tag, as text.
func (d *Disc) metadata(tag C.uint32_t) (string, bool) {
	buf := make([]byte, 512)
	var n C.uint32_t
	err := C.chd_get_metadata(d.f, tag, 0, unsafe.Pointer(&buf[0]), C.uint32_t(len(buf)), &n, nil, nil)
	if failed(err) {
		return "", false
	}
	return strings.TrimRight(string(buf[:min(int(n), len(buf))]), "\x00"), true
}

// ReadAt reads the data sectors as one contiguous image, as an ISO holds them.
func (d *Disc) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ErrFormat
	}
	n := 0
	for n < len(p) {
		sector, within := (off+int64(n))/sectorSize, (off+int64(n))%sectorSize
		unit := d.firstUnit + sector
		hunk, inHunk := unit*d.unitBytes/d.hunkBytes, unit*d.unitBytes%d.hunkBytes
		if err := d.load(hunk); err != nil {
			return n, err
		}
		start := inHunk + d.dataOffset + within
		n += copy(p[n:], d.hunk[start:inHunk+d.dataOffset+sectorSize])
	}
	return n, nil
}

// load reads hunk into the buffer, unless it is there. A hunk past the end is io.EOF.
func (d *Disc) load(hunk int64) error {
	if hunk == d.hunkNum {
		return nil
	}
	header := C.chd_get_header(d.f)
	if hunk >= int64(header.totalhunks) {
		return io.EOF
	}
	if err := C.chd_read(d.f, C.uint32_t(hunk), unsafe.Pointer(&d.hunk[0])); failed(err) {
		d.hunkNum = -1
		return fmt.Errorf("chd: hunk %d: %s", hunk, C.GoString(C.chd_error_string(err)))
	}
	d.hunkNum = hunk
	return nil
}

// Close releases the image.
func (d *Disc) Close() {
	if d.f != nil {
		C.chd_close(d.f)
		d.f = nil
	}
}
