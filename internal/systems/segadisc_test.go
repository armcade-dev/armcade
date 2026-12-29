package systems

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// discFiles writes files (name → content) into a new folder and returns it.
func discFiles(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const (
	dataCue  = "FILE \"g.bin\" BINARY\n  TRACK 01 MODE1/2048\n    INDEX 01 00:00:00\n"
	gdromCue = "FILE \"g (Track 1).bin\" BINARY\n  TRACK 01 MODE1/2352\n    INDEX 01 00:00:00\n" +
		"FILE \"g (Track 2).bin\" BINARY\n  TRACK 02 AUDIO\n    INDEX 01 00:00:00\n" +
		"FILE \"g (Track 3).bin\" BINARY\n  TRACK 03 MODE1/2352\n    INDEX 01 00:00:00\n"
	saturnCue = "FILE \"g (Track 1).bin\" BINARY\n  TRACK 01 MODE1/2352\n    INDEX 01 00:00:00\n" +
		"FILE \"g (Track 2).bin\" BINARY\n  TRACK 02 AUDIO\n    INDEX 01 00:00:00\n"
	gdiSheet = "3\n1 0 4 2352 track01.bin 0\n2 756 0 2352 track02.raw 0\n3 45000 4 2352 \"track 03.bin\" 0\n"
)

func TestSegaCD(t *testing.T) {
	track := systemstest.SegaCDTrack()
	dir := discFiles(t, map[string][]byte{"g.cue": []byte(dataCue), "g.bin": track})
	for name, tt := range map[string]struct {
		path  string
		parts []string
	}{
		"an iso":    {write(t, "g.iso", track), nil},
		"a chd":     {write(t, "g.chd", systemstest.CHD(track, "MODE1_RAW")), nil},
		"a bin/cue": {filepath.Join(dir, "g.cue"), []string{filepath.Join(dir, "g.bin")}},
	} {
		f, err := Recognise(All(), tt.path)
		want := File{Path: tt.path, System: SegaCDID, Kind: KindGame, Parts: tt.parts}
		if err != nil || !reflect.DeepEqual(f, want) {
			t.Errorf("%s: got %+v, %v; want %+v", name, f, err, want)
		}
		if f, err := Recognise(modern(Keys{}), tt.path); errs.CodeOf(err) != errs.CodeGameUnknown {
			t.Errorf("%s among the modern systems: got %+v, %v; want game_unknown", name, f, err)
		}
	}
	if f, err := Recognise(All(), filepath.Join(dir, "g.bin")); err == nil {
		t.Errorf("the track of a bin/cue on its own: recognised as %s", f.System)
	}
}

func TestSegaCDRejects(t *testing.T) {
	for name, path := range map[string]string{
		"a disc of another console": write(t, "g.iso", make([]byte, 2048)),
		"too short":                 write(t, "g.iso", []byte("SEGADISC")),
		"empty":                     write(t, "g.iso", nil),
		"not a chd":                 write(t, "g.chd", []byte("SEGADISCSYSTEM  ")),
		"not a sheet":               write(t, "g.cue", []byte("SEGADISCSYSTEM  ")),
		"a gd-rom":                  write(t, "g.chd", systemstest.GDROM(systemstest.SegaCDTrack())),
	} {
		if _, err := Recognise([]System{SegaCD{}}, path); errs.CodeOf(err) != errs.CodeGameUnknown {
			t.Errorf("%s: got %v, want game_unknown", name, err)
		}
	}
}

func TestSaturn(t *testing.T) {
	track := systemstest.SaturnTrack("T-12705H")
	dir := discFiles(t, map[string][]byte{"g.cue": []byte(dataCue), "g.bin": track,
		"blank.cue": []byte(strings.Replace(dataCue, "g.bin", "blank.bin", 1)), "blank.bin": systemstest.SaturnTrack("")})
	raw := discFiles(t, map[string][]byte{"g.cue": []byte(saturnCue), "g (Track 1).bin": systemstest.RawMode1Bin(track),
		"g (Track 2).bin": make([]byte, 2352)})
	rawParts := []string{filepath.Join(raw, "g (Track 1).bin"), filepath.Join(raw, "g (Track 2).bin")}
	for name, tt := range map[string]struct {
		path, identity string
		parts          []string
	}{
		"a chd":                              {write(t, "g.chd", systemstest.CHD(track, "MODE1_RAW")), "saturn:T-12705H", nil},
		"a bin/cue":                          {filepath.Join(dir, "g.cue"), "saturn:T-12705H", []string{filepath.Join(dir, "g.bin")}},
		"a bin/cue of raw sectors and music": {filepath.Join(raw, "g.cue"), "saturn:T-12705H", rawParts},
		"a disc without product number":      {filepath.Join(dir, "blank.cue"), "", []string{filepath.Join(dir, "blank.bin")}},
	} {
		f, err := Recognise(All(), tt.path)
		want := File{Path: tt.path, System: SaturnID, Kind: KindGame, Identity: tt.identity, Parts: tt.parts}
		if err != nil || !reflect.DeepEqual(f, want) {
			t.Errorf("%s: got %+v, %v; want %+v", name, f, err, want)
		}
		if f, err := Recognise(modern(Keys{}), tt.path); errs.CodeOf(err) != errs.CodeGameUnknown {
			t.Errorf("%s among the modern systems: got %+v, %v; want game_unknown", name, f, err)
		}
	}
	if f, err := Recognise(All(), filepath.Join(dir, "g.bin")); err == nil {
		t.Errorf("the track of a bin/cue on its own: recognised as %s", f.System)
	}
}

func TestSaturnRejects(t *testing.T) {
	track := systemstest.SaturnTrack("T-12705H")
	short := discFiles(t, map[string][]byte{"g.cue": []byte(dataCue), "g.bin": []byte("SEGA SEGASATURN ")})
	empty := discFiles(t, map[string][]byte{"g.cue": []byte(dataCue), "g.bin": nil})
	for name, path := range map[string]string{
		"a disc of another console": write(t, "g.chd", systemstest.CHD(systemstest.SegaCDTrack(), "MODE1_RAW")),
		"too short":                 filepath.Join(short, "g.cue"),
		"empty":                     filepath.Join(empty, "g.cue"),
		"not a chd":                 write(t, "g.chd", track),
		"not a sheet":               write(t, "g.cue", track),
		"a gd-rom":                  write(t, "g.chd", systemstest.GDROM(track)),
		"an iso, no format of its":  write(t, "g.iso", track),
	} {
		if _, err := Recognise([]System{Saturn{}}, path); errs.CodeOf(err) != errs.CodeGameUnknown {
			t.Errorf("%s: got %v, want game_unknown", name, err)
		}
	}
}

func TestDreamcast(t *testing.T) {
	raw, data := systemstest.DreamcastBoot("MK-51058", true), systemstest.DreamcastBoot("T-1203N", false)
	gdi := discFiles(t, map[string][]byte{"g.gdi": []byte(gdiSheet), "track 03.bin": raw})
	gdiParts := []string{filepath.Join(gdi, "track01.bin"), filepath.Join(gdi, "track02.raw"),
		filepath.Join(gdi, "track 03.bin")}
	crlf := discFiles(t, map[string][]byte{
		"g.gdi": []byte("1\r\n1 0 4 2048 C:\\dumps\\track01.iso 0\r\n"), "track01.iso": data})
	lone := discFiles(t, map[string][]byte{"g.gdi": []byte(gdiSheet)})
	blank := discFiles(t, map[string][]byte{"g.gdi": []byte(gdiSheet),
		"track 03.bin": systemstest.DreamcastBoot("", true)})
	sheet := discFiles(t, map[string][]byte{"g.cue": []byte(gdromCue), "g (Track 1).bin": make([]byte, 2352),
		"g (Track 3).bin": raw})
	cueParts := make([]string, 0, 3)
	for _, n := range []string{"1", "2", "3"} {
		cueParts = append(cueParts, filepath.Join(sheet, "g (Track "+n+").bin"))
	}
	for name, tt := range map[string]struct {
		path, identity string
		parts          []string
	}{
		"a gdi":                         {filepath.Join(gdi, "g.gdi"), "dreamcast:MK-51058", gdiParts},
		"a gdi of one track, with CRLF": {filepath.Join(crlf, "g.gdi"), "", []string{filepath.Join(crlf, "track01.iso")}},
		"a gdi without its tracks":      {filepath.Join(lone, "g.gdi"), "", nil},
		"a gdi without product number":  {filepath.Join(blank, "g.gdi"), "", nil},
		"a cue":                         {filepath.Join(sheet, "g.cue"), "dreamcast:MK-51058", cueParts},
		"a gd-rom chd":                  {write(t, "g.chd", systemstest.GDROM(data)), "", nil},
		"a cdi":                         {write(t, "g.cdi", []byte("image")), "", nil},
	} {
		f, err := Recognise(All(), tt.path)
		if err != nil || f.System != DreamcastID || f.Identity != tt.identity || f.Title != "" ||
			(tt.parts != nil && !slices.Equal(f.Parts, tt.parts)) {
			t.Errorf("%s: got %+v, %v; want dreamcast, %q, parts %v", name, f, err, tt.identity, tt.parts)
		}
		if f, err := Recognise(modern(Keys{}), tt.path); errs.CodeOf(err) != errs.CodeGameUnknown {
			t.Errorf("%s among the modern systems: got %+v, %v; want game_unknown", name, f, err)
		}
	}
}

func TestDreamcastRejects(t *testing.T) {
	audio := discFiles(t, map[string][]byte{"g.cue": []byte(gdromCue), "g (Track 3).bin": make([]byte, 2352)})
	short := discFiles(t, map[string][]byte{"g.cue": []byte(gdromCue), "g (Track 3).bin": []byte("SEGA")})
	missing := discFiles(t, map[string][]byte{"g.cue": []byte(gdromCue)})
	for name, path := range map[string]string{
		"a cue whose third track is audio":   filepath.Join(audio, "g.cue"),
		"a cue whose third track is short":   filepath.Join(short, "g.cue"),
		"a cue whose third track is missing": filepath.Join(missing, "g.cue"),
		"a cue of one track":                 write(t, "g.cue", []byte(dataCue)),
		"a cd chd":                           write(t, "g.chd", systemstest.CHD(systemstest.SegaCDTrack(), "MODE1_RAW")),
		"not a chd":                          write(t, "g.chd", []byte("hello")),
		"a gdi with fewer tracks than said":  write(t, "g.gdi", []byte("3\n1 0 4 2352 track01.bin 0\n")),
		"a gdi without a count":              write(t, "g.gdi", []byte("1 0 4 2352 track01.bin 0\n")),
		"a gdi with a line that is no track": write(t, "g.gdi", []byte("1\ntrack01.bin\n")),
		"a gdi that is not text":             write(t, "g.gdi", make([]byte, 4096)),
		"an empty gdi":                       write(t, "g.gdi", nil),
		"an empty cdi":                       write(t, "g.cdi", nil),
	} {
		if _, err := Recognise([]System{Dreamcast{}}, path); errs.CodeOf(err) != errs.CodeGameUnknown {
			t.Errorf("%s: got %v, want game_unknown", name, err)
		}
	}
}

// TestDiscsOfTheOtherSystemsAreStillTheirs recognises PlayStation discs in the formats the Sega consoles share with
// them, among every system.
func TestDiscsOfTheOtherSystemsAreStillTheirs(t *testing.T) {
	psx, ps2 := systemstest.PSXDisc("SCUS_944.26"), systemstest.PS2Disc("SLUS_200.62")
	psp := systemstest.PSPDisc("ULUS10041")
	psxCue := strings.Replace(gdromCue, "MODE1/2352", "MODE2/2352", 1)
	multi := discFiles(t, map[string][]byte{"g.cue": []byte(psxCue), "g (Track 1).bin": systemstest.RawBin(psx),
		"g (Track 2).bin": make([]byte, 2352), "g (Track 3).bin": make([]byte, 2352)})
	for name, tt := range map[string]struct{ path, identity string }{
		"a psx chd":                {write(t, "g.chd", systemstest.CHD(psx, "MODE2_RAW")), "psx:SCUS-94426"},
		"a psx iso":                {write(t, "g.iso", psx), "psx:SCUS-94426"},
		"a psx cue":                {binCue(t, t.TempDir()), "psx:SCES-00344"},
		"a psx cue of three files": {filepath.Join(multi, "g.cue"), "psx:SCUS-94426"},
		"a ps2 chd":                {write(t, "g.chd", systemstest.CHD(ps2, "")), "ps2:SLUS-20062"},
		"a ps2 iso":                {write(t, "g.iso", ps2), "ps2:SLUS-20062"},
		"a psp chd":                {write(t, "g.chd", systemstest.CHD(psp, "")), "psp:ULUS10041"},
	} {
		if f, err := Recognise(All(), tt.path); err != nil || f.Identity != tt.identity {
			t.Errorf("%s: got %+v, %v; want %s", name, f, err, tt.identity)
		}
	}
	bin := write(t, "g.bin", systemstest.RawBin(psx))
	if f, err := Recognise(All(), bin); errs.CodeOf(err) != errs.CodeGameUnknown {
		t.Errorf("a psx track: got %+v, %v; want game_unknown", f, err)
	}
}

func TestCandidatesOfTheClassicSystems(t *testing.T) {
	for path, want := range map[string][]ID{
		"/roms/g.chd": {PS2ID, PSPID, PSXID, SegaCDID, SaturnID, DreamcastID, XboxID},
		"/roms/g.cue": {PSXID, SegaCDID, SaturnID, DreamcastID},
		"/roms/g.bin": {MegaDriveID, Sega32XID},
		"/roms/g.gb":  {GBID, GBCID},
		"/roms/g.gdi": {DreamcastID},
	} {
		if got := Candidates(All(), path); !slices.Equal(got, want) {
			t.Errorf("Candidates(%q) = %v, want %v", path, got, want)
		}
	}
}
