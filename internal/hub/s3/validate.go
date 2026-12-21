package s3

import (
	"net/url"
	"strings"
)

// Validation rules of a bucket's settings, shared by the hub bucket's variables and a workspace's own bucket
// (S14-CFG-1, S14-TGT-1). Each returns false for a value the rules reject.

// ValidEndpoint accepts an http or https URL with a host and nothing else.
func ValidEndpoint(value string, allowHTTP bool) bool {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return false
	}
	return u.Scheme == "https" || allowHTTP && u.Scheme == "http"
}

// ValidRegion accepts whatever the provider calls its region (us-east-1, auto, fr-par): 1–64 printable ASCII
// characters without a "/", the separator of the signature's credential scope.
func ValidRegion(value string) bool {
	return Printable(value, 64) && !strings.Contains(value, "/")
}

// ValidBucket follows the S3 bucket naming rules: 3–63 of [a-z0-9.-], starting and ending with a letter or digit,
// no "..", and not an IPv4 address.
func ValidBucket(value string) bool {
	if len(value) < 3 || len(value) > 63 || strings.Trim(value, "abcdefghijklmnopqrstuvwxyz0123456789.-") != "" ||
		strings.Contains(value, "..") {
		return false
	}
	edge := func(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }
	if !edge(value[0]) || !edge(value[len(value)-1]) {
		return false
	}
	return strings.Trim(value, "0123456789.") != "" || strings.Count(value, ".") != 3
}

// CleanPrefix checks a key prefix (up to 256 bytes, no leading "/", no "." or ".." segment) and returns it with a
// trailing "/", or "" for an empty prefix.
func CleanPrefix(value string) (string, bool) {
	value = strings.TrimSuffix(value, "/")
	if value == "" {
		return "", true
	}
	if len(value) > 256 || strings.HasPrefix(value, "/") || !Printable(value, 256) {
		return "", false
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", false
		}
	}
	return value + "/", true
}

// Printable accepts 1–max printable ASCII characters.
func Printable(value string, maxLen int) bool {
	if len(value) < 1 || len(value) > maxLen {
		return false
	}
	for _, c := range []byte(value) {
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}
