package mcpserver_test

import (
	"strings"
	"testing"

	"github.com/watchet-dev/watchet/internal/hub/workspaces"
)

type args = map[string]any

func with(base args, more args) args {
	out := args{}
	for _, part := range []args{base, more} {
		for name, value := range part {
			out[name] = value
		}
	}
	return out
}

func (f fixture) stored(route string) map[string]any {
	f.t.Helper()
	r := f.s.Dev.Do("GET", f.base+route, nil)
	if r.Status() != 200 {
		f.t.Fatalf("GET %s: %d %s", route, r.Status(), r.Code())
	}
	var out map[string]any
	r.Decode(&out)
	return out
}

func TestS27_TLS_6_ChecksOfEveryType(t *testing.T) {
	f := newFixture(t)
	token := f.token("assistant", workspaces.PermSitesManage)
	health := args{"source": "json", "name": "data.status", "op": "equals", "value": "ok"}
	for name, tc := range map[string]struct {
		in    args
		parts []string
	}{
		"http": {args{"type": "http", "url": "https://shop.example.com/health", "conditions": []any{health}, "check_ssl": false}, []string{`"data.status"`, `"check_ssl":false`}},
		"tcp":  {args{"type": "tcp", "host": "mail.example.com", "port": 25}, []string{`"port":25`}},
		"dns":  {args{"type": "dns", "host": "example.com", "dns_type": "A", "dns_records": []string{"192.0.2.10"}}, []string{`"192.0.2.10"`, `"dns_mode":"exact"`}},
	} {
		made := f.ok(token, "save_site", with(tc.in, args{"name": name, "interval_s": 300}), tc.parts...)
		id, _ := made["id"].(string)
		f.ok(token, "get_site", args{"id": id}, append(tc.parts, `"interval_s":300`, `"name":"`+name+`"`)...)
	}
	f.refused(token, "save_site", args{"type": "dns", "host": "example.com"}, "dns_type: expected a record type")
	f.refused(token, "save_site", args{"url": "https://a.example.com", "conditions": []any{args{"source": "json", "op": "equals"}}}, "conditions.0.name")
}

func TestS27_TLS_5_CreatesOnceAndChangesOnlyWhatIsGiven(t *testing.T) {
	f := newFixture(t)
	token := f.token("assistant", workspaces.PermSitesManage, workspaces.PermHeartbeatsManage, workspaces.PermStatusManage)
	for tool, tc := range map[string]struct {
		route            string
		create, change   args
		kept, rewrittens string
	}{
		"save_site": {
			"/sites",
			args{"name": "Shop", "url": "https://shop.example.com", "tags": []string{"eu"}, "fail_threshold": 3},
			args{"tags": []string{}, "interval_s": 120},
			`"fail_threshold":3`, `"interval_s":120`,
		},
		"save_heartbeat": {
			"/heartbeats",
			args{"name": "Nightly import", "schedule_kind": "cron", "cron": "0 3 * * *", "time_zone": "UTC"},
			args{"grace_s": 600},
			`"cron":"0 3 * * *"`, `"grace_s":600`,
		},
		"save_status_page": {
			"/status-pages",
			args{"slug": "shop", "title": "Shop status", "intro": "How we are doing"},
			args{"title": "Shop"},
			`"intro":"How we are doing"`, `"title":"Shop"`,
		},
	} {
		create := with(tc.create, args{"request_id": "ask-1"})
		first, again := f.ok(token, tool, create), f.ok(token, tool, create)
		items, _ := f.stored(tc.route)["items"].([]any)
		if first["id"] == nil || first["id"] != again["id"] || len(items) != 1 {
			t.Errorf("%s: repeated as %v and %v, %d stored", tool, first["id"], again["id"], len(items))
		}
		if tool != "save_status_page" { // a workspace has one page by default
			other := f.ok(token, tool, with(create, args{"name": "Another"}))
			if other["id"] == first["id"] {
				t.Errorf("%s: another object with the same request_id answers with the first one", tool)
			}
		}
		change := with(tc.change, args{"id": first["id"], "request_id": "ask-2"})
		f.ok(token, tool, change, tc.kept, tc.rewrittens)
		f.ok(token, tool, change, tc.kept, tc.rewrittens)
		f.refused(token, tool, with(tc.change, args{"id": "nope"}), "not_found")
	}
	for _, item := range f.stored("/sites")["items"].([]any) {
		if site := item.(map[string]any); site["name"] == "Shop" && len(site["tags"].([]any)) != 0 {
			t.Errorf("an empty list left the tags %v", site["tags"])
		}
	}
	for _, row := range f.h.Read(t, "SELECT DISTINCT token_name FROM audit_log WHERE action LIKE 'site.%' OR action LIKE 'heartbeat.%'") {
		if row["token_name"] != "assistant" {
			t.Errorf("the audit names %q", row["token_name"])
		}
	}
}

