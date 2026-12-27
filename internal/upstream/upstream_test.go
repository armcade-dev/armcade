package upstream

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/catalog"
	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/platform"
)

const v021 = `{"tag_name": "v0.2.1", "prerelease": false, "assets": [
  {"name": "Eden-Linux-aarch64-clang-pgo.AppImage.zsync", "browser_download_url": "https://dl/x.zsync"},
  {"name": "Eden-Linux-v0.2.1-aarch64-clang-pgo.AppImage", "browser_download_url": "https://dl/x.AppImage"}]}`

const nightly = `{"tag_name": "v1795995219.ef22d01ad2", "assets": [], "body": "Nightly build.\n\n` +
	`- [aarch64](https://nightly.eden-emu.dev/v1795995219.ef22d01ad2/Eden-Linux-ef22d01ad2-aarch64-gcc-standard.AppImage)\n` +
	`- [zsync](https://nightly.eden-emu.dev/v1795995219.ef22d01ad2/Eden-Linux-aarch64-gcc-standard.AppImage.zsync)"}`

// forge serves the Forgejo API of eden-emu/eden with one release, v0.2.1, and a file.
func forge(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	for _, path := range []string{"releases/latest", "releases/tags/v0.2.1"} {
		mux.HandleFunc("GET /api/v1/repos/eden-emu/eden/"+path, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, v021)
		})
	}
	mux.HandleFunc("GET /api/v1/repos/eden-ci/nightly/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, nightly)
	})
	mux.HandleFunc("GET /api/v1/repos/broken/repo/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	mux.HandleFunc("GET /file", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "bytes") })
	mux.HandleFunc("GET /cut", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, "only part")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func releases(t *testing.T, srv *httptest.Server, repo string) Releases {
	t.Helper()
	r, err := For(catalog.Origin{Type: "forgejo", URL: srv.URL, Repo: repo}, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestForgejoRelease(t *testing.T) {
	srv := forge(t)
	for _, version := range []string{"", "v0.2.1"} {
		r, err := releases(t, srv, "eden-emu/eden").Release(t.Context(), version)
		if err != nil {
			t.Fatalf("%q: %v", version, err)
		}
		a, ok := r.Find(regexp.MustCompile(`aarch64-clang-pgo\.AppImage$`))
		if r.Version != "v0.2.1" || !ok || a.URL != "https://dl/x.AppImage" {
			t.Errorf("%q: got %+v, asset %+v", version, r, a)
		}
	}
}

func TestForgejoReleaseLinkingItsBuilds(t *testing.T) {
	r, err := releases(t, forge(t), "eden-ci/nightly").Release(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	a, ok := r.Find(regexp.MustCompile(`^Eden-Linux-[0-9a-f]+-aarch64-gcc-standard\.AppImage$`))
	want := "https://nightly.eden-emu.dev/v1795995219.ef22d01ad2/Eden-Linux-ef22d01ad2-aarch64-gcc-standard.AppImage"
	if r.Version != "v1795995219.ef22d01ad2" || !ok || a.URL != want {
		t.Errorf("got %+v, asset %+v", r, a)
	}
}

func TestForgejoErrors(t *testing.T) {
	srv := forge(t)
	tests := map[string]struct {
		repo, version string
		code          errs.Code
	}{
		"unknown version": {"eden-emu/eden", "v9", errs.CodeNotFound},
		"no release":      {"other/repo", "", errs.CodeNotFound},
		"server error":    {"broken/repo", "", errs.CodeDownloadFailed},
	}
	for name, tt := range tests {
		_, err := releases(t, srv, tt.repo).Release(t.Context(), tt.version)
		if errs.CodeOf(err) != tt.code {
			t.Errorf("%s: got %v, want %s", name, err, tt.code)
		}
	}
}

func TestUnsupportedUpstream(t *testing.T) {
	if _, err := For(catalog.Origin{Type: "gitlab"}, http.DefaultClient); err == nil {
		t.Error("want an error")
	}
}

func TestDownload(t *testing.T) {
	srv := forge(t)
	body, size, err := Download(t.Context(), srv.Client(), srv.URL+"/file")
	if err != nil || size != int64(len("bytes")) {
		t.Fatalf("size %d, err %v", size, err)
	}
	defer func() { _ = body.Close() }()
	if b, _ := io.ReadAll(body); string(b) != "bytes" {
		t.Errorf("got %q", b)
	}
	if _, _, err := Download(t.Context(), srv.Client(), srv.URL+"/gone"); errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("missing file: got %v, want %s", err, errs.CodeDownloadFailed)
	}
	cut, _, err := Download(t.Context(), srv.Client(), srv.URL+"/cut")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cut.Close() }()
	if _, err := io.ReadAll(cut); errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("cut connection: got %v, want %s", err, errs.CodeDownloadFailed)
	}
}

func TestResolve(t *testing.T) {
	srv := forge(t)
	entry := catalog.Entry{Install: catalog.Install{Type: catalog.InstallTypeAppImage,
		Origins: []catalog.Origin{{Type: "forgejo", URL: srv.URL, Repo: "eden-emu/eden",
			Files: map[platform.Arch]*regexp.Regexp{
				platform.ARM64: regexp.MustCompile(`aarch64-clang-pgo\.AppImage$`),
				platform.AMD64: regexp.MustCompile(`amd64-clang-pgo\.AppImage$`), // not in the release
			}}}},
	}
	b, err := Resolve(t.Context(), srv.Client(), "eden", entry, platform.ARM64, "")
	if err != nil || b != (Build{Version: "v0.2.1", URL: "https://dl/x.AppImage"}) {
		t.Errorf("aarch64: got %+v, %v", b, err)
	}
	if _, err := Resolve(t.Context(), srv.Client(), "eden", entry, platform.AMD64, ""); errs.CodeOf(err) != errs.CodeBuildUnavailable {
		t.Errorf("x86_64: got %v, want %s", err, errs.CodeBuildUnavailable)
	}
	if _, err := Resolve(t.Context(), srv.Client(), "eden", entry, "riscv64", ""); errs.CodeOf(err) != errs.CodeBuildUnavailable {
		t.Errorf("riscv64: got %v, want %s", err, errs.CodeBuildUnavailable)
	}
}

func TestDownloadCancelled(t *testing.T) {
	srv := forge(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // as Ctrl-C or SIGTERM would
	if _, _, err := Download(ctx, srv.Client(), srv.URL+"/file"); errs.CodeOf(err) != errs.CodeCancelled {
		t.Errorf("got %v, want %s", err, errs.CodeCancelled)
	}
}

func TestDolphinRelease(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /update/latest/dev/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"shortrev": "2609-332", "hash": "c241bf33", "artifacts": [
		  {"system": "Linux arm64 (AppImage)", "url": "https://dl/builds/1b/7c/dolphin-master-2609-332-arm64.AppImage"},
		  {"system": "Windows x64", "url": "https://dl/builds/51/34/dolphin-master-2609-332-x64.7z"}]}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	r, err := For(catalog.Origin{Type: "dolphin", URL: srv.URL, Track: "dev"}, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	rel, err := r.Release(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	a, ok := rel.Find(regexp.MustCompile(`^dolphin-.+-arm64\.AppImage$`))
	if rel.Version != "2609-332" || !ok || a.URL != "https://dl/builds/1b/7c/dolphin-master-2609-332-arm64.AppImage" {
		t.Errorf("got %+v, asset %+v", rel, a)
	}
	if _, err := r.Release(t.Context(), "2509"); errs.CodeOf(err) != errs.CodeNotFound {
		t.Errorf("an older version: got %v, want %s", err, errs.CodeNotFound)
	}
	other, _ := For(catalog.Origin{Type: "dolphin", URL: srv.URL, Track: "nope"}, srv.Client())
	if _, err := other.Release(t.Context(), ""); errs.CodeOf(err) != errs.CodeNotFound {
		t.Errorf("an unknown track: got %v", err)
	}
}

func TestGitHubPicksTheNewestReleaseWhoseTagMatches(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/ARMSX2/ARMSX2/releases", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[
		  {"tag_name": "iOSv2.6.2", "assets": [{"name": "ARMSX2.ipa", "browser_download_url": "https://dl/ios"}]},
		  {"tag_name": "nightly-20261129", "prerelease": true, "assets": [
		    {"name": "ARMSX2-nightly-20261129-c727c2d13c-Linux-arm64.AppImage", "browser_download_url": "https://dl/n"}]},
		  {"tag_name": "2.9.8", "draft": true, "assets": []},
		  {"tag_name": "2.9.7", "assets": [
		    {"name": "ARMSX2-2.9.7-Linux-arm64.AppImage", "browser_download_url": "https://dl/s"}]}]`)
	})
	mux.HandleFunc("GET /repos/ARMSX2/ARMSX2/releases/tags/2.9.6", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"tag_name": "2.9.6", "assets": []}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	for tags, want := range map[string]string{`^\d+(\.\d+)+$`: "2.9.7", `^nightly-`: "nightly-20261129"} {
		r, _ := For(catalog.Origin{Type: "github", URL: srv.URL, Repo: "ARMSX2/ARMSX2",
			Tags: regexp.MustCompile(tags)}, srv.Client())
		rel, err := r.Release(t.Context(), "")
		if err != nil || rel.Version != want || len(rel.Assets) != 1 {
			t.Errorf("%s: got %+v, %v; want %s", tags, rel, err, want)
		}
		if old, err := r.Release(t.Context(), "2.9.6"); err != nil || old.Version != "2.9.6" {
			t.Errorf("a given version: %+v, %v", old, err)
		}
		if _, err := r.Release(t.Context(), "9.9.9"); errs.CodeOf(err) != errs.CodeNotFound {
			t.Errorf("an unknown version: %v", err)
		}
	}
}

func TestGitHubVersionsARollingTagByWhenItWasPublished(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[
		  {"tag_name": "preview", "published_at": "2026-12-01T13:38:33Z", "assets": []},
		  {"tag_name": "latest", "published_at": "2026-11-26T01:40:51Z", "assets": [
		    {"name": "DuckStation-arm64.AppImage", "browser_download_url": "https://dl/a"}]},
		  {"tag_name": "v0.1-12777", "published_at": "2026-11-19T03:13:53Z", "assets": []}]`)
	}))
	t.Cleanup(srv.Close)
	r, _ := For(catalog.Origin{Type: "github", URL: srv.URL, Repo: "stenzek/duckstation",
		Tags: regexp.MustCompile(`^latest$`), VersionFrom: "published"}, srv.Client())
	rel, err := r.Release(t.Context(), "")
	if err != nil || rel.Version != "20261126.0140" || len(rel.Assets) != 1 {
		t.Fatalf("got %+v, %v", rel, err)
	}
	if same, err := r.Release(t.Context(), "20261126.0140"); err != nil || same.Version != rel.Version {
		t.Errorf("the newest by its version: %+v, %v", same, err)
	}
	if _, err := r.Release(t.Context(), "20261119.0313"); errs.CodeOf(err) != errs.CodeNotFound {
		t.Errorf("an older build: %v, want not_found", err)
	}
}

