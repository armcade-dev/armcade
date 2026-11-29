// Package upstream reads the releases emulator projects publish and downloads their builds. Each forge type
// the catalog names has a Releases implementation.
package upstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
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

// Releases reads an upstream project's releases.
type Releases interface {
	// Release returns the release tagged version, or the latest stable one when version is "".
	Release(ctx context.Context, version string) (Release, error)
}

// For returns the reader of u's releases.
func For(u catalog.Upstream, client *http.Client) (Releases, error) {
	if u.Type == "forgejo" {
		return Forgejo{Client: client, URL: u.URL, Repo: u.Repo}, nil
	}
	return nil, fmt.Errorf("unsupported upstream type %q", u.Type)
}

// NewClient returns an HTTP client for upstream requests. There is no overall timeout, so large downloads can
// take their time; connecting and waiting for a response cannot.
func NewClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: t}
}

// Download opens the file at url; the caller reads and closes it. A connection lost while reading is
// download_failed too.
func Download(ctx context.Context, client *http.Client, url string) (io.ReadCloser, error) {
	resp, err := get(ctx, client, url, nil)
	if err != nil {
		return nil, err
	}
	return body{resp.Body, url}, nil
}

type body struct {
	io.ReadCloser
	url string
}

func (b body) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = errs.New(errs.DownloadFailed, errs.Params{"url": b.url}, err.Error())
	}
	return n, err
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
		return nil, errs.New(errs.DownloadFailed, errs.Params{"url": url}, err.Error())
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && notFound != nil {
		return nil, notFound
	}
	return nil, errs.New(errs.DownloadFailed, errs.Params{"url": url, "status": resp.StatusCode},
		fmt.Sprintf("GET %s: %s", url, resp.Status))
}
