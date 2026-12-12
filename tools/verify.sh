#!/bin/sh
# Runs every step of `make verify` even when an earlier one fails, so one run shows all failures. Each step
# logs to dist/verify/NN-<step>.log; the end prints a summary with the failing tests of each failed step.
# Exits 1 when any step failed. Called by `make verify`, which passes MAKE and its command-line variables.
set -u

make=${MAKE:-make}
dir=dist/verify
rm -rf "$dir"
mkdir -p "$dir"
summary="$dir/summary.txt"
: >"$summary"
failed=""
n=0
began=$(date +%s)

step() {
	name=$1
	shift
	n=$((n + 1))
	log=$(printf '%s/%02d-%s.log' "$dir" "$n" "$name")
	start=$(date +%s)
	printf '[%s] %s: started\n' "$(date +%H:%M:%S)" "$name"
	if "$make" "$@" >"$log" 2>&1; then
		status=ok
	else
		status=FAIL
		failed="$failed $log"
	fi
	line=$(printf '%-4s %-18s %5ss  %s' "$status" "$name" "$(($(date +%s) - start))" "$log")
	printf '[%s] %s\n' "$(date +%H:%M:%S)" "$line"
	echo "$line" >>"$summary"
}

# What a failed log says about its failures. From `go test -json` lines: the output of each failed test and of
# each failed package; from plain lines: go test, vitest, coverage gate and make errors.
failures() {
	awk '
	function field(line, name,    rest) {
		if (!match(line, "\"" name "\":\"")) return ""
		rest = substr(line, RSTART + RLENGTH)
		match(rest, /^([^"\\]|\\.)*/)
		return substr(rest, 1, RLENGTH)
	}
	function text(s) {
		sub(/\\n$/, "", s)
		gsub(/\\t/, "\t", s); gsub(/\\"/, "\"", s)
		gsub(/\\u003c/, "<", s); gsub(/\\u003e/, ">", s); gsub(/\\u0026/, "\\&", s)
		return s
	}
	NR == FNR {
		if ($0 ~ /^\{.*"Action":"fail"/) failed[field($0, "Package") "|" field($0, "Test")] = 1
		next
	}
	/^\{/ {
		if ($0 ~ /"Action":"output"/ && (field($0, "Package") "|" field($0, "Test")) in failed) {
			out = text(field($0, "Output"))
			if (out !~ /^=== (RUN|PAUSE|CONT)/ && !seen[out]++) print out
		}
		next
	}
	/--- FAIL|_test\.go:[0-9]+:|panic:|^FAIL|✗|×|Error:|error:|\*\*\*|minimum/ && !seen[$0]++ { print }
	' "$1" "$1" | head -80
}

step lint lint
step test test
step webcheck webcheck
step test-storage test-storage VERIFYING=1
step test-hostproc test-hostproc VERIFYING=1
step acceptance-stage3 acceptance-stage3 VERIFYING=1
step acceptance-stage4 acceptance-stage4 VERIFYING=1
step acceptance-stage5 acceptance-stage5 VERIFYING=1
step itest-backup itest-backup VERIFYING=1
step itest itest VERIFYING=1
step memtest memtest VERIFYING=1
step fuzz fuzz FUZZTIME=5s VERIFYING=1
step size size VERIFYING=1
step test-agents test-agents VERIFYING=1
step proxytest proxytest VERIFYING=1
step installtest installtest VERIFYING=1
step trace trace PREFIX= VERIFYING=1 "RELEASE=${RELEASE:-}"

{
	echo
	echo "verify: $n steps in $(($(date +%s) - began))s, logs in $dir/"
	if [ -z "$failed" ]; then
		echo "verify: all steps passed"
	else
		for log in $failed; do
			echo
			echo "=== FAILED: $log"
			failures "$log"
		done
	fi
} | tee -a "$summary"

[ -z "$failed" ]
