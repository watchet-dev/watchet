#!/bin/sh
# Prints what logs say about their failures, LINES lines at most:
#   sh tools/failures.sh LINES FILE...
# From `go test -json` lines: compiler errors, the output of each failed test and of each failed package, and what made
# a test binary die or a race: Go gives that output to whichever test ran last. From plain lines: go test, vitest,
# coverage gate and make errors.
set -eu

lines=$1
shift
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
pass == 1 {
	if ($0 ~ /^\{.*"Action":"fail"/) failed[field($0, "Package") "|" field($0, "Test")] = 1
	next
}
/^\{.*"Action":"build-output"/ {
	out = text(field($0, "Output"))
	if (!seen[out]++) print out
	next
}
/^\{/ {
	package = field($0, "Package")
	if ($0 !~ /"Action":"output"/ || !((package "|") in failed)) next
	out = text(field($0, "Output"))
	if (out ~ /^(panic|fatal error): /) died[package] = 1
	if (out ~ /^WARNING: DATA RACE/) race[package] = 1
	if (died[package] || race[package] || (package "|" field($0, "Test")) in failed)
		if (out !~ /^=== (RUN|PAUSE|CONT)/ && !seen[out]++) print out
	if (out ~ /^=+$/) race[package] = 0
	next
}
/--- FAIL|_test\.go:[0-9]+:|panic:|^FAIL|✗|×|Error:|error:|\*\*\*|minimum/ && !seen[$0]++ { print }
' pass=1 "$@" pass=2 "$@" | head -n "$lines"
