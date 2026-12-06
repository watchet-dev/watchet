// Command sentrycapture records synthetic SDK requests for offline replay.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const maxBody = 1 << 20

var (
	fixtureName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	headerKey   = regexp.MustCompile(`(?i)([ ,]sentry_key\s*=\s*)(?:"[^"]*"|[^,\s]*)`)
)

type recordedRequest struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Query   string            `json:"query"`
	Headers map[string]string `json:"headers"`
}

func main() {
	port := flag.String("port", "8086", "loopback server port")
	dir := flag.String("out", "internal/hub/errtrack/testdata/sentry", "capture directory")
	name := flag.String("name", "", "capture name, such as browser-typeerror")
	static := flag.String("static", "test/sdk/browser", "directory to serve")
	flag.Parse()
	if !fixtureName.MatchString(*name) {
		fmt.Fprintln(os.Stderr, "-name must contain lower-case letters or numbers separated by hyphens")
		os.Exit(2)
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", *port))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	server := &http.Server{Handler: newCapture(*dir, *name, *static), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second}
	fmt.Fprintln(os.Stderr, "Capture listening on", listener.Addr(), "for", *name)
	if err := server.Serve(listener); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func newCapture(dir, name, static string) http.Handler {
	mux := http.NewServeMux()
	for _, endpoint := range []string{"envelope", "store"} {
		for _, suffix := range []string{"", "/{$}"} {
			path := "/api/{pid}/" + endpoint + suffix
			mux.HandleFunc("OPTIONS "+path, func(w http.ResponseWriter, _ *http.Request) {
				corsHeaders(w.Header())
				w.WriteHeader(http.StatusNoContent)
			})
			mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
				corsHeaders(w.Header())
				reader := http.MaxBytesReader(w, r.Body, maxBody)
				if err := saveCapture(dir, name, requestMetadata(r), reader); err != nil {
					http.Error(w, "capture could not be saved", http.StatusBadRequest)
					fmt.Fprintln(os.Stderr, "capture failed for", name)
					return
				}
				fmt.Fprintln(os.Stderr, "Captured", name)
				w.Header().Set("Content-Type", "application/json")
				var id [16]byte
				rand.Read(id[:])
				_ = json.NewEncoder(w).Encode(map[string]string{"id": hex.EncodeToString(id[:])})
			})
		}
	}
	mux.Handle("/", http.FileServer(http.Dir(static)))
	return mux
}

func requestMetadata(r *http.Request) recordedRequest {
	query := r.URL.Query()
	if query.Has("sentry_key") {
		query.Set("sentry_key", "<key>")
	}
	headers := make(map[string]string)
	for _, name := range []string{"Content-Type", "Content-Encoding", "X-Sentry-Auth", "User-Agent", "Origin"} {
		if value := r.Header.Get(name); value != "" {
			if name == "X-Sentry-Auth" {
				value = headerKey.ReplaceAllString(value, "${1}<key>")
			}
			headers[name] = value
		}
	}
	return recordedRequest{r.Method, r.URL.Path, query.Encode(), headers}
}

func saveCapture(dir, name string, meta recordedRequest, body io.Reader) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	temp, err := os.MkdirTemp(dir, ".capture-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	root, err := os.OpenRoot(temp)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile("body.bin", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, body)
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := root.WriteFile("request.json", append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(temp, filepath.Join(dir, name))
}

func corsHeaders(h http.Header) {
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "content-type, content-encoding, x-sentry-auth, authorization, sentry-trace, baggage")
	h.Set("Access-Control-Expose-Headers", "retry-after")
	h.Set("Access-Control-Max-Age", "86400")
}
