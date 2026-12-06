// Package errtracktest builds and sends reports to an isolated test hub.
package errtracktest

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Client is safe for concurrent requests when its fields are left unchanged.
type Client struct {
	HTTP    *http.Client
	Hub     string
	Project int64
	Key     string
}

// Options selects the SDK transport settings.
type Options struct {
	KeySource   string
	Encoding    string
	Origin      string
	ContentType string
}

// Result is a single complete HTTP sample.
type Result struct {
	Status     int
	RetryAfter string
	Latency    time.Duration
	Header     http.Header
	Body       []byte
}

// Send compresses the body and posts it to the selected ingest endpoint.
func (c Client) Send(ctx context.Context, endpoint string, payload []byte, opts Options) (Result, error) {
	var encoded bytes.Buffer
	var encoder io.WriteCloser
	switch opts.Encoding {
	case "gzip":
		encoder = gzip.NewWriter(&encoded)
	case "deflate":
		encoder = zlib.NewWriter(&encoded)
	}
	if encoder != nil {
		if _, err := encoder.Write(payload); err != nil {
			return Result{}, err
		}
		if err := encoder.Close(); err != nil {
			return Result{}, err
		}
		payload = encoded.Bytes()
	}
	return c.Request(ctx, http.MethodPost, endpoint, bytes.NewReader(payload), int64(len(payload)), opts)
}

// Request sends an already encoded or deliberately streamed body.
func (c Client) Request(ctx context.Context, method, endpoint string, body io.Reader, size int64, opts Options) (Result, error) {
	u := strings.TrimRight(c.Hub, "/") + "/api/" + strconv.FormatInt(c.Project, 10) + "/" + endpoint + "/"
	if opts.KeySource == "query" {
		u += "?sentry_key=" + url.QueryEscape(c.Key)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return Result{}, err
	}
	req.ContentLength = size
	switch opts.KeySource {
	case "query":
	case "authorization":
		req.Header.Set("Authorization", "Sentry sentry_version=7, sentry_key="+c.Key)
	default:
		if c.Key != "" {
			req.Header.Set("X-Sentry-Auth", "Sentry sentry_version=7, sentry_key="+c.Key)
		}
	}
	if opts.Origin != "" {
		req.Header.Set("Origin", opts.Origin)
	}
	if method == http.MethodOptions {
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "content-type, x-sentry-auth")
	}
	if opts.Encoding != "" {
		req.Header.Set("Content-Encoding", opts.Encoding)
	}
	if opts.ContentType != "" {
		req.Header.Set("Content-Type", opts.ContentType)
	}
	start := time.Now()
	res, err := c.HTTP.Do(req)
	if err != nil {
		return Result{Latency: time.Since(start)}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	return Result{
		Status: res.StatusCode, RetryAfter: res.Header.Get("Retry-After"),
		Header: res.Header, Body: data, Latency: time.Since(start),
	}, err
}

// ID creates a unique SDK event ID for test reports.
func ID() string {
	var key [16]byte
	rand.Read(key[:])
	return hex.EncodeToString(key[:])
}

// Event describes the fields most commonly varied in load and lifecycle tests.
type Event struct {
	ID          string         `json:"event_id"`
	Level       string         `json:"level,omitempty"`
	Message     string         `json:"message,omitempty"`
	Fingerprint []string       `json:"fingerprint,omitempty"`
	Release     string         `json:"release,omitempty"`
	Environment string         `json:"environment,omitempty"`
	Timestamp   float64        `json:"timestamp,omitempty"`
	User        map[string]any `json:"user,omitempty"`
}

// Envelope generates a single event with an explicit item length.
func (e Event) Envelope() []byte {
	if e.ID == "" {
		e.ID = ID()
	}
	body, err := json.Marshal(e)
	if err != nil {
		panic(err)
	}
	return Pack(e.ID, body)
}

// Pack frames a JSON event with a known item length.
func Pack(id string, payload []byte) []byte {
	header := fmt.Sprintf("{\"event_id\":%q}\n{\"type\":\"event\",\"length\":%d}\n", id, len(payload))
	return append([]byte(header), payload...)
}

// Fixture is a single-event SDK capture decoded to its original HTTP payload.
type Fixture struct {
	Endpoint, Encoding, ContentType, EventID string
	Body                                     []byte
}

// Load reads a captured SDK request from the fixture directory.
func Load(dir, name string) (Fixture, error) {
	path := filepath.Join(dir, name)
	meta, err := os.ReadFile(filepath.Join(path, "request.json"))
	if err != nil {
		return Fixture{}, err
	}
	var capture struct {
		Path    string
		Headers map[string]string
	}
	if err := json.Unmarshal(meta, &capture); err != nil {
		return Fixture{}, err
	}
	raw, err := os.ReadFile(filepath.Join(path, "body.bin"))
	if err != nil {
		return Fixture{}, err
	}
	f := Fixture{
		Endpoint: filepath.Base(capture.Path), Encoding: capture.Headers["Content-Encoding"],
		ContentType: capture.Headers["Content-Type"], Body: raw,
	}
	if f.Encoding == "gzip" {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return Fixture{}, err
		}
		defer gz.Close()
		f.Body, err = io.ReadAll(io.LimitReader(gz, 5<<20))
		if err != nil {
			return Fixture{}, err
		}
	}
	header := f.Body
	if f.Endpoint != "store" {
		header, _, _ = bytes.Cut(f.Body, []byte("\n"))
	}
	var identity struct {
		ID string `json:"event_id"`
	}
	if err := json.Unmarshal(header, &identity); err != nil {
		return Fixture{}, err
	}
	f.EventID = identity.ID
	return f, nil
}

// WithID replays the fixture with a new event ID and a matching item length.
func (f Fixture) WithID(id string) ([]byte, error) {
	payload := f.Body
	if f.Endpoint != "store" {
		_, rest, ok := bytes.Cut(payload, []byte("\n"))
		if !ok {
			return nil, fmt.Errorf("fixture has no item header")
		}
		_, payload, ok = bytes.Cut(rest, []byte("\n"))
		if !ok {
			return nil, fmt.Errorf("fixture has no event payload")
		}
	}
	var event map[string]json.RawMessage
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil, err
	}
	event["event_id"] = json.RawMessage(strconv.Quote(id))
	data, err := json.Marshal(event)
	if err != nil || f.Endpoint == "store" {
		return data, err
	}
	return Pack(id, data), nil
}
