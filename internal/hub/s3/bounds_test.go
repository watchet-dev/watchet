package s3_test

import (
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/s3"
	"github.com/watchet-dev/watchet/internal/hub/s3/s3test"
)

// answering is a client whose every request gets the body answer returns.
func answering(t *testing.T, answer func(*http.Request) io.Reader) *s3.Client {
	t.Helper()
	server := s3test.New(clock.Real().Now)
	t.Cleanup(server.Close)
	h := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(answer(r)), Request: r}, nil
	})}
	c, err := s3.New(server.Config("bucket"), h, clock.Real().Now)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func versionsPage(entries int, next string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+`<ListVersionsResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><IsTruncated>%t</IsTruncated>`, next != "")
	if next != "" {
		fmt.Fprintf(&b, "<NextKeyMarker>%s</NextKeyMarker><NextVersionIdMarker>v</NextVersionIdMarker>", next)
	}
	for i := range entries {
		key := fmt.Sprintf("%06d", i)
		key += strings.Repeat("k", 1024-len(key))
		fmt.Fprintf(&b, `<Version><Key>%s</Key><VersionId>%064d</VersionId><IsLatest>true</IsLatest>`+
			`<LastModified>2026-01-02T03:04:05.000Z</LastModified><ETag>&quot;%032d&quot;</ETag><Size>16777216</Size>`+
			`<Owner><ID>%064d</ID><DisplayName>owner</DisplayName></Owner><StorageClass>STANDARD</StorageClass></Version>`, key, i, i, i)
	}
	b.WriteString("</ListVersionsResult>\n")
	return b.String()
}

func TestS14_S3_6_ListingMemoryIsBounded(t *testing.T) {
	const mib = 1 << 20
	for name, page := range map[string]string{
		"unknown elements":   "<r>" + strings.Repeat("<a/>", mib) + "</r>",
		"too many entries":   versionsPage(2100, ""),
		"deep nesting":       "<r>" + strings.Repeat("<a>", mib) + strings.Repeat("</a>", mib) + "</r>",
		"many attributes":    "<r><Version" + strings.Repeat(` a=""`, mib) + "/></r>",
		"many fields":        "<r><Version>" + strings.Repeat("<Size>1</Size>", mib) + "</Version></r>",
		"one endless value":  "<r><NextKeyMarker>" + strings.Repeat("n", 4*mib) + "</NextKeyMarker></r>",
		"a value in pieces":  "<r><NextKeyMarker>" + strings.Repeat("n<!---->", mib) + "</NextKeyMarker></r>",
		"cut in the middle":  "<r><Version><Key>k</Key>",
		"crossed elements":   "<r><Version><Key>k</Version></Key></r>",
		"nothing":            "",
		"a size that is not": "<r><Version><Size>many</Size></Version></r>",
	} {
		t.Run(name, func(t *testing.T) {
			c := answering(t, func(*http.Request) io.Reader { return strings.NewReader(page) })
			for call, list := range map[string]func() error{
				"versions": func() error { return c.ListVersions(t.Context(), "p", func(s3.Version) error { return nil }) },
				"objects":  func() error { return c.List(t.Context(), "p", func(s3.Listed) error { return nil }) },
			} {
				if call == "objects" && name == "a size that is not" {
					continue // Version is not an entry of an object listing.
				}
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				err := list()
				runtime.ReadMemStats(&after)
				if err == nil {
					t.Fatalf("%s: the answer was accepted", call)
				}
				// Everything the call allocated, freed or not, so the peak is below it.
				if got := after.TotalAlloc - before.TotalAlloc; got > 48*mib {
					t.Fatalf("%s allocated %d MiB", call, got/mib)
				}
			}
		})
	}
}

func TestS14_S3_6_FullPageOfLongKeysFits(t *testing.T) {
	c := answering(t, func(r *http.Request) io.Reader {
		if r.URL.Query().Get("key-marker") == "" {
			return strings.NewReader(versionsPage(1000, "next"))
		}
		return strings.NewReader(versionsPage(1, ""))
	})
	count := 0
	var last s3.Version
	if err := c.ListVersions(t.Context(), "p", func(v s3.Version) error {
		count++
		if count == 1000 {
			last = v
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 1001 || len(last.Key) != 1024 || last.VersionID != fmt.Sprintf("%064d", 999) || last.Size != 16<<20 ||
		!last.Latest || last.DeleteMarker || last.LastModified.Year() != 2026 {
		t.Fatalf("%d entries, the thousandth %+v", count, last)
	}
}

func TestS14_S3_4_SmallAnswersAreBounded(t *testing.T) {
	c := answering(t, func(*http.Request) io.Reader {
		return strings.NewReader("<r><Status>Enabled</Status>" + strings.Repeat(" ", 64<<10) + "</r>")
	})
	if status, err := c.Versioning(t.Context()); err == nil {
		t.Fatalf("a large versioning answer was accepted: %q", status)
	}
	if _, err := c.ObjectLock(t.Context()); err == nil {
		t.Fatal("a large object lock answer was accepted")
	}
	if err := c.Delete(t.Context(), "k", ""); err == nil {
		t.Fatal("a large answer to a delete was accepted")
	}
}

func TestS14_S3_6_PageLimit(t *testing.T) {
	requests := 0
	c := answering(t, func(*http.Request) io.Reader {
		requests++
		return strings.NewReader(fmt.Sprintf("<r><IsTruncated>true</IsTruncated><NextContinuationToken>t%d</NextContinuationToken>"+
			"<NextKeyMarker>k%d</NextKeyMarker></r>", requests, requests))
	}).WithMaxPages(3)
	if err := c.List(t.Context(), "p", func(s3.Listed) error { return nil }); err == nil || requests != 3 {
		t.Fatalf("objects: %d requests, %v", requests, err)
	}
	requests = 0
	if err := c.ListVersions(t.Context(), "p", func(s3.Version) error { return nil }); err == nil || requests != 3 {
		t.Fatalf("versions: %d requests, %v", requests, err)
	}
}
