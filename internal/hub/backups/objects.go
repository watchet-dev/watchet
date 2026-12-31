package backups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/hub/s3"
)

func (s *Storage) upload(w http.ResponseWriter, r *http.Request) error {
	s.metrics.uploads.Add(1)
	defer s.metrics.uploads.Add(-1)
	ref, err := s.object(r)
	if err != nil {
		return err
	}
	if r.ContentLength < 0 || r.ContentLength == 0 && r.Header.Get("Content-Length") == "" {
		return &httpx.Error{Status: http.StatusLengthRequired, Code: "length_required", Message: "Content-Length is required"}
	}
	if r.ContentLength > maxObjectBytes || ref.kind == "locks" && r.ContentLength > maxLockBytes {
		return &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: "request body is too large"}
	}
	repo, err := s.repository(r.Context())
	if err != nil {
		return err
	}
	if err := s.refuseNewRepository(r.Context(), repo); err != nil {
		return err
	}
	stored, err := s.store(w, r, repo, ref)
	if err != nil {
		return s.failure(r.Context(), repo.policyRepo, err)
	}
	if !stored.IsZero() && ref.kind == "" {
		if err := s.recordInitialization(r.Context(), repo, stored); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusOK)
	return nil
}

// store lands an upload (S5-RST-5, S14-STO-2) and returns its receipt time, zero when the name already existed.
func (s *Storage) store(w http.ResponseWriter, r *http.Request, repo repoStorage, ref objectRef) (time.Time, error) {
	objects, err := s.objects(r.Context(), repo.policyRepo)
	if err != nil {
		return time.Time{}, err
	}
	stop := interruptStorage(r.Context(), s.clock.Now, http.NewResponseController(w).SetReadDeadline)
	defer stop()
	if _, err := objects.stat(r.Context(), ref); err == nil || errors.Is(err, errNotRegular) {
		return time.Time{}, s.discard(r, ref)
	} else if !notExist(err) {
		return time.Time{}, err
	}
	var state *repositoryState
	var admission *reservation
	if s.policy != nil {
		state = s.policy.track(repo.policyRepo)
		charge := r.ContentLength
		if !repo.place.ownBucket() {
			charge = hubCharge(charge)
		}
		admission, err = s.policy.reserve(r.Context(), state, repo.workspace, ref.kind, charge)
		if err != nil {
			return time.Time{}, err
		}
		defer admission.finish(false)
	}
	file, err := objects.spool(r.Context())
	if errors.Is(err, errNoRepository) {
		return time.Time{}, storageNotFound
	}
	if err != nil {
		return time.Time{}, err
	}
	defer func() { _ = objects.release(file) }()
	if err := copyUpload(file, r, ref.name); err != nil {
		return time.Time{}, err
	}
	if file.durable {
		if err := file.file.Sync(); err != nil {
			return time.Time{}, err
		}
	}
	now, err := s.land(r.Context(), objects, ref, file, state, admission)
	if errors.Is(err, os.ErrExist) {
		return time.Time{}, s.discard(nil, ref)
	}
	if err != nil {
		return time.Time{}, err
	}
	if ref.kind == "snapshots" {
		s.landed.add(repo.id, ref.name, now)
	}
	return now, objects.release(file)
}

// discard answers an upload of a name that exists: config is never replaced, any other name is the same content.
func (s *Storage) discard(r *http.Request, ref objectRef) error {
	if ref.kind == "" {
		return forbiddenStorage
	}
	if r == nil {
		return nil
	}
	return copyUpload(nil, r, ref.name)
}

