package sftp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/watchet-dev/watchet/internal/hub/sftp/sftptest"
)

const fixturePassword = "watchet-fixture-password-3"

func config(s *sftptest.Server) Config {
	return Config{Host: s.Host, Port: s.Port, User: sftptest.User, HostKey: s.HostKey(), Password: fixturePassword}
}

func session(t *testing.T, s *sftptest.Server, cfg Config) *Client {
	t.Helper()
	c, err := Connect(t.Context(), cfg, dialer(s))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// dialer connects to the server whatever address is asked for.
func dialer(s *sftptest.Server) Dial {
	return func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", s.Address())
	}
}

func whole(size int64) int64 { return size }

func TestS19_SSH_1_HostKeyIsPinned(t *testing.T) {
	s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword})
	key, err := HostKey(t.Context(), s.Host, s.Port, dialer(s))
	if err != nil || FormatKey(key) != s.HostKey() {
		t.Fatalf("host key %v, err %v", key, err)
	}
	if n := s.SignIns.Load(); n != 0 {
		t.Fatalf("reading the host key tried to sign in %d times", n)
	}
	cfg := config(s)
	session(t, s, cfg)
	signedIn := s.SignIns.Load()
	s.NewHostKey(t)
	if _, err := Connect(t.Context(), cfg, dialer(s)); !errors.Is(err, ErrHostKey) {
		t.Fatalf("changed host key: %v", err)
	}
	if n := s.SignIns.Load(); n != signedIn {
		t.Fatal("the password was sent to a server with another host key")
	}
	cfg.HostKey = "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBEmKSENjQEezOmxkZMy7opKgwFB9nkt5YRrYMjNuG5N87uRgg6CLrbo5wAdT/y6v0mKV0U2w0WZ2YB/++Tpockg="
	if _, err := Connect(t.Context(), cfg, dialer(s)); !errors.Is(err, ErrHostKey) {
		t.Fatalf("a server without a key of the pinned type: %v", err)
	}
}

func TestS19_SSH_2_NoAlgorithmOnSHA1(t *testing.T) {
	c := clientConfig("u", nil, nil, nil)
	for _, name := range append(append(c.KeyExchanges, c.MACs...), c.Ciphers...) {
		if strings.Contains(name, "sha1") {
			t.Errorf("%s is offered", name)
		}
	}
	for _, known := range hostKeyTypes {
		for _, name := range known.algorithms {
			if name == ssh.KeyAlgoRSA {
				t.Error("ssh-rsa signatures are taken")
			}
		}
	}
	s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword})
	s.OldAlgorithms()
	if _, err := Connect(t.Context(), config(s), dialer(s)); !errors.Is(err, ErrAlgorithms) {
		t.Fatalf("old server: %v", err)
	}
	if _, err := HostKey(t.Context(), s.Host, s.Port, dialer(s)); !errors.Is(err, ErrAlgorithms) {
		t.Fatalf("host key of an old server: %v", err)
	}
}

func TestS19_SSH_3_SignIn(t *testing.T) {
	private, public, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	s := sftptest.New(t, sftptest.Behavior{PublicKey: public})
	cfg := config(s)
	cfg.Password, cfg.PrivateKey = "", private
	session(t, s, cfg)
	if _, err := Connect(t.Context(), config(s), dialer(s)); !errors.Is(err, ErrAuth) {
		t.Fatalf("password on a server with keys only: %v", err)
	}
	asks := sftptest.New(t, sftptest.Behavior{Password: fixturePassword, AskPassword: true})
	session(t, asks, config(asks))
	wrong := config(asks)
	wrong.Password = "wrong"
	if _, err := Connect(t.Context(), wrong, dialer(asks)); !errors.Is(err, ErrAuth) {
		t.Fatalf("wrong password: %v", err)
	}
	for name, change := range map[string]func(*sftptest.Behavior){
		"no question": func(b *sftptest.Behavior) { b.RefuseAsk = true },
		"asks a code": func(b *sftptest.Behavior) { b.AskCode = true },
	} {
		s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword, AskPassword: true})
		s.Set(change)
		if _, err := Connect(t.Context(), config(s), dialer(s)); !errors.Is(err, ErrAuth) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	asks.Set(func(b *sftptest.Behavior) { b.NoSFTP = true })
	if _, err := Connect(t.Context(), config(asks), dialer(asks)); !errors.Is(err, ErrNoSFTP) {
		t.Fatalf("no subsystem: %v", err)
	}
}

