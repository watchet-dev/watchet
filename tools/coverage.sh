#!/bin/sh
set -eu

awk '
NR == 1 { next }
{
    split($1, loc, ":")
    file = loc[1]
    sub(/^github\.com\/watchet-dev\/watchet\//, "", file)
    if (file !~ /^internal\//) next
    total["internal/"] += $2
    if ($3 > 0) hit["internal/"] += $2
    sub(/\/[^/]+$/, "", file)
    total[file] += $2
    if ($3 > 0) hit[file] += $2
}
function gate(pkg, minimum,    score) {
    if (!(pkg in total)) return
    score = 100 * hit[pkg] / total[pkg]
    printf "%s %.2f%% (minimum %d%%)\n", pkg, score, minimum
    if (score < minimum) failed = 1
}
END {
    gate("internal/", 70)
    gate("internal/hub/auth", 85)
    gate("internal/hub/access", 85)
    gate("internal/hub/secrets", 85)
    gate("internal/hub/httpx", 85)
    gate("internal/redact", 85)
    exit failed
}' "$1"
