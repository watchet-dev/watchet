// Package s3test is an in-memory S3 server for tests (S14-S3-5): path-style addressing, Signature Version 4 checked
// with the hub's own signer, versioning, Object Lock retention, payload checksums and paged listings.
package s3test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/s3"
)

// Region, AccessKey and SecretKey are the credentials every bucket of a Server accepts.
const (
	Region    = "us-east-1"
	AccessKey = "AKIDTEST"
	SecretKey = "test-secret-key"
)

// Server holds buckets in memory. Its fields may be set before the first request.
type Server struct {
	*httptest.Server
	// Now is the time stamped on writes.
	Now func() time.Time
	// PageSize limits listing pages, so tests see paging.
	PageSize int

	mu       sync.Mutex
	noDates  bool
	fail     func(*http.Request) int
	buckets  map[string]*Bucket
	requests map[string]int
}

// HideRetention serves objects as to a key without s3:GetObjectRetention.
func (s *Server) HideRetention() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noDates = true
}

// SetFail makes the server answer a request with the status fail returns instead of serving it (0 serves it); nil
// serves every request.
func (s *Server) SetFail(fail func(*http.Request) int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = fail
}

// Bucket is one bucket's state.
type Bucket struct {
	Versioning string // "Enabled", "Suspended" or ""
	Lock       *s3.LockConfig
	keys       map[string][]*entry // newest last
	// namesVersions gives every object a version id while keeping no versions (AddUnversionedBucket).
	namesVersions bool
}

type entry struct {
	version  string
	id       string // the version id named for an object of an unversioned bucket that names versions
	marker   bool
	data     []byte
	modified time.Time
	meta     map[string]string
	lock     *s3.Lock
}

