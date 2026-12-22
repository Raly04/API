package source

import (
	"errors"
	"strings"
	"testing"

	"glx/internal/state"
)

func TestParseUpdateInfo(t *testing.T) {
	s, err := ParseUpdateInfo("gh-releases-zsync|mfat|sshpilot|latest|sshpilot-*-linux-x86_64.AppImage.zsync")
	if err != nil {
		t.Fatal(err)
	}
	want := state.Source{Type: "github", Repo: "mfat/sshpilot", Asset: "sshpilot-*-linux-x86_64.AppImage", Release: "latest", Origin: "embedded"}
	if *s != want {
		t.Fatalf("got %+v", *s)
	}
	if _, err := ParseUpdateInfo("zsync|https://example.com/x.zsync"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("zsync: err = %v", err)
	}
	if s, err := ParseUpdateInfo(""); s != nil || err != nil {
		t.Fatalf("empty: %v %v", s, err)
	}
	if _, err := ParseUpdateInfo("gh-releases-zsync|mfat|sshpilot"); err == nil {
		t.Fatal("short: expected error")
	}
}

func TestParseSpec(t *testing.T) {
	s, err := ParseSpec("github:a/b")
	if err != nil || *s != (state.Source{Type: "github", Repo: "a/b", Release: "latest", Origin: "user"}) {
		t.Fatalf("got %+v %v", s, err)
	}
	s, err = ParseSpec("github:a/b#*.AppImage")
	if err != nil || s.Asset != "*.AppImage" || s.Repo != "a/b" {
		t.Fatalf("got %+v %v", s, err)
	}
	for _, bad := range []string{"gitlab:a/b", "github:a", "github:/b", "a/b", "github:a/b/c"} {
		if _, err := ParseSpec(bad); err == nil {
			t.Errorf("ParseSpec(%q): expected error", bad)
		}
	}
}

func TestSelectAsset(t *testing.T) {
	names := []string{"app-1.0-x86_64.AppImage", "app-1.0-aarch64.AppImage", "app-1.0-x86_64.AppImage.zsync", "SHA256SUMS"}
	if n, err := SelectAsset(names, "app-*-aarch64.AppImage", "x86_64"); err != nil || n != "app-1.0-aarch64.AppImage" {
		t.Fatalf("pattern: %q %v", n, err)
	}
	if n, err := SelectAsset(names, "", "x86_64"); err != nil || n != "app-1.0-x86_64.AppImage" {
		t.Fatalf("default: %q %v", n, err)
	}
	two := []string{"a-x86_64.AppImage", "b-x86_64.AppImage"}
	_, err := SelectAsset(two, "", "x86_64")
	if err == nil || !strings.Contains(err.Error(), "a-x86_64.AppImage") || !strings.Contains(err.Error(), "b-x86_64.AppImage") || !strings.Contains(err.Error(), "#") {
		t.Fatalf("ambiguous: %v", err)
	}
	if _, err := SelectAsset(names, "nomatch*", "x86_64"); err == nil {
		t.Fatal("no match: expected error")
	}
}

func TestNewer(t *testing.T) {
	cases := []struct {
		installed, latest string
		want              bool
	}{
		{"1.2.22", "1.3.0", true},
		{"1.10.0", "1.9.0", false},
		{"1.2.22", "1.2.22", false},
		{"2024-05", "2024-06", true},
		{"same", "same", false},
		{"", "1.0.0", true},
		{"4.6.2", "v4.6.3", true},
	}
	for _, c := range cases {
		if got := Newer(c.installed, c.latest); got != c.want {
			t.Errorf("Newer(%q,%q) = %v", c.installed, c.latest, got)
		}
	}
}
