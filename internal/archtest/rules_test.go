package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// inspectRepository reads the sources of the repository once for all the tests.
var inspectRepository = sync.OnceValues(func() (map[string][]string, error) { return inspectSources(os.DirFS(root)) })

func inspectSources(tree fs.FS) (map[string][]string, error) {
	findings := make(map[string][]string)
	set := token.NewFileSet()
	err := fs.WalkDir(tree, ".", func(file string, item fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case item.IsDir():
			if strings.HasPrefix(item.Name(), ".") && file != "." || item.Name() == "node_modules" ||
				file == "tools" || file == "test" || file == "internal/hub/apptest" || file == "dist" {
				return fs.SkipDir
			}
			return nil
		case !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go"):
			return nil
		}

		source, err := fs.ReadFile(tree, file)
		if err != nil {
			return err
		}
		parsed, err := parser.ParseFile(set, file, source, 0)
		if err != nil {
			return err
		}
		report := func(rule string, pos token.Pos, name string) {
			findings[rule] = append(findings[rule], fmt.Sprintf("%s: %s", set.Position(pos), name))
		}
		inspectFile(file, parsed, report)
		return nil
	})
	return findings, err
}

func within(file, dir string) bool {
	return strings.HasPrefix(file, dir+"/")
}

func inspectFile(file string, source *ast.File, report func(string, token.Pos, string)) {
	base := path.Base(file)
	store := within(file, "internal/hub/db") || base == "store.go" || strings.HasPrefix(base, "store_")
	imports := make(map[string]string)
	dotImports := []string{}
	for _, spec := range source.Imports {
		pkg, _ := strconv.Unquote(spec.Path.Value)
		name := path.Base(pkg)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "." {
			dotImports = append(dotImports, pkg)
		}
		imports[name] = pkg
		if !stage1ImportAllowed(path.Dir(file), pkg) {
			report("S1-WIRE-2", spec.Pos(), pkg)
		}
		if !metricsImportAllowed(file, pkg) {
			report("S3-WIRE-2", spec.Pos(), pkg)
		}
		if !sitesImportAllowed(file, pkg) {
			report("S2-WIRE-2", spec.Pos(), pkg)
		}
		if !backupImportAllowed(file, pkg) {
			report("S5-WIRE-2", spec.Pos(), pkg)
		}
		if path.Dir(file) == "internal/hub/errtrack" {
			for _, forbidden := range []string{"errtrack/api", "sites", "hostmetrics"} {
				hubPackage := "github.com/watchet-dev/watchet/internal/hub/" + forbidden
				if pkg == hubPackage || within(pkg, hubPackage) {
					report("S4-WIRE-2", spec.Pos(), pkg)
				}
			}
		}
		if !agentLinkImportAllowed(file, pkg) {
			report("S1-WIRE-5", spec.Pos(), pkg)
		}
		if (pkg == "github.com/coder/websocket" || within(pkg, "github.com/coder/websocket")) &&
			!slices.Contains([]string{"internal/hub/gateway", "internal/agent/conn", "internal/hub/gateway/gatewaytest"}, path.Dir(file)) {
			report("S1-WIRE-3", spec.Pos(), pkg)
		}
		switch {
		case !store && (pkg == "database/sql" || pkg == "modernc.org/sqlite" || pkg == "github.com/pressly/goose/v3"):
			report("S0-ARCH-2", spec.Pos(), pkg)
		case pkg == "math/rand" || pkg == "math/rand/v2":
			report("S0-ARCH-3", spec.Pos(), pkg)
		case pkg == "log":
			report("S0-ARCH-5", spec.Pos(), pkg)
		case pkg == "os/exec" && file != "cmd/agent/uninstall.go" || pkg == "unsafe" || pkg == "plugin":
			report("S0-ARCH-8", spec.Pos(), pkg)
		}
	}
	names := func(expr ast.Expr) (pkg, name string) {
		if sel, ok := expr.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil {
				return imports[id.Name], sel.Sel.Name
			}
		}
		return "", ""
	}
	var dockerDialer token.Pos
	check := func(pkg, name string, pos token.Pos) {
		if (within(file, "internal/agent/metrics") || within(file, "internal/agent/docker")) &&
			(pkg == "os" && slices.Contains([]string{"Open", "ReadFile", "ReadDir", "Stat"}, name) ||
				pkg == "os/exec" && (name == "Command" || name == "CommandContext")) {
			report("S3-ARCH-1", pos, pkg+"."+name)
		}
		if sitesOutboundScope(file) && (pkg == "net/http" && (name == "Get" || name == "DefaultClient") ||
			pkg == "net" && name == "Dial" || pkg == "crypto/tls" && name == "Dial") {
			report("S2-ARCH-1", pos, pkg+"."+name)
		}
		if rule := restricted(file, pkg, name); rule != "" && pos != dockerDialer {
			report(rule, pos, pkg+"."+name)
		}
	}
	isMuxType := func(expr ast.Expr) bool {
		if star, ok := expr.(*ast.StarExpr); ok {
			expr = star.X
		}
		pkg, name := names(expr)
		return pkg == "net/http" && name == "ServeMux"
	}
	tlsExceptions := insecureTLSExceptions(file, source)
	ast.Inspect(source, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.SelectorExpr:
			pkg, name := names(n)
			check(pkg, name, n.Pos())
			if n.Sel.Name == "InsecureSkipVerify" {
				report("S0-ARCH-8", n.Pos(), n.Sel.Name)
			}
			if !within(file, "internal/hub/httpx") && (n.Sel.Name == "Handle" || n.Sel.Name == "HandleFunc") &&
				(muxReceiver(n.X, isMuxType, names) || isMuxType(ast.Unparen(n.X))) {
				report("S0-ARCH-6", n.Pos(), "ServeMux."+n.Sel.Name)
			}
		case *ast.Ident:
			if n.Obj == nil {
				for _, pkg := range dotImports {
					check(pkg, n.Name, n.Pos())
				}
			}
		case *ast.KeyValueExpr:
			if id, ok := n.Key.(*ast.Ident); ok && id.Name == "InsecureSkipVerify" && !tlsExceptions[id.Pos()] {
				report("S0-ARCH-8", id.Pos(), id.Name)
			}
		case *ast.CompositeLit:
			pkg, name := names(n.Type)
			if sitesOutboundScope(file) && (pkg == "net/http" && (name == "Client" || name == "Transport") ||
				pkg == "net" && name == "Dialer") {
				report("S2-ARCH-1", n.Pos(), pkg+"."+name)
			}
			if pkg == "net/http" && name == "Client" && !outboundAllowed(file) {
				report("S0-ARCH-7", n.Pos(), "http.Client literal")
			}
		case *ast.BasicLit:
			if n.Kind == token.STRING {
				s, _ := strconv.Unquote(n.Value)
				if !within(file, "internal/hub/sites") && siteTableSQL.MatchString(s) {
					report("S2-DB-4", n.Pos(), "sites SQL outside its owning package")
				}
				if !within(file, "internal/hub/hostmetrics") && metricsWrite(s) {
					report("S3-DB-4", n.Pos(), "metrics writes outside the owning package")
				}
				if !within(file, "internal/hub/errtrack") && errorTableWrite.MatchString(s) ||
					!within(file, "internal/hub/quota") && errorQuotaWrite.MatchString(s) {
					report("S4-DB-4", n.Pos(), "error tracking writes outside the owning package")
				}
				if !within(file, "internal/hub/backups") && backupTableWrite.MatchString(s) ||
					!within(file, "internal/hub/quota") && backupQuotaWrite.MatchString(s) {
					report("S5-DB-4", n.Pos(), "backup writes outside the owning package")
				}
				if !stage1AlertTablesAllowed(file) && alertTableSQL.MatchString(s) {
					report("S1-DB-4", n.Pos(), "incident or notification SQL outside its owning packages")
				}
				if !within(file, "internal/hub/servers") && !within(file, "internal/hub/gateway") &&
					serverTableSQL.MatchString(s) && serverCredentialSQL.MatchString(s) {
					report("S1-DB-9", n.Pos(), "server credentials or session SQL outside its owning packages")
				}
				if !within(file, "internal/hub/gateway") && (!within(file, "internal/hub/maintenance") || !commandPruneSQL.MatchString(s)) &&
					commandTableSQL.MatchString(s) {
					report("S1-DB-9", n.Pos(), "command SQL outside its owning packages")
				}
			}
		case *ast.CallExpr:
			if file == "internal/agent/docker/docker.go" {
				dockerDialer = unixDialer(n, names)
			}
			if !store && len(n.Args) > 0 {
				var name string
				switch fun := n.Fun.(type) {
				case *ast.SelectorExpr:
					name = fun.Sel.Name
				case *ast.Ident:
					name = fun.Name
				}
				// The agent's Docker Exec takes seven arguments and streams a remote process.
				dockerExec := name == "Exec" && len(n.Args) == 7 && within(file, "internal/agent/backup")
				if !dockerExec && slices.Contains([]string{"Exec", "ExecContext", "QueryContext", "QueryRow", "QueryRowContext", "Query"}, name) {
					report("S0-ARCH-2", n.Pos(), name)
				}
			}
		}
		return true
	})
}

