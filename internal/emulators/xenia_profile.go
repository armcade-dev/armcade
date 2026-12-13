package emulators

import (
	"crypto/hmac"
	"crypto/rc4"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"unicode/utf16"

	"github.com/armcade-dev/armcade/internal/state"
)

// An Xbox 360 profile is a folder named by its XUID, content/<XUID>/FFFE07D1/00010000/<XUID>/, holding Account:
// X_XAMACCOUNTINFO (kernel/xam/xam.h in Xenia), encrypted as the console does (ProfileManager::EncryptAccountFile).
// Xenia shows a dialog no pad can answer on every start until one exists ("No Profiles Found", then a gamertag to
// type), and without one signed in games cannot save: armcade writes one before the first game and signs it in. Xenia
// makes its own Live-enabled, with an online XUID; armcade's is offline: playing and saving need no Live account.
const (
	xeniaAccountInfoSize = 0x17C
	xeniaGamertagAt      = 8
	xeniaGamertagUnits   = 0x10 // its last one the terminator
	xeniaConfounderSize  = 8
	xeniaHashSize        = 0x10
	xeniaDashboard       = "FFFE07D1" // the dashboard's title ID, under which profiles live
	xeniaProfileType     = "00010000"
	xeniaGamertag        = "Armcade"
)

// xeniaAccountKey is XeKey 0x19 (retail), which the console encrypts Account files with, as Xenia's source ships it
// (kernel/util/crypto_utils.cc). It reads no game: it only lets armcade write the profile Xenia would.
var xeniaAccountKey = []byte{
	0xE1, 0xBC, 0x15, 0x9C, 0x73, 0xB1, 0xEA, 0xE9, 0xAB, 0x31, 0x70, 0xF3, 0xAD, 0x47, 0xEB, 0xF3,
}

var xeniaXUIDName = regexp.MustCompile(`^[0-9A-F]{16}$`)

// xeniaProfileDir is where Xenia reads the profile of xuid (ProfileManager::GetProfilePath), in its content folder.
func xeniaProfileDir(content, xuid string) string {
	return filepath.Join(content, xuid, xeniaDashboard, xeniaProfileType, xuid)
}

// xeniaProfiles returns, sorted, the XUIDs of the profiles Xenia loads from its content folder: a folder named by a
// XUID other than zero (title updates live under that one), whose Account decrypts. A folder without one, as a profile
// whose creation was cut short leaves, is none: Xenia would still ask for a profile.
func xeniaProfiles(content string) ([]string, error) {
	entries, err := os.ReadDir(content)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var xuids []string
	for _, e := range entries {
		if !e.IsDir() || !xeniaXUIDName.MatchString(e.Name()) || e.Name() == "0000000000000000" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(xeniaProfileDir(content, e.Name()), "Account"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if _, ok := xeniaDecryptAccount(data); ok {
			xuids = append(xuids, e.Name())
		}
	}
	return xuids, nil // os.ReadDir sorts by name
}

// xeniaCreateProfile writes an offline profile named gamertag in Xenia's content folder and returns its XUID, a new
// one as Xenia makes them (GenerateXuid: 0xE03 then 31 random bits). The Account is written whole or not at all.
func xeniaCreateProfile(content, gamertag string) (string, error) {
	xuid := fmt.Sprintf("%016X", uint64(0xE03)<<52+uint64(rand.Uint32N(1<<31)))
	account := filepath.Join(xeniaProfileDir(content, xuid), "Account")
	if err := state.WriteFile(account, xeniaAccount(gamertag), 0o644); err != nil {
		return "", err
	}
	return xuid, nil
}

// xeniaAccount returns the Account file of an offline profile named gamertag: a hash of the data, then the data, a
// confounder and the account info, RC4-encrypted with a key derived from the hash, both by HMAC-SHA1 with XeKey 0x19.
func xeniaAccount(gamertag string) []byte {
	plain := make([]byte, xeniaConfounderSize+xeniaAccountInfoSize)
	for i := range xeniaConfounderSize {
		plain[i] = 0xFD // Xenia's own confounder
	}
	info := plain[xeniaConfounderSize:]
	units := utf16.Encode([]rune(gamertag))
	for i, u := range units[:min(len(units), xeniaGamertagUnits-1)] {
		binary.BigEndian.PutUint16(info[xeniaGamertagAt+2*i:], u)
	}
	hash := xeniaHMAC(plain)[:xeniaHashSize]
	c, err := rc4.NewCipher(xeniaHMAC(hash)[:16])
	if err != nil {
		panic(err) // a 16-byte key is always valid
	}
	out := make([]byte, xeniaHashSize+len(plain))
	copy(out, hash)
	c.XORKeyStream(out[xeniaHashSize:], plain)
	return out
}

// xeniaDecryptAccount decrypts an Account file as Xenia does (ProfileManager::DecryptAccountFile) and returns its
// account info; ok is false when it is not one, its hash not matching.
func xeniaDecryptAccount(data []byte) (info []byte, ok bool) {
	if len(data) != xeniaHashSize+xeniaConfounderSize+xeniaAccountInfoSize {
		return nil, false
	}
	c, err := rc4.NewCipher(xeniaHMAC(data[:xeniaHashSize])[:16])
	if err != nil {
		return nil, false
	}
	plain := make([]byte, len(data)-xeniaHashSize)
	c.XORKeyStream(plain, data[xeniaHashSize:])
	if !hmac.Equal(xeniaHMAC(plain)[:xeniaHashSize], data[:xeniaHashSize]) {
		return nil, false
	}
	return plain[xeniaConfounderSize:], true
}

func xeniaHMAC(data []byte) []byte {
	mac := hmac.New(sha1.New, xeniaAccountKey)
	mac.Write(data)
	return mac.Sum(nil)
}
