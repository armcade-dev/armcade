package systems

import (
	"reflect"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems/systemstest"
)

// rom is a file a cartridge test recognises among every system: system is "" when it is no game.
type rom struct {
	name, file string
	data       []byte
	system     ID
	identity   string
}

// recogniseROMs recognises each rom among every system, as a file and as the only file of a zip.
func recogniseROMs(t *testing.T, roms []rom) {
	t.Helper()
	for _, tt := range roms {
		zipped := systemstest.Zip(map[string]string{tt.file: string(tt.data)})
		for form, path := range map[string]string{"plain": write(t, tt.file, tt.data), "zipped": write(t, "g.zip", zipped)} {
			f, err := Recognise(All(), path)
			if tt.system == "" {
				if errs.CodeOf(err) != errs.CodeGameUnknown {
					t.Errorf("%s (%s): got %+v, %v; want game_unknown", tt.name, form, f, err)
				}
				continue
			}
			want := File{Path: path, System: tt.system, Kind: KindGame, Identity: tt.identity}
			if err != nil || !reflect.DeepEqual(f, want) {
				t.Errorf("%s (%s): got %+v, %v; want %+v", tt.name, form, f, err, want)
			}
		}
	}
}

// with returns a copy of b with the byte at off set to v.
func with(b []byte, off int, v byte) []byte {
	out := append([]byte{}, b...)
	out[off] = v
	return out
}
