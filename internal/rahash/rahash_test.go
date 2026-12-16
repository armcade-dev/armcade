package rahash_test

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/rahash"
)

func write(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHashesACartridgeAsRetroAchievementsDoes(t *testing.T) {
	body := bytes.Repeat([]byte{0xA5}, 0x8000)
	cases := []struct {
		name    string
		console uint32
		file    []byte
		want    []byte
	}{
		{"gba.gba", 5, body, body}, // whole file
		{"nes.nes", 7, append([]byte("NES\x1a"+strings.Repeat("\x00", 12)), body...), body}, // iNES header dropped
		{"snes.sfc", 3, append(make([]byte, 512), body...), body},                           // copier header dropped
	}
	for _, c := range cases {
		got, err := rahash.Hash(c.console, write(t, c.name, c.file))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		sum := md5.Sum(c.want)
		if want := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s: hash %s, want %s", c.name, got, want)
		}
	}
}

func TestARomRetroAchievementsCannotReadIsUnhashable(t *testing.T) {
	_, err := rahash.Hash(0, write(t, "unknown.rom", []byte("not a game")))
	if !errors.Is(err, rahash.ErrUnhashable) {
		t.Fatalf("err %v, want ErrUnhashable", err)
	}
	if !strings.Contains(err.Error(), "Unsupported console") {
		t.Errorf("err %q does not carry rcheevos' message", err)
	}
}