func insecureTLSExceptions(file string, source *ast.File) map[token.Pos]bool {
	if file != "internal/hub/egress/workspace.go" {
		return nil
	}
	allowed := make(map[token.Pos]bool)
	for _, decl := range source.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || (fn.Name.Name != "workspaceClient" && fn.Name.Name != "InspectTLS") {
			continue
		}
		receiver, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
		if !ok || fn.Body == nil {
			continue
		}
		service, ok := receiver.X.(*ast.Ident)
		if !ok || service.Name != "Service" {
			continue
		}
		var fields []token.Pos
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			if field, ok := node.(*ast.KeyValueExpr); ok {
				if id, ok := field.Key.(*ast.Ident); ok && id.Name == "InsecureSkipVerify" {
					fields = append(fields, id.Pos())
				}
			}
			return true
		})
		if len(fields) == 1 {
			allowed[fields[0]] = true
		}
	}
	return allowed
}

var (
	errorTableWrite     = regexp.MustCompile("(?i)\\b(?:DELETE\\s+FROM|UPDATE(?:\\s+OR\\s+\\w+)?|INTO|TABLE)\\s+[`\\\"\\[]?(?:error_projects|error_issues|error_events|error_event_ids|error_counts_1h|error_user_hashes|error_project_counts_1h)\\b")
	errorQuotaWrite     = regexp.MustCompile(`(?is)\bUPDATE\s+workspaces\s+SET\s+[^;]*?\blimit_error_projects\s*=`)
	backupTableWrite    = regexp.MustCompile("(?i)\\b(?:DELETE\\s+FROM|UPDATE(?:\\s+OR\\s+\\w+)?|INTO|TABLE)\\s+[`\\\"\\[]?(?:backup_repos|backup_sources|backup_jobs|backup_runs|backup_snapshots|backup_read_tokens)\\b")
	backupQuotaWrite    = regexp.MustCompile(`(?is)\bUPDATE\s+workspaces\s+SET\s+[^;]*?\blimit_backup_gb\s*=`)
	serverTableSQL      = regexp.MustCompile(`(?i)\b(?:FROM|JOIN|UPDATE|INTO)\s+servers\b`)
	serverCredentialSQL = regexp.MustCompile(`(?i)\b(?:token_hash|token_gen|enroll_code_hash|session_id|connected)\b`)
	commandTableSQL     = regexp.MustCompile(`(?i)\b(?:FROM|JOIN|UPDATE|INTO)\s+agent_commands\b`)
	commandPruneSQL     = regexp.MustCompile(`(?i)^\s*DELETE\s+FROM\s+agent_commands\b`)
)

