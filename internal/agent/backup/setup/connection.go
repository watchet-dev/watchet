package setup

import (
	"context"
	"errors"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/watchet-dev/watchet/internal/agent/backup"
)

const loopback = "127.0.0.1"

var (
	errPeer = errors.New("PostgreSQL does not let watchet_backup sign in with its password on the socket")
	// passwordMethods work over the socket, whose folder belongs to the database's user.
	passwordMethods = []string{"scram-sha-256", "md5", "password", "trust"}
	// hashedMethods never show the password itself to whoever listens on the port.
	hashedMethods = []string{"scram-sha-256", "md5"}
	firstNumber   = regexp.MustCompile(`[0-9]+`)
)

// requireAuthVersion is the first libpq that can refuse to send a password in clear text (S5-DMP-9).
const requireAuthVersion = 16

// planConnection decides how the new sources of a PostgreSQL on the host connect (S5-SET-17). The socket is first: no
// other program can take it over. The packages of Debian and Ubuntu allow only "peer" there, so a password works only
// over 127.0.0.1, where any local program can listen while the database is down; that needs a client that keeps the
// password to itself. Without either, the error asks for a line in pg_hba.conf.
func (o Options) planConnection(ctx context.Context, server databaseServer, rules []hbaRule, databases []string, selected []backup.Source, opts flags) (func(*backup.Source), error) {
	if passwordOnSocket(rules, databases) {
		return func(source *backup.Source) { source.Host, source.Socket = "", server.Socket }, nil
	}
	keepsPassword := false
	if _, version, err := o.dumpTool(ctx, backup.Source{Type: "postgres"}); err == nil {
		major, _ := strconv.Atoi(firstNumber.FindString(version))
		keepsPassword = major >= requireAuthVersion
	}
	addresses, err := o.query(ctx, server, "", "SHOW listen_addresses;")
	if keepsPassword && err == nil && listens(addresses) && passwordOnLoopback(rules, databases) {
		return func(source *backup.Source) { source.Host, source.Socket = loopback, "" }, nil
	}
	// An entry that is there already stays as it is, and so does a project that connects over TCP itself, when the rules
	// let the backup role in there too: the project proves that only for its own role.
	admits := !slices.ContainsFunc(databases, func(database string) bool {
		return !allowed(rules, database, append([]string{"trust"}, hashedMethods...), onLoopback)
	})
	if slices.ContainsFunc(selected, func(source backup.Source) bool {
		return !listed(opts.previous, source.Name) && (source.Host == "" || !admits)
	}) {
		return nil, errPeer
	}
	return func(*backup.Source) {}, nil
}

func listed(entries []backup.Source, name string) bool {
	return slices.ContainsFunc(entries, func(entry backup.Source) bool { return entry.Name == name })
}

// listens reports whether PostgreSQL takes connections on 127.0.0.1.
func listens(addresses string) bool {
	return slices.ContainsFunc(strings.Split(addresses, ","), func(address string) bool {
		return slices.Contains([]string{"*", "0.0.0.0", loopback, "localhost"}, strings.TrimSpace(address))
	})
}

// meeting says whether a rule decides about a connection of the backup user.
type meeting int

const (
	never meeting = iota
	maybe         // only PostgreSQL can tell: a regular expression, a group, an encrypted connection
	always
)

func meets(entries []string, name string) meeting {
	found := never
	for _, entry := range entries {
		switch {
		case entry == "all" || entry == name:
			return always
		case strings.HasPrefix(entry, "/") || strings.HasPrefix(entry, "+") || entry == "samerole" || entry == "samegroup":
			found = maybe
		}
	}
	return found
}

// allowed reads the rules as PostgreSQL does: the first one that meets the connection decides. A rule that only may
// meet it must allow the methods as well, and the next one is read.
func allowed(rules []hbaRule, database string, methods []string, connection func(hbaRule) meeting) bool {
	for _, rule := range rules {
		met := min(connection(rule), meets(rule.Database, database), meets(rule.User, backupUser))
		if met == never {
			continue
		}
		if !slices.Contains(methods, rule.Method) {
			return false
		}
		if met == always {
			return true
		}
	}
	return false
}

func passwordOnSocket(rules []hbaRule, databases []string) bool {
	return !slices.ContainsFunc(databases, func(database string) bool {
		return !allowed(rules, database, passwordMethods, func(rule hbaRule) meeting {
			if rule.Type == "local" {
				return always
			}
			return never
		})
	})
}

func passwordOnLoopback(rules []hbaRule, databases []string) bool {
	return !slices.ContainsFunc(databases, func(database string) bool {
		return !allowed(rules, database, hashedMethods, onLoopback)
	})
}

func onLoopback(rule hbaRule) meeting {
	if rule.Type == "local" || rule.Type == "hostgssenc" {
		return never
	}
	covers := never
	ip, mask := net.ParseIP(rule.Address).To4(), net.ParseIP(rule.Netmask).To4()
	switch {
	case rule.Address == "all" || rule.Address == "samehost":
		covers = always
	case rule.Address == "samenet" || rule.Address == "localhost":
		covers = maybe
	case ip != nil && mask != nil && (&net.IPNet{IP: ip, Mask: net.IPMask(mask)}).Contains(net.ParseIP(loopback)):
		covers = always
	}
	if rule.Type != "host" { // hostssl and the like hold for some connections only
		return min(covers, maybe)
	}
	return covers
}
