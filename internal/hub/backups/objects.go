package backups

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func (s *Storage) upload(w http.ResponseWriter, r *http.Request) error {
	s.metrics.uploads.Add(1)
	defer s.metrics.uploads.Add(-1)
	path, name, err := s.object(r)
	if err != nil {
		return err
	}
	if r.ContentLength < 0 || r.ContentLength == 0 && r.Header.Get("Content-Length") == "" {
		return &httpx.Error{Status: http.StatusLengthRequired, Code: "length_required", Message: "Content-Length is required"}
	}
	if r.ContentLength > maxObjectBytes {
		return &httpx.Error{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: "request body is too large"}
	}
	repo, err := s.repository(r.Context())
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	stop := interruptStorage(r.Context(), s.clock.Now, http.NewResponseController(w).SetReadDeadline)
	defer stop()
	if _, err := root.Lstat(path); err == nil {
		if name == "config" {
			return forbiddenStorage
		}
		if err := copyUpload(io.Discard, r, name); err != nil {
			return err
		}
		w.WriteHeader(http.StatusOK)
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var state *repositoryState
	var admission *reservation
	if s.policy != nil {
		state = s.policy.track(repo.policyRepo)
		admission, err = s.policy.reserve(r.Context(), state, repo.workspace, r.ContentLength)
		if err != nil {
			return err
		}
		defer admission.finish(false)
	}
	temp := filepath.Join(repoDirectory(r), ".tmp", "upload-"+rand.Text())
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrNotExist) {
		return storageNotFound
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(temp) }()
	defer f.Close()
	if err := copyUpload(f, r, name); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	now, err := linkUpload(r.Context(), root, temp, path, state, admission, s.clock)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			if name == "config" {
				return forbiddenStorage
			}
			w.WriteHeader(http.StatusOK)
			return nil
		}
		return err
	}
	if err := root.Remove(temp); err != nil {
		return err
	}
	if err := syncDirectory(root, filepath.Dir(path)); err != nil {
		return err
	}
	if name == "config" {
		if err := s.recordInitialization(r.Context(), repo, now); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusOK)
	return nil
}

func linkUpload(ctx context.Context, root *os.Root, temp, path string, state *repositoryState, admission *reservation, c clock.Clock) (time.Time, error) {
	if state != nil {
		if err := state.files.LockContext(ctx); err != nil {
			return time.Time{}, storageBadRequest("upload interrupted")
		}
		defer state.files.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return time.Time{}, storageBadRequest("upload interrupted")
	}
	now := c.Now()
	if err := root.Chtimes(temp, now, now); err != nil {
		return time.Time{}, err
	}
	if err := root.Link(temp, path); err != nil {
		return time.Time{}, err
	}
	admission.finish(true)
	return now, nil
}

func copyUpload(to io.Writer, r *http.Request, name string) error {
	digest := sha256.New()
	n, err := io.CopyBuffer(io.MultiWriter(to, digest), io.LimitReader(r.Body, r.ContentLength), make([]byte, copyBufferBytes))
	if err != nil || n != r.ContentLength || r.Context().Err() != nil {
		return storageBadRequest("incomplete upload")
	}
	if name != "config" && hex.EncodeToString(digest.Sum(nil)) != name {
		return storageBadRequest("hash mismatch")
	}
	return nil
}

func syncDirectory(root *os.Root, path string) error {
	dir, err := root.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func (s *Storage) download(w http.ResponseWriter, r *http.Request) error {
	path, name, err := s.object(r)
	if err != nil {
		return err
	}
	repo, err := s.repository(r.Context())
	if err != nil {
		return err
	}
	root, view, err := s.readRoot(r)
	if err != nil {
		return err
	}
	defer root.Close()
	if view != nil {
		kind := r.PathValue("type")
		path, err = view.find(path, kind, name)
		if errors.Is(err, os.ErrNotExist) {
			return storageNotFound
		}
		if err != nil {
			return err
		}
	}
	f, err := root.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return storageNotFound
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return storageNotFound
	}
	if _, read := readScope(r.Context()); name == "config" && !read {
		if err := s.recordInitialization(r.Context(), repo, info.ModTime()); err != nil {
			return err
		}
	}
	stop := interruptStorage(r.Context(), s.clock.Now, http.NewResponseController(w).SetWriteDeadline)
	defer stop()
	w.Header().Set("Content-Type", "application/octet-stream")
	writer := storageContentWriter{ResponseWriter: w}
	http.ServeContent(&writer, r, name, info.ModTime(), f)
	if writer.errorStatus != 0 {
		return &httpx.Error{Status: writer.errorStatus, Code: "bad_request", Message: "unable to serve requested range"}
	}
	return nil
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
	if _, err := s.repository(r.Context()); err != nil {
		return err
	}
	root, view, err := s.readRoot(r)
	if err != nil {
		return err
	}
	defer root.Close()
	const v2Type = "application/vnd.x.restic.rest.v2"
	v2 := strings.Contains(strings.Join(r.Header.Values("Accept"), ","), v2Type)
	contentType := "application/json"
	if v2 {
		contentType = v2Type
	}
	w.Header().Set("Content-Type", contentType)
	stop := interruptStorage(r.Context(), s.clock.Now, http.NewResponseController(w).SetWriteDeadline)
	defer stop()
	dir := filepath.Join(repoDirectory(r), kind)
	encoder := json.NewEncoder(w)
	prefix := "["
	write := func(entry os.DirEntry) error {
		name := entry.Name()
		if !hexName(name, 64) || !entry.Type().IsRegular() {
			return nil
		}
		var value any = name
		if v2 {
			info, err := entry.Info()
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			value = struct {
				Name string `json:"name"`
				Size int64  `json:"size"`
			}{Name: name, Size: info.Size()}
		}
		if _, err := io.WriteString(w, prefix); err != nil {
			return err
		}
		prefix = ","
		return encoder.Encode(value)
	}
	if view != nil {
		err = view.walk(repoDirectory(r), kind, write)
	} else {
		err = walkLiveObjects(root, dir, kind, func(_ string, entry os.DirEntry) error { return write(entry) })
	}
	if err != nil {
		return err
	}
	if prefix == "[" {
		_, err := io.WriteString(w, "[]")
		return err
	}
	_, err = io.WriteString(w, "]")
	return err
}

func scanDirectory(root *os.Root, path string, visit func(os.DirEntry) error) error {
	dir, err := root.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		batch, err := dir.ReadDir(64)
		for _, item := range batch {
			if err := visit(item); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (s *Storage) deleteObject(w http.ResponseWriter, r *http.Request) error {
	path, name, err := s.object(r)
	if err != nil {
		return err
	}
	kind := r.PathValue("type")
	if kind == "" || kind == "keys" {
		return forbiddenStorage
	}
	repo, err := s.repository(r.Context())
	if err != nil {
		return err
	}
	if s.policy != nil {
		if err := s.policy.remove(r.Context(), repo.policyRepo, path, kind, name); err != nil {
			return err
		}
		w.WriteHeader(http.StatusOK)
		return nil
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Stat(path); errors.Is(err, os.ErrNotExist) {
		w.WriteHeader(http.StatusOK)
		return nil
	} else if err != nil {
		return err
	}
	if kind != "locks" {
		return forbiddenStorage
	}
	if err := root.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	w.WriteHeader(http.StatusOK)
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