// New starts a server; close it with Close.
func New(now func() time.Time) *Server {
	s := &Server{Now: now, PageSize: 1000, buckets: make(map[string]*Bucket), requests: make(map[string]int)}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// AddBucket creates an empty bucket.
func (s *Server) AddBucket(name, versioning string, lock *s3.LockConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buckets[name] = &Bucket{Versioning: versioning, Lock: lock, keys: make(map[string][]*entry)}
}

// SetVersioning changes the versioning of a bucket that has objects.
func (s *Server) SetVersioning(name, versioning string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buckets[name].Versioning = versioning
}

// AddUnversionedBucket creates an empty bucket without versioning that still names a version id for every object,
// as Cloudflare R2 does: the versioning state, version listings and any versionId parameter answer NotImplemented.
func (s *Server) AddUnversionedBucket(name string) {
	s.AddBucket(name, "", nil)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buckets[name].namesVersions = true
}

// Config is a client configuration for bucket on this server.
func (s *Server) Config(bucket string) s3.Config {
	return s3.Config{Endpoint: s.URL, Region: Region, Bucket: bucket, AccessKeyID: AccessKey, SecretAccessKey: SecretKey, PathStyle: true}
}

// Requests counts the requests of one method served so far.
func (s *Server) Requests(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests[method]
}

// Object is a version or delete marker as tests see it.
type Object struct {
	Key, VersionID string
	DeleteMarker   bool
	Data           []byte
	Modified       time.Time
	Metadata       map[string]string
	Lock           *s3.Lock
}

// Versions lists every entry under prefix, by key and newest first.
func (s *Server) Versions(bucket, prefix string) []Object {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buckets[bucket]
	var out []Object
	for _, key := range sortedKeys(b, prefix) {
		list := b.keys[key]
		for i := len(list) - 1; i >= 0; i-- {
			e := list[i]
			out = append(out, Object{Key: key, VersionID: e.version, DeleteMarker: e.marker, Data: slices.Clone(e.data), Modified: e.modified, Metadata: e.meta, Lock: e.lock})
		}
	}
	return out
}

// Current returns the current object of key, or false.
func (s *Server) Current(bucket, key string) (Object, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := current(s.buckets[bucket], key)
	if e == nil {
		return Object{}, false
	}
	return Object{Key: key, VersionID: e.version, Data: slices.Clone(e.data), Modified: e.modified, Metadata: e.meta, Lock: e.lock}, true
}

// Corrupt replaces the bytes of key's current version, keeping its size, as a damaged copy would.
func (s *Server) Corrupt(bucket, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := current(s.buckets[bucket], key); e != nil && len(e.data) > 0 {
		e.data = slices.Clone(e.data)
		e.data[0] ^= 0xff
	}
}

func current(b *Bucket, key string) *entry {
	if b == nil {
		return nil
	}
	list := b.keys[key]
	if len(list) == 0 || list[len(list)-1].marker {
		return nil
	}
	return list[len(list)-1]
}

func sortedKeys(b *Bucket, prefix string) []string {
	var keys []string
	for key := range b.keys {
		if strings.HasPrefix(key, prefix) && len(b.keys[key]) > 0 {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

type failure struct {
	XMLName xml.Name `xml:"Error"`
	Code    string   `xml:"Code"`
	Message string   `xml:"Message"`
}

func fail(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_ = xml.NewEncoder(w).Encode(failure{Code: code, Message: code})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests[r.Method]++
	failure := s.fail
	s.mu.Unlock()
	if failure != nil {
		if status := failure(r); status != 0 {
			fail(w, status, "InjectedFailure")
			return
		}
	}
	if !s3.Verify(r, s3.Credentials{AccessKeyID: AccessKey, SecretAccessKey: SecretKey, Region: Region}) {
		fail(w, http.StatusForbidden, "SignatureDoesNotMatch")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		fail(w, http.StatusBadRequest, "IncompleteBody")
		return
	}
	if sum := sha256.Sum256(body); r.Header.Get("X-Amz-Content-Sha256") != hex.EncodeToString(sum[:]) {
		fail(w, http.StatusBadRequest, "XAmzContentSHA256Mismatch")
		return
	}
	if md5 := r.Header.Get("Content-Md5"); md5 != "" {
		digest := s3.NewMD5()
		digest.Write(body)
		if md5 != base64.StdEncoding.EncodeToString(digest.Sum(nil)) {
			fail(w, http.StatusBadRequest, "BadDigest")
			return
		}
	}
	bucketName, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.buckets[bucketName]
	if b == nil {
		fail(w, http.StatusNotFound, "NoSuchBucket")
		return
	}
	query := r.URL.Query()
	if b.namesVersions && (query.Has("versionId") || key == "" && (query.Has("versioning") || query.Has("versions"))) {
		fail(w, http.StatusNotImplemented, "NotImplemented")
		return
	}
	if key == "" {
		s.bucket(w, r, b, query)
		return
	}
	switch r.Method {
	case http.MethodPut:
		if query.Has("retention") {
			s.retain(w, r, b, key, query.Get("versionId"), body)
			return
		}
		s.put(w, r, b, key, body)
	case http.MethodGet, http.MethodHead:
		s.get(w, r, b, key, query.Get("versionId"))
	case http.MethodDelete:
		s.remove(w, b, key, query.Get("versionId"))
	default:
		fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed")
	}
}

func (s *Server) newVersion(b *Bucket) string {
	if b.Versioning != "Enabled" {
		return "null"
	}
	return rand.Text()
}

func (s *Server) put(w http.ResponseWriter, r *http.Request, b *Bucket, key string, body []byte) {
	if r.Header.Get("Content-Md5") == "" && r.Header.Get("X-Amz-Object-Lock-Mode") != "" {
		fail(w, http.StatusBadRequest, "InvalidRequest")
		return
	}
	e := &entry{version: s.newVersion(b), data: body, modified: s.Now().UTC().Truncate(time.Millisecond), meta: map[string]string{}}
	if b.namesVersions {
		e.id = rand.Text()
	}
	for name, values := range r.Header {
		if meta, ok := strings.CutPrefix(strings.ToLower(name), "x-amz-meta-"); ok {
			e.meta[meta] = values[0]
		}
	}
	if mode := r.Header.Get("X-Amz-Object-Lock-Mode"); mode != "" {
		if b.Lock == nil || !b.Lock.Enabled {
			fail(w, http.StatusBadRequest, "InvalidRequest")
			return
		}
		until, err := time.Parse(time.RFC3339, r.Header.Get("X-Amz-Object-Lock-Retain-Until-Date"))
		if err != nil {
			fail(w, http.StatusBadRequest, "InvalidArgument")
			return
		}
		e.lock = &s3.Lock{Mode: mode, Until: until}
	} else if b.Lock != nil && b.Lock.Enabled && b.Lock.Days > 0 {
		e.lock = &s3.Lock{Mode: b.Lock.Mode, Until: e.modified.AddDate(0, 0, b.Lock.Days)}
	}
	s.store(b, key, e)
	if id := e.versionID(); id != "" {
		w.Header().Set("X-Amz-Version-Id", id)
	}
	w.WriteHeader(http.StatusOK)
}

// versionID is the X-Amz-Version-Id an answer names: none for the null version, unless the bucket names versions.
func (e *entry) versionID() string {
	if e.version != "null" {
		return e.version
	}
	return e.id
}

func (s *Server) store(b *Bucket, key string, e *entry) {
	list := b.keys[key]
	if e.version == "null" {
		list = slices.DeleteFunc(list, func(old *entry) bool { return old.version == "null" })
	}
	b.keys[key] = append(list, e)
}

func find(b *Bucket, key, version string) *entry {
	if version == "" {
		return current(b, key)
	}
	for _, e := range b.keys[key] {
		if e.version == version {
			return e
		}
	}
	return nil
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, b *Bucket, key, version string) {
	e := find(b, key, version)
	if e == nil || e.marker {
		fail(w, http.StatusNotFound, "NoSuchKey")
		return
	}
	h := w.Header()
	h.Set("Last-Modified", e.modified.UTC().Format(http.TimeFormat))
	if id := e.versionID(); id != "" {
		h.Set("X-Amz-Version-Id", id)
	}
	for name, value := range e.meta {
		h.Set("X-Amz-Meta-"+name, value)
	}
	if e.lock != nil && !s.noDates {
		h.Set("X-Amz-Object-Lock-Mode", e.lock.Mode)
		h.Set("X-Amz-Object-Lock-Retain-Until-Date", e.lock.Until.UTC().Format(time.RFC3339))
	}
	data, status := e.data, http.StatusOK
	if spec, ok := strings.CutPrefix(r.Header.Get("Range"), "bytes="); ok && r.Method == http.MethodGet {
		start, end, _ := strings.Cut(spec, "-")
		from, err := strconv.ParseInt(start, 10, 64)
		to := int64(len(data)) - 1
		if end != "" {
			if parsed, perr := strconv.ParseInt(end, 10, 64); perr == nil {
				to = min(parsed, to)
			}
		}
		if err != nil || from > to {
			fail(w, http.StatusRequestedRangeNotSatisfiable, "InvalidRange")
			return
		}
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
		data, status = data[from:to+1], http.StatusPartialContent
	}
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	if r.Method == http.MethodGet {
		_, _ = w.Write(data)
	}
}

func (s *Server) remove(w http.ResponseWriter, b *Bucket, key, version string) {
	if version == "" {
		if b.Versioning == "Enabled" || b.Versioning == "Suspended" {
			s.store(b, key, &entry{version: s.newVersion(b), marker: true, modified: s.Now().UTC().Truncate(time.Millisecond)})
		} else {
			delete(b.keys, key)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	list := b.keys[key]
	for i, e := range list {
		if e.version != version {
			continue
		}
		if e.lock != nil && e.lock.Until.After(s.Now()) {
			fail(w, http.StatusForbidden, "AccessDenied")
			return
		}
		b.keys[key] = slices.Delete(list, i, i+1)
		if len(b.keys[key]) == 0 {
			delete(b.keys, key)
		}
		break
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) retain(w http.ResponseWriter, r *http.Request, b *Bucket, key, version string, body []byte) {
	if r.Header.Get("Content-Md5") == "" {
		fail(w, http.StatusBadRequest, "InvalidRequest")
		return
	}
	var retention struct {
		Mode  string `xml:"Mode"`
		Until string `xml:"RetainUntilDate"`
	}
	if xml.Unmarshal(body, &retention) != nil {
		fail(w, http.StatusBadRequest, "MalformedXML")
		return
	}
	until, err := time.Parse(time.RFC3339, retention.Until)
	e := find(b, key, version)
	switch {
	case err != nil:
		fail(w, http.StatusBadRequest, "InvalidArgument")
	case b.Lock == nil || !b.Lock.Enabled:
		fail(w, http.StatusBadRequest, "InvalidRequest")
	case e == nil || e.marker:
		fail(w, http.StatusNotFound, "NoSuchKey")
	case e.lock != nil && until.Before(e.lock.Until):
		fail(w, http.StatusForbidden, "AccessDenied")
	default:
		e.lock = &s3.Lock{Mode: retention.Mode, Until: until}
		w.WriteHeader(http.StatusOK)
	}
}

func (s *Server) bucket(w http.ResponseWriter, r *http.Request, b *Bucket, query map[string][]string) {
	if r.Method != http.MethodGet {
		fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed")
		return
	}
	var answer any
	switch {
	case has(query, "versioning"):
		answer = struct {
			XMLName xml.Name `xml:"VersioningConfiguration"`
			Status  string   `xml:"Status,omitempty"`
		}{Status: b.Versioning}
	case has(query, "object-lock"):
		if b.Lock == nil {
			fail(w, http.StatusNotFound, "ObjectLockConfigurationNotFoundError")
			return
		}
		type retention struct {
			Mode string `xml:"Mode"`
			Days int    `xml:"Days"`
		}
		type rule struct {
			Default *retention `xml:"DefaultRetention"`
		}
		config := struct {
			XMLName xml.Name `xml:"ObjectLockConfiguration"`
			Enabled string   `xml:"ObjectLockEnabled"`
			Rule    *rule    `xml:"Rule,omitempty"`
		}{Enabled: "Enabled"}
		if b.Lock.Mode != "" {
			config.Rule = &rule{Default: &retention{Mode: b.Lock.Mode, Days: b.Lock.Days}}
		}
		answer = config
	case has(query, "versions"):
		answer = s.versions(b, first(query, "prefix"), first(query, "key-marker"), first(query, "version-id-marker"))
	case first(query, "list-type") == "2":
		answer = s.list(b, first(query, "prefix"), first(query, "continuation-token"))
	default:
		fail(w, http.StatusNotImplemented, "NotImplemented")
		return
	}
	var out bytes.Buffer
	out.WriteString(xml.Header)
	_ = xml.NewEncoder(&out).Encode(answer)
	w.Header().Set("Content-Type", "application/xml")
	_, _ = w.Write(out.Bytes())
}

func has(query map[string][]string, name string) bool { _, ok := query[name]; return ok }

func first(query map[string][]string, name string) string {
	if values := query[name]; len(values) > 0 {
		return values[0]
	}
	return ""
}

type listedObject struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	Size         int    `xml:"Size"`
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func (s *Server) list(b *Bucket, prefix, token string) any {
	type result struct {
		XMLName   xml.Name       `xml:"ListBucketResult"`
		Truncated bool           `xml:"IsTruncated"`
		Next      string         `xml:"NextContinuationToken,omitempty"`
		Contents  []listedObject `xml:"Contents"`
	}
	var out result
	for _, key := range sortedKeys(b, prefix) {
		e := current(b, key)
		if key <= token || e == nil {
			continue
		}
		if len(out.Contents) == s.PageSize {
			out.Truncated, out.Next = true, out.Contents[len(out.Contents)-1].Key
			break
		}
		out.Contents = append(out.Contents, listedObject{Key: key, LastModified: stamp(e.modified), Size: len(e.data)})
	}
	return out
}

type versionXML struct {
	XMLName      xml.Name
	Key          string `xml:"Key"`
	VersionID    string `xml:"VersionId"`
	Latest       bool   `xml:"IsLatest"`
	LastModified string `xml:"LastModified"`
	Size         *int   `xml:"Size,omitempty"`
}

func (s *Server) versions(b *Bucket, prefix, keyMarker, versionMarker string) any {
	type result struct {
		XMLName       xml.Name     `xml:"ListVersionsResult"`
		Truncated     bool         `xml:"IsTruncated"`
		NextKey       string       `xml:"NextKeyMarker,omitempty"`
		NextVersionID string       `xml:"NextVersionIdMarker,omitempty"`
		Entries       []versionXML `xml:",any"`
	}
	var all []versionXML
	for _, key := range sortedKeys(b, prefix) {
		list := b.keys[key]
		for i := len(list) - 1; i >= 0; i-- {
			e := list[i]
			name := "Version"
			var size *int
			if e.marker {
				name = "DeleteMarker"
			} else {
				n := len(e.data)
				size = &n
			}
			all = append(all, versionXML{
				XMLName: xml.Name{Local: name}, Key: key, VersionID: e.version, Latest: i == len(list)-1,
				LastModified: stamp(e.modified), Size: size,
			})
		}
	}
	if keyMarker != "" {
		next := slices.IndexFunc(all, func(v versionXML) bool { return v.Key == keyMarker && v.VersionID == versionMarker })
		all = all[next+1:]
	}
	var out result
	if len(all) > s.PageSize {
		all = all[:s.PageSize]
		last := all[len(all)-1]
		out.Truncated, out.NextKey, out.NextVersionID = true, last.Key, last.VersionID
	}
	out.Entries = all
	return out
}