func TestS19_SSH_4_FilesRoundTrip(t *testing.T) {
	s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword})
	c := session(t, s, config(s))
	ctx := t.Context()
	body := make([]byte, 3<<20+17)
	for i := range body {
		body[i] = byte(rand.Uint32())
	}
	at := time.Unix(1_700_000_000, 0)
	if err := c.Mkdir(ctx, "d"); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteFile(ctx, "d/new", bytes.NewReader(body), int64(len(body)), at); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteFile(ctx, "d/new", bytes.NewReader(body), int64(len(body)), at); err == nil {
		t.Fatal("an existing file was written again")
	}
	if err := c.Rename(ctx, "d/new", "d/file"); err != nil {
		t.Fatal(err)
	}
	if err := c.WriteFile(ctx, "d/other", strings.NewReader("x"), 1, at); err != nil {
		t.Fatal(err)
	}
	if err := c.Rename(ctx, "d/other", "d/file"); err == nil {
		t.Fatal("a rename replaced a file")
	}
	info, err := c.Stat(ctx, "d/file")
	if err != nil || info.Size != int64(len(body)) || !info.Modified.Equal(at) || !info.Regular() || info.Dir() {
		t.Fatalf("info %+v, err %v", info, err)
	}
	if mode, _ := os.Stat(filepath.Join(s.Dir, "d/file")); mode.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", mode.Mode())
	}
	f, err := c.Open(ctx, "d/file", whole)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("read %d bytes, err %v", len(got), err)
	}
	if _, err := f.Seek(1<<20, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	part := make([]byte, 100_000)
	if _, err := io.ReadFull(f, part); err != nil || !bytes.Equal(part, body[1<<20:1<<20+100_000]) {
		t.Fatalf("ranged read: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for i := range 120 {
		if err := os.WriteFile(filepath.Join(s.Dir, "d", fmt.Sprintf("n%03d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	names := map[string]bool{}
	if err := c.ReadDir(ctx, "d", func(name string, _ Info) error { names[name] = true; return nil }); err != nil || len(names) != 122 {
		t.Fatalf("%d names, err %v", len(names), err)
	}
	if _, err := c.Stat(ctx, "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	if space, err := c.Space(ctx, "."); err != nil || space.Total <= 0 || space.Free <= 0 || space.Free > space.Total {
		t.Fatalf("space %+v, err %v", space, err)
	}
}

// Files that go away while their folder is listed are left out, and the session goes on: OpenSSH's server never sends a
// list without a name, and the client takes one for malformed (S19-SSH-5).
func TestS19_SSH_7_ListOfFilesThatGoAway(t *testing.T) {
	s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword})
	c := session(t, s, config(s))
	folder := filepath.Join(s.Dir, "d")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	// More than one answer holds, so that the rest goes away between two of them.
	for i := range 60 {
		if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("n%03d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	seen := 0
	err := c.ReadDir(t.Context(), "d", func(string, Info) error {
		seen++
		return os.RemoveAll(folder)
	})
	if err != nil || seen == 0 || seen >= 60 {
		t.Fatalf("saw %d files, err %v", seen, err)
	}
	if _, err := c.Stat(t.Context(), "."); err != nil {
		t.Fatalf("the session after the list: %v", err)
	}
}

func TestS19_SSH_4_ShortReadsAndAFileThatShrank(t *testing.T) {
	s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword, ShortReads: true})
	c := session(t, s, config(s))
	body := bytes.Repeat([]byte("0123456789abcdef"), 20_000)
	name := filepath.Join(s.Dir, "f")
	if err := os.WriteFile(name, body, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := c.Open(t.Context(), "f", whole)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("read %d of %d bytes, err %v", len(got), len(body), err)
	}
	if err := os.Truncate(name, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(f); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("a file shorter than its size: %v", err)
	}
}

func TestS19_SSH_5_UntrustedServer(t *testing.T) {
	short := limits{answer: 300 * time.Millisecond, idle: time.Hour, look: 20 * time.Millisecond}
	for name, set := range map[string]func(*sftptest.Behavior){
		"silent":  func(b *sftptest.Behavior) { b.Silent = true },
		"garbage": func(b *sftptest.Behavior) { b.Garbage = true },
	} {
		t.Run(name, func(t *testing.T) {
			s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword})
			c, err := connectWith(t.Context(), config(s), dialer(s), short)
			if err != nil {
				t.Fatal(err)
			}
			s.Set(set)
			var lost *ConnError
			if _, err := c.Stat(t.Context(), "x"); !errors.As(err, &lost) || c.failure() == nil {
				t.Fatalf("err %v, session %v", err, c.failure())
			}
			var network net.Error
			if _, err := c.Stat(t.Context(), "x"); !errors.As(err, &network) {
				t.Fatalf("a dead session answered %v", err)
			}
		})
	}
	t.Run("context", func(t *testing.T) {
		s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword})
		c := session(t, s, config(s))
		s.Set(func(b *sftptest.Behavior) { b.Silent = true })
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if _, err := c.Stat(ctx, "x"); !errors.Is(err, context.DeadlineExceeded) || c.failure() != nil {
			t.Fatalf("err %v, session %v", err, c.failure())
		}
	})
	t.Run("more than asked", func(t *testing.T) {
		s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword, LongReads: true})
		c := session(t, s, config(s))
		if err := os.WriteFile(filepath.Join(s.Dir, "f"), make([]byte, 40*chunkBytes), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := c.Open(t.Context(), "f", whole)
		if err != nil {
			t.Fatal(err)
		}
		// The caller takes the first chunk only: the others must not pile up behind it.
		_, _ = f.Read(make([]byte, 1))
		select {
		case <-c.Ended():
		case <-time.After(5 * time.Second):
			t.Fatal("answers larger than asked are kept")
		}
	})
	t.Run("packets", func(t *testing.T) {
		for _, packet := range [][]byte{{0, 0, 0, 0}, {0, 4, 0, 1, 1}, {0xff, 0xff, 0xff, 0xff}} {
			if _, err := readPacket(bytes.NewReader(packet)); !errors.Is(err, errMalformed) {
				t.Errorf("packet %v: %v", packet, err)
			}
		}
		d := decoder{data: []byte{0x80, 0, 0, 0, 0xff, 0xff, 0xff, 0xff}}
		if d.attrs(); !d.bad {
			t.Error("attributes that lie about their count were taken")
		}
	})
}

