package s3

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

// endingBody ends the request's context after some bytes and goes on answering, as buffered data would.
type endingBody struct {
	io.Reader
	left int
	end  context.CancelFunc
}

func (b *endingBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if b.left -= n; b.left <= 0 {
		b.end()
	}
	return n, err
}

func TestS14_S3_6_DeadlineEndsDecoding(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	page := "<r>" + strings.Repeat("<Version><Key>"+strings.Repeat("k", 1000)+"</Key></Version>", 1000) + "</r>"
	body := &endingBody{Reader: strings.NewReader(page), left: 64 << 10, end: cancel}
	if _, err := decodePage(ctx, body, []string{"Version"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if body.left < -(64 << 10) {
		t.Fatalf("read %d bytes after the context ended", -body.left)
	}
}
