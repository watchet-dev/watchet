#!/usr/bin/env bash
# Live Stage 5 checks (S5-MAN-1, S5-MAN-2) against the dev hub on the Pi.
# Steps and the commands around them: docs/evidence/stage-5.md, "Manual checks".
# Passwords and tokens are read without echo and never passed in argv or printed.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
STATE=${XDG_STATE_HOME:-$HOME/.local/state}/watchet-manual
CONTAINER=watchet-it-man-pg
WS=backup-check
SERVER_NAME=pi-backup-check
mkdir -p "$STATE" && chmod 0700 "$STATE"
JAR=$STATE/cookies

hub_url() {
	if [[ -n ${HUB:-} ]]; then printf '%s\n' "$HUB"; return; fi
	docker inspect watchet-dev-watchet-1 --format '{{range .Config.Env}}{{println .}}{{end}}' |
		sed -n 's/^WATCHET_PUBLIC_URL=//p'
}
HUB=$(hub_url)
[[ -n $HUB ]] || { echo "dev hub is not running: run make dev, or set HUB" >&2; exit 1; }
API=$HUB/api/watchet
BASE=$API/w/$WS

say() { printf '\n== %s\n' "$*"; }

# api METHOD URL [JSON] [header...]: prints the body, fails on a non-2xx status.
api() {
	local method=$1 url=$2 body=${3:-} out status
	shift $(($# < 3 ? $# : 3))
	local args=(-sS -o "$STATE/body" -w '%{http_code}' -b "$JAR" -c "$JAR" -X "$method" -H "Origin: $HUB")
	for h in "$@"; do args+=(-H "$h"); done
	if [[ -n $body ]]; then args+=(-H 'Content-Type: application/json' --data-binary @-); fi
	status=$(printf '%s' "$body" | curl "${args[@]}" "$url")
	out=$(cat "$STATE/body")
	if [[ $status != 2* ]]; then
		printf '%s %s -> HTTP %s %s\n' "$method" "${url#"$HUB"}" "$status" "$out" >&2
		return 1
	fi
	printf '%s' "$out"
}

read_secret() { local v; read -rsp "$1: " v </dev/tty; echo >&2; printf '%s' "$v"; }

PASSWORD=
password() { [[ -n $PASSWORD ]] || PASSWORD=$(read_secret 'dev hub password'); }

login() {
	local email
	read -rp 'dev hub admin email: ' email </dev/tty
	password
	api POST "$API/auth/login" "$(jq -n --arg e "$email" --arg p "$PASSWORD" '{email:$e,password:$p}')" >/dev/null
}

confirm() {
	password
	api POST "$API/auth/confirm" "$(jq -n --arg p "$PASSWORD" --arg a "$1" --arg t "$2" '{password:$p,action:$a,target:$t}')" |
		jq -r .confirm_token
}

job_id() {
	api GET "$BASE/backups/jobs" | jq -r --arg c "$CONTAINER" \
		'[.items[] | select(.source.docker == $c and .source.present)][0].id // empty'
}

# run_job: starts a run now and waits for its final status.
run_job() {
	local job run status
	job=$(job_id)
	[[ -n $job ]] || { echo "no present job for $CONTAINER yet: run backup setup first" >&2; exit 1; }
	api PATCH "$BASE/backups/jobs/$job" '{"enabled":true}' >/dev/null
	run=$(api POST "$BASE/backups/jobs/$job/run" "$(jq -n --arg r "$(cat /proc/sys/kernel/random/uuid)" '{request_id:$r}')" | jq -r .run_id)
	for i in $(seq 1 60); do
		status=$(api GET "$BASE/backups/jobs/$job/runs" | jq -r --arg r "$run" '.items[] | select(.id == $r) | .status')
		case $status in queued | running) printf '\r%s after %ds ' "$status" $((i * 5)); sleep 5 ;; *) break ;; esac
	done
	echo
	api GET "$BASE/backups/jobs/$job/runs" | jq -r --arg r "$run" \
		'.items[] | select(.id == $r) | "run \(.status), dump \(.dump_bytes // 0) bytes \(.error)"'
}