func muxReceiver(expr ast.Expr, isType func(ast.Expr) bool, names func(ast.Expr) (string, string)) bool {
	switch x := expr.(type) {
	case *ast.UnaryExpr:
		return muxReceiver(x.X, isType, names)
	case *ast.CompositeLit:
		return isType(x.Type)
	case *ast.CallExpr:
		pkg, name := names(x.Fun)
		return pkg == "net/http" && name == "NewServeMux" ||
			len(x.Args) == 1 && isType(x.Args[0])
	case *ast.Ident:
		if x.Obj != nil {
			switch decl := x.Obj.Decl.(type) {
			case *ast.Field:
				return isType(decl.Type)
			case *ast.ValueSpec:
				return isType(decl.Type) || len(decl.Values) == 1 && muxReceiver(decl.Values[0], isType, names)
			case *ast.AssignStmt:
				for i, lhs := range decl.Lhs {
					id, ok := lhs.(*ast.Ident)
					if ok && id.Name == x.Name && i < len(decl.Rhs) && decl.Rhs[i] != expr {
						return muxReceiver(decl.Rhs[i], isType, names)
					}
				}
			}
		}
	}
	return false
}

func outboundAllowed(file string) bool {
	return within(file, "internal/hub/heartbeat") || within(file, "internal/hub/cli") ||
		within(file, "internal/hub/egress") || within(file, "internal/agent/conn") || within(file, "internal/agent/enroll") ||
		within(file, "internal/agent/update")
}

