#!/bin/sh
# Runs every step of `make verify` even when an earlier one fails, so one run shows all failures. Each step
# logs to dist/verify/NN-<step>.log; the end prints a summary with the failing tests of each failed step.
# Exits 1 when any step failed. Called by `make verify`, which passes MAKE and its command-line variables.
set -u

make=${MAKE:-make}
dir=dist/verify
rm -rf "$dir"
mkdir -p "$dir"
# trace reads every dist/test*.json: a result left by an earlier run would count for a step that failed before
# its tests wrote anything.
rm -f dist/test.json dist/test-*.json dist/coverage.out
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

skip() {
	n=$((n + 1))
	line=$(printf '%-4s %-18s %5ss  %s' skip "$1" 0 "$2")
	printf '[%s] %s\n' "$(date +%H:%M:%S)" "$line"
	echo "$line" >>"$summary"
}

# Whether the branch changes web/ against main, committed or not. Without a merge base the SPA checks run.
web_changed() {
	[ "${WEBCHECK:-}" = 1 ] && return 0
	base=$(git merge-base HEAD origin/main 2>/dev/null || git merge-base HEAD main 2>/dev/null) || return 0
	! git diff --quiet "$base" -- web/ || [ -n "$(git ls-files --others --exclude-standard -- web/)" ]
}

step lint lint
step test test
# The SPA checks only for a branch that changes web/ (owner, 2026-12-16); WEBCHECK=1 forces them.
if web_changed; then
	step webcheck webcheck
else
	skip webcheck "web/ unchanged against main"
fi
step test-storage test-storage VERIFYING=1
step test-hostproc test-hostproc VERIFYING=1
step acceptance-stage5 acceptance-stage5 VERIFYING=1
step itest-backup itest-backup VERIFYING=1
step itest-s3 itest-s3 VERIFYING=1
step itest-sftp itest-sftp VERIFYING=1
step itest itest VERIFYING=1
step memtest memtest VERIFYING=1
step size size VERIFYING=1
step notices notices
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
			# `make test` leaves its results in a file and only a summary of them in its log.
			results=
			case $log in *-test.log) results=$(ls dist/test.json 2>/dev/null) ;; esac
			sh tools/failures.sh 80 ${results:+"$results"} "$log"
		done
	fi
} | tee -a "$summary"

[ -z "$failed" ]
