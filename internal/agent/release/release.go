// Package release compares stable Linux agent versions.
package release

import (
	"regexp"
	"strconv"
)

var stable = regexp.MustCompile(`^v?(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)

func Stable(v string) bool { return stable.MatchString(v) }

func Newer(target, current string) bool {
	a, b := stable.FindStringSubmatch(target), stable.FindStringSubmatch(current)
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