pg() { docker exec -i "$CONTAINER" psql -XAtq -U postgres -v ON_ERROR_STOP=1 -d "$1"; }

case ${1:-} in
prepare)
	say "Signing in to $HUB"
	login
	say "Workspace $WS and developer membership"
	api POST "$API/workspaces" "$(jq -n --arg s "$WS" '{name:"Backup check",slug:$s}')" >/dev/null 2>&1 || true
	ws=$(api GET "$API/workspaces" | jq -r --arg s "$WS" '.items[] | select(.slug == $s) | .id')
	api POST "$BASE/members/self" '{"role":"developer"}' "X-Watchet-Confirm: $(confirm member.self "$ws")" >/dev/null || true
	say "Throwaway PostgreSQL $CONTAINER with 1000 rows"
	if ! docker inspect "$CONTAINER" >/dev/null 2>&1; then
		docker run -d --name "$CONTAINER" --label watchet-it=1 -e POSTGRES_PASSWORD="$(openssl rand -hex 16)" postgres:16 >/dev/null
		until docker exec "$CONTAINER" pg_isready -U postgres -q; do sleep 1; done
		sleep 2
		printf 'CREATE DATABASE app;\n' | pg postgres
		printf 'CREATE TABLE items(id int PRIMARY KEY, name text); INSERT INTO items SELECT g, md5(g::text) FROM generate_series(1,1000) g;\n' | pg app
	fi
	say "Server $SERVER_NAME"
	cmd=$(api POST "$BASE/servers" "$(jq -n --arg n "$SERVER_NAME" '{name:$n}')" | jq -r .install_cmd)
	printf '\nRun this install command (the enroll code is single-use, 30 minutes):\n\n  %s --backup --docker\n' "$cmd"
	;;
run)
	login
	run_job
	;;
restore)
	login
	job=$(job_id)
	snap=$(api GET "$BASE/backups/jobs/$job/snapshots" | jq -c '[.items[] | select(.present)][0]')
	repo=$(jq -r .repo_id <<<"$snap")
	token=$(api POST "$BASE/backups/repos/$repo/read-token" '{}' "X-Watchet-Confirm: $(confirm backup.read_access "$repo")")
	pwfile=$STATE/repository.pw
	(umask 077 && read_secret 'repository password saved at setup' >"$pwfile")
	dump=$STATE/app.dump
	say "restic dump $(jq -r .short_id <<<"$snap") /$(jq -r .file_name <<<"$snap")"
	RESTIC_REPOSITORY="rest:$(jq -r .repo_url <<<"$token")" RESTIC_REST_USERNAME=$(jq -r .username <<<"$token") \
		RESTIC_REST_PASSWORD=$(jq -r .token <<<"$token") RESTIC_PASSWORD_FILE=$pwfile \
		"$ROOT/.cache/restic/0.20.0/restic" --no-lock dump "$(jq -r .short_id <<<"$snap")" "/$(jq -r .file_name <<<"$snap")" >"$dump"
	rm -f "$pwfile"
	say "pg_restore into database restored"
	printf 'DROP DATABASE IF EXISTS restored; CREATE DATABASE restored;\n' | pg postgres
	docker exec -i "$CONTAINER" pg_restore --exit-on-error --no-owner -U postgres -d restored <"$dump"
	rm -f "$dump"
	before=$(echo 'SELECT count(*) FROM items;' | pg app)
	after=$(echo 'SELECT count(*) FROM items;' | pg restored)
	echo "rows: app $before, restored $after"
	if [[ $before != "$after" ]]; then echo "S5-MAN-1 FAILED"; exit 1; fi
	echo "S5-MAN-1 passed"
	;;
