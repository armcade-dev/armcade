package systems

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/chd"
	"github.com/armcade-dev/armcade/internal/cue"
)

// DreamcastID is the Dreamcast.
const DreamcastID ID = "dreamcast"

// Dreamcast recognises GD-ROM dumps: a .gdi sheet, whose parts are its track files; a .cue whose third track, a
// file of its own, holds a Dreamcast boot sector; a GD-ROM CHD (package chd); and a .cdi (DiscJuggler), by its
// extension alone. The identity is the product number of the boot sector ("dreamcast:MK-51058"), read from a .gdi's
// or a .cue's third track; a CHD and a .cdi give none, as theirs lies deep in the image.
type Dreamcast struct{}

func (Dreamcast) ID() ID               { return DreamcastID }
func (Dreamcast) Extensions() []string { return []string{".gdi", ".cue", ".chd", ".cdi"} }

func (Dreamcast) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	f := File{Path: path, System: DreamcastID, Kind: KindGame}
	var product string
	switch strings.ToLower(filepath.Ext(path)) {
	case ".gdi":
		tracks, ok, err := gdiTracks(io.NewSectionReader(r, 0, min(size, gdiMaxSheet)), filepath.Dir(path))
		if err != nil || !ok {
			return File{}, false, err
		}
		f.Parts = tracks
		if len(tracks) >= gdromDataTrack {
			if product, _, err = dreamcastProduct(tracks[gdromDataTrack-1]); err != nil {
				return File{}, false, err
			}
		}
	case ".cue":
		tracks, err := cue.Files(path)
		if errors.Is(err, cue.ErrFormat) || (err == nil && len(tracks) < gdromDataTrack) {
			return File{}, false, nil
		}
		if err != nil {
			return File{}, false, err
		}
		var ok bool
		if product, ok, err = dreamcastProduct(tracks[gdromDataTrack-1]); err != nil || !ok {
			return File{}, false, err
		}
		f.Parts = tracks
	case ".chd":
		if ok, err := chd.IsGDROM(path); err != nil || !ok {
			return File{}, false, err
		}
	case ".cdi":
		if size <= 0 {
			return File{}, false, nil
		}
	default:
		return File{}, false, nil
	}
	if product != "" {
		f.Identity = identity(DreamcastID, product)
	}
	return f, true, nil
}

const (
	gdiMaxSheet = 64 << 10 // a sheet is a few hundred bytes

	// gdromDataTrack is the track a GD-ROM's game starts in: the first of its high-density area, after a data
	// track and an audio one any CD drive reads.
	gdromDataTrack = 3
)

// gdiTrack is a track's line in a .gdi sheet: its number, first sector, type, sector size, file (quoted when its
// name has spaces) and offset.
var gdiTrack = regexp.MustCompile(`^\d+\s+\d+\s+\d+\s+\d+\s+(?:"([^"]+)"|(\S+))\s+\d+$`)

// gdiTracks returns the track files a .gdi sheet names, in dir and in the sheet's order, whether they exist or
// not. ok is false when sheet is not one: a count of tracks, then a line for each.
func gdiTracks(sheet io.Reader, dir string) (tracks []string, ok bool, err error) {
	var lines []string
	sc := bufio.NewScanner(sheet)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			lines = append(lines, line)
		}
	}
	if errors.Is(sc.Err(), bufio.ErrTooLong) || len(lines) == 0 {
		return nil, false, nil // not text
	}
	if err := sc.Err(); err != nil {
		return nil, false, err
	}
	if n, err := strconv.Atoi(lines[0]); err != nil || n < 1 || n != len(lines)-1 {
		return nil, false, nil //nolint:nilerr // no count of tracks first: not a sheet
	}
	for _, line := range lines[1:] {
		m := gdiTrack.FindStringSubmatch(line)
		if m == nil {
			return nil, false, nil
		}
		// Sheets written on Windows may name a path: the tracks are next to the sheet, as a .cue's.
		name := strings.ReplaceAll(m[1]+m[2], `\`, "/")
		tracks = append(tracks, filepath.Join(dir, filepath.Base(name)))
	}
	return tracks, true, nil
}

// Dreamcast boot sector (IP.BIN) layout.
const (
	dreamcastMagic      = "SEGA SEGAKATANA "
	dreamcastProductAt  = 0x40
	dreamcastProductLen = 10
	rawSectorSync       = "\x00\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\x00" // starts a 2352-byte sector
	rawSectorHeader     = 16                                                 // the sync, then the address and mode
)

// dreamcastProduct reads the boot sector that starts the track file at path, whose sectors are raw (2352 bytes)
// or data alone. ok is false when the file is missing or holds no Dreamcast boot sector; product is "" when the
// sector names none.
func dreamcastProduct(path string) (product string, ok bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer func() { _ = f.Close() }() // read only
	b := make([]byte, rawSectorHeader+dreamcastProductAt+dreamcastProductLen)
	n, err := io.ReadFull(f, b)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", false, err
	}
	b = b[:n]
	if strings.HasPrefix(string(b), rawSectorSync) {
		b = b[rawSectorHeader:]
	}
	if !strings.HasPrefix(string(b), dreamcastMagic) {
		return "", false, nil
	}
	product = strings.TrimSpace(field(b, dreamcastProductAt, dreamcastProductLen))
	if !segaSerialForm.MatchString(product) {
		product = ""
	}
	return product, true, nil
}
