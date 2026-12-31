#!/bin/sh
# Puts the results of the parts of tools/shard.sh together (S0-CI-1), so the coverage gates and `make trace` see the
# whole suite:
#   go list ./... | sh tools/merge-shards.sh DIR
# Reads DIR/shard-*.json and DIR/shard-*.out, writes DIR/test.json and DIR/coverage.out. Fails when a package of the
# input finished in no part.
set -eu

dir=$1
cat "$dir"/shard-*.json >"$dir/test.json"
{
	echo 'mode: atomic'
	cat "$dir"/shard-*.out | grep -v '^mode:'
} >"$dir/coverage.out"

# A package's own result is its line without a test name; "skip" is a package without tests.
awk '
	NR == FNR {
		if (/"Action":"(pass|skip)"/ && !/"Test":/ && match($0, /"Package":"[^"]*"/))
			finished[substr($0, RSTART + 11, RLENGTH - 12)] = 1
		next
	}
	NF && !($1 in finished) { print "no part of the suite finished " $1; missing = 1 }
	NF { packages++ }
	END { exit missing || !packages }
' "$dir/test.json" - >&2
