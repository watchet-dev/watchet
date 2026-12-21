package s3_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/s3"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
)

// AWS's published examples ("Signature Calculations for the Authorization Header: Transferring Payload in a Single
// Chunk"), bucket examplebucket in us-east-1 at 20130524T000000Z.
func TestS14_S3_1_SignatureMatchesAWSExamples(t *testing.T) {
	creds := s3.Credentials{AccessKeyID: "AKIAIOSFODNN7EXAMPLE", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", Region: "us-east-1"}
	at := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, url, rng, signature string
	}{
		{"get object", "https://examplebucket.s3.amazonaws.com/test.txt", "bytes=0-9", "f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"},
		{"list objects", "https://examplebucket.s3.amazonaws.com/?max-keys=2&prefix=J", "", "34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"},
		{"bucket lifecycle", "https://examplebucket.s3.amazonaws.com/?lifecycle", "", "fea454ca298b7da1c68078a5d1bdbfbbe0d65c699e0f91ac7a200a0136783543"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := http.NewRequest(http.MethodGet, tc.url, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.rng != "" {
				r.Header.Set("Range", tc.rng)
			}
			s3.Sign(r, creds, s3.PayloadHash(nil), at)
			if got := r.Header.Get("Authorization"); !strings.HasSuffix(got, "Signature="+tc.signature) {
				t.Fatalf("authorization = %s", got)
			}
		})
	}
}

func TestS14_S3_2_KeysAreEscapedPerSegment(t *testing.T) {
	if got := s3.EscapeKey("a b/c$d/~e_f.g-h"); got != "a%20b/c%24d/~e_f.g-h" {
		t.Fatalf("escaped = %s", got)
	}
	server := s3test.New(clock.Real().Now)
	defer server.Close()
	server.AddBucket("bucket", "", nil)
	c := client(t, server, "bucket")
	put(t, c, "odd key/with $pecial+chars", "x")
	if _, err := c.Head(t.Context(), "odd key/with $pecial+chars", ""); err != nil {
		t.Fatal(err)
	}
}

