// Package release compares stable Linux agent versions and names the repository that publishes them.
package release

import (
	"regexp"
	"strconv"
)

// Repository publishes the agent releases. It is compiled in, so a hub cannot redirect agent downloads or name
// another install script.
const Repository = "https://github.com/watchet-dev/watchet"

var (
	stable = regexp.MustCompile(`^v?(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
	// A build after a tag, as git describe names it: the tag, commits since it, and the commit.
	afterTag = regexp.MustCompile(`^v?(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(?:-[1-9][0-9]*-g[0-9a-f]{4,40})?$`)
)

func Stable(v string) bool { return stable.MatchString(v) }

// Base returns the release a build belongs to: the version of a release, the tag of a build after it (as git
// describe names it), "" for a build without a tag (dev, main).
func Base(v string) string {
	m := afterTag.FindStringSubmatch(v)
	if m == nil {
		return ""
	}
	return m[1] + "." + m[2] + "." + m[3]
}

// Newer reports whether the stable target is a later release than current. A current build after a tag counts
// as newer than that tag and older than the next one; builds without a tag (dev, main) are never updated.
func Newer(target, current string) bool {
	a, b := stable.FindStringSubmatch(target), afterTag.FindStringSubmatch(current)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}
