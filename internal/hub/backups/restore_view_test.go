package backups_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/watchet-dev/watchet/internal/hub/gateway"
)

func TestS5_TOK_5_S5_4_SameDayTrashKeepsHistoricalReceipt(t *testing.T) {
	f, m := newPolicyFixture(t)
	connectPolicyAgent(t, f, m)
	if _, err := m.app.Gateway.Send(t.Context(), f.server, maintenanceCommand, struct{}{}, gateway.SendOpts{}); err != nil {
		t.Fatal(err)
	}
	const payload = "identical index contents"
	name := nameOf(payload)
	path := "index/" + name
	f.do(t, "POST", path, strings.NewReader(payload), 200)
	at := f.hub.Clock().Now().UnixMilli()
	f.hub.Clock().Advance(time.Second)
	f.do(t, "DELETE", path, nil, 200)
	f.do(t, "POST", path, strings.NewReader(payload), 200)
	f.do(t, "DELETE", path, nil, 200)
	header := readTokenHeader(seedReadToken(t, f, false, &at))
	list, _ := f.do(t, "GET", "index/", nil, 200, "Authorization", header)
	if !strings.Contains(string(list), name) {
		t.Fatal("historical index disappeared from the listing")
	}
	got, _ := f.do(t, "GET", path, nil, 200, "Authorization", header)
	if string(got) != payload {
		t.Fatal("historical index contained the wrong bytes")
	}
}

func TestS5_TOK_2_LongDownloadChecksIssuerAndExpiry(t *testing.T) {
	for _, mode := range []string{"membership", "expiry"} {
		t.Run(mode, func(t *testing.T) {
			f := newStorageFixture(t)
			f.do(t, "POST", "?create=true", nil, 200)
			const size = 128 << 20
			name := nameOf("sparse fixture")
			path := filepath.Join(f.root, "restic", f.server, "index", name)
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(path, size); err != nil {
				t.Fatal(err)
			}
			raw := seedReadToken(t, f, mode == "membership", nil)
			req, err := f.request(t.Context(), "GET", "index/"+name, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", readTokenHeader(raw))
			res, err := f.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != 200 {
				t.Fatalf("download status = %d", res.StatusCode)
			}
			if mode == "membership" {
				f.hub.Exec(t, "DELETE FROM workspace_members WHERE user_id=(SELECT id FROM users WHERE email='dev@test.local')")
				f.hub.Clock().Advance(30 * time.Second)
			} else {
				f.hub.Clock().Advance(time.Hour)
			}
			// Leave the socket backpressured until authorization stops the writer.
			time.Sleep(25 * time.Millisecond)
			n, err := io.Copy(io.Discard, res.Body)
			if err == nil || n == size {
				t.Fatalf("download survived authorization expiry: %d, %v", n, err)
			}
		})
	}
}

func TestS5_TOK_5_ResticRestoresHistoricalView(t *testing.T) {
	f := newStorageFixture(t)
	run := fixtureRestic(t, f)
	run(f.server, f.token, "init")
	source := filepath.Join(t.TempDir(), "db.sql")
	const original = "SELECT 7;\n"
	if err := os.WriteFile(source, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	run(f.server, f.token, "backup", source)
	at := f.hub.Clock().Now().UnixMilli()
	f.hub.Clock().Advance(time.Second)
	repo := filepath.Join(f.root, "restic", f.server)
	for _, kind := range []string{"data", "index", "snapshots"} {
		err := filepath.WalkDir(filepath.Join(repo, kind), func(_ string, entry os.DirEntry, err error) error {
			if err == nil && entry.Type().IsRegular() {
				moveFixtureToTrash(t, f, kind, entry.Name())
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"index", "keys", "locks"} {
		contents := "added-" + kind
		f.do(t, "POST", kind+"/"+nameOf(contents), strings.NewReader(contents), 200)
	}
	target := t.TempDir()
	user, password, _ := strings.Cut(seedReadToken(t, f, false, &at), " ")
	run(user, password, "--no-lock", "restore", "latest", "--target", target)
	data, err := os.ReadFile(filepath.Join(target, strings.TrimPrefix(source, "/")))
	if err != nil || string(data) != original {
		t.Fatalf("restored bytes = %q, %v", data, err)
	}
}