func TestGitHubWithoutTagsReadsTheLatestReleaseVersionedByName(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/RPCS3/rpcs3-binaries-linux-arm64/releases", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"tag_name": "build-ffeb16fe", "name": "0.0.37-18146", "assets": []}]`) // by tag
	})
	mux.HandleFunc("GET /repos/RPCS3/rpcs3-binaries-linux-arm64/releases/latest",
		func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"tag_name": "build-26c0f450", "name": "0.0.44-20683", "assets": [
			  {"name": "rpcs3-v0.0.44-20683-26c0f450_linux_aarch64.AppImage", "browser_download_url": "https://dl/a"}]}`)
		})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	r, _ := For(catalog.Origin{Type: "github", URL: srv.URL, Repo: "RPCS3/rpcs3-binaries-linux-arm64", VersionFrom: "name"},
		srv.Client())
	rel, err := r.Release(t.Context(), "")
	if err != nil || rel.Version != "0.0.44-20683" || len(rel.Assets) != 1 {
		t.Fatalf("got %+v, %v", rel, err)
	}
	if same, err := r.Release(t.Context(), "0.0.44-20683"); err != nil || same.Version != rel.Version {
		t.Errorf("the newest by its version: %+v, %v", same, err)
	}
	if _, err := r.Release(t.Context(), "0.0.37-18146"); errs.CodeOf(err) != errs.CodeNotFound {
		t.Errorf("an older build: %v, want not_found", err)
	}
}

func TestOriginsDefaultToTheirOwnService(t *testing.T) {
	for _, tt := range []struct {
		origin catalog.Origin
		want   Releases
	}{
		{catalog.Origin{Type: "github", Repo: "a/b"}, GitHub{URL: "https://api.github.com", Repo: "a/b", VersionFrom: "tag"}},
		{catalog.Origin{Type: "dolphin", Track: "dev"}, Dolphin{URL: "https://dolphin-emu.org", Track: "dev"}},
	} {
		if got, err := For(tt.origin, nil); err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%+v: got %+v, %v; want %+v", tt.origin, got, err, tt.want)
		}
	}
}

func TestGitHubLooksForATagPastTheFirstPageOfReleases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		list := make([]string, 0, perPage) // a nightly a day pushes the stable release onto a later page
		for i := range perPage {
			list = append(list, fmt.Sprintf(`{"tag_name": "nightly-%d", "assets": []}`, (page-1)*perPage+i))
		}
		if page == 3 {
			list = []string{`{"tag_name": "2.9.7", "assets": [{"name": "a", "browser_download_url": "https://dl/a"}]}`}
		}
		_, _ = io.WriteString(w, "["+strings.Join(list, ",")+"]")
	}))
	t.Cleanup(srv.Close)
	r, _ := For(catalog.Origin{Type: "github", URL: srv.URL, Repo: "ARMSX2/ARMSX2",
		Tags: regexp.MustCompile(`^\d+(\.\d+)+$`)}, srv.Client())
	if rel, err := r.Release(t.Context(), ""); err != nil || rel.Version != "2.9.7" {
		t.Errorf("got %+v, %v; want 2.9.7", rel, err)
	}
	none, _ := For(catalog.Origin{Type: "github", URL: srv.URL, Repo: "ARMSX2/ARMSX2",
		Tags: regexp.MustCompile(`^v`)}, srv.Client())
	if _, err := none.Release(t.Context(), ""); errs.CodeOf(err) != errs.CodeNotFound {
		t.Errorf("no tag matching: %v, want not_found", err)
	}
}

func TestCoresReadsTheBuildbotsIndex(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /nightly/linux/aarch64/latest/.index-extended", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "2026-12-01 0a1b2c3d mgba_libretro.so.zip\n"+
			"not a line of the index\n"+
			"2026-12-02 0a1b2c3d README.zip\n"+
			"2026-12-04 85D6CA7D mesen-s_libretro.so.zip\n")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	got, err := Cores(t.Context(), srv.Client(), srv.URL, platform.ARM64)
	dir := srv.URL + "/nightly/linux/aarch64/latest/"
	want := []Core{{ID: "mgba", Version: "2026-12-01", URL: dir + "mgba_libretro.so.zip"},
		{ID: "mesen-s", Version: "2026-12-04", URL: dir + "mesen-s_libretro.so.zip"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	if _, err := Cores(t.Context(), srv.Client(), srv.URL, platform.AMD64); errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("an arch with no index: got %v, want download_failed", err)
	}
}

// hakux is a project publishing a core in its own releases, a nightly newer than its stable one: each an archive per
// arch with its checksum, but 0.38.0's aarch64 one.
func hakux(t *testing.T) (*httptest.Server, catalog.Origin) {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	asset := func(name string) string {
		return fmt.Sprintf(`{"name": %q, "browser_download_url": %q}`, name, srv.URL+"/dl/"+name)
	}
	mux.HandleFunc("GET /repos/portare-ch/hakuX-lr/releases", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[
		  {"tag_name": "nightly-2026-12-03", "prerelease": true, "assets": [`+
			asset("hakux-lr-nightly-2026-12-03-aarch64.tar.gz")+`]},
		  {"tag_name": "linux-v0.39.1", "assets": [`+
			asset("hakux-lr-0.39.1-aarch64.tar.gz")+`,`+asset("hakux-lr-0.39.1-aarch64.tar.gz.sha256")+`,`+
			asset("hakux-lr-0.39.1-android-arm64.zip")+`,`+asset("hakux-lr-0.39.1-x86_64.tar.gz")+`]}]`)
	})
	mux.HandleFunc("GET /dl/{name}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, map[string]string{
			"sum":   "9F86D081884C7D659A2FEAA0C55AD015A3BF4F1B2B0B822CD15D6C15B0F00A08  hakux-lr-0.39.1-aarch64.tar.gz\n",
			"nosum": "see the release notes\n",
		}[r.PathValue("name")])
	})
	return srv, catalog.Origin{Type: "github", URL: srv.URL, Repo: "portare-ch/hakuX-lr",
		Tags: regexp.MustCompile(`^linux-v(?P<version>\d.*)$`), Files: map[platform.Arch]*regexp.Regexp{
			platform.ARM64: regexp.MustCompile(`^hakux-lr-.+-aarch64\.tar\.gz$`),
			platform.AMD64: regexp.MustCompile(`^hakux-lr-.+-x86_64\.tar\.gz$`),
		}}
}

