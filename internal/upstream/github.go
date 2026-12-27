package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
)

// GitHub reads releases from a GitHub repository. Tags picks the releases a build follows among all of the
// repository's (ARMSX2 publishes its stable releases, its nightlies and its iOS releases side by side): the latest
// is the newest release, not a draft, whose tag matches, prerelease or not: of a build versioned by its tag, the
// highest tag (Newer), whenever it was published (PCSX2 publishes its nightlies out of order, and a stable point
// release between nightlies of the next series); of another, the one published last. Without Tags, the latest is
// the one GitHub marks so: a repository listing its releases out of date order (RPCS3's, by tag) needs it.
type GitHub struct {
	Client *http.Client
	URL    string // API base: https://api.github.com
	Repo   string // "owner/name"
	// Tags picks the releases followed. One with a group named version versions a build by what it captures of the
	// tag ("^linux-v(?P<version>.+)$": "0.39.1"), and offers the newest build only, as the tag is not the version.
	Tags *regexp.Regexp
	// VersionFrom names a build's version: "tag"; "name", the release's, when the tag names none (RPCS3's
	// "build-<commit>" is "0.0.44-20683"); or "published", when the tag is moved to each new build (DuckStation's
	// "latest"), the time it was published ("20261126.0140", UTC). Only a tag can be looked up by its version: the
	// others offer the newest build only.
	VersionFrom catalog.VersionSource
}

// perPage is GitHub's largest page of releases; maxPages bounds the search for a tag at a thousand releases.
const (
	perPage  = 100
	maxPages = 10
)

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

// Release returns the release tagged version, or the newest one whose tag matches Tags when version is "". A build
// not versioned by its tag offers its newest only: another version is not_found (installed ones stay usable
// through emulators use).
func (g GitHub) Release(ctx context.Context, version string) (Release, error) {
	if version != "" && g.VersionFrom == catalog.VersionSourceTag && !g.capturesVersion() {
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
	// Newest first, a page at a time: ARMSX2's nightlies, one a day, push its stable release past the first page.
	// Within a page GitHub's order is not by date (FeralAI's lists an older RC first): the first page with a match
	// gives the newest of its matches.
	for page := 1; page <= maxPages; page++ {
		endpoint := fmt.Sprintf("%s/repos/%s/releases?per_page=%d&page=%d", g.URL, g.Repo, perPage, page)
		var list []githubRelease
		if err := g.get(ctx, endpoint, errs.NotFoundOf("release", g.Repo+" latest"), &list); err != nil {
			return Release{}, err
		}
		var newest *githubRelease
		for i, r := range list {
			if !r.Draft && g.Tags.MatchString(r.TagName) && (newest == nil || g.newer(r, *newest)) {
				newest = &list[i]
			}
		}
		if newest != nil {
			return g.release(*newest), nil
		}
		if len(list) < perPage {
			break // the last page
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

// newer says whether release r is newer than than: by its tag when the tag is the version, else by when it was
// published.
func (g GitHub) newer(r, than githubRelease) bool {
	if g.VersionFrom == catalog.VersionSourceTag {
		return Newer(r.TagName, than.TagName)
	}
	return r.PublishedAt.After(than.PublishedAt)
}

// versionGroup is the group of Tags that names a build's version.
const versionGroup = "version"

// capturesVersion says whether Tags has the group naming the version.
func (g GitHub) capturesVersion() bool { return g.Tags != nil && g.Tags.SubexpIndex(versionGroup) >= 0 }

// release returns r versioned as VersionFrom says.
func (g GitHub) release(r githubRelease) Release {
	out := Release{Version: r.TagName, Assets: make([]Asset, len(r.Assets))}
	switch g.VersionFrom {
	case catalog.VersionSourceTag:
		if g.capturesVersion() {
			if m := g.Tags.FindStringSubmatch(r.TagName); m != nil {
				out.Version = m[g.Tags.SubexpIndex(versionGroup)]
			}
		}
	case catalog.VersionSourceName:
		out.Version = r.Name
	case catalog.VersionSourcePublished:
		out.Version = r.PublishedAt.UTC().Format("20060102.1504")
	}
	for i, a := range r.Assets {
		out.Assets[i] = Asset{Name: a.Name, URL: a.URL}
	}
	return out
}
