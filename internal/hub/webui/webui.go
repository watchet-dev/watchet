// Package webui serves the embedded single-page application.
package webui

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/access"
	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

const (
	index       = "index.html"
	placeholder = "<!doctype html><html lang=\"en\"><title>Watchet</title><p>The UI is not built. Run <code>make web</code> and rebuild the hub.</p></html>"
)

type asset struct {
	etag, contentType string
	size              int
}

// Handler holds the asset metadata computed before the server starts.
type Handler struct {
	build       fs.FS
	assets      map[string]asset
	csp         string
	placeholder bool
}

// New indexes the build and prepares the index's content security policy.
func New(build fs.FS) (*Handler, error) {
	h := &Handler{build: build, assets: make(map[string]asset)}
	var scripts []string
	err := fs.WalkDir(build, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		data, err := fs.ReadFile(build, name)
		if err != nil {
			return err
		}
		h.assets[name] = describe(name, data)
		if name == index {
			scripts = inlineScriptHashes(string(data))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("index web build: %w", err)
	}
	if _, found := h.assets[index]; !found {
		h.placeholder = true
		h.assets[index] = describe(index, []byte(placeholder))
	}
	h.csp = "default-src 'self'; script-src 'self'"
	for _, hash := range scripts {
		h.csp += " " + hash
	}
	h.csp += "; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'; object-src 'none'"
	return h, nil
}

func describe(name string, data []byte) asset {
	digest := sha256.Sum256(data)
	contentType := mime.TypeByExtension(path.Ext(name))
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	return asset{etag: fmt.Sprintf("\"%x\"", digest[:8]), contentType: contentType, size: len(data)}
}

// Register installs the SPA catch-all on the UI host. Search engines are kept from a status page unless it is indexed
// (S21-PUB-4).
func (h *Handler) Register(r *httpx.Router, publicURL func() string, indexed func(slug string) bool) {
	r.Handle("GET /{path...}", access.Public, func(w http.ResponseWriter, req *http.Request) error {
		if slug, ok := strings.CutPrefix(req.URL.Path, "/status/"); ok && !indexed(strings.TrimSuffix(slug, "/")) {
			w.Header().Set("X-Robots-Tag", "noindex")
		}
		h.Serve(w, req, strings.HasPrefix(publicURL(), "https://"))
		return nil
	})
}

// Serve serves the asset or falls back to the SPA shell.
func (h *Handler) Serve(w http.ResponseWriter, r *http.Request, secure bool) {
	headers := w.Header()
	headers.Set("X-Frame-Options", "DENY")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Referrer-Policy", "same-origin")
	headers.Set("Cache-Control", "no-cache")
	if secure {
		headers.Set("Strict-Transport-Security", "max-age=31536000")
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		headers.Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if name == "" && r.URL.Path == "/" {
		name = index
	}
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") ||
		name == "api" || name == "dl" || strings.HasPrefix(name, "api/") || strings.HasPrefix(name, "dl/") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	original, exists := h.assets[name]
	if strings.HasSuffix(r.URL.Path, "/") && r.URL.Path != "/" {
		exists = false
	}
	if !exists {
		if strings.Contains(path.Base(name), ".") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		name, original = index, h.assets[index]
	}
	representation, encoding := name, ""
	if name != index || !h.placeholder {
		representation, encoding = h.negotiate(headers, r, name)
	}
	headers.Set("ETag", h.assets[representation].etag)
	headers.Set("Content-Type", original.contentType)
	if encoding != "" {
		headers.Set("Content-Encoding", encoding)
		// ServeContent omits Content-Length for encoded responses.
		headers.Set("Content-Length", strconv.Itoa(h.assets[representation].size))
		// A range of an encoded body would contradict that length; serve encoded variants whole.
		r.Header.Del("Range")
		r.Header.Del("If-Range")
	}
	if strings.HasPrefix(name, "_app/immutable/") {
		headers.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	if strings.HasPrefix(original.contentType, "text/html") {
		headers.Set("Content-Security-Policy", h.csp)
	}
	if name == index && h.placeholder {
		http.ServeContent(w, r, name, time.Time{}, strings.NewReader(placeholder))
		return
	}
	file, err := h.build.Open(representation)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	defer file.Close()
	content, ok := file.(io.ReadSeeker)
	if !ok {
		data, err := io.ReadAll(file)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		content = bytes.NewReader(data)
	}
	http.ServeContent(w, r, name, time.Time{}, content)
}

func (h *Handler) negotiate(headers http.Header, r *http.Request, name string) (string, string) {
	_, brotli := h.assets[name+".br"]
	_, gzip := h.assets[name+".gz"]
	if !brotli && !gzip {
		return name, ""
	}
	headers.Add("Vary", "Accept-Encoding")
	allowed := encodings(r.Header.Values("Accept-Encoding"))
	switch {
	case brotli && allows(allowed, "br"):
		return name + ".br", "br"
	case gzip && allows(allowed, "gzip"):
		return name + ".gz", "gzip"
	default:
		return name, ""
	}
}

func encodings(values []string) map[string]bool {
	result := make(map[string]bool)
	for _, value := range values {
		for member := range strings.SplitSeq(value, ",") {
			name, params, hasParams := strings.Cut(strings.ToLower(member), ";")
			allowed := true
			if hasParams {
				key, weight, ok := strings.Cut(strings.TrimSpace(params), "=")
				q, err := strconv.ParseFloat(weight, 64)
				allowed = ok && key == "q" && err == nil && q > 0 && q <= 1
			}
			result[strings.TrimSpace(name)] = allowed
		}
	}
	return result
}

func allows(values map[string]bool, name string) bool {
	if allowed, found := values[name]; found {
		return allowed
	}
	return values["*"]
}
