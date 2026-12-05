package upstream

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/armcade-dev/armcade/internal/platform"
)

// Core is the newest build of a libretro core for one arch: a zip holding <id>_libretro.so.
type Core struct {
	ID      string
	Version string // the date the buildbot built it: a core has no version of its own
	URL     string
}

// coreZip is the name the buildbot gives a core's zip: "snes9x_libretro.so.zip".
const coreZip = "_libretro.so.zip"

// indexLine is a line of .index-extended: "2026-12-04 85d6ca7d snes9x_libretro.so.zip", the zip's date, the CRC-32
// of the core it holds and its name. The CRC-32 is the one the zip itself records for its file, which unpacking
// checks: armcade does not check it again.
var indexLine = regexp.MustCompile(`^(\d{4}-\d\d-\d\d) [0-9a-fA-F]{8} (\S+)$`)

// Buildbot is the libretro buildbot: libretro cores and the files RetroArch reads (its menu assets, core info).
const Buildbot = "https://buildbot.libretro.com"

// Cores reads every core the libretro buildbot at base publishes for arch, in the index's order: its
// nightly/linux/<arch>/latest/ is a folder of zips, one per core, replaced as each is rebuilt, and an index of them.
// It keeps no older build.
func Cores(ctx context.Context, client *http.Client, base string, arch platform.Arch) ([]Core, error) {
	dir := fmt.Sprintf("%s/nightly/linux/%s/latest/", base, arch)
	index := dir + ".index-extended"
	resp, err := get(ctx, client, index, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }() // read only
	var cores []Core
	lines := bufio.NewScanner(resp.Body)
	for lines.Scan() {
		m := indexLine.FindStringSubmatch(strings.TrimSpace(lines.Text()))
		if m == nil {
			continue
		}
		if id, ok := strings.CutSuffix(m[2], coreZip); ok && id != "" {
			cores = append(cores, Core{ID: id, Version: m[1], URL: dir + url.PathEscape(m[2])})
		}
	}
	if err := lines.Err(); err != nil {
		return nil, downloadFailed(index, err)
	}
	return cores, nil
}
