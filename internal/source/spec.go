// Package source finds new releases of AppImages (GitHub releases).
package source

import (
	"errors"
	"fmt"
	"path"
	"strings"

	"glx/internal/state"
)

// ErrUnsupported is returned for update-information transports glx does not handle.
var ErrUnsupported = errors.New("unsupported update information")

// ParseUpdateInfo parses an AppImage .upd_info string. Only
// gh-releases-zsync|owner|repo|tag|pattern is supported. "" gives nil, nil.
func ParseUpdateInfo(s string) (*state.Source, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, "|")
	if parts[0] != "gh-releases-zsync" {
		return nil, fmt.Errorf("%w: %q", ErrUnsupported, parts[0])
	}
	if len(parts) != 5 || parts[1] == "" || parts[2] == "" {
		return nil, fmt.Errorf("malformed update information %q", s)
	}
	release := parts[3]
	if release == "" {
		release = "latest"
	}
	return &state.Source{
		Type:    "github",
		Repo:    parts[1] + "/" + parts[2],
		Asset:   strings.TrimSuffix(parts[4], ".zsync"),
		Release: release,
		Origin:  "embedded",
	}, nil
}

// ParseSpec parses a user source: github:owner/repo[#pattern].
func ParseSpec(spec string) (*state.Source, error) {
	rest, ok := strings.CutPrefix(spec, "github:")
	if !ok {
		return nil, fmt.Errorf("invalid source %q: expected github:owner/repo[#pattern]", spec)
	}
	repo, pattern, _ := strings.Cut(rest, "#")
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return nil, fmt.Errorf("invalid source %q: expected github:owner/repo[#pattern]", spec)
	}
	if pattern != "" {
		if _, err := path.Match(pattern, ""); err != nil {
			return nil, fmt.Errorf("invalid pattern %q: %w", pattern, err)
		}
	}
	return &state.Source{Type: "github", Repo: repo, Asset: pattern, Release: "latest", Origin: "user"}, nil
}

// SelectAsset picks the release asset matching pattern, or with no pattern
// the single *.AppImage asset whose name contains arch.
func SelectAsset(names []string, pattern, arch string) (string, error) {
	var hits []string
	for _, n := range names {
		if pattern != "" {
			if ok, _ := path.Match(pattern, n); ok {
				hits = append(hits, n)
			}
		} else if strings.HasSuffix(n, ".AppImage") && strings.Contains(n, arch) {
			hits = append(hits, n)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return "", fmt.Errorf("no release asset matches %q among: %s", describe(pattern, arch), strings.Join(names, ", "))
	default:
		return "", fmt.Errorf("several release assets match (%s); choose one with github:owner/repo#pattern", strings.Join(hits, ", "))
	}
}

func describe(pattern, arch string) string {
	if pattern != "" {
		return pattern
	}
	return "*" + arch + "*.AppImage"
}
