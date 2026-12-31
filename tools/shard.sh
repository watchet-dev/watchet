#!/bin/sh
# Prints the packages of one part of the test suite, for CI jobs that run at the same time (S0-CI-1):
#   go list ./... | sh tools/shard.sh PART PARTS
# Every package of the input lands in exactly one part, whether the table below knows it or not. The table holds
# the seconds the slow packages took in CI and only balances the parts: refresh it when one part runs much longer than
# the others. The slowest packages come first, so that none of them is left to run alone at the end.
set -eu

part=$1
parts=$2
[ "$part" -ge 1 ] && [ "$part" -le "$parts" ] || { echo "shard.sh: no part $part of $parts" >&2; exit 1; }

slow='
900 internal/hub/hostmetrics
790 internal/hub/errtrack
650 internal/hub/alerting
630 internal/hub/db
530 internal/hub/access
420 internal/hub/backups
370 internal/hub/auth
320 internal/hub/sites
310 internal/hub/notify
170 internal/hub/gateway
100 internal/archtest
80 internal/hub/selfbackup
70 internal/hub/heartbeats/api
60 internal/hub/workspaces/api
50 internal/hub/cli
50 internal/hub/app
50 internal/hub/errtrack/api
50 internal/hub/s3
'

{
	printf '%s\n' "$slow" | sed 's/^/slow /'
	cat
} | awk '
	$1 == "slow" { seconds[$3] = $2; next }
	NF {
		name = $1
		sub(/^github\.com\/watchet-dev\/watchet\//, "", name)
		print (name in seconds ? seconds[name] : 20), $1
	}
' | sort -k1,1nr -k2,2 | awk -v part="$part" -v parts="$parts" '
	{
		least = 1
		for (i = 2; i <= parts; i++) if (load[i] < load[least]) least = i
		load[least] += $1
		if (least == part) print $2
	}
'