hourly)
	login
	job=$(job_id)
	api PATCH "$BASE/backups/jobs/$job" '{"enabled":true,"schedule":"0 * * * *"}' | jq -r '"schedule \(.schedule), next run \(.next_run_ms / 1000 | todate)"'
	;;
telegram)
	login
	bot=$(read_secret 'Telegram bot token')
	read -rp 'Telegram chat id (a group id starts with -100): ' chat </dev/tty
	api POST "$BASE/channels" "$(jq -n --arg b "$bot" --argjson c "$chat" '{name:"Telegram",type:"telegram",config:{bot_token:$b,chat_id:$c}}')" >/dev/null
	echo "channel added to workspace $WS"
	;;
fail)
	login
	say "Stopping $CONTAINER: the run must fail and Telegram must get backup_failed"
	docker stop "$CONTAINER" >/dev/null
	run_job || true
	read -rp 'Press Enter once backup_failed is in Telegram. ' </dev/tty
	docker start "$CONTAINER" >/dev/null
	until docker exec "$CONTAINER" pg_isready -U postgres -q; do sleep 1; done
	sleep 30 # the agent reports the source present again on its next scan
	say "Database is back: this run must succeed and Telegram must get the recovery"
	run_job
	;;
check-fail)
	login
	data=${HUB_DATA:-$HOME/projects/watchet/data-dev}
	server=$(api GET "$BASE/backups/jobs/$(job_id)" | jq -r .server_id)
	repo=$(api GET "$BASE/backups/repos" | jq -r --arg s "$server" '.items[] | select(.server_id == $s) | .id')
	pack=$(find "$data/restic/$server/data" -type f | head -1)
	[[ -n $pack ]] || { echo "no pack under $data/restic/$server/data" >&2; exit 1; }
	say "Moving one pack aside: maintenance must report backup_check_failed"
	mv "$pack" "$STATE/pack.aside"
	api POST "$BASE/backups/repos/$repo/maintain" "$(jq -n --arg r "$(cat /proc/sys/kernel/random/uuid)" '{request_id:$r}')" >/dev/null
	read -rp 'Press Enter once backup_check_failed is in Telegram. ' </dev/tty
	mv "$STATE/pack.aside" "$pack"
	say "Pack restored: the next maintenance must pass and resolve the alert"
	until api POST "$BASE/backups/repos/$repo/maintain" "$(jq -n --arg r "$(cat /proc/sys/kernel/random/uuid)" '{request_id:$r}')" >/dev/null 2>&1; do
		sleep 30 # 409 until the previous window closes, ten minutes after its result
	done
	echo "maintenance started; wait for the recovery message in Telegram"
	;;
delete)
	# Run with sudo: reads the agent credentials and deletes a snapshot outside a maintenance window.
	# shellcheck source=/dev/null
	set -a && . /etc/watchet-agent/agent.env && set +a
	server=$(curl -fsS -H "Authorization: Bearer $WATCHET_AGENT_TOKEN" "$WATCHET_HUB_URL/api/watchet/agent/self" | jq -r .server_id)
	snapshot=$(curl -fsS -u "$server:$WATCHET_AGENT_TOKEN" -H 'Accept: application/vnd.x.restic.rest.v2' \
		"$WATCHET_HUB_URL/api/watchet/restic/$server/snapshots/" | jq -r '.[0].name')
	code=$(curl -sS -o /dev/null -w '%{http_code}' -u "$server:$WATCHET_AGENT_TOKEN" -X DELETE \
		"$WATCHET_HUB_URL/api/watchet/restic/$server/snapshots/$snapshot")
	echo "DELETE outside the window -> HTTP $code (want 403); Telegram must get backup_unexpected_delete"
	;;
*)
	echo "usage: $0 prepare | run | restore | hourly | telegram | fail | check-fail | delete (with sudo)" >&2
	exit 2
	;;
esac