// land stores the spooled file and turns the reservation into used bytes under the repository lock. A bucket put
// runs outside the lock (config excepted, which must never be replaced); its name stays out of rescans until it is
// counted.
func (s *Storage) land(ctx context.Context, objects repoObjects, ref objectRef, file *spoolFile, state *repositoryState, admission *reservation) (time.Time, error) {
	locked := objects.atomic() || ref.kind == ""
	if state != nil && locked {
		if err := state.files.LockContext(ctx); err != nil {
			return time.Time{}, storageBadRequest("upload interrupted")
		}
		defer state.files.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return time.Time{}, storageBadRequest("upload interrupted")
	}
	now := s.clock.Now()
	if !objects.atomic() && ref.kind == "" {
		if _, err := objects.stat(ctx, ref); err == nil {
			return time.Time{}, os.ErrExist
		} else if !notExist(err) {
			return time.Time{}, err
		}
	}
	if state == nil || locked {
		if err := objects.put(ctx, ref, file, now); err != nil {
			return time.Time{}, err
		}
		admission.finish(true)
		return now, nil
	}
	s.policy.markLanding(state, ref.path(), true)
	if err := objects.put(ctx, ref, file, now); err != nil {
		s.policy.markLanding(state, ref.path(), false)
		return time.Time{}, err
	}
	// Counting and leaving the landing set happen together under the lock a rescan holds.
	state.files.Lock()
	defer state.files.Unlock()
	admission.finish(true)
	s.policy.markLanding(state, ref.path(), false)
	return now, nil
}

func copyUpload(to *spoolFile, r *http.Request, name string) error {
	digest, md5 := sha256.New(), s3.NewMD5()
	sink := io.Discard
	if to != nil {
		sink = io.MultiWriter(to.file, md5)
	}
	n, err := io.CopyBuffer(io.MultiWriter(sink, digest), io.LimitReader(r.Body, r.ContentLength), make([]byte, copyBufferBytes))
	if err != nil || n != r.ContentLength || r.Context().Err() != nil {
		return storageBadRequest("incomplete upload")
	}
	sum := digest.Sum(nil)
	if name != "config" && hex.EncodeToString(sum) != name {
		return storageBadRequest("hash mismatch")
	}
	if to != nil {
		to.size, to.sha256, to.md5 = n, sum, md5.Sum(nil)
	}
	return nil
}

func (s *Storage) download(w http.ResponseWriter, r *http.Request) error {
	ref, err := s.object(r)
	if err != nil {
		return err
	}
	repo, err := s.repository(r.Context())
	if err != nil {
		return err
	}
	reader, info, err := s.openObject(r, repo, ref)
	if _, read := readScope(r.Context()); ref.kind == "" && !read && repo.initializedMS != nil && (err == nil || notExist(err)) {
		s.repositoryFound(repo.policyRepo, err == nil)
	}
	if notExist(err) {
		return storageNotFound
	}
	if err != nil {
		return s.failure(r.Context(), repo.policyRepo, err)
	}
	defer reader.Close()
	if _, read := readScope(r.Context()); ref.kind == "" && !read {
		if err := s.recordInitialization(r.Context(), repo, info.received); err != nil {
			return err
		}
	}
	stop := interruptStorage(r.Context(), s.clock.Now, http.NewResponseController(w).SetWriteDeadline)
	defer stop()
	w.Header().Set("Content-Type", "application/octet-stream")
	writer := storageContentWriter{ResponseWriter: w}
	http.ServeContent(&writer, r, ref.name, info.received, reader)
	if writer.errorStatus != 0 {
		return &httpx.Error{Status: writer.errorStatus, Code: "bad_request", Message: "unable to serve requested range"}
	}
	return nil
}

func (s *Storage) openObject(r *http.Request, repo repoStorage, ref objectRef) (io.ReadSeekCloser, objectInfo, error) {
	end := rangeEnd(r.Header.Get("Range"))
	view, err := s.readView(r.Context(), repo)
	if err != nil {
		return nil, objectInfo{}, err
	}
	return view.open(r.Context(), ref, end)
}

// readView is what a request reads: the repository, or its point-in-time view for a read token with a time.
func (s *Storage) readView(ctx context.Context, repo repoStorage) (repoView, error) {
	objects, err := s.objects(ctx, repo.policyRepo)
	if err != nil {
		return nil, err
	}
	grant, ok := readScope(ctx)
	if !ok || grant.asOfMS == nil {
		return objects, nil
	}
	return objects.view(ctx, time.UnixMilli(*grant.asOfMS))
}

