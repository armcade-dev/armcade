package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"

	"github.com/armcade-dev/armcade/internal/errs"
)

// Dolphin reads Dolphin's update service (dolphin-emu.org/update/latest/<track>/), the one its own updater asks: the
// latest build of a track ("beta": releases; "dev": every master commit) with a download per platform. The download
// page itself is behind a browser challenge; this service is not.
type Dolphin struct {
	Client *http.Client
	URL    string // https://dolphin-emu.org
	Track  string
}

type dolphinBuild struct {
	ShortRev  string `json:"shortrev"` // "2609b", "2609-332"
	Artifacts []struct {
		System string `json:"system"` // "Linux arm64 (AppImage)"
		URL    string `json:"url"`
	} `json:"artifacts"`
}

// Release returns the track's latest build. The service gives no other: an older version is not_found, so Dolphin
// cannot be rolled back by installing an older release.
func (d Dolphin) Release(ctx context.Context, version string) (Release, error) {
	endpoint := fmt.Sprintf("%s/update/latest/%s/", d.URL, d.Track)
	resp, err := get(ctx, d.Client, endpoint, errs.NotFoundOf("release", "dolphin "+d.Track))
	if err != nil {
		return Release{}, err
	}
	defer func() { _ = resp.Body.Close() }() // read only

	var b dolphinBuild
	if err := json.NewDecoder(resp.Body).Decode(&b); err != nil {
		return Release{}, fmt.Errorf("%s: %w", endpoint, err)
	}
	if version != "" && version != b.ShortRev {
		return Release{}, errs.NotFoundOf("release", "dolphin "+version+" (only the latest "+d.Track+" build is offered)")
	}
	out := Release{Version: b.ShortRev}
	for _, a := range b.Artifacts {
		out.Assets = append(out.Assets, Asset{Name: path.Base(a.URL), URL: a.URL})
	}
	return out, nil
}
