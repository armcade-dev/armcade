// Package cue reads BIN/CUE disc images: a .cue sheet naming the .bin files that hold its tracks. A disc opens as
// an io.ReaderAt of its first track's 2048-byte data sectors, so a file system reader (package iso9660) works on it
// as on a plain ISO. It knows nothing of armcade.
package cue

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ErrFormat is returned when the sheet is not one armcade can read: not a sheet, or one whose first track is
// audio.
var ErrFormat = errors.New("cue: not a readable BIN/CUE image")

const (
	sectorSize = 2048
	maxSheet   = 64 << 10 // a sheet is a few hundred bytes; dozens of tracks fit in a few KiB
)

// modes are the data track modes: the bytes of each sector in the .bin, and where its 2048 bytes of data start.
var modes = map[string]struct{ size, offset int64 }{
	"MODE1/2048": {2048, 0},
	"MODE1/2352": {2352, 16},
	"MODE2/2336": {2336, 8},
	"MODE2/2352": {2352, 24}, // form 1: sync, header and subheader first
}

// Disc is the first track of an open BIN/CUE image.
type Disc struct {
	f      *os.File
	start  int64 // the track's first sector, in bytes into its file
	size   int64 // bytes of each sector
	offset int64 // where its data starts in a sector
}

// Open reads the sheet at path and opens the file of its first track. Close it when done.
func Open(path string) (*Disc, error) {
	sheet, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = sheet.Close() }() // read only
	var file, mode string
	var index int64 = -1
	sc := bufio.NewScanner(io.LimitReader(sheet, maxSheet))
	for sc.Scan() && index < 0 {
		fields := strings.Fields(sc.Text())
		if len(fields) == 0 {
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "FILE":
			if file == "" {
				file = fileName(sc.Text())
			}
		case "TRACK":
			if mode != "" {
				return nil, ErrFormat // a second track before the first's INDEX 01
			}
			if len(fields) < 3 {
				return nil, ErrFormat
			}
			mode = strings.ToUpper(fields[2])
		case "INDEX":
			if len(fields) >= 3 && fields[1] == "01" && mode != "" {
				if index, err = msf(fields[2]); err != nil {
					return nil, ErrFormat
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	m, ok := modes[mode]
	if file == "" || index < 0 || !ok {
		return nil, ErrFormat // no data track first: an audio CD, or not a sheet
	}
	f, err := os.Open(filepath.Join(filepath.Dir(path), filepath.Base(file)))
	if err != nil {
		return nil, err
	}
	return &Disc{f: f, start: index * m.size, size: m.size, offset: m.offset}, nil
}

// Files returns every file the sheet at path names, each once and in the sheet's order, in the sheet's folder,
// whether it exists or not: the files that make up the disc. A sheet naming none is ErrFormat.
func Files(path string) ([]string, error) {
	sheet, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = sheet.Close() }() // read only
	var files []string
	sc := bufio.NewScanner(io.LimitReader(sheet, maxSheet))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 0 || !strings.EqualFold(fields[0], "FILE") {
			continue
		}
		file := filepath.Join(filepath.Dir(path), filepath.Base(fileName(sc.Text())))
		if !slices.Contains(files, file) {
			files = append(files, file)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, ErrFormat
	}
	return files, nil
}

// fileName returns the file a FILE line names, quoted or not, without its type.
func fileName(line string) string {
	rest := strings.TrimSpace(line)[len("FILE"):]
	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, `"`) {
		if end := strings.Index(rest[1:], `"`); end >= 0 {
			return rest[1 : end+1]
		}
	}
	if i := strings.LastIndex(rest, " "); i > 0 {
		return rest[:i]
	}
	return rest
}

// msf turns "mm:ss:ff" (75 frames, the sectors, a second) into sectors.
func msf(s string) (int64, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, fmt.Errorf("cue: index %q", s)
	}
	var n [3]int64
	for i, p := range parts {
		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil || v < 0 {
			return 0, fmt.Errorf("cue: index %q", s)
		}
		n[i] = v
	}
	return (n[0]*60+n[1])*75 + n[2], nil
}

// ReadAt reads the data sectors as one contiguous image, as an ISO holds them.
func (d *Disc) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ErrFormat
	}
	n := 0
	for n < len(p) {
		sector, within := (off+int64(n))/sectorSize, (off+int64(n))%sectorSize
		chunk := p[n:min(len(p), n+int(sectorSize-within))]
		m, err := d.f.ReadAt(chunk, d.start+sector*d.size+d.offset+within)
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// Close closes the track's file.
func (d *Disc) Close() { _ = d.f.Close() } // read only
