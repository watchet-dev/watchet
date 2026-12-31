package errtrack

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/alerting"
	"github.com/watchet-dev/watchet/internal/hub/db"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/jobs"
	"github.com/watchet-dev/watchet/internal/hub/ratelimit"
	"github.com/watchet-dev/watchet/internal/hub/secrets"
)

const (
	compressedLimit = 1 << 20
	decodedLimit    = 5 << 20
	slotWait        = 2 * time.Second
	slotRetry       = 5 * time.Second
	pauseRetry      = time.Minute
	readWindow      = 10 * time.Second
	// projectRequests is how many requests of one project are in work: one processed, the others arriving or waiting.
	projectRequests = 17
	// A compressed body over smallBody takes one of its project's largeBodies places while it arrives and waits, and
	// all bodies in the hub together may hold bodyMemory (S4-ING-5).
	smallBody   = 64 << 10
	largeBodies = 2
	bodyMemory  = 16 << 20
	// freeDecoded is how much of a body is decoded before the request costs an event token (S4-ING-9). A session
	// envelope has under 2 KiB.
	freeDecoded = 256 << 10
	// requestsPerEvent is how many requests a project may send for each event of its rate (S4-ING-6).
	requestsPerEvent = 10
)

type ingestStatus uint8

const (
	accepted ingestStatus = iota
	dropped
	rateLimited
	rejected
)

// Service owns Sentry ingest and its shared admission limits.
type Service struct {
	db              *db.DB
	clock           clock.Clock
	keys            *secrets.Keyring
	alerts          *alerting.Engine
	globalSlots     chan struct{}
	globalRate      *ratelimit.Limiter
	inFlight        atomic.Int64
	bodyBytes       atomic.Int64
	counts          [4]atomic.Int64
	projectRejected atomic.Uint64

	mu        sync.Mutex
	slots     map[projectScope]*projectSlot
	buckets   map[projectScope]projectBucket
	refusals  map[projectScope]dropCounts
	lastSweep time.Time
}

type projectSlot struct {
	busy  chan struct{}
	large chan struct{}
	refs  int
}

// projectBucket holds a project's allowance of events and, apart from it, of requests: browser SDKs send a session
// envelope with every page view, which must not cost the project its errors.
type projectBucket struct {
	rate     int
	lastUsed time.Time
	events   *ratelimit.Limiter
	requests *ratelimit.Limiter
}

type dropCounts struct {
	rate, size, invalid, flood, budget int64
}

type authenticatedProject struct {
	project  projectRow
	received time.Time
}

type ingestContextKey struct{}

// ingestRequest is what the authenticator hands to the handler: the project and its held admission.
type ingestRequest struct {
	authenticatedProject
	admission *admission
}

// New creates an error-tracking service with independent rate limits for each project.
func New(d *db.DB, c clock.Clock, keys *secrets.Keyring) *Service {
	rule := ratelimit.Rule{Name: "errors_global", Events: 600, Burst: 600, Per: time.Minute}
	return &Service{
		db: d, clock: c, keys: keys, globalSlots: make(chan struct{}, 4), globalRate: ratelimit.New(c, rule, 1),
		slots: make(map[projectScope]*projectSlot), buckets: make(map[projectScope]projectBucket),
		refusals: make(map[projectScope]dropCounts), lastSweep: c.Now(),
	}
}

// RegisterIngest registers the machine policy, ingest routes, and batched drop flush job.
func (s *Service) RegisterIngest(a *access.Service, jobsRunner *jobs.Runner, router *httpx.Router) error {
	if err := a.RegisterMachineAuth("sentry", s.authenticate); err != nil {
		return err
	}
	if err := jobsRunner.Register(jobs.Job{
		Name: "errors_drop_flush", Schedule: jobs.Every(time.Minute), Timeout: slotRetry, Run: s.flushDrops,
	}); err != nil {
		return err
	}
	policy := access.Machine("sentry")
	opts := []httpx.RouteOption{
		httpx.Hosts(httpx.AnyHost), httpx.RawBody(), httpx.BodyLimit(compressedLimit), httpx.CORS(),
		httpx.PreBody(func(r *http.Request) error {
			if r.ContentLength > compressedLimit {
				s.counts[rejected].Add(1)
			}
			return nil
		}),
	}
	for _, endpoint := range []string{"envelope", "store", "security"} {
		for _, suffix := range []string{"", "/{$}"} {
			router.Handle("POST /api/{pid}/"+endpoint+suffix, policy, func(w http.ResponseWriter, r *http.Request) error {
				return s.ingest(w, r, endpoint)
			}, opts...)
		}
	}
	return nil
}

