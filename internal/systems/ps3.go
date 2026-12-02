package systems

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/armcade-dev/armcade/internal/iso9660"
)

// PS3ID is the PlayStation 3.
const PS3ID ID = "ps3"

// PS3 recognises PS3 disc games, dumped as a folder of the disc's files ("JB" folder) or as an ISO 9660 image. A
// Redump ISO is encrypted, but its file tree and PARAM.SFO sit in the plain region its first sector lists, so it is
// recognised all the same. The identity is the TITLE_ID of PS3_GAME/PARAM.SFO ("ps3:BCES00611"), as RPCS3 names
// games, and the title its TITLE.
type PS3 struct{}

func (PS3) ID() ID               { return PS3ID }
func (PS3) Extensions() []string { return []string{".iso"} }

// ps3SFOMax bounds PARAM.SFO: about 1 KiB on a disc.
const ps3SFOMax = 1 << 16

// Markers: a JB folder holds the disc's files, PS3_GAME/PARAM.SFO among them.
func (PS3) Markers() []string { return []string{"PS3_GAME/PARAM.SFO"} }

// Match reads a folder's PARAM.SFO (its marker; path is the folder), or an ISO.
func (PS3) Match(r io.ReaderAt, size int64, path string) (File, bool, error) {
	magic := make([]byte, 4)
	if _, err := r.ReadAt(magic, 0); err == nil && string(magic) == "\x00PSF" {
		return matchFolder(r, size, path)
	}
	im, err := iso9660.Open(r)
	if errors.Is(err, iso9660.ErrFormat) {
		return File{}, false, nil
	}
	if err != nil {
		return File{}, false, err
	}
	sfb, err := im.ReadFile("PS3_DISC.SFB", ps3SFOMax)
	if notThere(err) || (err == nil && !bytes.HasPrefix(sfb, []byte(".SFB"))) {
		return File{}, false, nil // another console's disc
	}
	if err != nil {
		return File{}, false, err
	}
	sfo, err := im.ReadFile("PS3_GAME/PARAM.SFO", ps3SFOMax)
	if notThere(err) {
		return File{}, false, nil // a PS3 disc that is no game (a Blu-ray movie)
	}
	if err != nil {
		return File{}, false, err
	}
	return ps3Game(path, sfo), true, nil
}

// matchFolder recognises the folder at path by its PARAM.SFO: a disc game's CATEGORY is DG, while patches and game
// data dumped from the console's drive (GD, ...) are not games.
func matchFolder(r io.ReaderAt, size int64, path string) (File, bool, error) {
	if size > ps3SFOMax {
		return File{}, false, nil
	}
	sfo := make([]byte, size)
	if _, err := r.ReadAt(sfo, 0); err != nil && !errors.Is(err, io.EOF) {
		return File{}, false, err
	}
	if paramSFO(sfo)["CATEGORY"] != "DG" {
		return File{}, false, nil
	}
	return ps3Game(path, sfo), true, nil
}

// notThere reports a file missing from an image, or one that is not a file of the expected size.
func notThere(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, iso9660.ErrFormat)
}

// ps3Game is the game at path whose PARAM.SFO is sfo. Its TITLE loses its marks ("LittleBigPlanet™") and its lines
// ("Title\nSubtitle") are joined with spaces.
func ps3Game(path string, sfo []byte) File {
	values := paramSFO(sfo)
	title := strings.Join(strings.Fields(titleMarks.Replace(values["TITLE"])), " ")
	f := File{Path: path, System: PS3ID, Kind: KindGame, Title: title}
	if id := values["TITLE_ID"]; ps3TitleID.MatchString(id) {
		f.Identity = identity(PS3ID, id)
	}
	return f
}

// titleMarks removes the trademark, registered and copyright signs games put in their titles.
var titleMarks = strings.NewReplacer("™", "", "®", "", "©", "")

// ps3TitleID is a PS3 game's TITLE_ID: four letters, then five digits ("BCES00611").
var ps3TitleID = regexp.MustCompile(`^[A-Z]{4}\d{5}$`)

// DiscKeyMissing reports whether the PS3 ISO at path is encrypted (its first sector lists two or more plain
// regions, leaving encrypted ones between them, as Redump dumps are) with no disc key RPCS3 reads: a <name>.dkey or
// <name>.key next to it, or a 3k3y watermark ("Encrypted 3K BLD" with its key, or "Decrypted 3K BLD") at 0xF70.
func DiscKeyMissing(path string) bool {
	head := make([]byte, 0xF80)
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }() // read only
	if _, err := io.ReadFull(f, head); err != nil || binary.BigEndian.Uint32(head) < 2 ||
		bytes.Contains(head[0xF70:], []byte("3K BLD")) {
		return false
	}
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	return !slices.ContainsFunc([]string{".dkey", ".key"}, func(ext string) bool {
		_, err := os.Stat(stem + ext)
		return err == nil
	})
}
