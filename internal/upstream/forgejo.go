package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"

	"github.com/armcade-dev/armcade/internal/errs"
)

// Forgejo reads releases from a Forgejo or Gitea forge (e.g. git.eden-emu.dev).
type Forgejo struct {
	Client *http.Client
	URL    string // forge base URL
	Repo   string // "owner/name"
}

type forgejoRelease struct {
	TagName string `json:"tag_name"`
	Body    string `json:"body"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// Release returns the release tagged version, or the latest one that is neither a draft nor a prerelease.
func (f Forgejo) Release(ctx context.Context, version string) (Release, error) {
	endpoint := fmt.Sprintf("%s/api/v1/repos/%s/releases/", f.URL, f.Repo)
	notFound := errs.NotFoundOf("release", f.Repo+" latest")
	if version == "" {
		endpoint += "latest"
	} else {
		endpoint += "tags/" + url.PathEscape(version)
		notFound = errs.NotFoundOf("release", f.Repo+" "+version)
	}
	resp, err := get(ctx, f.Client, endpoint, notFound)
	if err != nil {
		return Release{}, err
	}
	defer func() { _ = resp.Body.Close() }() // read only

	var r forgejoRelease
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return Release{}, fmt.Errorf("%s: %w", endpoint, err)
	}
	out := Release{Version: r.TagName, Assets: make([]Asset, len(r.Assets))}
	for i, a := range r.Assets {
		out.Assets[i] = Asset{Name: a.Name, URL: a.URL}
	}
	if len(out.Assets) == 0 {
		out.Assets = linkedAssets(r.Body)
	}
	return out, nil
}

var link = regexp.MustCompile(`https://[^\s()<>\[\]"']+`)

// linkedAssets returns the files a release links to in its notes, for projects that host builds elsewhere (Eden's
// nightlies): each named after the last element of its URL.
func linkedAssets(notes string) []Asset {
	urls := link.FindAllString(notes, -1)
	assets := make([]Asset, 0, len(urls))
	for _, u := range urls {
		assets = append(assets, Asset{Name: path.Base(u), URL: u})
	}
	return assets
}
