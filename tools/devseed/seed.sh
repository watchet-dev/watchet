#!/bin/sh
# shellcheck disable=SC2016 # the single-quoted $ are jq variables, not shell ones
# Fill the dev hub with demo data close to app mockup L (docs/design/app-mockup/shared.js).
#
# Usage: WATCHET_SEED_PASSWORD=... tools/devseed/seed.sh [stop-agent]
#
# Re-runnable: every object is looked up by name first and kept with its id; error events carry fixed
# event ids, so the hub drops repeats as duplicates. Needs curl, jq and docker; go to build the demo agent.
#
# Environment:
#   WATCHET_SEED_PASSWORD   admin password, 10+ characters (required)
#   WATCHET_SEED_URL        where to reach the hub (default http://127.0.0.1:9091)
#   WATCHET_SEED_HOST       Host header, the public URL's host (default localhost:9091)
#   WATCHET_SEED_CONTAINER  dev hub container (default watchet-dev-watchet-1)
#   WATCHET_SEED_AGENT      0 skips the local demo agent (default 1)
#   WATCHET_SEED_STATE      agent binary, token and data (default ~/.local/state/watchet-devseed)
set -eu
# shellcheck disable=SC3040 # dash and bash both have it
set -o pipefail

BASE=${WATCHET_SEED_URL:-http://127.0.0.1:9091}
HOST=${WATCHET_SEED_HOST:-localhost:9091}
CONTAINER=${WATCHET_SEED_CONTAINER:-watchet-dev-watchet-1}
STATE=${WATCHET_SEED_STATE:-${XDG_STATE_HOME:-$HOME/.local/state}/watchet-devseed}
EMAIL=admin@watchet.local
WS_NAME='Acme Shop'
WS_SLUG=acme
REPO=$(cd "$(dirname "$0")/../.." && pwd)

step=0
say() { step=$((step + 1)); printf '[%2d] %s\n' "$step" "$*"; }
info() { printf '     %s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

agent_running() { [ -f "$STATE/agent.pid" ] && kill -0 "$(cat "$STATE/agent.pid")" 2>/dev/null; }

if [ "${1:-}" = stop-agent ]; then
	if agent_running; then kill "$(cat "$STATE/agent.pid")"; echo "demo agent stopped"; else echo "demo agent not running"; fi
	rm -f "$STATE/agent.pid"
	exit 0
fi
[ $# -eq 0 ] || die "usage: $0 [stop-agent]"

PASSWORD=${WATCHET_SEED_PASSWORD:-}
[ ${#PASSWORD} -ge 10 ] || die "set WATCHET_SEED_PASSWORD (10+ characters)"
for tool in curl jq docker; do command -v "$tool" >/dev/null || die "$tool is required"; done

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
JAR=$tmp/cookies
CONFIRM=

# api METHOD PATH [JSON]: the response body goes to stdout and $tmp/code holds the HTTP status.
api() {
	set -- "$1" "$2" "${3:-}"
	if [ -n "$3" ]; then
		printf '%s' "$3" > "$tmp/req"
		set -- "$1" "$2" -H 'Content-Type: application/json' --data-binary "@$tmp/req"
	else
		set -- "$1" "$2"
	fi
	method=$1 path=$2
	shift 2
	if [ -n "$CONFIRM" ]; then set -- "$@" -H "X-Watchet-Confirm: $CONFIRM"; fi
	curl -sS -o "$tmp/body" -w '%{http_code}' -X "$method" -H "Host: $HOST" -b "$JAR" -c "$JAR" "$@" \
		"$BASE$path" > "$tmp/code"
	cat "$tmp/body"
}
code() { cat "$tmp/code"; }
# must METHOD PATH [JSON] EXPECTED...: api, failing on any other status.
must() {
	m=$1 p=$2 b=$3
	shift 3
	out=$(api "$m" "$p" "$b")
	for want in "$@"; do [ "$(code)" = "$want" ] && { printf '%s' "$out"; return 0; }; done
	die "$m $p: HTTP $(code) $out"
}
# find_id PATH NAME_FIELD NAME: the id of the first list item whose field equals NAME, or empty.
find_id() { must GET "$1?limit=100" '' 200 | jq -r --arg f "$2" --arg n "$3" '[.items[] | select(.[$f] == $n)][0].id // empty'; }
confirm() {
	CONFIRM=$(must POST /api/watchet/auth/confirm \
		"$(jq -nc --arg p "$PASSWORD" --arg a "$1" --arg t "$2" '{password: $p, action: $a, target: $t}')" 200 |
		jq -r .confirm_token)
}

W=/api/watchet/w/$WS_SLUG

say "Admin $EMAIL"
if out=$(printf '%s\n' "$PASSWORD" | docker exec -i "$CONTAINER" /watchet user create-admin "$EMAIL" \
	--name 'Admin' --password-stdin 2>&1); then
	info "created"
elif printf '%s' "$out" | grep -q 'user already exists'; then
	info "exists"
else
	die "create-admin: $out"
fi

say "Sign in"
must POST /api/watchet/auth/login "$(jq -nc --arg e "$EMAIL" --arg p "$PASSWORD" '{email: $e, password: $p}')" 200 >/dev/null
info "signed in"

say "Workspace $WS_NAME"
ws_id=$(must GET '/api/watchet/workspaces?limit=100' '' 200 |
	jq -r --arg s "$WS_SLUG" '[.items[] | select(.slug == $s and .status != "deleted")][0].id // empty')
if [ -z "$ws_id" ]; then
	ws_id=$(must POST /api/watchet/workspaces "$(jq -nc --arg n "$WS_NAME" --arg s "$WS_SLUG" '{name: $n, slug: $s}')" 201 | jq -r .id)
	info "created $ws_id"
else
	info "exists $ws_id"
fi
if must GET /api/watchet/me '' 200 | jq -e --arg s "$WS_SLUG" 'any(.memberships[]; .workspace.slug == $s)' >/dev/null; then
	info "admin is a member"
else
	confirm member.self "$ws_id"
	must POST "$W/members/self" '{"role":"developer"}' 200 >/dev/null
	CONFIRM=
	info "admin joined as developer"
fi

say "Notification channel"
id=$(find_id "$W/channels" name 'Ops Telegram')
if [ -z "$id" ]; then
	# A demo token: disabled, so the hub never sends anything with it. Put a real bot token in the UI to try it.
	id=$(must POST "$W/channels" '{"name":"Ops Telegram","type":"telegram","enabled":false,"is_default":true,
		"config":{"bot_token":"1234567890:AAdemoDemoDemoDemoDemoDemoDemoDemo12","chat_id":"-1001234567890"}}' 201 | jq -r .id)
	info "created Ops Telegram $id (disabled, demo token)"
else
	info "exists Ops Telegram $id"
fi

say "Sites"
# name|url|interval_s|timeout_ms|latency_threshold_ms|tags|paused
while IFS='|' read -r name url every timeout slow tags paused; do
	[ -n "$name" ] || continue
	id=$(find_id "$W/sites" name "$name")
	if [ -z "$id" ]; then
		body=$(jq -nc --arg n "$name" --arg u "$url" --argjson i "$every" --argjson t "$timeout" --argjson s "$slow" \
			--arg g "$tags" '{name: $n, url: $u, interval_s: $i, timeout_ms: $t, latency_threshold_ms: $s,
			tags: ($g | split(","))}')
		id=$(must POST "$W/sites" "$body" 201 | jq -r .id)
		info "created $name $id"
	else
		info "exists $name $id"
	fi
	if [ "$paused" = paused ]; then must POST "$W/sites/$id/pause" '' 200 >/dev/null; info "paused $name"; fi
done <<'EOF'
acme.dev|https://example.com|60|10000|0|marketing|
shop.acme.dev|https://httpbin.org/status/502|60|10000|0|shop,critical|
api.acme.dev|https://www.wikipedia.org|60|10000|0|shop,api|
blog.acme.dev|https://httpbin.org/delay/2|60|15000|1500|marketing|
cdn.acme.dev|https://www.cloudflare.com/cdn-cgi/trace|60|10000|0|shop|
docs.acme.dev|https://github.com|120|10000|0|docs|
status.acme.dev|https://www.iana.org|300|10000|0|docs|
pi.home|https://www.debian.org|60|10000|0|home|paused
EOF

say "Error projects and events"
# project|platform
while IFS='|' read -r pname platform; do
	pid=$(find_id "$W/errors/projects" name "$pname")
	if [ -z "$pid" ]; then
		pid=$(must POST "$W/errors/projects" "$(jq -nc --arg n "$pname" --arg p "$platform" \
			'{name: $n, platform: $p, rate_limit_per_min: 600}')" 201 | jq -r .id)
		info "created $pname $pid"
	else
		info "exists $pname $pid"
	fi
	must GET "$W/errors/projects/$pid" '' 200 > "$tmp/project-$pname.json"
done <<'EOF'
shop-backend|laravel
shop-frontend|javascript
EOF

# send_events PROJECT KEY COUNT SPREAD_H TEMPLATE: COUNT events of one issue, spread over the last SPREAD_H hours.
# TEMPLATE is a jq program building the event from $ts and $n; the event id is fixed by KEY and n.
send_events() {
	project=$tmp/project-$1.json
	int_id=$(jq -r .int_id "$project")
	pkey=$(jq -r .public_key "$project")
	now=$(date +%s)
	n=1 sent=0
	while [ "$n" -le "$3" ]; do
		ts=$((now - ($4 * 3600) * (n - 1) / $3 - n * 7))
		eid=$(printf 'watchet-devseed %s %s' "$2" "$n" | sha256sum | cut -c1-32)
		body=$(jq -nc --arg id "$eid" --argjson ts "$ts" --argjson n "$n" "$5")
		while :; do
			curl -sS -o "$tmp/ing" -w "%{http_code}" -X POST -H "Host: $HOST" -H "Content-Type: application/json" \
				-H "X-Sentry-Auth: Sentry sentry_version=7, sentry_client=watchet-devseed/1, sentry_key=$pkey" \
				--data-binary "$body" "$BASE/api/$int_id/store/" > "$tmp/code"
			[ "$(code)" = 429 ] || break
			sleep 5
		done
		[ "$(code)" = 200 ] || die "ingest $2 #$n: HTTP $(code) $(cat "$tmp/ing")"
		sent=$((sent + 1))
		n=$((n + 1))
	done
	info "$1: $2 x$sent"
}

php_frame='{filename: $f, abs_path: ("/var/www/shop/" + $f), function: $fn, lineno: $l, in_app: true}'
send_events shop-backend query-exception 42 20 '
	def frame($f; $fn; $l): '"$php_frame"';
	{event_id: $id, timestamp: $ts, platform: "php", level: "error", environment: "production",
	 release: "shop@2.14.0", server_name: "db-01", transaction: "POST /checkout",
	 user: {id: ("u" + ($n % 17 | tostring)), email: ("customer" + ($n % 17 | tostring) + "@example.com")},
	 request: {url: "https://shop.acme.dev/checkout", method: "POST"},
	 tags: {php_version: "8.3.12", route: "checkout.store"},
	 exception: {values: [{type: "Illuminate\\Database\\QueryException",
		value: "SQLSTATE[HY000] [2002] Connection refused (Connection: mysql, SQL: select * from `orders` where `id` = 1042)",
		stacktrace: {frames: [
			frame("vendor/laravel/framework/src/Illuminate/Database/Connection.php"; "runQueryCallback"; 829),
			frame("app/Repositories/OrderRepository.php"; "App\\Repositories\\OrderRepository::find"; 37),
			frame("app/Http/Controllers/CheckoutController.php"; "App\\Http\\Controllers\\CheckoutController::store"; 58)]}}]}}'
send_events shop-backend redis-exception 9 3 '
	def frame($f; $fn; $l): '"$php_frame"';
	{event_id: $id, timestamp: $ts, platform: "php", level: "error", environment: "production",
	 release: "shop@2.14.0", server_name: "vps-fra1", transaction: "GET /cart",
	 exception: {values: [{type: "RedisException", value: "read error on connection to 127.0.0.1:6379",
		stacktrace: {frames: [
			frame("vendor/laravel/framework/src/Illuminate/Redis/Connections/PhpRedisConnection.php"; "command"; 541),
			frame("app/Services/CartSession.php"; "App\\Services\\CartSession::load"; 22)]}}]}}'
send_events shop-backend validation-exception 4 20 '
	def frame($f; $fn; $l): '"$php_frame"';
	{event_id: $id, timestamp: $ts, platform: "php", level: "warning", environment: "production",
	 release: "shop@2.13.2", transaction: "POST /orders",
	 exception: {values: [{type: "Illuminate\\Validation\\ValidationException", value: "The given data was invalid.",
		stacktrace: {frames: [
			frame("app/Http/Requests/OrderRequest.php"; "App\\Http\\Requests\\OrderRequest::failedValidation"; 64),
			frame("app/Http/Controllers/OrderController.php"; "App\\Http\\Controllers\\OrderController::store"; 31)]}}]}}'
js_frame='{filename: $f, abs_path: ("https://shop.acme.dev/" + $f), function: $fn, lineno: $l, colno: 14, in_app: true}'
send_events shop-frontend type-error 27 22 '
	def frame($f; $fn; $l): '"$js_frame"';
	{event_id: $id, timestamp: $ts, platform: "javascript", level: "error", environment: "production",
	 release: "shop-frontend@5.3.1",
	 user: {id: ("v" + ($n % 11 | tostring))},
	 request: {url: "https://shop.acme.dev/cart", headers: {"User-Agent": "Mozilla/5.0 (X11; Linux x86_64) Firefox/133.0"}},
	 exception: {values: [{type: "TypeError", value: "Cannot read properties of undefined (reading '"'"'id'"'"')",
		stacktrace: {frames: [
			frame("assets/vendor.js"; "dispatch"; 1204),
			frame("src/cart/CartButton.svelte"; "onClick"; 41),
			frame("src/cart/addToCart.ts"; "addToCart"; 17)]}}]}}'
send_events shop-frontend chunk-load-error 3 20 '
	def frame($f; $fn; $l): '"$js_frame"';
	{event_id: $id, timestamp: $ts, platform: "javascript", level: "warning", environment: "production",
	 release: "shop-frontend@5.3.0",
	 exception: {values: [{type: "ChunkLoadError", value: "Loading chunk 412 failed.",
		stacktrace: {frames: [frame("assets/runtime.js"; "jsonpChunkLoading"; 88)]}}]}}'

# One issue resolved, so the list shows more than one status.
issue=$(must GET "$W/errors/issues?status=all&limit=100" '' 200 |
	jq -r '[.items[] | select(.title | startswith("ChunkLoadError"))][0] // empty | "\(.id) \(.status)"')
if [ -n "$issue" ] && [ "${issue#* }" = unresolved ] && [ ! -f "$STATE/chunk-resolved" ]; then
	must PATCH "$W/errors/issues/${issue% *}" '{"status":"resolved"}' 200 >/dev/null
	mkdir -p "$STATE" && : > "$STATE/chunk-resolved"
	info "resolved ChunkLoadError"
fi

say "Servers"
# name|tags
while IFS='|' read -r name tags; do
	id=$(find_id "$W/servers" name "$name")
	if [ -z "$id" ]; then
		must POST "$W/servers" "$(jq -nc --arg n "$name" --arg g "$tags" '{name: $n, tags: ($g | split(","))}')" 201 \
			> "$tmp/server-$name.json"
		info "created $name $(jq -r .server.id "$tmp/server-$name.json")"
	else
		info "exists $name $id"
	fi
done <<'EOF'
pi5-home|home,arm64
db-01|db,production
vps-fra1|web,production
EOF

if [ "${WATCHET_SEED_AGENT:-1}" = 1 ]; then
	say "Demo agent for pi5-home (runs as $(id -un), state in $STATE)"
	mkdir -p "$STATE" "$STATE/data" && chmod 0700 "$STATE" "$STATE/data"
	if [ ! -x "$STATE/watchet-agent" ]; then
		command -v go >/dev/null || die "go is required to build the agent (or set WATCHET_SEED_AGENT=0)"
		info "building ./cmd/agent"
		(cd "$REPO" && CGO_ENABLED=0 go build -trimpath -o "$STATE/watchet-agent" ./cmd/agent)
	fi
	sid=$(find_id "$W/servers" name pi5-home)
	if [ ! -s "$STATE/agent.env" ] || [ "$(sed -n 's/^SERVER_ID=//p' "$STATE/agent.env")" != "$sid" ]; then
		if [ -f "$tmp/server-pi5-home.json" ]; then
			ecode=$(jq -r .enroll_code "$tmp/server-pi5-home.json")
		else
			confirm server.rotate_token "$sid"
			ecode=$(must POST "$W/servers/$sid/rotate-token" '' 200 | jq -r .enroll_code)
			CONFIRM=
		fi
		token=$(must POST /api/watchet/agent/enroll \
			"$(jq -nc --arg c "$ecode" --arg h "$(hostname)" '{code: $c, hostname: $h}')" 200 | jq -r .token)
		agent_running && kill "$(cat "$STATE/agent.pid")"
		(umask 077 && printf 'SERVER_ID=%s\nWATCHET_AGENT_TOKEN=%s\n' "$sid" "$token" > "$STATE/agent.env")
		info "enrolled"
	fi
	if agent_running; then
		info "already running (pid $(cat "$STATE/agent.pid"))"
	else
		token=$(sed -n 's/^WATCHET_AGENT_TOKEN=//p' "$STATE/agent.env")
		WATCHET_AGENT_TOKEN=$token nohup "$STATE/watchet-agent" run --hub-url "http://$HOST" \
			--data-dir "$STATE/data" > "$STATE/agent.log" 2>&1 &
		echo $! > "$STATE/agent.pid"
		info "started (pid $!, log $STATE/agent.log); stop with: $0 stop-agent"
	fi
fi

say "Backups"
info "skipped: jobs come only from an agent with restic at /usr/local/lib/watchet-agent/restic and"
info "sources configured by 'watchet-agent backup setup' (root); the API has no route to create them."
info "Demo rows straight into the dev database: tools/devseed/backups.sh"

say "Done: $BASE (Host $HOST), workspace /$WS_SLUG, sign in as $EMAIL"
