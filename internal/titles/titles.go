// Package titles turns game file names into display titles.
package titles

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	tags   = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]`) // (Europe) (En,Fr) [v1.2] [0100152000022000]
	spaces = regexp.MustCompile(`\s+`)
	// trailingArticle is an article No-Intro and Redump move behind a comma: "Legend of Zelda, The".
	trailingArticle = regexp.MustCompile(
		`^(.+), (The|A|An|La|Le|Les|L'|El|Los|Las|Il|Un|Une|Der|Die|Das|De|Het|Een)$`)
)

// Clean returns the title of a game file: the base name without extension, tags in parentheses or brackets
// (region, languages, revision, disc, IDs) and underscores, as stores write it: No-Intro's and Redump's trailing
// articles put back in front, and their " - ", which stands for a colon files cannot hold, made ": ". It falls back
// to the bare name when nothing is left.
func Clean(path string) string {
	base := filepath.Base(path)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	title := tags.ReplaceAllString(name, " ")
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