func (s *Service) authenticate(r *http.Request) (access.Principal, func(), error) {
	received := s.clock.Now()
	key, found := sentryKey(r)
	if !found {
		return s.deny(projectScope{}, &httpx.Error{Status: 401, Code: "unauthenticated", Message: "authentication required"})
	}
	pid := r.PathValue("pid")
	id, err := strconv.ParseUint(pid, 10, 31)
	if err != nil || len(pid) > 10 || id == 0 || strconv.FormatUint(id, 10) != pid {
		return s.deny(projectScope{}, &httpx.Error{Status: 404, Code: "not_found", Message: "not found"})
	}
	p, err := ingestProject(r.Context(), s.db.Reader(), int64(id))
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		return access.Principal{}, nil, ingestInternal()
	}
	if err != nil || !validSentryKey(key) || subtle.ConstantTimeCompare([]byte(key), []byte(p.publicKey)) != 1 {
		return s.deny(projectScope{}, invalidProject())
	}
	scope := p.scope()
	if p.paused {
		return s.deny(scope, limitedIngest(pauseRetry))
	}
	if vals := r.Header.Values("Origin"); len(vals) > 0 && len(p.allowedOrigins) > 0 {
		origin := ""
		if len(vals) == 1 {
			origin = CanonicalOrigin(vals[0])
		}
		if origin == "" || !slices.Contains(p.allowedOrigins, origin) {
			return s.deny(scope, &httpx.Error{Status: 403, Code: "forbidden", Message: "origin denied"})
		}
	}
	admitted, ok := s.acquire(scope)
	if !ok {
		return s.deny(scope, limitedIngest(slotRetry))
	}
	if ok, retry := s.admitRequest(p); !ok {
		admitted.release()
		return s.deny(scope, limitedIngest(retry))
	}
	// The router's auth callback runs synchronously and carries this context into the handler.
	*r = *r.WithContext(context.WithValue(r.Context(), ingestContextKey{}, ingestRequest{authenticatedProject{p, received}, admitted}))
	return access.Principal{Machine: "sentry"}, admitted.release, nil
}

func (s *Service) deny(scope projectScope, response *httpx.Error) (access.Principal, func(), error) {
	status := rejected
	if response.Status == http.StatusTooManyRequests {
		status = rateLimited
	}
	s.counts[status].Add(1)
	if status == rateLimited {
		s.recordDrop(scope, dropCounts{rate: 1})
	}
	return access.Principal{}, nil, response
}

func sentryKey(r *http.Request) (string, bool) {
	for _, field := range []string{"X-Sentry-Auth", "Authorization"} {
		scheme, params, ok := strings.Cut(strings.TrimSpace(r.Header.Get(field)), " ")
		if !ok || !strings.EqualFold(scheme, "Sentry") {
			continue
		}
		for pair := range strings.SplitSeq(params, ",") {
			name, value, ok := strings.Cut(pair, "=")
			if ok && strings.TrimSpace(name) == "sentry_key" {
				value = strings.TrimSpace(value)
				if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
					value = value[1 : len(value)-1]
				}
				return value, true
			}
		}
	}
	query := r.URL.Query()
	return query.Get("sentry_key"), query.Has("sentry_key")
}

