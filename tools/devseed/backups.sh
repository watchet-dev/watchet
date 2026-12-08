#!/bin/sh
# Demo backups for the dev hub's workspace `acme` (run after seed.sh), written straight into its
# SQLite database: the API has no route to create sources, they come only from an agent with restic
# (see seed.sh, "Backups"). Dev only; never point it at a real hub.
#
# Usage: tools/devseed/backups.sh [DB]   (default data-dev/watchet.db)
#
# Re-runnable: rows have fixed ids (runs and snapshots are keyed by job and day), so a second run
# replaces the same rows and adds only the days that passed since. The servers db-01 and vps-fra1
# have no agent, so the hub reports their next scheduled runs as missed, like a real outage would.
set -eu

DB=${1:-data-dev/watchet.db}
WS=acme
[ -f "$DB" ] || { echo "no database at $DB" >&2; exit 1; }
command -v sqlite3 >/dev/null || { echo "sqlite3 is required" >&2; exit 1; }

q() { sqlite3 -cmd '.timeout 5000' "$DB" "$@"; }
ws_id=$(q "SELECT id FROM workspaces WHERE slug='$WS'")
[ -n "$ws_id" ] || { echo "workspace $WS not found; run seed.sh first" >&2; exit 1; }
server() { q "SELECT id FROM servers WHERE workspace_id='$ws_id' AND name='$1'"; }
db01=$(server db-01)
vps=$(server vps-fra1)
[ -n "$db01" ] && [ -n "$vps" ] || { echo "servers db-01 and vps-fra1 not found; run seed.sh first" >&2; exit 1; }

now=$(($(date +%s) * 1000))
day=86400000
today3=$(( (now / day) * day + 3 * 3600000 )) # 03:00 UTC today
[ "$today3" -gt "$now" ] && today3=$((today3 - day))
created=$((today3 - 20 * day))
hex() { printf '%s' "$1" | sha256sum | cut -c1-64; }

sql=$(mktemp)
trap 'rm -f "$sql"' EXIT
{
	echo 'BEGIN;'
	for s in "$db01 db-01" "$vps vps-fra1"; do
		set -- $s
		echo "INSERT OR REPLACE INTO backup_repos (id, workspace_id, server_id, server_name, location, restic_version,
created_ms, initialized_ms, password_confirmed_ms, used_bytes, last_maintenance_ms, last_maintenance_ok,
last_check_ms, last_check_ok, updated) VALUES ('SEEDREPO-$2', '$ws_id', '$1', '$2', 'restic/$1', 'restic 0.17.3',
$created, $created, $created, 0, $((today3 - day + 3600000)), 1, $((today3 - 2 * day + 3600000)), 1, $now);"
	done

	# server|name|type|docker|database|base size MB|daily growth MB|failed days ago (space separated)|error
	while IFS='|' read -r srv name type docker database base growth fails err; do
		[ -n "$srv" ] || continue
		sid=$(eval echo "\$$srv")
		src="SEEDSRC-$srv-$name"
		job="SEEDJOB-$srv-$name"
		repo=$([ "$srv" = db01 ] && echo SEEDREPO-db-01 || echo SEEDREPO-vps-fra1)
		echo "INSERT OR REPLACE INTO backup_sources (id, server_id, name, type, docker, database, tool_version, created,
updated) VALUES ('$src', '$sid', '$name', '$type', '$docker', '$database', '$type tools', $created, $now);"
		last_ok= last_size= last_status= last_run=
		i=13
		while [ "$i" -ge 0 ]; do
			slot=$((today3 - i * day))
			key=$(date -u -d "@$((slot / 1000))" +%Y%m%d)
			run="SEEDRUN-$srv-$name-$key"
			size=$(( (base + (13 - i) * growth) * 1048576 ))
			dur=$(( 20000 + size / 400000 ))
			case " $fails " in
			*" $i "*)
				echo "INSERT OR REPLACE INTO backup_runs (id, job_id, trigger, slot_ms, command_id, status, created_ms,
started_ms, finished_ms, duration_ms, error, log_tail) VALUES ('$run', '$job', 'schedule', $slot, 'SEEDCMD-$run',
'failed', $slot, $((slot + 2000)), $((slot + 9000)), 7000, '$err', '$err');"
				last_status=failed
				;;
			*)
				snap=$(hex "$run")
				echo "INSERT OR REPLACE INTO backup_runs (id, job_id, trigger, slot_ms, command_id, status, created_ms,
started_ms, finished_ms, duration_ms, snapshot_id, dump_bytes, added_bytes) VALUES ('$run', '$job', 'schedule',
$slot, 'SEEDCMD-$run', 'success', $slot, $((slot + 2000)), $((slot + 2000 + dur)), $dur, '$snap', $size,
$((size / 20)));"
				if [ "$i" -lt 7 ]; then
					echo "INSERT OR REPLACE INTO backup_snapshots (repo_id, snapshot_id, short_id, source_name, job_id,
file_name, time_ms, received_ms, size_bytes) VALUES ('$repo', '$snap', '$(echo "$snap" | cut -c1-8)', '$name',
'$job', '$name.$([ "$type" = postgres ] && echo dump || echo sql)', $((slot + 2000 + dur)), $((slot + 3000 + dur)),
$size);"
				fi
				last_status=success last_ok=$((slot + 2000 + dur)) last_size=$size
				;;
			esac
			last_run=$((slot + 2000))
			i=$((i - 1))
		done
		echo "INSERT OR REPLACE INTO backup_jobs (id, source_id, enabled, enabled_ms, schedule, schedule_from_ms,
last_status, last_run_ms, last_success_ms, last_size_bytes, missed_checked_ms, created, updated) VALUES ('$job',
'$src', 1, $created, '0 3 * * *', $created, '$last_status', $last_run, ${last_ok:-NULL}, ${last_size:-NULL}, $now,
$created, $now);"
	done <<'EOF'
db01|shop|postgres|shop-db|shop|180|2||
db01|analytics|mysql||analytics|1200|15|3|mysqldump: Got error: 2013: Lost connection to server during query
vps|app|sqlite||/var/lib/app/app.db|24|0||
vps|wiki|mysql|wiki-db|wiki|310|1|0 1|mysqldump: Got error: 2002: Cannot connect to local server through socket
EOF
	echo "UPDATE backup_repos SET used_bytes = (SELECT COALESCE(SUM(size_bytes), 0) FROM backup_snapshots
WHERE repo_id = backup_repos.id AND present = 1) WHERE id LIKE 'SEEDREPO-%';"
	echo 'COMMIT;'
} > "$sql"
q < "$sql"
echo "backups seeded: $(q "SELECT count(*) FROM backup_jobs WHERE id LIKE 'SEEDJOB-%'") jobs, \
$(q "SELECT count(*) FROM backup_runs WHERE id LIKE 'SEEDRUN-%'") runs, \
$(q "SELECT count(*) FROM backup_snapshots WHERE repo_id LIKE 'SEEDREPO-%'") snapshots"
