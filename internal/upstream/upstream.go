// Package upstream reads the releases emulator projects publish and downloads their builds. Each origin type
// the catalog names has a Releases implementation.
package upstream

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
)

// Release is one published version of an emulator.
type Release struct {
	Version string
	Assets  []Asset
}

// Asset is a file attached to a release.
type Asset struct {
	Name string
	URL  string
}

// Find returns the first asset whose name matches pattern.
func (r Release) Find(pattern *regexp.Regexp) (Asset, bool) {
	for _, a := range r.Assets {
		if pattern.MatchString(a.Name) {
			return a, true
		}
	}
	return Asset{}, false
}

// GitHubAPI is the GitHub API's base URL.
const GitHubAPI = "https://api.github.com"

// Releases reads an upstream project's releases.
type Releases interface {
	// Release returns the release tagged version, or the latest stable one when version is "".
	Release(ctx context.Context, version string) (Release, error)
}

// For returns the reader of o's releases.
func For(o catalog.Origin, client *http.Client) (Releases, error) {
	switch o.Type {
	case catalog.OriginTypeForgejo:
		return Forgejo{Client: client, URL: o.URL, Repo: o.Repo}, nil
	case catalog.OriginTypeDolphin:
		return Dolphin{Client: client, URL: cmp.Or(o.URL, "https://dolphin-emu.org"), Track: o.Track}, nil
	case catalog.OriginTypeGitHub:
		return GitHub{Client: client, URL: cmp.Or(o.URL, GitHubAPI), Repo: o.Repo, Tags: o.Tags,
			VersionFrom: cmp.Or(o.VersionFrom, catalog.VersionSourceTag)}, nil
	}
	return nil, fmt.Errorf("unsupported origin type %q", o.Type)
}

// NewClient returns an HTTP client for upstream requests. There is no overall timeout, so large downloads can
// take their time; connecting and waiting for a response cannot.
func NewClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: t}
}

// Download opens the file at url and returns its size (-1 when the server does not tell); the caller reads and
// closes it. A connection lost while reading is download_failed too.
func Download(ctx context.Context, client *http.Client, url string) (io.ReadCloser, int64, error) {
	resp, err := get(ctx, client, url, nil)
	if err != nil {
		return nil, 0, err
	}
	return body{resp.Body, url}, resp.ContentLength, nil
}

type body struct {
	io.ReadCloser
	url string
}

func (b body) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = downloadFailed(b.url, err)
	}
	return n, err
}

// downloadFailed reports a network error, or the user stopping armcade (Ctrl-C, SIGTERM) as cancelled.
func downloadFailed(url string, err error) *errs.Error {
	if errors.Is(err, context.Canceled) {
		return errs.New(errs.CodeCancelled, nil, "cancelled")
	}
	return errs.New(errs.CodeDownloadFailed, errs.Params{"url": url}, err.Error())
}

// get sends a GET request and returns the response when it is 200 OK. A 404 returns notFound when given; other
// statuses and network errors are download_failed.
func get(ctx context.Context, client *http.Client, url string, notFound *errs.Error) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "armcade")
	resp, err := client.Do(req)
	if err != nil {
		return nil, downloadFailed(url, err)
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && notFound != nil {
		return nil, notFound
	}
	return nil, errs.New(errs.CodeDownloadFailed, errs.Params{"url": url, "status": resp.StatusCode},
		fmt.Sprintf("GET %s: %s", url, resp.Status))
}

// Build is the AppImage of one emulator version for one architecture.
type Build struct {
	Version string
	URL     string
}

// Resolve finds the build of emulator id for arch in its upstream releases: version's, or the latest stable
// one's when version is "".
func Resolve(ctx context.Context, client *http.Client, id string, entry catalog.Entry, arch platform.Arch,
	version string) (Build, error) {
	unavailable := func(version string) error {
		return errs.New(errs.CodeBuildUnavailable, errs.Params{"emulator": id, "version": version, "arch": arch},
			fmt.Sprintf("no %s build of %s %s", arch, id, version))
	}
	origin, ok := entry.Origin(arch)
	if !ok {
		return Build{}, unavailable(version)
	}
	r, asset, ok, err := find(ctx, client, origin, arch, version)
	if err != nil {
		return Build{}, err
	}
	if !ok {
		return Build{}, unavailable(r.Version)
	}
	return Build{Version: r.Version, URL: asset.URL}, nil
}

// find returns origin's release at version (its latest when "") and the file it holds for arch; ok is false when it
// holds none.
func find(ctx context.Context, client *http.Client, origin catalog.Origin, arch platform.Arch, version string) (
	Release, Asset, bool, error) {
	releases, err := For(origin, client)
	if err != nil {
		return Release{}, Asset{}, false, err
	}
	r, err := releases.Release(ctx, version)
	if err != nil {
		return Release{}, Asset{}, false, err
	}
	pattern := origin.Files[arch]
	if pattern == nil {
		return r, Asset{}, false, nil
	}
	asset, ok := r.Find(pattern)
	return r, asset, ok, nil
}

var digits = regexp.MustCompile(`\d+`)

// Newer says whether version a is newer than b: their numbers compared in turn, as a date's and a release's are
// ("0.10.0" is newer than "0.9.0", "nightly-20261226" than "nightly-20261225").
// More numbers win a tie ("2.0-rc1" over "2.0"): the tags a tag-versioned build follows must be comparable so, as the
// catalog's tags patterns make them (numbers alone, or a date).
func Newer(a, b string) bool {
	x, y := digits.FindAllString(a, -1), digits.FindAllString(b, -1)
	for i := range min(len(x), len(y)) {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return len(x) > len(y)
}
