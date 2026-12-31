package mcpserver

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/watchet-dev/watchet/internal/clock"
)

// caller calls the hub's routes for the owner of the token an MCP request came with.
type caller struct {
	hub     http.Handler
	request *http.Request
	base    string // the address of the token's workspace
	clock   clock.Clock
}

// answer keeps the response of a route.
type answer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (a *answer) Header() http.Header { return a.header }

func (a *answer) WriteHeader(status int) { a.status = cmp.Or(a.status, status) }

func (a *answer) Write(p []byte) (int, error) {
	a.WriteHeader(http.StatusOK)
	return a.body.Write(p)
}

func (c *caller) get(route string, query url.Values) (object, error) {
	return c.send(http.MethodGet, route+"?"+query.Encode(), nil)
}

// send calls a route of the workspace as the client of the MCP request would: with its token, from its address.
func (c *caller) send(method, route string, body any) (object, error) {
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			return nil, err
		}
	}
	address, err := url.Parse(c.base + route)
	if err != nil {
		return nil, err
	}
	req := *c.request // with its context, host and address
	req.Method, req.URL, req.RequestURI = method, address, ""
	req.Body, req.ContentLength, req.TransferEncoding = io.NopCloser(&payload), int64(payload.Len()), nil
	req.Header = http.Header{}
	for _, key := range []string{"Authorization", "X-Forwarded-For"} {
		req.Header[key] = slices.Clone(c.request.Header.Values(key))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := &answer{header: http.Header{}}
	c.hub.ServeHTTP(w, &req)
	if w.status >= 300 {
		return nil, refusal(w)
	}
	if w.body.Len() == 0 {
		return object{}, nil
	}
	decoder := json.NewDecoder(&w.body)
	decoder.UseNumber()
	var out object
	return out, decoder.Decode(&out)
}

// refusal words the error of a route for the assistant (S27-SRV-4).
func refusal(w *answer) error {
	var problem struct {
		Code, Message string
		Fields        map[string]struct{ Message string }
	}
	if err := json.Unmarshal(w.body.Bytes(), &problem); err != nil {
		return fmt.Errorf("the hub answered %d", w.status)
	}
	text := problem.Message + " (" + problem.Code + ")"
	for _, name := range slices.Sorted(maps.Keys(problem.Fields)) {
		text += "; " + name + ": " + problem.Fields[name].Message
	}
	switch problem.Code {
	case "forbidden":
		text += ". The API token, or its owner, does not have the right for this; a token with more rights is made in Account → API tokens"
	case "rate_limited":
		text += ". Try again in " + w.header.Get("Retry-After") + " s"
	}
	return errors.New(text)
}

// segment escapes an ID that goes into the path of a route.
func segment(id string) string { return url.PathEscape(id) }

// add registers a tool whose answer is JSON in a text, without an output schema: the assistant reads it either way.
func add[In any](server *mcp.Server, tool mcp.Tool, run func(In) (any, error)) {
	mcp.AddTool(server, &tool, func(_ context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		out, err := run(in)
		if err != nil {
			return nil, nil, err
		}
		var text strings.Builder
		encoder := json.NewEncoder(&text)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(out); err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimSpace(text.String())}}}, nil, nil
	})
}
