package switchfs

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"io"
	"strings"
)

// HeaderKey is the key NCA headers are encrypted with: prod.keys' header_key, two AES-128 keys (data, tweak).
type HeaderKey [32]byte

// ParseHeaderKey reads header_key from the contents of a prod.keys file.
func ParseHeaderKey(prodKeys []byte) (HeaderKey, bool) {
	s := bufio.NewScanner(bytes.NewReader(prodKeys))
	for s.Scan() {
		name, value, ok := strings.Cut(s.Text(), "=")
		if !ok || strings.TrimSpace(name) != "header_key" {
			continue
		}
		var k HeaderKey
		raw, err := hex.DecodeString(strings.TrimSpace(value))
		if err != nil || len(raw) != len(k) {
			return HeaderKey{}, false
		}
		copy(k[:], raw)
		return k, true
	}
	return HeaderKey{}, false
}

// ContentType is what an NCA holds.
type ContentType byte

// The content types of an NCA.
const (
	Program ContentType = iota
	Meta                // the content metadata (cnmt): which title this is
	Control
	Manual
	Data
	PublicData
)

// NCAHeader is what armcade reads of an NCA header.
type NCAHeader struct {
	ContentType ContentType
	ProgramID   uint64 // the title ID of the content
}

// ncaHeaderSize is the encrypted part read: the two signatures (0x200) and the header proper; the section
// headers that follow are not needed.
const (
	ncaHeaderSize   = 0x400
	ncaSectorSize   = 0x200
	ncaMagicAt      = 0x200
	ncaTypeAt       = 0x205
	ncaProgramIDAt  = 0x210
	ncaMagicVersion = "NCA"
)

// ReadNCAHeader decrypts and reads the header of the NCA (or NCZ) at offset in r.
func ReadNCAHeader(r io.ReaderAt, offset int64, key HeaderKey) (NCAHeader, error) {
	buf := make([]byte, ncaHeaderSize)
	if err := readAt(r, buf, offset); err != nil {
		return NCAHeader{}, err
	}
	newXTS(key).crypt(buf, buf, false)
	if string(buf[ncaMagicAt:ncaMagicAt+3]) != ncaMagicVersion {
		return NCAHeader{}, ErrFormat // not an NCA, or another key
	}
	return NCAHeader{
		ContentType: ContentType(buf[ncaTypeAt]),
		ProgramID:   binary.LittleEndian.Uint64(buf[ncaProgramIDAt:]),
	}, nil
}

// EncryptNCAHeader encrypts a plain NCA header in place, as a dump has it: the inverse of what ReadNCAHeader
// decrypts, for tests and tools that build NCAs.
func EncryptNCAHeader(header []byte, key HeaderKey) {
	newXTS(key).crypt(header, header, true)
}

// xts is AES-128-XTS as Nintendo uses it for NCA headers: 0x200-byte sectors numbered from 0, the sector number
// big-endian in the tweak (standard XTS puts it little-endian).
type xts struct{ data, tweak cipher.Block }

func newXTS(key HeaderKey) xts {
	data, _ := aes.NewCipher(key[:16]) // a 16-byte key: cannot fail
	tweak, _ := aes.NewCipher(key[16:])
	return xts{data, tweak}
}

func (x xts) crypt(dst, src []byte, encrypt bool) {
	for sector := 0; sector*ncaSectorSize < len(src); sector++ {
		var t [16]byte
		binary.BigEndian.PutUint64(t[8:], uint64(sector))
		x.tweak.Encrypt(t[:], t[:])
		start := sector * ncaSectorSize
		for i := start; i+16 <= start+ncaSectorSize && i+16 <= len(src); i += 16 {
			var b [16]byte
			for j := range b {
				b[j] = src[i+j] ^ t[j]
			}
			if encrypt {
				x.data.Encrypt(b[:], b[:])
			} else {
				x.data.Decrypt(b[:], b[:])
			}
			for j := range b {
				dst[i+j] = b[j] ^ t[j]
			}
			double(&t)
		}
	}
}

// double multiplies the tweak by x in GF(2^128), little-endian as XTS defines it.
func double(t *[16]byte) {
	carry := t[15] >> 7
	for j := 15; j > 0; j-- {
		t[j] = t[j]<<1 | t[j-1]>>7
	}
	t[0] = t[0]<<1 ^ carry*0x87
}
