package egress

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestS1_EGR_9_ResponseHeaderLimit(t *testing.T) {
	t.Parallel()
	for _, http2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("http2=%v", http2), func(t *testing.T) {
			t.Parallel()
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count := 50
				if r.URL.Path == "/large" {
					count = 70
				}
				for i := range count {
					w.Header().Set(fmt.Sprintf("X-Fill-%d", i), strings.Repeat("a", 1000))
				}
			}))
			server.EnableHTTP2 = http2
			server.StartTLS()
			t.Cleanup(server.Close)
			roots := x509.NewCertPool()
			roots.AddCert(server.Certificate())
			s := New(func(context.Context, string) (bool, error) { return true, nil }, nil)
			s.testHooks.Store(&resolverOverrides{loopback: true, roots: roots})
			client, err := s.Probe(t.Context(), "w", ProbeOptions{})
			if err != nil {
				t.Fatal(err)
			}
			resp, err := client.Do(testRequest(t, server.URL+"/usual"))
			if err != nil {
				t.Fatalf("50 KB of headers: %v", err)
			}
			_ = resp.Body.Close()
			if (resp.ProtoMajor == 2) != http2 {
				t.Fatalf("answered over %s", resp.Proto)
			}
			resp, err = client.Do(testRequest(t, server.URL+"/large"))
			if err == nil {
				_ = resp.Body.Close()
			}
			if !errors.Is(err, ErrHeadersTooLarge) {
				t.Fatalf("70 KB of headers: %v", err)
			}
		})
	}
}
