// Package titles turns game file names into display titles.
package titles

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	tags   = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]`) // (Europe) (En,Fr) [v1.2] [0100152000022000]
	spaces = regexp.MustCompile(`\s+`)
	// leadingID is the title ID 3DS dump sets put before the name: "0004000E00164800 Pokemon Sun (v2.4.0).cia".
	leadingID = regexp.MustCompile(`^[0-9A-Fa-f]{16}\s+`)
	// trailingArticle is an article No-Intro and Redump move behind a comma: "Legend of Zelda, The".
	trailingArticle = regexp.MustCompile(
		`^(.+), (The|A|An|La|Le|Les|L'|El|Los|Las|Il|Un|Une|Der|Die|Das|De|Het|Een)$`)
)

// Clean returns the title of a game file: the base name without extension, tags in parentheses or brackets
// (region, languages, revision, disc, IDs), a title ID before the name and underscores, as stores write it: No-Intro's and Redump's trailing
// articles put back in front, and their " - ", which stands for a colon files cannot hold, made ": ". It falls back
// to the bare name when nothing is left.
func Clean(path string) string {
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	title := tags.ReplaceAllString(leadingID.ReplaceAllString(name, ""), " ")
	title = strings.ReplaceAll(title, "_", " ")
	title = spaces.ReplaceAllString(title, " ")
	title = strings.Trim(title, " -")
	if title == "" {
		return name
	}
	parts := strings.Split(title, " - ")
	for i, part := range parts {
		if m := trailingArticle.FindStringSubmatch(part); m != nil {
			parts[i] = m[2] + " " + m[1]
			if m[2] == "L'" {
				parts[i] = m[2] + m[1]
			}
		}
	}
	return strings.Join(parts, ": ")
}

// discTag is the tag Redump and TOSEC give a disc of a multi-disc game: "(Disc 2)", "(Disc 1 of 4)", "(Disk 1)",
// "(CD 2)", "(Disc B)".
var discTag = regexp.MustCompile(`\s*\((?:Disc|Disk|CD) (\d{1,2}|[A-Z])(?: of (\d{1,2}))?\)`)

// DiscTag is the disc tag in a file's name.
type DiscTag struct {
	Key    string // the file's name without its extension and the tag: what the discs of one game share
	Number int    // 1 for "(Disc 1)" and "(Disc A)"
	Of     int    // the M of "(Disc N of M)"; 0 when the name does not say
}

// Disc returns the disc tag of the file at path; ok is false when its name has none, or more than one.
func Disc(path string) (tag DiscTag, ok bool) {
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	found := discTag.FindAllStringSubmatchIndex(name, -1)
	if len(found) != 1 {
		return DiscTag{}, false
	}
	m := found[0]
	tag.Key = name[:m[0]] + name[m[1]:]
	if n := name[m[2]:m[3]]; n[0] >= 'A' {
		tag.Number = int(n[0]-'A') + 1
	} else {
		tag.Number, _ = strconv.Atoi(n)
	}
	if m[4] >= 0 {
		tag.Of, _ = strconv.Atoi(name[m[4]:m[5]])
	}
	return tag, tag.Number > 0
}
