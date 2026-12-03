//go:build agents

package agentdist

import (
	"compress/gzip"
	"embed"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
	"github.com/watchet-dev/watchet/internal/version"
)

//go:embed bin/*.gz
var payloads embed.FS

type binary struct {
	sha256 string
	size   int64
}

func handler() httpx.Handler {
	active := make(chan struct{}, 4)
	return func(w http.ResponseWriter, r *http.Request) error {
		arch := r.PathValue("arch")
		bin, found := binaries[arch]
		if !found {
			return &httpx.Error{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
		}
		select {
		case active <- struct{}{}:
			defer func() { <-active }()
		default:
			return &httpx.Error{
				Status: http.StatusServiceUnavailable, Code: "busy",
				Message: "too many agent downloads", RetryAfter: 5 * time.Second,
			}
		}
		if r.Method == http.MethodHead {
			downloadHeaders(w.Header(), bin)
			w.WriteHeader(http.StatusOK)
			return nil
		}
		file, err := payloads.Open("bin/" + arch + ".gz")
		if err != nil {
			return err
		}
		defer file.Close()
		reader, err := gzip.NewReader(file)
		if err != nil {
			return err
		}
		defer reader.Close()
		downloadHeaders(w.Header(), bin)
		w.WriteHeader(http.StatusOK)
		written, err := io.CopyBuffer(w, io.LimitReader(reader, bin.size), make([]byte, 32<<10))
		if err == nil && written != bin.size {
			return io.ErrUnexpectedEOF
		}
		return err
	}
}

func downloadHeaders(h http.Header, bin binary) {
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.FormatInt(bin.size, 10))
	h.Set("Content-Disposition", `attachment; filename="watchet-agent"`)
	h.Set("X-Checksum-SHA256", bin.sha256)
	h.Set("Cache-Control", "no-cache")
}

func writeDeadline() httpx.RouteOption { return httpx.LongWrite(10 * time.Minute) }

func installHandler(origin func() string) httpx.Handler {
	return serveInstall(origin, version.Version, Checksums{
		AMD64: binaries["amd64"].sha256, ARM64: binaries["arm64"].sha256, ARMv7: binaries["armv7"].sha256,
	})
}
