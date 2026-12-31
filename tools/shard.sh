#!/bin/sh
# Prints the packages of one part of the test suite, for CI jobs that run at the same time (S0-CI-1):
#   go list ./... | sh tools/shard.sh PART PARTS
# Every package of the input lands in exactly one part, whether the table below knows it or not. The table holds
# the seconds the slow packages took in CI and only balances the parts: refresh it when one part runs much longer than
# the others. The slowest packages come first, so that none of them is left to run alone at the end.
set -eu

part=$1
parts=$2
if [ "$part" -lt 1 ] || [ "$part" -gt "$parts" ]; then
	echo "shard.sh: no part $part of $parts" >&2
	exit 1
fi

slow='
260 internal/hub/access
240 internal/hub/backups
230 internal/hub/db
210 internal/hub/errtrack
140 internal/hub/hostmetrics
80 internal/hub/selfbackup
80 internal/hub/sites
50 internal/archtest
40 internal/hub/alerting
40 internal/hub/auth
40 internal/hub/gateway
40 internal/hub/heartbeats/api
'

{
	printf '%s\n' "$slow" | sed 's/^/slow /'
	cat
} | awk '
	$1 == "slow" { seconds[$3] = $2; next }
	NF {
		name = $1
		sub(/^github\.com\/watchet-dev\/watchet\//, "", name)
		print (name in seconds ? seconds[name] : 10), $1
	}
' | sort -k1,1nr -k2,2 | awk -v part="$part" -v parts="$parts" '
	BEGIN { load[1] = 150 } # the tagged suites that ci.yml runs in the job of part 1
	{
		least = 1
		for (i = 2; i <= parts; i++) if (load[i] < load[least]) least = i
		load[least] += $1
		if (least == part) print $2
	}
'
