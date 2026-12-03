//go:build !agents

package agentdist

import (
	"net/http"

	"github.com/watchet-dev/watchet/internal/hub/httpx"
)

func handler() httpx.Handler {
	return func(http.ResponseWriter, *http.Request) error {
		return &httpx.Error{
			Status: http.StatusNotFound, Code: "not_found",
			Message: "agent binaries are not embedded in this build; use the Docker image",
		}
	}
}

func writeDeadline() httpx.RouteOption { return httpx.LongWrite(0) }

func installHandler(func() string) httpx.Handler { return handler() }
