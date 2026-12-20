package emulators

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

// QVariant types as QSettings streams them into an INI value (QDataStream Qt_4_0, so Qt 4's type IDs): Azahar keeps
// its integer settings so, and reads a plain number back as its default.
const (
	qtLong  byte = 0x81 // qint64
	qtULong byte = 0x84 // quint64
)

// qtVariantInt encodes n as QSettings writes a QVariant of type typ: @Variant( + its stream, escaped + ), as
// layout_option=@Variant(\0\0\0\x84\0\0\0\0\0\0\0\x2).
func qtVariantInt(typ byte, n int64) string {
	stream := make([]byte, 12)
	stream[3] = typ
	binary.BigEndian.PutUint64(stream[4:], uint64(n))
	return "@Variant(" + qtEscape(stream) + ")"
}

// qtEscape escapes bytes as QSettings does in an INI value: \0, \xHH for other control and non-ASCII bytes, and a
// hex digit right after an escape escaped too, or it would read as part of it.
func qtEscape(b []byte) string {
	var s strings.Builder
	escaped := false
	for _, c := range b {
		switch {
		case c == 0:
			s.WriteString(`\0`)
			escaped = true
		case c == '\\' || c == '"':
			s.WriteByte('\\')
			s.WriteByte(c)
			escaped = false
		case c < 0x20 || c >= 0x7f || escaped && isHexDigit(c):
			fmt.Fprintf(&s, `\x%x`, c)
			escaped = true
		default:
			s.WriteByte(c)
			escaped = false
		}
	}
	return s.String()
}

// qtVariantNumber returns the number a QSettings @Variant of an integer type holds, in decimal, or false for any
// other value: a plain one, or a variant of another type.
func qtVariantNumber(raw string) (string, bool) {
	inner, ok := strings.CutPrefix(raw, "@Variant(")
	if !ok {
		return "", false
	}
	if inner, ok = strings.CutSuffix(inner, ")"); !ok {
		return "", false
	}
	stream, ok := qtUnescape(inner)
	if !ok || len(stream) != 12 || stream[0] != 0 || stream[1] != 0 || stream[2] != 0 {
		return "", false
	}
	n := binary.BigEndian.Uint64(stream[4:])
	switch stream[3] {
	case qtLong:
		return strconv.FormatInt(int64(n), 10), true
	case qtULong:
		return strconv.FormatUint(n, 10), true
	}
	return "", false
}

// qtUnescape reverses QSettings' escaping of an INI value: octal (\0) and hex (\xHH) escapes take every digit that
// follows, as Qt reads them.
func qtUnescape(s string) ([]byte, bool) {
	named := map[byte]byte{'a': '\a', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t', 'v': '\v', '\\': '\\',
		'"': '"', '\'': '\'', '?': '?'}
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			out = append(out, s[i])
			continue
		}
		if i++; i == len(s) {
			return nil, false
		}
		c := s[i]
		switch {
		case named[c] != 0:
			out = append(out, named[c])
		case c >= '0' && c <= '7':
			v := 0
			for ; i < len(s) && s[i] >= '0' && s[i] <= '7'; i++ {
				v = v*8 + int(s[i]-'0')
			}
			i--
			out = append(out, byte(v))
		case c == 'x':
			j := i + 1
			for j < len(s) && isHexDigit(s[j]) {
				j++
			}
			v, err := strconv.ParseUint(s[i+1:j], 16, 8)
			if err != nil {
				return nil, false
			}
			out = append(out, byte(v))
			i = j - 1
		default:
			return nil, false
		}
	}
	return out, true
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
