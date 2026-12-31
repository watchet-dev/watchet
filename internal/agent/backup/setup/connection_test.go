package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

// debianRules are the rules of the packages of Debian and Ubuntu.
func debianRules() []hbaRule {
	all := []string{"all"}
	return []hbaRule{
		{Type: "local", Database: all, User: []string{"postgres"}, Method: "peer"},
		{Type: "local", Database: all, User: all, Method: "peer"},
		{Type: "host", Database: all, User: all, Address: "127.0.0.1", Netmask: "255.255.255.255", Method: "scram-sha-256"},
		{Type: "host", Database: all, User: all, Address: "::1", Netmask: "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", Method: "scram-sha-256"},
		{Type: "local", Database: []string{"replication"}, User: all, Method: "peer"},
	}
}

func TestS5_SET_17_HostPostgresConnection(t *testing.T) {
	all := []string{"all"}
	first := func(rule hbaRule) []hbaRule { return append([]hbaRule{rule}, debianRules()...) }
	server := databaseServer{Kind: "postgres", Socket: "/run/db", Port: 5432}
	onSocket := backup.Source{Name: "shop", Type: "postgres", Database: "shop", Socket: server.Socket, Port: 5432}
	project := backup.Source{Name: "shop", Type: "postgres", Database: "shop", Host: "127.0.0.1", Port: 5432}
	for name, tt := range map[string]struct {
		rules        []hbaRule
		client       string
		source       backup.Source
		listed       bool
		host, socket string
		fails        bool
		listen       string // "*" when empty
	}{
		"Debian's rules":                 {debianRules(), "17.6", onSocket, false, "127.0.0.1", "", false, ""},
		"Debian's rules, a project":      {debianRules(), "17.6", project, false, "127.0.0.1", "", false, ""},
		"a client that sends clear text": {debianRules(), "15.14", onSocket, false, "", "", true, ""},
		"no client":                      {debianRules(), "", onSocket, false, "", "", true, ""},
		"an old client, a project":       {debianRules(), "15.14", project, false, "127.0.0.1", "", false, ""},
		"an old client, a listed source": {debianRules(), "15.14", onSocket, true, "", server.Socket, false, ""},
		"a password on the socket": {
			first(hbaRule{Type: "local", Database: all, User: []string{backupUser}, Method: "scram-sha-256"}), "15.14", project, false, "", server.Socket, false, "",
		},
		"a line for another database": {
			first(hbaRule{Type: "local", Database: []string{"blog"}, User: all, Method: "scram-sha-256"}), "17.6", onSocket, false, "127.0.0.1", "", false, "",
		},
		"clear text on the loopback": {
			first(hbaRule{Type: "host", Database: all, User: all, Address: "127.0.0.0", Netmask: "255.0.0.0", Method: "password"}), "17.6", onSocket, false, "", "", true, "",
		},
		"the loopback is refused": {
			first(hbaRule{Type: "host", Database: all, User: []string{backupUser}, Address: "all", Method: "reject"}), "17.6", onSocket, false, "", "", true, "",
		},
		"TLS only": {
			first(hbaRule{Type: "hostssl", Database: all, User: all, Address: "all", Method: "cert"}), "17.6", onSocket, false, "", "", true, "",
		},
		"no rule": {nil, "17.6", onSocket, false, "", "", true, ""},
		"a group's rule before the loopback": {
			first(hbaRule{Type: "host", Database: all, User: []string{"+staff"}, Address: "samenet", Method: "ident"}), "17.6", onSocket, false, "", "", true, "",
		},
		"a pattern that allows a password": {
			first(hbaRule{Type: "host", Database: []string{"/^sh"}, User: all, Address: "all", Method: "md5"}), "17.6", onSocket, false, "127.0.0.1", "", false, "",
		},
		"a project, the loopback is refused": {
			first(hbaRule{Type: "host", Database: all, User: []string{backupUser}, Address: "0.0.0.0", Netmask: "0.0.0.0", Method: "reject"}), "17.6", project, false, "", "", true, "",
		},
		"a project, ident for other roles": {
			first(hbaRule{Type: "host", Database: all, User: all, Address: "127.0.0.1", Netmask: "255.255.255.255", Method: "ident"}), "17.6", project, false, "", "", true, "",
		},
		"no TCP":          {debianRules(), "17.6", onSocket, false, "", "", true, " "},
		"a LAN address":   {debianRules(), "17.6", onSocket, false, "", "", true, "192.0.2.4"},
		"several of them": {debianRules(), "17.6", onSocket, false, "127.0.0.1", "", false, "192.0.2.4, localhost"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			script := "#!/bin/sh\necho '" + firstNonEmpty(tt.listen, "*") + "'\n"
			if err := os.WriteFile(filepath.Join(dir, "psql"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			if tt.client != "" {
				script := "#!/bin/sh\necho 'pg_dump (PostgreSQL) " + tt.client + " (Debian fixture 12)'\n"
				if err := os.WriteFile(filepath.Join(dir, "pg_dump"), []byte(script), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			var opts flags
			if tt.listed {
				opts.previous = []backup.Source{tt.source}
			}
			connect, err := Options{Options: backup.Options{Search: dir}, TestMode: true}.planConnection(t.Context(), server, tt.rules, []string{"shop"}, []backup.Source{tt.source}, opts)
			if (err != nil) != tt.fails {
				t.Fatalf("error %v", err)
			}
			if err != nil {
				return
			}
			source := tt.source
			connect(&source)
			if source.Host != tt.host || source.Socket != tt.socket {
				t.Fatalf("host %q socket %q, want %q %q", source.Host, source.Socket, tt.host, tt.socket)
			}
		})
	}
}

// The lines setup asks for close the port to everybody but this host, which setup itself then uses.
func TestS5_SET_6_PrintedRulesKeepTheLoopback(t *testing.T) {
	rules := []hbaRule{
		{Type: "host", Address: "127.0.0.1", Netmask: "255.255.255.255", Method: "scram-sha-256"},
		{Type: "host", Address: "::1", Netmask: "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", Method: "scram-sha-256"},
		{Type: "host", Address: "0.0.0.0", Netmask: "0.0.0.0", Method: "reject"},
		{Type: "host", Address: "::", Netmask: "::", Method: "reject"},
	}
	for i := range rules {
		rules[i].Database, rules[i].User = []string{"all"}, []string{backupUser}
	}
	want := "host all watchet_backup 127.0.0.1/32 scram-sha-256\nhost all watchet_backup ::1/128 scram-sha-256\n" +
		"host all watchet_backup 0.0.0.0/0 reject\nhost all watchet_backup ::/0 reject"
	if got := rejectLines(databaseServer{Kind: "postgres", Socket: "/run/db"}); got != want {
		t.Fatalf("lines for a server on the host:\n%s", got)
	}
	open := hbaRule{Type: "host", Database: []string{"all"}, User: []string{"all"}, Address: "0.0.0.0", Netmask: "0.0.0.0", Method: "md5"}
	if !unsafeHBA([]hbaRule{open}, []string{"shop"}, true) || unsafeHBA(append(rules, open), []string{"shop"}, true) {
		t.Fatal("the lines do not close the remote access")
	}
	if !passwordOnLoopback(append(rules, open), []string{"shop"}) {
		t.Fatal("the lines close the loopback")
	}
}

func TestS5_SET_17_RerunRecognizesTheLoopbackEntry(t *testing.T) {
	server := databaseServer{Kind: "postgres", Socket: "/run/db", Port: 5432}
	onSocket := candidate{server: server, source: backup.Source{Type: "postgres", Database: "shop", Socket: server.Socket, Port: 5432}}
	project := candidate{server: server, source: backup.Source{Type: "postgres", Database: "shop", Host: "127.0.0.1", Port: 5432}}
	otherPort := candidate{source: backup.Source{Type: "postgres", Database: "shop", Host: "127.0.0.1", Port: 5433}}
	remote := candidate{source: backup.Source{Type: "postgres", Database: "shop", Host: "192.0.2.9", Port: 5432}}
	found := nameCandidates([]candidate{onSocket, project, otherPort, remote}, nil)
	if len(found) != 3 || found[0].source.Name != "shop" || found[0].source.Host != "127.0.0.1" || found[0].source.Socket != "" {
		t.Fatalf("first run: %+v", found)
	}
	entry := found[0].source
	entry.User, entry.PasswordFile = backupUser, "/etc/fixture/shop.pw"
	again := nameCandidates([]candidate{onSocket, project}, []backup.Source{entry})
	if len(again) != 1 || again[0].source != entry {
		t.Fatalf("second run: %+v", again)
	}
	// Entries that name both connections already are both kept.
	socketEntry := onSocket.source
	socketEntry.Name = "shop-socket"
	if both := nameCandidates([]candidate{onSocket, project}, []backup.Source{entry, socketEntry}); len(both) != 2 {
		t.Fatalf("two entries: %+v", both)
	}
}

// hostPostgres answers setup's questions like a PostgreSQL 17 of Debian and refuses to be changed.
func hostPostgres(t *testing.T, client string, out io.Writer) Options {
	t.Helper()
	rules, err := json.Marshal(debianRules())
	if err != nil {
		t.Fatal(err)
	}
	etc := t.TempDir()
	return Options{Options: backup.Options{Etc: etc}, Etc: etc, TestMode: true, Out: out, RunLocal: func(_ context.Context, command backup.LocalCommand) (int, error) {
		var sql []byte
		if command.Stdin != nil {
			sql, _ = io.ReadAll(command.Stdin)
		}
		answer, known := map[string]string{
			"SHOW server_version_num;": "170004", postgresHBA: string(rules), "SHOW listen_addresses;": "localhost", postgresLargeObjects: "0", "": client,
		}[strings.TrimSpace(string(sql))]
		if !known && !strings.HasPrefix(string(sql), "SELECT ") {
			t.Errorf("setup changes the server: %s", sql)
		}
		_, _ = io.WriteString(command.Stdout, answer+"\n")
		return 0, nil
	}}
}

func TestS5_SET_17_NothingIsCreatedWithoutAConnection(t *testing.T) {
	var out bytes.Buffer
	o := hostPostgres(t, "pg_dump (PostgreSQL) 15.14", &out)
	server := databaseServer{Kind: "postgres", Socket: "/run/db", Port: 5432}
	source := backup.Source{Name: "shop", Type: "postgres", Database: "shop", Socket: server.Socket, Port: 5432}
	if sources, code := o.configureDatabase(t.Context(), server, []backup.Source{source}, flags{yes: true}, ""); len(sources) != 0 || code != 3 {
		t.Fatalf("sources %+v, code %d:\n%s", sources, code, out.String())
	}
	if !strings.Contains(out.String(), "\n"+socketRule+"\n") {
		t.Fatalf("the line is not printed:\n%s", out.String())
	}
	// An entry of an earlier setup is kept, with the same advice.
	source.User = backupUser
	plan := o.planGrant(t.Context(), server, []backup.Source{source}, flags{yes: true, dryRun: true, previous: []backup.Source{source}})
	if len(plan.Notes) != 1 || !strings.Contains(plan.Notes[0], socketRule) || plan.Unsafe {
		t.Fatalf("plan for a listed entry: %+v", plan)
	}
}
