package source

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"glx/internal/state"
)

// Release is the asset glx would install.
type Release struct {
	Tag, Version, AssetName, AssetURL string
	Size                              int64
	SHA256                            string // "" when the release publishes no checksum
}

// GitHub queries the GitHub releases API.
type GitHub struct {
	BaseURL, Token, Arch string
	Client               *http.Client
}

// NewGitHub returns a client for api.github.com using GITHUB_TOKEN if set.
func NewGitHub() GitHub {
	return GitHub{Token: os.Getenv("GITHUB_TOKEN")}
}

func (g GitHub) base() string {
	if g.BaseURL != "" {
		return strings.TrimSuffix(g.BaseURL, "/")
	}
	return "https://api.github.com"
}

func (g GitHub) arch() string {
	if g.Arch != "" {
		return g.Arch
	}
	switch runtime.GOARCH {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "aarch64"
	}
	return runtime.GOARCH
}

func (g GitHub) client() *http.Client {
	if g.Client != nil {
		return g.Client
	}
	return &http.Client{Timeout: 15 * time.Second}
}

type ghRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

// Latest returns the release asset to install for src.
func (g GitHub) Latest(ctx context.Context, src state.Source) (Release, error) {
	endpoint := g.base() + "/repos/" + src.Repo + "/releases/latest"
	if src.Release != "" && src.Release != "latest" {
		endpoint = g.base() + "/repos/" + src.Repo + "/releases/tags/" + url.PathEscape(src.Release)
	}
	var rel ghRelease
	if err := g.getJSON(ctx, endpoint, src.Repo, &rel); err != nil {
		return Release{}, err
	}
	names := make([]string, len(rel.Assets))
	for i, a := range rel.Assets {
		names[i] = a.Name
	}
	name, err := SelectAsset(names, src.Asset, g.arch())
	if err != nil {
		return Release{}, fmt.Errorf("%s %s: %w", src.Repo, rel.TagName, err)
	}
	out := Release{Tag: rel.TagName, Version: strings.TrimPrefix(rel.TagName, "v"), AssetName: name}
	for _, a := range rel.Assets {
		if a.Name == name {
			out.AssetURL, out.Size = a.URL, a.Size
		}
	}
	for _, a := range rel.Assets {
		if a.Name == name+".sha256" || strings.HasPrefix(a.Name, "SHA256SUMS") {
			if sum, err := g.checksum(ctx, a.URL, name, a.Name == name+".sha256"); err == nil && sum != "" {
				out.SHA256 = sum
				break
			}
		}
	}
	return out, nil
}

func (g GitHub) request(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "glx")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	return g.client().Do(req)
}

func (g GitHub) getJSON(ctx context.Context, u, repo string, v any) error {
	resp, err := g.request(ctx, u)
	if err != nil {
		return fmt.Errorf("%s: %w", repo, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0",
		resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("%s: GitHub API rate limit reached; set GITHUB_TOKEN to raise it", repo)
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%s: repository or release not found on GitHub", repo)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("%s: GitHub API returned %s", repo, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(v)
}

// checksum reads a sha256sum-style file and returns the hash for name.
func (g GitHub) checksum(ctx context.Context, u, name string, single bool) (string, error) {
	resp, err := g.request(ctx, u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum: %s", resp.Status)
	}
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		switch {
		case single && len(f) >= 1 && (len(f) == 1 || strings.TrimPrefix(f[1], "*") == name):
			return f[0], nil // <asset>.sha256 holding only the hash
		case len(f) >= 2 && strings.TrimPrefix(f[1], "*") == name:
			return f[0], nil
		}
	}
	return "", sc.Err()
}