func client(t *testing.T, server *s3test.Server, bucket string) *s3.Client {
	t.Helper()
	c, err := s3.New(server.Config(bucket), server.Client(), server.Now)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func digests(data string) s3.PutOptions {
	sum := sha256.Sum256([]byte(data))
	md5 := s3.NewMD5()
	md5.Write([]byte(data))
	return s3.PutOptions{SHA256: sum[:], MD5: md5.Sum(nil)}
}

func put(t *testing.T, c *s3.Client, key, data string) string {
	t.Helper()
	version, err := c.Put(t.Context(), key, strings.NewReader(data), int64(len(data)), digests(data))
	if err != nil {
		t.Fatal(err)
	}
	return version
}

func TestS14_S3_3_S14_S3_4_S14_S3_5_ObjectOperations(t *testing.T) {
	fake := clock.NewFake(time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC))
	server := s3test.New(fake.Now)
	defer server.Close()
	server.PageSize = 2
	server.AddBucket("versioned", "Enabled", &s3.LockConfig{Enabled: true})
	c := client(t, server, "versioned")
	ctx := t.Context()

	opt := digests("hello world")
	opt.Metadata = map[string]string{"watchet-received": "123"}
	opt.Lock = &s3.Lock{Mode: "GOVERNANCE", Until: fake.Now().Add(time.Hour)}
	first, err := c.Put(ctx, "repo/data/ab/one", strings.NewReader("hello world"), 11, opt)
	if err != nil || first == "" {
		t.Fatalf("put: %q %v", first, err)
	}
	object, err := c.Head(ctx, "repo/data/ab/one", "")
	if err != nil || object.Size != 11 || object.Metadata["watchet-received"] != "123" || object.VersionID != first ||
		!object.LastModified.Equal(fake.Now().Truncate(time.Second)) {
		t.Fatalf("head = %+v, %v", object, err)
	}
	body, object, err := c.Get(ctx, "repo/data/ab/one", "", 6, 5)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(body)
	body.Close()
	if string(data) != "world" || object.Size != 11 {
		t.Fatalf("range = %q size %d", data, object.Size)
	}

	t.Run("a bad checksum is refused", func(t *testing.T) {
		bad := digests("other")
		_, err := c.Put(ctx, "repo/bad", strings.NewReader("hello"), 5, bad)
		if s3.StatusOf(err) != http.StatusBadRequest {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("missing keys are ErrNotFound", func(t *testing.T) {
		if _, err := c.Head(ctx, "repo/missing", ""); !errors.Is(err, s3.ErrNotFound) {
			t.Fatalf("head err = %v", err)
		}
		if _, _, err := c.Get(ctx, "repo/missing", "", 0, -1); !errors.Is(err, s3.ErrNotFound) {
			t.Fatalf("get err = %v", err)
		}
	})
	t.Run("a wrong secret is refused and not echoed", func(t *testing.T) {
		cfg := server.Config("versioned")
		cfg.SecretAccessKey = "wrong-secret-value"
		bad, err := s3.New(cfg, server.Client(), fake.Now)
		if err != nil {
			t.Fatal(err)
		}
		_, err = bad.Head(ctx, "repo/data/ab/one", "")
		if s3.StatusOf(err) != http.StatusForbidden || strings.Contains(err.Error(), "wrong-secret-value") {
			t.Fatalf("err = %v", err)
		}
	})

	for _, key := range []string{"repo/data/ab/two", "repo/index/three", "repo/keys/four"} {
		put(t, c, key, key)
	}
	fake.Advance(time.Minute)
	if err := c.Delete(ctx, "repo/index/three", ""); err != nil {
		t.Fatal(err)
	}
	var listed []string
	if err := c.List(ctx, "repo/", func(item s3.Listed) error {
		listed = append(listed, item.Key)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(listed, ",") != "repo/data/ab/one,repo/data/ab/two,repo/keys/four" {
		t.Fatalf("listed = %v", listed)
	}
	var versions []string
	if err := c.ListVersions(ctx, "repo/", func(v s3.Version) error {
		kind := "v"
		if v.DeleteMarker {
			kind = "m"
		}
		if v.Latest {
			kind += "*"
		}
		versions = append(versions, v.Key+":"+kind)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(versions, ",") != "repo/data/ab/one:v*,repo/data/ab/two:v*,repo/index/three:m*,repo/index/three:v,repo/keys/four:v*" {
		t.Fatalf("versions = %v", versions)
	}

	t.Run("a locked version cannot be deleted, an extended lock holds", func(t *testing.T) {
		if err := c.Delete(ctx, "repo/data/ab/one", first); s3.StatusOf(err) != http.StatusForbidden {
			t.Fatalf("delete locked: %v", err)
		}
		if err := c.Retain(ctx, "repo/data/ab/one", first, s3.Lock{Mode: "GOVERNANCE", Until: fake.Now().Add(48 * time.Hour)}); err != nil {
			t.Fatal(err)
		}
		fake.Advance(2 * time.Hour)
		if err := c.Delete(ctx, "repo/data/ab/one", first); s3.StatusOf(err) != http.StatusForbidden {
			t.Fatalf("delete after extension: %v", err)
		}
	})
	t.Run("bucket configuration", func(t *testing.T) {
		status, err := c.Versioning(ctx)
		if err != nil || status != "Enabled" {
			t.Fatalf("versioning %q %v", status, err)
		}
		lock, err := c.ObjectLock(ctx)
		if err != nil || !lock.Enabled {
			t.Fatalf("lock %+v %v", lock, err)
		}
		server.AddBucket("plain", "", nil)
		plain := client(t, server, "plain")
		lock, err = plain.ObjectLock(ctx)
		if err != nil || lock.Enabled {
			t.Fatalf("plain lock %+v %v", lock, err)
		}
		status, err = plain.Versioning(ctx)
		if err != nil || status != "" {
			t.Fatalf("plain versioning %q %v", status, err)
		}
		put(t, plain, "k", "v")
		if err := plain.Delete(ctx, "k", ""); err != nil {
			t.Fatal(err)
		}
		if len(server.Versions("plain", "")) != 0 {
			t.Fatal("an unversioned delete left something")
		}
	})
}

func TestS14_S3_2_VirtualHostedAddressing(t *testing.T) {
	var host, path string
	server := s3test.New(clock.Real().Now)
	defer server.Close()
	h := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		host, path = r.Host, r.URL.EscapedPath()
		return &http.Response{StatusCode: 200, Header: http.Header{"Last-Modified": {"Mon, 02 Jan 2006 15:04:05 GMT"}}, Body: io.NopCloser(bytes.NewReader(nil)), Request: r}, nil
	})}
	cfg := server.Config("bucket")
	cfg.PathStyle = false
	c, err := s3.New(cfg, h, clock.Real().Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Head(t.Context(), "dir/key", ""); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(host, "bucket.") || path != "/dir/key" {
		t.Fatalf("host %s path %s", host, path)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestS14_LCK_4_LockedRefusals(t *testing.T) {
	for _, tc := range []struct {
		err    error
		locked bool
	}{
		{&s3.Error{Status: http.StatusForbidden, Code: "AccessDenied"}, true},
		{fmt.Errorf("delete: %w", &s3.Error{Status: http.StatusBadRequest, Code: "InvalidRequest"}), true},
		{&s3.Error{Status: http.StatusBadRequest, Code: "InvalidArgument"}, false},
		{&s3.Error{Status: http.StatusNotFound, Code: "NoSuchVersion"}, false},
		{errors.New("connection reset"), false},
	} {
		if got := s3.Locked(tc.err); got != tc.locked {
			t.Errorf("Locked(%v) = %t", tc.err, got)
		}
	}
}

// A ranged GET answered with the whole object, or with another range, is an error, not bytes from the wrong
// offset; from offset 0 a whole-object answer is cut to the length asked (S14-S3-3).
func TestS14_S3_3_RangeAnswersAreChecked(t *testing.T) {
	server := s3test.New(clock.Real().Now)
	defer server.Close()
	var status int
	var contentRange string
	h := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		header := http.Header{"Last-Modified": {"Mon, 02 Jan 2006 15:04:05 GMT"}}
		if contentRange != "" {
			header.Set("Content-Range", contentRange)
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader("0123456789")), Request: r}, nil
	})}
	c, err := s3.New(server.Config("bucket"), h, clock.Real().Now)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status        int
		contentRange  string
		offset, limit int64
		want          string
	}{
		{http.StatusOK, "", 2, 3, ""},
		{http.StatusPartialContent, "bytes 0-2/10", 2, 3, ""},
		{http.StatusPartialContent, "", 2, 3, ""},
		{http.StatusOK, "", 0, 4, "0123"},
		{http.StatusPartialContent, "bytes 2-4/10", 2, 3, "0123456789"},
	} {
		status, contentRange = tc.status, tc.contentRange
		body, _, err := c.Get(t.Context(), "key", "", tc.offset, tc.limit)
		if tc.want == "" {
			if err == nil {
				body.Close()
				t.Fatalf("%d %q from %d: no error", tc.status, tc.contentRange, tc.offset)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%d %q from %d: %v", tc.status, tc.contentRange, tc.offset, err)
		}
		data, err := io.ReadAll(body)
		body.Close()
		if err != nil || string(data) != tc.want {
			t.Fatalf("%d %q from %d = %q, %v", tc.status, tc.contentRange, tc.offset, data, err)
		}
	}
}