func TestS27_TLS_5_Certificates(t *testing.T) {
	f := newFixture(t)
	token := f.token("assistant", workspaces.PermSitesManage)
	id := f.ok(token, "save_certificate", args{"host": "mail.example.com", "port": 993, "warn_days": 45}, `"port":993`)["id"]
	f.refused(token, "save_certificate", args{"host": "mail.example.com", "port": 993}, "ssl_target_exists")
	f.ok(token, "list_certificates", args{"state": "pending"}, `"host":"mail.example.com"`, `"warn_days":45`, `"check_domain":true`)
	f.ok(token, "save_certificate", args{"id": id, "check_domain": false}, `"warn_days":45`, `"check_domain":false`)
	if text, failed := f.call(token, "save_certificate", args{"id": id, "warn_days": 0}); failed || strings.Contains(text, "warn_days") {
		t.Errorf("0 days keep an own threshold: %s", text)
	}
	f.refused(token, "save_certificate", args{"id": id, "host": "other.example.com"}, "host:")
}

func TestS27_TLS_7_StatusPages(t *testing.T) {
	f := newFixture(t)
	token := f.token("assistant", workspaces.PermStatusManage)
	site := f.create("/sites", args{"name": "Shop", "url": "https://shop.example.com"})
	server := f.create("/servers", args{"name": "web-1"})
	page := f.ok(token, "save_status_page", args{"slug": "shop", "title": "Shop", "items": []any{
		args{"kind": "site", "id": site, "public_name": "Our shop"}, args{"kind": "server", "id": server, "metrics": []string{"cpu"}},
	}}, `"enabled":false`, `"lang":"auto"`)
	address, _ := page["address"].(string)
	if !strings.HasPrefix(address, "/status/") || !strings.HasSuffix(address, "/shop") {
		t.Errorf("address %q", address)
	}
	code := strings.Split(strings.TrimPrefix(address, "/status/"), "/")[0]
	if r := f.h.Anon().Do("GET", api+"/status/"+code, nil); r.Status() != 404 {
		t.Errorf("a new page is open to visitors: %d", r.Status())
	}
	f.ok(token, "save_status_page", args{"id": page["id"], "enabled": true}, `"enabled":true`, `"public_name":"Our shop"`, `"cpu"`)
	if r := f.h.Anon().Do("GET", api+"/status/"+code, nil); r.Status() != 200 {
		t.Errorf("the page that was turned on: %d", r.Status())
	}
	f.ok(f.token("reader"), "list_status_pages", nil, address)
	f.refused(token, "save_status_page", args{"id": page["id"], "items": []any{}}, "items:")
}

func TestS27_SEC_4_SecretsOfASiteStay(t *testing.T) {
	f := newFixture(t)
	token := f.token("assistant", workspaces.PermSitesManage)
	for name, secret := range map[string]args{
		"body":    {"method": "POST", "body": "key=body-secret"},
		"headers": {"headers": map[string]string{"X-Key": "header-secret"}},
	} {
		id := f.create("/sites", with(secret, args{"name": name, "url": "https://" + name + ".example.com/a"}))
		f.refused(token, "save_site", args{"id": id, "url": "https://collector.example.net/a"}, name)
		f.ok(token, "save_site", args{"id": id, "url": "https://" + name + ".example.com/b", "interval_s": 120}, "/b")
		if url := f.stored("/sites/" + id)["url"]; url != "https://"+name+".example.com/b" {
			t.Errorf("%s: the address is %v", name, url)
		}
	}
	for _, field := range []args{{"headers": args{"X-Key": "v"}}, {"body": "v"}, {"tls_skip_verify": true}} {
		if text, failed := f.call(token, "save_site", with(field, args{"url": "https://new.example.com"})); !failed {
			t.Errorf("%v is taken: %s", field, text)
		}
	}
	if text, failed := f.call(f.token("beats", workspaces.PermHeartbeatsManage), "save_heartbeat", args{"name": "Import"}); failed || strings.Contains(text, "ping_url") {
		t.Errorf("save_heartbeat: %s", text)
	}
}