var stage1Deps = map[string][]string{
	"alerting": {}, "egress": {}, "quota": {},
	"netcheck":    {"egress"},
	"notify":      {"alerting", "egress", "netcheck"},
	"maintenance": {"alerting", "quota"},
	"dashboard":   {"alerting", "quota"},
}

func stage1ImportAllowed(dir, imported string) bool {
	deps, stage1 := stage1Deps[strings.TrimPrefix(dir, "internal/hub/")]
	if !stage1 {
		return true
	}
	if dir == "internal/hub/alerting" && imported == "net/http" {
		return false
	}
	const prefix = "github.com/watchet-dev/watchet/internal/hub/"
	if !strings.HasPrefix(imported, prefix) {
		return true
	}
	pkg, _, _ := strings.Cut(strings.TrimPrefix(imported, prefix), "/")
	_, isStage1 := stage1Deps[pkg]
	return pkg != "app" && (!isStage1 || slices.Contains(deps, pkg))
}

func agentLinkImportAllowed(file, imported string) bool {
	const module = "github.com/watchet-dev/watchet/"
	first, _, _ := strings.Cut(imported, "/")
	standard := !strings.Contains(first, ".")
	switch {
	case within(file, "internal/proto"):
		return standard || imported == module+"internal/version"
	case within(file, "internal/agent") || within(file, "cmd/agent"):
		return standard || within(imported, module+"internal/agent") ||
			slices.Contains([]string{module + "internal/clock", module + "internal/proto", module + "internal/redact", module + "internal/version"}, imported) ||
			within(file, "internal/agent/conn") && within(imported+"/", "github.com/coder/websocket")
	}
	const hub = module + "internal/hub/"
	if !strings.HasPrefix(imported, hub) {
		return true
	}
	pkg, _, _ := strings.Cut(strings.TrimPrefix(imported, hub), "/")
	_, blockA := stage1Deps[pkg]
	switch {
	case within(file, "internal/hub/servers"):
		return pkg != "app" && pkg != "gateway" && (!blockA || slices.Contains([]string{"alerting", "quota", "maintenance"}, pkg))
	case within(file, "internal/hub/gateway"):
		return pkg != "app" && !blockA
	default:
		return true
	}
}

var alertTableSQL = regexp.MustCompile("(?i)\\b(?:from|join|into|update|table)\\s+[`\"\\[]?(?:incidents|notifications_log)\\b")

func stage1AlertTablesAllowed(file string) bool {
	return within(file, "internal/hub/alerting") || within(file, "internal/hub/notify") || within(file, "internal/hub/maintenance")
}

func unixDialer(call *ast.CallExpr, names func(ast.Expr) (string, string)) token.Pos {
	fun, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || fun.Sel.Name != "DialContext" || len(call.Args) != 3 {
		return token.NoPos
	}
	network, ok := call.Args[1].(*ast.BasicLit)
	if !ok || network.Kind != token.STRING || network.Value != `"unix"` {
		return token.NoPos
	}
	receiver, ok := ast.Unparen(fun.X).(*ast.UnaryExpr)
	if !ok || receiver.Op != token.AND {
		return token.NoPos
	}
	literal, ok := receiver.X.(*ast.CompositeLit)
	if !ok || len(literal.Elts) != 0 {
		return token.NoPos
	}
	if pkg, name := names(literal.Type); pkg != "net" || name != "Dialer" {
		return token.NoPos
	}
	return literal.Type.Pos()
}

func restricted(file, pkg, name string) string {
	switch pkg {
	case "time":
		if !within(file, "internal/clock") && slices.Contains([]string{
			"Now", "Since", "Until", "Sleep", "After", "AfterFunc", "Tick", "NewTimer", "NewTicker",
		}, name) {
			return "S0-ARCH-1"
		}
	case "os":
		if !within(file, "cmd") && file != "internal/hub/app/config.go" &&
			slices.Contains([]string{"Getenv", "LookupEnv", "Environ"}, name) {
			return "S0-ARCH-4"
		}
		if !loggingAllowed(file) && (name == "Stdout" || name == "Stderr") {
			return "S0-ARCH-5"
		}
	case "fmt":
		if strings.HasPrefix(name, "Print") && !loggingAllowed(file) {
			return "S0-ARCH-5"
		}
	case "net/http":
		if !within(file, "internal/hub/httpx") && slices.Contains([]string{"Handle", "HandleFunc", "DefaultServeMux"}, name) {
			return "S0-ARCH-6"
		}
		if !outboundAllowed(file) && slices.Contains([]string{"Get", "Post", "Head", "DefaultClient", "DefaultTransport"}, name) {
			return "S0-ARCH-7"
		}
	case "net":
		if !outboundAllowed(file) && strings.HasPrefix(name, "Dial") {
			return "S0-ARCH-7"
		}
	case "github.com/watchet-dev/watchet/internal/redact":
		if name == "Allow" && !within(file, "internal/redact") {
			return "S0-ARCH-9"
		}
	}
	return ""
}

