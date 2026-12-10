package upstream

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
)

// Core is the newest build of a libretro core for one arch: an archive holding <id>_libretro.so, the buildbot's zip
// or a project's own.
type Core struct {
	ID      string
	Version string // the date the buildbot built it, as a core there has no version of its own; else its release's
	URL     string
	SumURL  string // of the file holding its SHA-256, for a project's own: the buildbot's zip checks itself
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

// sumSuffix names the file a release holds next to another with its SHA-256, as sha256sum writes it.
const sumSuffix = ".sha256"

// CoreFrom returns the newest build for arch of the core id, of the frontend emulator, that origin, the releases of
// its own project, publishes: an archive and, next to it, its SHA-256, without which it is not offered.
// build_unavailable when there is none.
func CoreFrom(ctx context.Context, client *http.Client, emulator, id string, origin catalog.Origin,
	arch platform.Arch) (Core, error) {
	r, asset, ok, err := find(ctx, client, origin, arch, "")
	if err != nil {
		return Core{}, err
	}
	var sum Asset
	if ok {
		sum, ok = r.Find(regexp.MustCompile("^" + regexp.QuoteMeta(asset.Name+sumSuffix) + "$"))
	}
	if !ok {
		return Core{}, errs.New(errs.CodeBuildUnavailable,
			errs.Params{"emulator": emulator, "core": id, "version": r.Version, "arch": arch},
			fmt.Sprintf("no %s build of %s's core %s %s", arch, emulator, id, r.Version))
	}
	return Core{ID: id, Version: r.Version, URL: asset.URL, SumURL: sum.URL}, nil
}

var sumLine = regexp.MustCompile(`^([0-9a-fA-F]{64})(\s|$)`)

// SHA256 reads the checksum file at url: the hash in hexadecimal, then the name of the file it is of.
func SHA256(ctx context.Context, client *http.Client, url string) (string, error) {
	resp, err := get(ctx, client, url, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }() // read only
	text, err := io.ReadAll(io.LimitReader(resp.Body, 1<<10))
	if err != nil {
		return "", downloadFailed(url, err)
	}
	m := sumLine.FindSubmatch(text)
	if m == nil {
		return "", errs.New(errs.CodeInvalidFile, errs.Params{"file": path.Base(url)}, "not a SHA-256 checksum: "+url)
	}
	return strings.ToLower(string(m[1])), nil
}

// Checked reads r, the file at url, and fails with invalid_file (file: its name) at its end when it does not hash to
// sum: whoever copies it whole never keeps another file.
func Checked(r io.Reader, sum, url string) io.Reader {
	return &checked{r: r, hash: sha256.New(), sum: sum, url: url}
}

type checked struct {
	r        io.Reader
	hash     hash.Hash
	sum, url string
}

func (c *checked) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.hash.Write(p[:n])
	if err == io.EOF {
		if got := hex.EncodeToString(c.hash.Sum(nil)); got != c.sum {
			return n, errs.New(errs.CodeInvalidFile, errs.Params{"file": path.Base(c.url)},
				"the download does not match its SHA-256: "+c.url)
		}
	}
	return n, err
}
