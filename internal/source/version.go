package source

import (
	"strings"

	"golang.org/x/mod/semver"
)

// Newer reports whether latest should replace installed: semver comparison
// when both parse, otherwise any difference counts. Unknown installed → true.
func Newer(installed, latest string) bool {
	if installed == "" {
		return true
	}
	a, b := "v"+strings.TrimPrefix(installed, "v"), "v"+strings.TrimPrefix(latest, "v")
	if semver.IsValid(a) && semver.IsValid(b) {
		return semver.Compare(a, b) < 0
	}
	return strings.TrimPrefix(installed, "v") != strings.TrimPrefix(latest, "v")
}
