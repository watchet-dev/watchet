// Package s3 is the hub's own client for the subset of the S3 API that backup storage needs (S14-S3-*). It signs
// with Signature Version 4 and uses only the standard library.
package s3

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxAnswer bounds every XML answer but a listing page: errors and bucket settings take a kilobyte or two
// (S14-S3-4).
const maxAnswer = 64 << 10

// ErrNotFound is a missing key, version or bucket configuration.
var ErrNotFound = errors.New("s3: not found")

// Error is a non-2xx answer: the HTTP status and the S3 error code (S14-S3-4).
type Error struct {
	Status int
	Code   string
}

func (e *Error) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("s3: HTTP %d", e.Status)
	}
	return fmt.Sprintf("s3: HTTP %d %s", e.Status, e.Code)
}

func (e *Error) Is(target error) bool {
	return target == ErrNotFound && (e.Status == http.StatusNotFound || e.Code == "NoSuchKey" || e.Code == "NoSuchVersion")
}

// StatusOf is the HTTP status of an S3 error, 0 for any other error.
func StatusOf(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// Locked reports a delete of a version refused under Object Lock: 403 on AWS, 400 InvalidRequest on MinIO.
func Locked(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Status == http.StatusForbidden || e.Status == http.StatusBadRequest && e.Code == "InvalidRequest")
}

// Config names a bucket and its credentials.
type Config struct {
	Endpoint        string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	PathStyle       bool
}

// Client talks to one bucket through an HTTP client the caller chooses (the hub's or a workspace's egress).
type Client struct {
	endpoint  *url.URL
	bucket    string
	pathStyle bool
	creds     Credentials
	http      *http.Client
	now       func() time.Time
	maxPages  int // of one listing; 0 is no limit
}

// New validates the endpoint. now gives the signing time.
func New(cfg Config, h *http.Client, now func() time.Time) (*Client, error) {
	endpoint, err := url.Parse(cfg.Endpoint)
	if err != nil || endpoint.Scheme != "https" && endpoint.Scheme != "http" || endpoint.Host == "" ||
		endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || strings.Trim(endpoint.Path, "/") != "" {
		return nil, errors.New("s3: invalid endpoint")
	}
	if cfg.Bucket == "" || cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" || cfg.Region == "" {
		return nil, errors.New("s3: bucket, region and keys are required")
	}
	endpoint.Path = ""
	return &Client{
		endpoint: endpoint, bucket: cfg.Bucket, pathStyle: cfg.PathStyle, http: h, now: now,
		creds: Credentials{AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey, Region: cfg.Region},
	}, nil
}

type request struct {
	method  string
	key     string
	query   url.Values
	header  http.Header
	body    io.Reader
	size    int64
	payload string
}

func (c *Client) url(key string, query url.Values) *url.URL {
	u := *c.endpoint
	path := "/" + EscapeKey(key)
	if c.pathStyle {
		path = "/" + Escape(c.bucket) + path
	} else {
		u.Host = c.bucket + "." + u.Host
	}
	u.RawPath = path
	u.Path, _ = url.PathUnescape(path)
	u.RawQuery = canonicalQuery(query)
	return &u
}

func (c *Client) do(ctx context.Context, req request) (*http.Response, error) {
	body := req.body
	if body == nil {
		body = http.NoBody
	}
	r, err := http.NewRequestWithContext(ctx, req.method, c.url(req.key, req.query).String(), body)
	if err != nil {
		return nil, err
	}
	r.ContentLength = req.size
	if req.body == nil {
		r.Body, r.GetBody = http.NoBody, func() (io.ReadCloser, error) { return http.NoBody, nil }
	}
	for name, values := range req.header {
		r.Header[name] = values
	}
	r.Header.Set("Accept-Encoding", "identity")
	payload := req.payload
	if payload == "" {
		payload = emptySHA256
	}
	Sign(r, c.creds, payload, c.now())
	resp, err := c.http.Do(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 == 2 {
		return resp, nil
	}
	defer resp.Body.Close()
	failure := &Error{Status: resp.StatusCode}
	if req.method != http.MethodHead {
		var answer struct {
			Code string `xml:"Code"`
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
		if xml.Unmarshal(data, &answer) == nil {
			failure.Code = answer.Code
		}
	}
	return nil, failure
}

// call performs a request whose small XML answer is decoded into into (nil discards it).
func (c *Client) call(ctx context.Context, req request, into any) (http.Header, error) {
	resp, err := c.do(ctx, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxAnswer {
		return nil, errAnswerTooLarge
	}
	if into != nil {
		if err := xml.Unmarshal(data, into); err != nil {
			return nil, fmt.Errorf("s3: invalid answer: %w", err)
		}
	}
	return resp.Header, nil
}

func xmlBody(v any) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	if err := xml.NewEncoder(&b).Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// WithMaxPages is the client with a limit on the pages of one listing; a longer listing is an error.
func (c *Client) WithMaxPages(n int) *Client {
	limited := *c
	limited.maxPages = n
	return &limited
}
