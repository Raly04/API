package source

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"glx/internal/state"
)

func ghServer(t *testing.T, h http.HandlerFunc) GitHub {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return GitHub{BaseURL: srv.URL, Arch: "x86_64", Client: srv.Client()}
}

func TestLatest(t *testing.T) {
	var gotPath, gotAuth string
	var base string
	g := ghServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		fmt.Fprintf(w, `{"tag_name":"v1.3.0","assets":[
			{"name":"emdash-1.3.0-x86_64.AppImage","browser_download_url":"%s/dl/e","size":1234},
			{"name":"emdash-1.3.0-arm64.dmg","browser_download_url":"%s/dl/d","size":1}]}`, base, base)
	})
	base = g.BaseURL
	g.Token = "tok"
	rel, err := g.Latest(context.Background(), state.Source{Type: "github", Repo: "o/emdash", Release: "latest"})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/repos/o/emdash/releases/latest" || gotAuth != "Bearer tok" {
		t.Errorf("path=%q auth=%q", gotPath, gotAuth)
	}
	want := Release{Tag: "v1.3.0", Version: "1.3.0", AssetName: "emdash-1.3.0-x86_64.AppImage", AssetURL: base + "/dl/e", Size: 1234}
	if rel != want {
		t.Errorf("got %+v", rel)
	}
}

func TestLatestTag(t *testing.T) {
	var gotPath string
	g := ghServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		fmt.Fprint(w, `{"tag_name":"continuous","assets":[{"name":"a-x86_64.AppImage","browser_download_url":"u","size":1}]}`)
	})
	if _, err := g.Latest(context.Background(), state.Source{Repo: "o/r", Release: "continuous"}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/repos/o/r/releases/tags/continuous" {
		t.Errorf("path = %q", gotPath)
	}
}

func TestLatestSHA256(t *testing.T) {
	var base string
	g := ghServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dl/sums" {
			fmt.Fprint(w, "deadbeef  other.AppImage\ncafe01  app-x86_64.AppImage\n")
			return
		}
		fmt.Fprintf(w, `{"tag_name":"1.0","assets":[
			{"name":"app-x86_64.AppImage","browser_download_url":"%s/dl/a","size":5},
			{"name":"SHA256SUMS","browser_download_url":"%s/dl/sums","size":5}]}`, base, base)
	})
	base = g.BaseURL
	rel, err := g.Latest(context.Background(), state.Source{Repo: "o/r", Release: "latest"})
	if err != nil || rel.SHA256 != "cafe01" {
		t.Fatalf("rel=%+v err=%v", rel, err)
	}
}

func TestLatestRateLimited(t *testing.T) {
	g := ghServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
	})
	_, err := g.Latest(context.Background(), state.Source{Repo: "o/r", Release: "latest"})
	if err == nil || !strings.Contains(err.Error(), "rate limit") || !strings.Contains(err.Error(), "GITHUB_TOKEN") {
		t.Fatalf("err = %v", err)
	}
}

func TestLatestNotFound(t *testing.T) {
	g := ghServer(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	_, err := g.Latest(context.Background(), state.Source{Repo: "o/r", Release: "latest"})
	if err == nil || !strings.Contains(err.Error(), "o/r") {
		t.Fatalf("err = %v", err)
	}
}
