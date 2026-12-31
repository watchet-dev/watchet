package s3

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Lock is an Object Lock retention: mode GOVERNANCE or COMPLIANCE and the retain-until time.
type Lock struct {
	Mode  string
	Until time.Time
}

// PutOptions describe one PutObject. SHA256 and MD5 are the body's digests (S14-STO-2); Metadata keys are sent as
// x-amz-meta-<key>.
type PutOptions struct {
	SHA256, MD5 []byte
	Metadata    map[string]string
	Lock        *Lock
}

// Object is what HeadObject and GetObject report.
type Object struct {
	Size         int64
	LastModified time.Time
	VersionID    string
	Metadata     map[string]string
	// LockedUntil is the end of the object's own retention; zero without one, or when the key may not read it.
	LockedUntil time.Time
}

// Put stores body (size bytes) under key and returns the version id when the bucket keeps versions.
func (c *Client) Put(ctx context.Context, key string, body io.Reader, size int64, opt PutOptions) (string, error) {
	if len(opt.SHA256) != 32 || len(opt.MD5) != 16 {
		return "", errors.New("s3: put needs the body's SHA-256 and MD5")
	}
	header := http.Header{}
	header.Set("Content-Md5", base64.StdEncoding.EncodeToString(opt.MD5))
	header.Set("Content-Type", "application/octet-stream")
	for name, value := range opt.Metadata {
		header.Set("X-Amz-Meta-"+name, value)
	}
	if opt.Lock != nil {
		header.Set("X-Amz-Object-Lock-Mode", opt.Lock.Mode)
		header.Set("X-Amz-Object-Lock-Retain-Until-Date", opt.Lock.Until.UTC().Format(time.RFC3339))
	}
	headers, err := c.call(ctx, request{
		method: http.MethodPut, key: key, header: header, body: body, size: size, payload: hex.EncodeToString(opt.SHA256),
	}, nil)
	if err != nil {
		return "", err
	}
	return headers.Get("X-Amz-Version-Id"), nil
}

// Head reads an object's size, time, version and metadata; version "" is the current one.
func (c *Client) Head(ctx context.Context, key, version string) (Object, error) {
	resp, err := c.do(ctx, request{method: http.MethodHead, key: key, query: versionQuery(version)})
	if err != nil {
		return Object{}, err
	}
	if err := resp.Body.Close(); err != nil {
		return Object{}, err
	}
	return objectOf(resp)
}

// Get streams an object from offset; length < 0 reads to the end. The caller closes the body.
func (c *Client) Get(ctx context.Context, key, version string, offset, length int64) (io.ReadCloser, Object, error) {
	header := http.Header{}
	if offset > 0 || length >= 0 {
		end := ""
		if length >= 0 {
			end = strconv.FormatInt(offset+length-1, 10)
		}
		header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-"+end)
	}
	resp, err := c.do(ctx, request{method: http.MethodGet, key: key, query: versionQuery(version), header: header})
	if err != nil {
		return nil, Object{}, err
	}
	object, err := objectOf(resp)
	if err != nil {
		return nil, Object{}, errors.Join(err, resp.Body.Close())
	}
	switch {
	case resp.StatusCode == http.StatusPartialContent:
		start, total, ok := contentRange(resp.Header.Get("Content-Range"))
		if !ok || start != offset {
			return nil, Object{}, errors.Join(fmt.Errorf("s3: range answer %q for offset %d", resp.Header.Get("Content-Range"), offset),
				resp.Body.Close())
		}
		object.Size = total
	case header.Get("Range") != "" && offset > 0:
		// A server that ignores Range sends the object from its start.
		return nil, Object{}, errors.Join(fmt.Errorf("s3: whole object for a range from offset %d", offset), resp.Body.Close())
	case header.Get("Range") != "":
		return struct {
			io.Reader
			io.Closer
		}{io.LimitReader(resp.Body, length), resp.Body}, object, nil
	}
	return resp.Body, object, nil
}

// contentRange reads "bytes <start>-<end>/<total>"; total is -1 when unknown ("*").
func contentRange(value string) (start, total int64, ok bool) {
	spec, ok := strings.CutPrefix(value, "bytes ")
	if !ok {
		return 0, 0, false
	}
	span, size, ok := strings.Cut(spec, "/")
	from, _, found := strings.Cut(span, "-")
	if !ok || !found {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(from, 10, 64)
	if err != nil {
		return 0, 0, false
	}
	total = -1
	if size != "*" {
		if total, err = strconv.ParseInt(size, 10, 64); err != nil {
			return 0, 0, false
		}
	}
	return start, total, true
}

// Delete removes a key (a delete marker in a versioned bucket) or, with a version, that version for good.
func (c *Client) Delete(ctx context.Context, key, version string) error {
	_, err := c.call(ctx, request{method: http.MethodDelete, key: key, query: versionQuery(version)}, nil)
	return err
}

func versionQuery(version string) url.Values {
	if version == "" {
		return nil
	}
	return url.Values{"versionId": {version}}
}

func objectOf(resp *http.Response) (Object, error) {
	modified, err := http.ParseTime(resp.Header.Get("Last-Modified"))
	if err != nil {
		return Object{}, errors.New("s3: answer without Last-Modified")
	}
	object := Object{Size: resp.ContentLength, LastModified: modified, VersionID: resp.Header.Get("X-Amz-Version-Id")}
	if until, err := time.Parse(time.RFC3339, resp.Header.Get("X-Amz-Object-Lock-Retain-Until-Date")); err == nil {
		object.LockedUntil = until
	}
	for name, values := range resp.Header {
		if key, ok := strings.CutPrefix(strings.ToLower(name), "x-amz-meta-"); ok && len(values) > 0 {
			if object.Metadata == nil {
				object.Metadata = make(map[string]string)
			}
			object.Metadata[key] = values[0]
		}
	}
	return object, nil
}