// rangeEnd reads the end of a single-range request, so a bucket fetches only that range (S14-STO-3).
func rangeEnd(header string) func(int64) int64 {
	spec, ok := strings.CutPrefix(header, "bytes=")
	if !ok || strings.Contains(spec, ",") {
		return fullEnd
	}
	first, last, ok := strings.Cut(spec, "-")
	if !ok || first == "" || last == "" {
		return fullEnd
	}
	end, err := strconv.ParseInt(last, 10, 64)
	if err != nil || end < 0 {
		return fullEnd
	}
	return func(size int64) int64 { return min(size, end+1) }
}

// ServeContent supplies range handling. Route errors still use the hub's error schema.
type storageContentWriter struct {
	http.ResponseWriter
	errorStatus int
}

func (w *storageContentWriter) WriteHeader(status int) {
	if status >= 400 {
		w.errorStatus = status
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *storageContentWriter) Write(data []byte) (int, error) {
	if w.errorStatus != 0 {
		return len(data), nil
	}
	return w.ResponseWriter.Write(data)
}

func (s *Storage) list(w http.ResponseWriter, r *http.Request) error {
	kind := r.PathValue("type")
	if !slices.Contains(objectDirectories, kind) {
		return storageNotFound
	}
	repo, err := s.repository(r.Context())
	if err != nil {
		return err
	}
	view, err := s.readView(r.Context(), repo)
	if err != nil {
		return s.failure(r.Context(), repo.policyRepo, err)
	}
	const v2Type = "application/vnd.x.restic.rest.v2"
	v2 := strings.Contains(strings.Join(r.Header.Values("Accept"), ","), v2Type)
	contentType := "application/json"
	if v2 {
		contentType = v2Type
	}
	stop := interruptStorage(r.Context(), s.clock.Now, http.NewResponseController(w).SetWriteDeadline)
	defer stop()
	encoder := json.NewEncoder(w)
	prefix := "["
	err = view.list(r.Context(), kind, v2, func(name string, size int64) error {
		var value any = name
		if v2 {
			value = struct {
				Name string `json:"name"`
				Size int64  `json:"size"`
			}{Name: name, Size: size}
		}
		if prefix == "[" {
			w.Header().Set("Content-Type", contentType)
		}
		if _, err := io.WriteString(w, prefix); err != nil {
			return err
		}
		prefix = ","
		return encoder.Encode(value)
	})
	if err != nil {
		if prefix == "[" {
			return s.failure(r.Context(), repo.policyRepo, err)
		}
		return err
	}
	if prefix == "[" {
		w.Header().Set("Content-Type", contentType)
		_, err := io.WriteString(w, "[]")
		return err
	}
	_, err = io.WriteString(w, "]")
	return err
}

func (s *Storage) deleteObject(w http.ResponseWriter, r *http.Request) error {
	ref, err := s.object(r)
	if err != nil {
		return err
	}
	if ref.kind == "" || ref.kind == "keys" {
		return forbiddenStorage
	}
	repo, err := s.repository(r.Context())
	if err != nil {
		return err
	}
	objects, err := s.objects(r.Context(), repo.policyRepo)
	if err != nil {
		return s.failure(r.Context(), repo.policyRepo, err)
	}
	if s.policy != nil {
		err = s.policy.remove(r.Context(), repo.policyRepo, objects, ref)
	} else {
		err = removeWithoutPolicy(r.Context(), objects, ref)
	}
	if err != nil {
		return s.failure(r.Context(), repo.policyRepo, err)
	}
	w.WriteHeader(http.StatusOK)
	return nil
}

func removeWithoutPolicy(ctx context.Context, objects repoObjects, ref objectRef) error {
	if _, err := objects.stat(ctx, ref); notExist(err) {
		return nil
	} else if err != nil && !errors.Is(err, errNotRegular) {
		return err
	}
	if ref.kind != "locks" {
		return forbiddenStorage
	}
	if _, _, err := objects.removeLock(ctx, ref); err != nil && !notExist(err) {
		return err
	}
	return nil
}

func interruptStorage(ctx context.Context, now func() time.Time, setDeadline func(time.Time) error) func() {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		_ = setDeadline(now())
	})
	return func() {
		if !stop() {
			<-done
		}
	}
}