func loggingAllowed(file string) bool {
	return within(file, "cmd") || within(file, "internal/hub/cli") || within(file, "internal/hub/app")
}

var (
	pinnedAction = regexp.MustCompile(`^[^@\s]+@[0-9a-fA-F]{40}$`)
	writePerm    = regexp.MustCompile(`(?:^|[{, ])([a-z-]+):\s*write(?:$|[}, ])`)
)

// inspectWorkflow reports S0-CI-2 problems. writes are the permissions a job (never the default) may set to write.
func inspectWorkflow(body string, writes []string) []string {
	var problems []string
	defaultRead := false
	permissionIndent := -1
	for i, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		if line == "" {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if strings.HasPrefix(line, "- ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "- "))
			indent += 2
		}
		if strings.HasPrefix(line, "uses:") {
			action := strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "uses:")), "'\"")
			if !strings.HasPrefix(action, "./") && !pinnedAction.MatchString(action) {
				problems = append(problems, fmt.Sprintf("%d: action must be pinned: %s", i+1, action))
			}
		}
		if indent <= permissionIndent {
			permissionIndent = -1
		}
		if strings.HasPrefix(line, "permissions:") {
			permissionIndent = indent
		}
		if permissionIndent == 0 && (line == "contents: read" || line == "permissions: {contents: read}") {
			defaultRead = true
		}
		if permissionIndent < 0 {
			continue
		}
		if strings.Contains(line, "write-all") {
			problems = append(problems, fmt.Sprintf("%d: write-all token permissions", i+1))
		}
		for _, match := range writePerm.FindAllStringSubmatch(line, -1) {
			if permissionIndent > 0 && slices.Contains(writes, match[1]) {
				continue
			}
			problems = append(problems, fmt.Sprintf("%d: unexpected %s write permission", i+1, match[1]))
		}
	}
	if !defaultRead {
		problems = append(problems, "1: missing default contents: read permission")
	}
	return problems
}

var siteTableSQL = regexp.MustCompile("(?i)\\b(?:from|join|into|update|table)\\s+[`\"\\[]?(?:sites|site_state|site_status_log|site_checks|site_checks_1h|ssl_targets|ssl_target_sites)\\b")

func sitesOutboundScope(file string) bool {
	return within(file, "internal/hub/sites") || within(file, "internal/hub/alerting") ||
		within(file, "internal/hub/notify") || within(file, "internal/hub/netcheck")
}

func sitesImportAllowed(file, imported string) bool {
	const hub = "github.com/watchet-dev/watchet/internal/hub/"
	const sites = "internal/hub/sites"
	switch {
	case within(file, sites+"/probe"):
		return !strings.HasPrefix(imported, hub) || imported == hub+"egress"
	case within(file, sites+"/schedule"):
		return !strings.HasPrefix(imported, hub)
	case path.Dir(file) == sites:
		return imported != hub+"sites/api"
	case !within(file, sites):
		return imported != hub+"sites/probe" && imported != hub+"sites/schedule"
	default:
		return true
	}
}

var (
	metricsTableWrite = regexp.MustCompile("(?i)\\b(?:DELETE\\s+FROM|UPDATE(?:\\s+OR\\s+\\w+)?|INTO|TABLE)\\s+[`\\\"\\[]?(?:metrics_raw|metrics_1m|metrics_1h|disk_metrics_1m|disk_metrics_1h|temp_metrics_1m|temp_metrics_1h|container_metrics_1m|container_metrics_1h|fan_metrics_1m|fan_metrics_1h|rollup_dirty|metrics_state|server_containers)\\b")
	serverUpdate      = regexp.MustCompile("(?is)\\bUPDATE(?:\\s+OR\\s+\\w+)?\\s+[\x60\"\\[]?servers[\x60\"\\]]?\\s+SET\\s+([^;]*?)(?:\\bWHERE\\b|\\bRETURNING\\b|;|$)")
	serverInsert      = regexp.MustCompile("(?is)\\bINTO\\s+[\x60\"\\[]?servers[\x60\"\\]]?\\s*\\(([^)]*)\\)")
	serverMetrics     = regexp.MustCompile(`(?i)\b(?:status|status_since_ms|last_sample_ms|grace_until_ms|docker_enabled|docker_alert_removed|docker_history|sample_interval_s|send_interval_s|disk_interval_s|mounts_exclude|nic_exclude)\b`)
)

