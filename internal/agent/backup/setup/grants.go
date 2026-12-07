package setup

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
)

func supportedDatabase(kind, version string) bool {
	version = strings.TrimSpace(version)
	if kind == "postgres" {
		v, err := strconv.Atoi(version)
		return err == nil && v >= 140000
	}
	bare, _, _ := strings.Cut(version, "-")
	var major, minor, patch int
	if _, err := fmt.Sscanf(bare, "%d.%d.%d", &major, &minor, &patch); err != nil {
		return false
	}
	if strings.Contains(strings.ToLower(version), "mariadb") {
		return major > 11 || major == 11 && minor >= 4
	}
	return major > 8 || major == 8 && (minor > 0 || patch >= 20)
}

const backupUser = "watchet_backup"

func pgIdentifier(value string) string { return `"` + strings.ReplaceAll(value, `"`, `""`) + `"` }
func sqlString(value string) string    { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }

func postgresGrant(databases []string, bypass, exists, rotate bool, password string) string {
	var sql strings.Builder
	if !exists {
		sql.WriteString("CREATE ROLE watchet_backup LOGIN")
		if password != "" {
			sql.WriteString(" PASSWORD " + sqlString(password))
		}
		sql.WriteString(";\n")
	} else if rotate && password != "" {
		sql.WriteString("ALTER ROLE watchet_backup PASSWORD " + sqlString(password) + ";\n")
	}
	sql.WriteString("GRANT pg_read_all_data TO watchet_backup;\n")
	for _, db := range databases {
		sql.WriteString("GRANT CONNECT ON DATABASE " + pgIdentifier(db) + " TO watchet_backup;\n")
	}
	if bypass {
		sql.WriteString("ALTER ROLE watchet_backup BYPASSRLS;\n")
	}
	return sql.String()
}

func checkMySQLHosts(hosts string) error {
	for _, host := range strings.Fields(hosts) {
		if host != "localhost" && host != "127.0.0.1" {
			return errors.New("watchet_backup has a non-local host; drop it first")
		}
	}
	return nil
}

func mysqlGrant(maria, tcp, rotate bool, password string) string {
	hosts := []string{"localhost"}
	if tcp {
		hosts = append(hosts, "127.0.0.1")
	}
	privilege := "SHOW_ROUTINE"
	if maria {
		privilege = "SHOW CREATE ROUTINE"
	}
	var sql strings.Builder
	literal := sqlString(strings.ReplaceAll(password, `\`, `\\`))
	for _, host := range hosts {
		user := "'watchet_backup'@" + sqlString(host)
		sql.WriteString("CREATE USER IF NOT EXISTS " + user + " IDENTIFIED BY " + literal + ";\n")
		if rotate {
			sql.WriteString("ALTER USER " + user + " IDENTIFIED BY " + literal + ";\n")
		}
		sql.WriteString("GRANT SELECT, SHOW VIEW, TRIGGER, EVENT, " + privilege + " ON *.* TO " + user + ";\n")
	}
	return sql.String()
}

type hbaRule struct {
	Type     string   `json:"type"`
	Database []string `json:"database"`
	User     []string `json:"user_name"`
	Address  string   `json:"address"`
	Netmask  string   `json:"netmask"`
	Method   string   `json:"auth_method"`
}

func (r hbaRule) matches(database string) bool {
	db := false
	for _, entry := range r.Database {
		if entry == "all" || entry == "sameuser" || entry == "samerole" || entry == database {
			db = true
			break
		}
	}
	if !db {
		return false
	}
	for _, user := range r.User {
		if user == "all" || user == backupUser || strings.HasPrefix(user, "+") {
			return true
		}
	}
	return false
}

func localTrust(rules []hbaRule, databases []string) bool {
	for _, database := range databases {
		first := slices.IndexFunc(rules, func(rule hbaRule) bool { return rule.Type == "local" && rule.matches(database) })
		if first < 0 || rules[first].Method != "trust" {
			return false
		}
	}
	return len(databases) > 0
}

func unsafeHBA(rules []hbaRule, databases []string, password bool) bool {
	for _, database := range databases {
		for i, rule := range rules {
			if !strings.HasPrefix(rule.Type, "host") || !rule.matches(database) ||
				(rule.Method != "trust" && (!password || !slices.Contains([]string{"password", "md5", "scram-sha-256"}, rule.Method))) {
				continue
			}
			family, _, local := hbaNetwork(rule)
			if !local && !coveredByReject(rules[:i], rule.Type, family, database) {
				return true
			}
		}
	}
	return false
}

func coveredByReject(rules []hbaRule, connection string, family int, database string) bool {
	var haveIPv4, haveIPv6 bool
	for _, rule := range rules {
		if rule.Method != "reject" || rule.Type != "host" && rule.Type != connection || !slices.Contains(rule.User, backupUser) || !rule.matches(database) {
			continue
		}
		family, prefix, _ := hbaNetwork(rule)
		if prefix == 0 {
			haveIPv4 = haveIPv4 || family == 4
			haveIPv6 = haveIPv6 || family == 6
		}
	}
	return family == 4 && haveIPv4 || family == 6 && haveIPv6 || family == 0 && haveIPv4 && haveIPv6
}

func hbaNetwork(rule hbaRule) (family, prefix int, local bool) {
	ip := net.ParseIP(rule.Address)
	mask := net.ParseIP(rule.Netmask)
	if ip == nil || mask == nil {
		return 0, -1, false
	}
	if ipv4 := ip.To4(); ipv4 != nil {
		prefix, bits := net.IPMask(mask.To4()).Size()
		return 4, prefix, bits == 32 && prefix >= 8 && ipv4[0] == 127
	}
	prefix, bits := net.IPMask(mask).Size()
	return 6, prefix, bits == 128 && prefix == 128 && ip.Equal(net.IPv6loopback)
}
