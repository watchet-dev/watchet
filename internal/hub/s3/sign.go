package s3

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	algorithm    = "AWS4-HMAC-SHA256"
	amzDate      = "20060102T150405Z"
	shortDate    = "20060102"
	emptySHA256  = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	headerSHA256 = "X-Amz-Content-Sha256"
)

// Credentials sign requests for one region.
type Credentials struct {
	AccessKeyID, SecretAccessKey, Region string
}

// Sign adds the Signature Version 4 headers to r. payload is the hex SHA-256 of the body; r.Host is signed as the
// host header. Signed are host, content-md5, range and every x-amz-* header (S14-S3-1).
func Sign(r *http.Request, c Credentials, payload string, at time.Time) {
	at = at.UTC()
	r.Header.Set("X-Amz-Date", at.Format(amzDate))
	r.Header.Set(headerSHA256, payload)
	scope := at.Format(shortDate) + "/" + c.Region + "/s3/aws4_request"
	names, canonical := canonicalHeaders(r)
	request := strings.Join([]string{
		r.Method, canonicalPath(r.URL), canonicalQuery(r.URL.Query()), canonical, names, payload,
	}, "\n")
	digest := sha256.Sum256([]byte(request))
	toSign := algorithm + "\n" + at.Format(amzDate) + "\n" + scope + "\n" + hex.EncodeToString(digest[:])
	key := mac([]byte("AWS4"+c.SecretAccessKey), at.Format(shortDate))
	for _, part := range []string{c.Region, "s3", "aws4_request"} {
		key = mac(key, part)
	}
	signature := hex.EncodeToString(mac(key, toSign))
	r.Header.Set("Authorization", algorithm+" Credential="+c.AccessKeyID+"/"+scope+", SignedHeaders="+names+", Signature="+signature)
}

func mac(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

func canonicalHeaders(r *http.Request) (string, string) {
	values := map[string]string{"host": r.Host}
	if r.Host == "" {
		values["host"] = r.URL.Host
	}
	for name, list := range r.Header {
		lower := strings.ToLower(name)
		if lower == "content-md5" || lower == "range" || strings.HasPrefix(lower, "x-amz-") {
			trimmed := make([]string, len(list))
			for i, v := range list {
				trimmed[i] = strings.Join(strings.Fields(v), " ")
			}
			values[lower] = strings.Join(trimmed, ",")
		}
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	var b strings.Builder
	for _, name := range names {
		b.WriteString(name + ":" + values[name] + "\n")
	}
	return strings.Join(names, ";"), b.String()
}

func canonicalPath(u *url.URL) string {
	if path := u.EscapedPath(); path != "" {
		return path
	}
	return "/"
}

func canonicalQuery(query url.Values) string {
	keys := make([]string, 0, len(query))
	for key := range query {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var parts []string
	for _, key := range keys {
		values := slices.Clone(query[key])
		slices.Sort(values)
		for _, value := range values {
			parts = append(parts, Escape(key)+"="+Escape(value))
		}
	}
	return strings.Join(parts, "&")
}

// Escape percent-encodes everything but RFC 3986 unreserved characters, as Signature Version 4 requires.
func Escape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteString(strings.ToUpper(hex.EncodeToString([]byte{c})))
	}
	return b.String()
}

// EscapeKey escapes each segment of an object key and keeps the slashes (S14-S3-2).
func EscapeKey(key string) string {
	segments := strings.Split(key, "/")
	for i, segment := range segments {
		segments[i] = Escape(segment)
	}
	return strings.Join(segments, "/")
}

// PayloadHash is the hex SHA-256 of a body held in memory.
func PayloadHash(body []byte) string {
	if len(body) == 0 {
		return emptySHA256
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// Verify recomputes the signature of a request signed by Sign; the test server uses it.
func Verify(r *http.Request, c Credentials) bool {
	auth := r.Header.Get("Authorization")
	at, err := time.Parse(amzDate, r.Header.Get("X-Amz-Date"))
	if err != nil || !strings.HasPrefix(auth, algorithm+" Credential="+c.AccessKeyID+"/") {
		return false
	}
	clone := r.Clone(r.Context())
	clone.Header.Del("Authorization")
	Sign(clone, c, r.Header.Get(headerSHA256), at)
	return hmac.Equal([]byte(clone.Header.Get("Authorization")), []byte(auth))
}