func TestS19_CON_2_SessionClosesWhenIdle(t *testing.T) {
	s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword})
	if err := os.WriteFile(filepath.Join(s.Dir, "f"), []byte("body"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := connectWith(t.Context(), config(s), dialer(s), quickLook)
	if err != nil {
		t.Fatal(err)
	}
	f, err := c.Open(t.Context(), "f", whole)
	if err != nil {
		t.Fatal(err)
	}
	c.forget()
	time.Sleep(50 * quickLook.look)
	if c.failure() != nil {
		t.Fatal("closed with an open file")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	c.forget()
	select {
	case <-c.Ended():
	case <-time.After(30 * time.Second):
		t.Fatal("still open")
	}
}

func TestS19_SSH_6_NothingOfTheServerOrTheLogin(t *testing.T) {
	s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword, ReadOnly: true})
	c := session(t, s, config(s))
	err := c.Mkdir(t.Context(), "d")
	if !errors.Is(err, ErrDenied) || strings.Contains(err.Error(), "only the server knows") {
		t.Fatalf("err %v", err)
	}
	hangup := fmt.Errorf("write: %w", errors.New("ssh: disconnect, reason 2: only the server knows"))
	if err := lost(hangup); !errors.Is(err, errClosed) || strings.Contains(err.Error(), "only the server knows") {
		t.Fatalf("a hangup keeps the server's text: %v", err)
	}
	if text := fmt.Sprintf("%v %+v %#v", config(s), config(s), config(s)); strings.Contains(text, fixturePassword) {
		t.Fatalf("a printed config shows the password: %s", text)
	}
}

func TestS19_SSH_7_FullDisk(t *testing.T) {
	s := sftptest.New(t, sftptest.Behavior{Password: fixturePassword, Full: true, FreeBytes: 4096, TotalBytes: 1 << 30})
	c := session(t, s, config(s))
	var status *StatusError
	if err := c.WriteFile(t.Context(), "f", strings.NewReader("body"), 4, time.Now()); !errors.As(err, &status) {
		t.Fatalf("err %v", err)
	}
	if space, err := c.Space(t.Context(), "."); err != nil || space.Free != 4096 {
		t.Fatalf("space %+v, err %v", space, err)
	}
}