func validSentryKey(key string) bool {
	if len(key) != 32 {
		return false
	}
	for i := range len(key) {
		c := key[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// CanonicalOrigin validates and canonicalizes an HTTP(S) origin for ingest.
func CanonicalOrigin(origin string) string {
	u, err := url.Parse(origin)
	if err != nil || u.User != nil || u.Path != "" || u.ForceQuery || strings.ContainsAny(origin, "?#") {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	host := httpx.NormalizeHost(u.Host, scheme)
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}

// admission is what one ingest request holds: a place in its project, the memory of its body and, once the body has
// arrived, the project's processing slot and a hub-wide one. The authenticator and then the handler use it on the
// request's goroutine, one after the other.
type admission struct {
	s                      *Service
	scope                  projectScope
	slot                   *projectSlot
	body                   int64
	large, project, global bool
}

// acquire takes a place in the project. The slots for processing are taken by admit after the body has arrived, so a
// slow sender keeps nobody from them.
func (s *Service) acquire(scope projectScope) (*admission, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	slot := s.slots[scope]
	if slot == nil {
		slot = &projectSlot{busy: make(chan struct{}, 1), large: make(chan struct{}, largeBodies)}
		s.slots[scope] = slot
	}
	if slot.refs >= projectRequests {
		return nil, false
	}
	slot.refs++
	return &admission{s: s, scope: scope, slot: slot}, true
}

func (a *admission) admit(ctx context.Context) bool {
	if a.project = a.s.waitSlot(ctx, a.slot.busy); !a.project {
		return false
	}
	if a.global = a.s.waitSlot(ctx, a.s.globalSlots); !a.global {
		return false
	}
	a.s.inFlight.Add(1)
	return true
}

func (a *admission) release() {
	if a.global {
		a.s.inFlight.Add(-1)
		<-a.s.globalSlots
	}
	if a.project {
		<-a.slot.busy
	}
	if a.large {
		<-a.slot.large
	}
	a.s.bodyBytes.Add(-a.body)
	a.s.mu.Lock()
	defer a.s.mu.Unlock()
	a.slot.refs--
	if a.slot.refs == 0 {
		delete(a.s.slots, a.scope)
	}
}

var errBodyMemory = errors.New("no memory for the request body")

// arrivingBody charges a compressed body to its admission as it arrives.
type arrivingBody struct {
	ctx  context.Context
	body io.Reader
	a    *admission
}

func (b arrivingBody) Read(p []byte) (int, error) {
	n, err := b.body.Read(p)
	b.a.body += int64(n)
	if b.a.s.bodyBytes.Add(int64(n)) > bodyMemory {
		return n, errBodyMemory
	}
	if b.a.body > smallBody && !b.a.large {
		if b.a.large = b.a.s.waitSlot(b.ctx, b.a.slot.large); !b.a.large {
			return n, errBodyMemory
		}
	}
	return n, err
}

func (s *Service) waitSlot(ctx context.Context, slot chan struct{}) bool {
	select {
	case slot <- struct{}{}:
	default:
		t := s.clock.NewTimer(slotWait)
		defer t.Stop()
		select {
		case slot <- struct{}{}:
		case <-ctx.Done():
			return false
		case <-t.C():
			return false
		}
	}
	if ctx.Err() != nil {
		<-slot
		return false
	}
	return true
}

// admitRequest charges a request, not an event, and refuses it early while no event of the project could pass.
func (s *Service) admitRequest(p projectRow) (bool, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bucket := s.bucket(p)
	ok, retry := bucket.requests.Allow("")
	if ok {
		ok, retry = bucket.events.Check("")
	}
	if !ok {
		s.projectRejected.Add(1)
		return false, retry
	}
	return s.globalRate.Check("")
}

// takeToken charges one event to the project and to the hub.
func (s *Service) takeToken(p projectRow) (bool, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bucket := s.bucket(p)
	if ok, retry := bucket.events.Check(""); !ok {
		s.projectRejected.Add(1)
		return false, retry
	}
	if ok, retry := s.globalRate.Allow(""); !ok {
		return false, retry
	}
	bucket.events.Charge("")
	return true, 0
}

// bucket returns the project's allowances for its current rate. The caller holds s.mu.
func (s *Service) bucket(p projectRow) projectBucket {
	now := s.clock.Now()
	if now.Sub(s.lastSweep) >= 2*time.Minute {
		s.lastSweep = now
		for scope, bucket := range s.buckets {
			if now.Sub(bucket.lastUsed) >= 2*time.Minute {
				delete(s.buckets, scope)
			}
		}
	}
	scope := p.scope()
	bucket := s.buckets[scope]
	if bucket.events == nil || bucket.rate != p.rateLimit {
		rule := ratelimit.Rule{Name: "errors_project", Events: p.rateLimit, Burst: 2 * p.rateLimit, Per: time.Minute}
		requests := ratelimit.Rule{
			Name: "errors_project_requests", Events: requestsPerEvent * p.rateLimit, Burst: 2 * requestsPerEvent * p.rateLimit,
			Per: time.Minute,
		}
		bucket = projectBucket{
			rate: p.rateLimit, events: ratelimit.New(s.clock, rule, 1), requests: ratelimit.New(s.clock, requests, 1),
		}
	}
	bucket.lastUsed = now
	s.buckets[scope] = bucket
	return bucket
}

func (s *Service) ingest(w http.ResponseWriter, r *http.Request, endpoint string) error {
	req, ok := r.Context().Value(ingestContextKey{}).(ingestRequest)
	if !ok {
		return ingestInternal()
	}
	auth := req.authenticatedProject
	if endpoint == "security" {
		return writeIngestID(w, newEventID())
	}
	err := http.NewResponseController(w).SetReadDeadline(s.clock.Now().Add(readWindow))
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		return ingestInternal()
	}
	decode, err := decoder(r.Header)
	if err != nil {
		return s.transportError(auth.project.scope(), err)
	}
	compressed, err := io.ReadAll(arrivingBody{r.Context(), r.Body, req.admission})
	if errors.Is(err, errBodyMemory) {
		_, _, err := s.deny(auth.project.scope(), limitedIngest(slotRetry))
		return err
	}
	if err != nil {
		return s.transportError(auth.project.scope(), err)
	}
	if !req.admission.admit(r.Context()) {
		_, _, err := s.deny(auth.project.scope(), limitedIngest(slotRetry))
		return err
	}
	decoded, err := decode(bytes.NewReader(compressed))
	if err != nil {
		return s.transportError(auth.project.scope(), err)
	}
	defer decoded.Close()
	body := &chargedBody{
		body: http.MaxBytesReader(w, decoded, decodedLimit),
		take: func() (bool, time.Duration) { return s.takeToken(auth.project) },
	}
	clientIP := httpx.ClientIP(r.Context())
	var events []preparedEvent
	var prepareErr error
	prepare := func(data []byte, fallbackID string) string {
		if prepareErr != nil {
			return ""
		}
		var event preparedEvent
		event, prepareErr = s.prepare(data, fallbackID, auth, clientIP)
		if prepareErr != nil {
			return ""
		}
		events = append(events, event)
		return event.event.ID
	}
	var result parsedEnvelope
	if endpoint == "store" {
		if ok, retry := body.event(); !ok {
			_, _, err := s.deny(auth.project.scope(), limitedIngest(retry))
			return err
		}
		result, err = parseStore(body, prepare)
	} else {
		result, err = parseEnvelope(body, func() bool {
			ok, _ := body.event()
			return ok
		}, prepare)
	}
	// A parse error can precede a transport error. Enforce both byte limits and
	// decoder integrity before choosing the response or consuming any results.
	if _, readErr := io.Copy(io.Discard, body); readErr != nil {
		err = readErr
	}
	if body.err != nil {
		_, _, err := s.deny(auth.project.scope(), body.err)
		return err
	}
	if err != nil {
		return s.transportError(auth.project.scope(), err)
	}
	if prepareErr != nil {
		return ingestInternal()
	}
	if len(events) != 0 {
		if _, err := s.commit(r.Context(), auth, events, result.drops); err != nil {
			return s.commitError(auth.project.scope(), err)
		}
	} else if result.drops != (dropCounts{}) {
		// A request that costs no token must not cost a write.
		s.recordDrop(auth.project.scope(), result.drops)
	}
	s.counts[accepted].Add(result.accepted)
	s.counts[dropped].Add(result.skipped + result.drops.invalid + result.drops.size)
	s.counts[rateLimited].Add(result.drops.rate)
	if result.id == "" {
		result.id = newEventID()
	}
	return writeIngestID(w, result.id)
}

// chargedBody is a decoded body that costs its request an event token once more than freeDecoded of it is unpacked
// before an event was paid for. The first event then uses that token, so a large event costs one.
type chargedBody struct {
	body          io.Reader
	take          func() (bool, time.Duration)
	read          int64
	paid, prepaid bool
	err           *httpx.Error
}

func (b *chargedBody) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	n, err := b.body.Read(p)
	b.read += int64(n)
	if b.read > freeDecoded && !b.paid {
		ok, retry := b.take()
		if !ok {
			b.err = limitedIngest(retry)
			return 0, b.err
		}
		b.paid, b.prepaid = true, true
	}
	return n, err
}

// event pays for one event.
func (b *chargedBody) event() (bool, time.Duration) {
	if b.prepaid {
		b.prepaid = false
		return true, 0
	}
	ok, retry := b.take()
	b.paid = b.paid || ok
	return ok, retry
}

func decoder(header http.Header) (func(io.Reader) (io.ReadCloser, error), error) {
	switch strings.ToLower(strings.Join(header.Values("Content-Encoding"), ",")) {
	case "", "identity":
		return func(body io.Reader) (io.ReadCloser, error) { return io.NopCloser(body), nil }, nil
	case "gzip":
		return func(body io.Reader) (io.ReadCloser, error) { return gzip.NewReader(body) }, nil
	case "deflate":
		return func(body io.Reader) (io.ReadCloser, error) { return zlib.NewReader(body) }, nil
	default:
		return nil, errEncoding
	}
}

var errEncoding = errors.New("unsupported content encoding")

func (s *Service) transportError(scope projectScope, err error) error {
	s.counts[rejected].Add(1)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		s.recordDrop(scope, dropCounts{size: 1})
		return &httpx.Error{Status: 413, Code: "payload_too_large", Message: "request body too large"}
	case errors.Is(err, errEncoding):
		s.recordDrop(scope, dropCounts{invalid: 1})
		return &httpx.Error{Status: 415, Code: "unsupported_media_type", Message: "unsupported content encoding"}
	default:
		s.recordDrop(scope, dropCounts{invalid: 1})
		return &httpx.Error{Status: 400, Code: "bad_request", Message: "invalid request body"}
	}
}

func newEventID() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func writeIngestID(w http.ResponseWriter, id string) error {
	return httpx.JSON(w, 200, struct {
		ID string `json:"id"`
	}{id})
}

func invalidProject() *httpx.Error {
	return &httpx.Error{Status: 403, Code: "forbidden", Message: "invalid key or project"}
}

func limitedIngest(retry time.Duration) *httpx.Error {
	return &httpx.Error{Status: 429, Code: "rate_limited", Message: "too many requests", RetryAfter: retry}
}

func ingestInternal() *httpx.Error {
	return &httpx.Error{Status: 500, Code: "internal", Message: "internal error"}
}

func (s *Service) recordDrop(scope projectScope, drops dropCounts) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refusals[scope] = sumDrops(s.refusals[scope], drops)
}

func sumDrops(a, b dropCounts) dropCounts {
	return dropCounts{a.rate + b.rate, a.size + b.size, a.invalid + b.invalid, a.flood + b.flood, a.budget + b.budget}
}

func (s *Service) flushDrops(ctx context.Context) error {
	s.mu.Lock()
	pending := s.refusals
	s.refusals = make(map[projectScope]dropCounts)
	s.mu.Unlock()
	if len(pending) == 0 {
		return nil
	}
	err := s.db.WriteLow(ctx, func(tx *db.Tx) error {
		for scope, drops := range pending {
			if err := addDrops(ctx, tx, scope, drops); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		for scope, drops := range pending {
			s.recordDrop(scope, drops)
		}
	}
	return err
}
