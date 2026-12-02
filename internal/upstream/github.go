package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/armcade-dev/armcade/internal/errs"
)

// GitHub reads releases from a GitHub repository. Tags picks the releases a build follows among all of the
// repository's (ARMSX2 publishes its stable releases, its nightlies and its iOS releases side by side): the latest
// is the newest release, not a draft, whose tag matches, prerelease or not. Without Tags, the latest is the one
// GitHub marks so: a repository listing its releases out of date order (RPCS3's, by tag) needs it.
type GitHub struct {
	Client *http.Client
	URL    string // API base: https://api.github.com
	Repo   string // "owner/name"
	Tags   *regexp.Regexp
	// Rolling: the tag is moved to each new build (DuckStation's "latest"), so it names no version: a build's is
	// the time it was published ("20261126.0140", UTC), and only the newest is offered.
	Rolling bool
	// Named: the tag names no version (RPCS3's "build-<commit>") but the release's name does ("0.0.44-20683"); a
	// tag cannot be found by its version, so only the newest is offered.
	Named bool
}

type githubRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Draft       bool      `json:"draft"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// Release returns the release tagged version, or the newest one whose tag matches Tags when version is "". A rolling
// or named repository offers its newest build only: another version is not_found (installed ones stay usable
// through emulators use).
func (g GitHub) Release(ctx context.Context, version string) (Release, error) {
	if version != "" && !g.Rolling && !g.Named {
		endpoint := fmt.Sprintf("%s/repos/%s/releases/tags/%s", g.URL, g.Repo, url.PathEscape(version))
		var r githubRelease
		if err := g.get(ctx, endpoint, errs.NotFoundOf("release", g.Repo+" "+version), &r); err != nil {
			return Release{}, err
		}
		return g.release(r), nil
	}
	newest, err := g.newest(ctx)
	if err == nil && version != "" && version != newest.Version {
		return Release{}, errs.NotFoundOf("release", g.Repo+" "+version+" (only the newest build is offered)")
	}
	return newest, err
}

// newest returns the newest release whose tag matches Tags, or GitHub's latest without Tags.
func (g GitHub) newest(ctx context.Context) (Release, error) {
	if g.Tags == nil {
		endpoint := fmt.Sprintf("%s/repos/%s/releases/latest", g.URL, g.Repo)
		var r githubRelease
		if err := g.get(ctx, endpoint, errs.NotFoundOf("release", g.Repo+" latest"), &r); err != nil {
			return Release{}, err
		}
		return g.release(r), nil
	}
	endpoint := fmt.Sprintf("%s/repos/%s/releases?per_page=50", g.URL, g.Repo)
	var list []githubRelease
	if err := g.get(ctx, endpoint, errs.NotFoundOf("release", g.Repo+" latest"), &list); err != nil {
		return Release{}, err
	}
	for _, r := range list { // newest first
		if !r.Draft && g.Tags.MatchString(r.TagName) {
			return g.release(r), nil
		}
	}
	return Release{}, errs.NotFoundOf("release", g.Repo+" latest matching "+fmt.Sprint(g.Tags))
}

func (g GitHub) get(ctx context.Context, endpoint string, notFound *errs.Error, v any) error {
	resp, err := get(ctx, g.Client, endpoint, notFound)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }() // read only
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return fmt.Errorf("%s: %w", endpoint, err)
	}
	return nil
}

// release returns r versioned by its tag, its name (Named) or its publication time (Rolling).
func (g GitHub) release(r githubRelease) Release {
	out := Release{Version: r.TagName, Assets: make([]Asset, len(r.Assets))}
	switch {
	case g.Named:
		out.Version = r.Name
	case g.Rolling:
		out.Version = r.PublishedAt.UTC().Format("20060102.1504")
	}
	for i, a := range r.Assets {
		out.Assets[i] = Asset{Name: a.Name, URL: a.URL}
	}
	return out
}