func TestCoreFromItsOwnOriginIsTheNewestReleaseVersionedByWhatItsTagCaptures(t *testing.T) {
	srv, origin := hakux(t)
	got, err := CoreFrom(t.Context(), srv.Client(), "retroarch", "hakux-lr", origin, platform.ARM64)
	want := Core{ID: "hakux-lr", Version: "0.39.1", URL: srv.URL + "/dl/hakux-lr-0.39.1-aarch64.tar.gz",
		SumURL: srv.URL + "/dl/hakux-lr-0.39.1-aarch64.tar.gz.sha256"}
	if err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
	for name, arch := range map[string]platform.Arch{"published without its checksum": platform.AMD64,
		"an arch it names no file for": "riscv64"} {
		if _, err := CoreFrom(t.Context(), srv.Client(), "retroarch", "hakux-lr", origin, arch); errs.CodeOf(err) != errs.CodeBuildUnavailable {
			t.Errorf("%s: got %v, want %s", name, err, errs.CodeBuildUnavailable)
		}
	}
	r, _ := For(origin, srv.Client())
	if _, err := r.Release(t.Context(), "0.38.0"); errs.CodeOf(err) != errs.CodeNotFound {
		t.Errorf("an older version, which no tag is: got %v, want %s", err, errs.CodeNotFound)
	}
}

