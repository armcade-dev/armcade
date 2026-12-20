package emulators

import (
	"strconv"
	"testing"
)

func TestQtVariantInt(t *testing.T) {
	tests := []struct {
		typ  byte
		n    int64
		want string
	}{
		{qtULong, 2, `@Variant(\0\0\0\x84\0\0\0\0\0\0\0\x2)`},
		{qtLong, -1, `@Variant(\0\0\0\x81\xff\xff\xff\xff\xff\xff\xff\xff)`},
		{qtULong, 800, `@Variant(\0\0\0\x84\0\0\0\0\0\0\x3 )`},
		{qtULong, 0x38, `@Variant(\0\0\0\x84\0\0\0\0\0\0\0\x38)`}, // "8" after an escape is escaped too
	}
	for _, tt := range tests {
		got := qtVariantInt(tt.typ, tt.n)
		if got != tt.want {
			t.Errorf("%#x %d: %s, want %s", tt.typ, tt.n, got, tt.want)
		}
		if n, ok := qtVariantNumber(got); !ok || n != strconv.FormatInt(tt.n, 10) {
			t.Errorf("%s read back %q, %v", got, n, ok)
		}
	}
}

// Values as Azahar wrote them on a device.
func TestQtVariantNumberReadsQtsEscapes(t *testing.T) {
	for raw, want := range map[string]string{
		`@Variant(\0\0\0\x84\0\0\0\0\0\0\x1\xe0)`: "480",
		`@Variant(\0\0\0\x84\0\0\0\0\0\0\0P)`:     "80",
		`@Variant(\0\0\0\x84\0\0\0\0\0\0` + "`q)": "24689",
		`@Variant(\0\0\0\x84\0\0\0\0\x38m5\xbd)`:  "946681277",
	} {
		if got, ok := qtVariantNumber(raw); !ok || got != want {
			t.Errorf("%s: %q, %v; want %s", raw, got, ok, want)
		}
	}
	for _, raw := range []string{"2", `@Variant(\0\0\0\x1\0)`, `@Variant(\0\0\0\x84\0\0\0\0\0\0\0\x2`,
		`@Variant(\q)`, `\0\0\0\x84\0\0\0\0\0\0\0\x2)`} {
		if got, ok := qtVariantNumber(raw); ok {
			t.Errorf("%s: read as %q", raw, got)
		}
	}
}