func metricsWrite(sql string) bool {
	if metricsTableWrite.MatchString(sql) {
		return true
	}
	for _, pattern := range []*regexp.Regexp{serverUpdate, serverInsert} {
		for _, write := range pattern.FindAllStringSubmatch(sql, -1) {
			if serverMetrics.MatchString(write[1]) {
				return true
			}
		}
	}
	return false
}

func metricsImportAllowed(file, imported string) bool {
	const prefix = "github.com/watchet-dev/watchet/internal/"
	first, _, _ := strings.Cut(imported, "/")
	if !strings.Contains(first, ".") {
		return true
	}
	pkg, ok := strings.CutPrefix(imported, prefix)
	switch {
	case within(file, "internal/agent/metrics"):
		return ok && slices.Contains([]string{"clock", "proto", "redact", "agent/module", "agent/docker"}, pkg)
	case within(file, "internal/agent/docker"):
		return ok && pkg == "clock"
	case within(file, "internal/hub/hostmetrics"):
		common := []string{
			"clock", "proto", "redact", "version", "hub/access", "hub/auth", "hub/db", "hub/health",
			"hub/httpx", "hub/jobs", "hub/ratelimit", "hub/secrets", "hub/selfbackup", "hub/settings", "hub/users", "hub/workspaces",
		}
		if within(file, "internal/hub/hostmetrics/api") {
			return ok && (slices.Contains(common, pkg) || pkg == "hub/hostmetrics")
		}
		return ok && (slices.Contains(common, pkg) ||
			slices.Contains([]string{"hub/alerting", "hub/gateway", "hub/servers", "hub/maintenance", "hub/netcheck", "hub/dashboard", "hub/status"}, pkg))
	default:
		return true
	}
}

func backupImportAllowed(file, imported string) bool {
	const prefix = "github.com/watchet-dev/watchet/internal/"
	first, _, _ := strings.Cut(imported, "/")
	if !strings.Contains(first, ".") {
		return true
	}
	pkg, ok := strings.CutPrefix(imported, prefix)
	switch {
	case within(file, "internal/agent/backup/setup"):
		return ok && slices.Contains([]string{"agent/backup", "agent/config", "agent/docker", "agent/release"}, pkg)
	case within(file, "internal/agent/backup"):
		return ok && slices.Contains([]string{"clock", "proto", "redact", "version", "agent/cmd", "agent/module", "agent/docker"}, pkg)
	case path.Dir(file) == "internal/hub/backups":
		for _, forbidden := range []string{"hub/backups/api", "hub/sites", "hub/hostmetrics", "hub/errtrack"} {
			if pkg == forbidden || within(pkg, forbidden) {
				return false
			}
		}
	}
	return true
}

// workflowTargets returns the make targets of each job of a workflow, without the variables passed to them.
func workflowTargets(body string) map[string][]string {
	targets := make(map[string][]string)
	inJobs, job := false, ""
	for raw := range strings.Lines(body) {
		if !strings.HasPrefix(raw, " ") && strings.TrimSpace(raw) != "" {
			inJobs = strings.HasPrefix(raw, "jobs:")
		}
		if name, ok := strings.CutPrefix(raw, "  "); inJobs && ok && !strings.HasPrefix(name, " ") && !strings.HasPrefix(name, "#") {
			job = strings.TrimSuffix(strings.TrimSpace(name), ":")
		}
		command, ok := strings.CutPrefix(strings.TrimSpace(raw), "- run: make ")
		if !ok {
			continue
		}
		for _, word := range strings.Fields(command) {
			if strings.Contains(word, "=") {
				break
			}
			targets[job] = append(targets[job], word)
		}
	}
	return targets
}

// workflowTriggers returns the trimmed lines of a workflow's `on:` block, comments dropped.
func workflowTriggers(body string) []string {
	var lines []string
	inOn := false
	for raw := range strings.Lines(body) {
		line := strings.TrimSpace(strings.SplitN(raw, "#", 2)[0])
		if line == "" {
			continue
		}
		if !strings.HasPrefix(raw, " ") {
			inOn = line == "on:"
			continue
		}
		if inOn {
			lines = append(lines, line)
		}
	}
	return lines
}
