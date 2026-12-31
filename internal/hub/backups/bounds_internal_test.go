package backups

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/clock"
	"github.com/watchet-dev/watchet/internal/hub/s3"
)

func TestS14_STO_7_ReceiptsAreBounded(t *testing.T) {
	var l landedSnapshots
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	found := func(repo string, n int) (count int) {
		for i := range n {
			if _, ok := l.get(repo, fmt.Sprint(i)); ok {
				count++
			}
		}
		return count
	}
	const uploads = 5000
	l.add("quiet", "0", start)
	l.add("quiet", "1", start.Add(time.Hour))
	began := time.Now()
	for i := range uploads {
		l.add("busy", fmt.Sprint(i), start.Add(time.Hour))
	}
	t.Logf("%d receipts in %s", uploads, time.Since(began))
	if got := found("busy", uploads); got != maxLandedSnapshots {
		t.Fatalf("a busy repository keeps %d receipts, want %d", got, maxLandedSnapshots)
	}
	if at, ok := l.get("busy", fmt.Sprint(uploads-1)); !ok || !at.Equal(start.Add(time.Hour)) {
		t.Fatalf("the newest receipt = %v, %t", at, ok)
	}
	if got := found("quiet", 2); got != 2 {
		t.Fatalf("a busy repository left the other %d receipts of 2", got)
	}
	// A name stored again keeps its newer receipt when the older one expires.
	l.add("quiet", "0", start.Add(2*time.Hour))
	l.add("other", "0", start.Add(25*time.Hour+time.Minute))
	if at, ok := l.get("quiet", "0"); !ok || !at.Equal(start.Add(2*time.Hour)) {
		t.Fatalf("receipt of a name stored again = %v, %t", at, ok)
	}
	if _, ok := l.get("quiet", "1"); ok {
		t.Fatal("a receipt older than a day is still there")
	}
	if got := found("busy", uploads); got != 0 {
		t.Fatalf("%d expired receipts of a repository without new uploads stay", got)
	}
}

func TestS14_MOV_1_FilesOfARepositoryAreBounded(t *testing.T) {
	full := nameSet{keys: make([]uint64, maxListedNames)}
	if err := full.add(1); !errors.Is(err, errTooManyFiles) {
		t.Fatalf("one file more: %v", err)
	}
	const count = 100_000
	name := func(i int) string { return fmt.Sprintf("%016x%048x", i, 0) }
	var files nameSet
	for i := range count {
		if err := files.add(fileKey(objectRef{"data", name(i)}, 100)); err != nil {
			t.Fatal(err)
		}
	}
	for ref, size := range map[objectRef]int64{
		{"data", name(0)}: 100, {"data", name(count - 1)}: 100,
	} {
		if !files.has(fileKey(ref, size)) {
			t.Errorf("%v is not found", ref)
		}
	}
	for ref, size := range map[objectRef]int64{
		{"data", name(0)}: 1 << 20, {"index", name(0)}: 100, {"data", name(1 << 40)}: 100, {"", "config"}: 100,
	} {
		if files.has(fileKey(ref, size)) {
			t.Errorf("%v of %d bytes is taken for another file", ref, size)
		}
	}
}

// The read tokens of all workspaces share the places of the hub; a server keeps its own.
func TestS5_AUTH_3_ReadsOfTheHub(t *testing.T) {
	s := NewStorage(t.TempDir(), nil, nil, nil)
	var release []func()
	take := func(places map[string]int) error {
		done, err := s.acquire(places)
		if err == nil {
			release = append(release, done)
		}
		return err
	}
	for i := range maxReads {
		if err := take(readPlaces("GET", fmt.Sprint("token", i/maxInFlight), fmt.Sprint("workspace", i/maxWorkspaceReads))); err != nil {
			t.Fatalf("read %d: %v", i, err)
		}
	}
	if err := take(readPlaces("GET", "another", "another")); err == nil {
		t.Fatal("a read over the limit of the hub was taken")
	}
	if err := errors.Join(take(readPlaces("HEAD", "another", "another")), take(map[string]int{"server": maxInFlight})); err != nil {
		t.Fatalf("restores took the places of others: %v", err)
	}
	for _, done := range release {
		done()
	}
	if len(s.inFlight) != 0 {
		t.Fatalf("places stay taken: %v", s.inFlight)
	}
}

func TestS5_HK_2_ReconcileKeepsABoundedNumberOfNames(t *testing.T) {
	names := snapshotNames{}
	for i := range maxSnapshotNames {
		if err := names.add(fmt.Sprintf("%064x", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := names.add(strings.Repeat("0", 64)); err != nil {
		t.Fatalf("a name already there: %v", err)
	}
	if err := names.add(strings.Repeat("f", 64)); err == nil {
		t.Fatal("one name over the limit was accepted")
	}
	if !names.has(fmt.Sprintf("%064x", 7)) || names.has(strings.Repeat("e", 64)) || names.has("short") {
		t.Fatal("wrong names are present")
	}
}

type answerFunc func(*http.Request) string

func (f answerFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(f(r))), Request: r}, nil
}

func TestS14_STO_6_VersionsOfOneKeyAreBounded(t *testing.T) {
	t.Parallel()
	const version = "<LastModified>2020-01-01T00:00:00Z</LastModified>"
	pages, deleted := 0, 0
	client, err := s3.New(s3.Config{Endpoint: "https://s3.test", Region: "r", Bucket: "bucket", AccessKeyID: "a", SecretAccessKey: "s"},
		&http.Client{Transport: answerFunc(func(r *http.Request) string {
			if r.Method == http.MethodDelete {
				deleted++
				return ""
			}
			pages++
			next := fmt.Sprintf("<IsTruncated>true</IsTruncated><NextKeyMarker>p/config</NextKeyMarker><NextVersionIdMarker>%d</NextVersionIdMarker>", pages)
			last := ""
			if pages%20 == 0 {
				next, last = "", "<Version><Key>p/index</Key><VersionId>v</VersionId>"+version+"</Version>"
			}
			return "<r>" + next + strings.Repeat("<Version><Key>p/config</Key><VersionId>v</VersionId>"+version+"</Version>"+
				"<DeleteMarker><Key>p/config</Key><VersionId>m</VersionId>"+version+"</DeleteMarker>", 500) + last + "</r>"
		})}, clock.Real().Now)
	if err != nil {
		t.Fatal(err)
	}
	b := &bucketObjects{client: client, prefix: "p/", versioned: true, hub: true}
	seen := map[string]int{}
	if err := b.keyVersions(t.Context(), "", func(path string, entries []s3.Version, cut bool) error {
		seen[path] = len(entries)
		if cut != (path == "config") {
			t.Errorf("%s: cut = %t", path, cut)
		}
		return nil
	}); err != nil || seen["config"] != maxKeyVersions || seen["index"] != 1 {
		t.Fatalf("one key with too many versions hid the rest: %v, %v", seen, err)
	}
	if _, _, err := b.pruneTrash(t.Context(), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 30); err != nil || deleted != maxKeyVersions-1 {
		t.Fatalf("cleaning deleted %d expired entries: %v", deleted, err)
	}
}