func TestSHA256ReadsAChecksumFile(t *testing.T) {
	srv, _ := hakux(t)
	sum, err := SHA256(t.Context(), srv.Client(), srv.URL+"/dl/sum")
	if want := "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"; err != nil || sum != want {
		t.Errorf("got %q, %v; want %q", sum, err, want)
	}
	if _, err := SHA256(t.Context(), srv.Client(), srv.URL+"/dl/nosum"); errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("a file that is no checksum: got %v, want %s", err, errs.CodeInvalidFile)
	}
}

func TestCheckedFailsAtTheEndOfWhatDoesNotMatchItsSum(t *testing.T) {
	const sum = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08" // of "test"
	if got, err := io.ReadAll(Checked(strings.NewReader("test"), sum, "u")); err != nil || string(got) != "test" {
		t.Errorf("the file itself: got %q, %v", got, err)
	}
	if _, err := io.ReadAll(Checked(strings.NewReader("tost"), sum, "u")); errs.CodeOf(err) != errs.CodeInvalidFile {
		t.Errorf("another file: got %v, want %s", err, errs.CodeInvalidFile)
	}
}

// A build versioned by its tag takes the highest tag, whenever it was published: PCSX2's CI publishes its nightlies
// out of order, and a stable point release comes out between nightlies of the next series.
func TestGitHubPicksTheHighestTagOfABuildVersionedByIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[
		  {"tag_name": "v2.8.3", "published_at": "2026-12-28T09:00:00Z", "assets": []},
		  {"tag_name": "v2.9.268", "prerelease": true, "published_at": "2026-12-27T11:16:46Z", "assets": []},
		  {"tag_name": "v2.9.267", "prerelease": true, "published_at": "2026-12-27T11:15:20Z", "assets": []},
		  {"tag_name": "v2.9.266", "prerelease": true, "published_at": "2026-12-27T11:18:34Z", "assets": []}]`)
	}))
	t.Cleanup(srv.Close)
	r, _ := For(catalog.Origin{Type: "github", URL: srv.URL, Repo: "PCSX2/pcsx2",
		Tags: regexp.MustCompile(`^v\d+(\.\d+)+$`)}, srv.Client())
	if rel, err := r.Release(t.Context(), ""); err != nil || rel.Version != "v2.9.268" {
		t.Errorf("got %+v, %v; want v2.9.268", rel, err)
	}
}

func TestGitHubPicksTheLatestPublishedMatchWhenReleasesAreOutOfOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[
		  {"tag_name": "b4888ba34-rc", "published_at": "2026-12-17T15:25:54Z", "assets": []},
		  {"tag_name": "9fa3232b1-rc", "published_at": "2026-12-18T04:46:30Z", "assets": []},
		  {"tag_name": "333d9c782", "published_at": "2026-12-16T02:48:05Z", "assets": []}]`)
	}))
	t.Cleanup(srv.Close)
	r, _ := For(catalog.Origin{Type: "github", URL: srv.URL, Repo: "FeralAI/azahar-rf-drm-lease-appimage",
		Tags: regexp.MustCompile(`-rc$`), VersionFrom: catalog.VersionSourcePublished}, srv.Client())
	if rel, err := r.Release(t.Context(), ""); err != nil || rel.Version != "20261218.0446" { // 9fa3232b1-rc's
		t.Errorf("got %+v, %v; want 9fa3232b1-rc's, 20261218.0446", rel, err)
	}
}
