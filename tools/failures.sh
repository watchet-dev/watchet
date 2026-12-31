#!/bin/sh
# Prints what a log says about its failures, LINES lines at most:
#   sh tools/failures.sh FILE LINES
# From `go test -json` lines: compiler errors and the output of each failed test and of each failed package; from plain
# lines: go test, vitest, coverage gate and make errors.
set -eu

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
/^\{.*"Action":"build-output"/ {
	out = text(field($0, "Output"))
	if (!seen[out]++) print out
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
' "$1" "$1" | head -n "$2"
