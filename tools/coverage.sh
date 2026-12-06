#!/bin/sh
set -eu

awk '
NR == 1 { next }
{
    split($1, loc, ":")
    file = loc[1]
    sub(/^github\.com\/watchet-dev\/watchet\//, "", file)
    if (file !~ /^internal\//) next
    sub(/\/[^/]+$/, "", file)
    package[$1] = file
    statements[$1] = $2
    if ($3 > 0) covered[$1] = 1
}
function gate(pkg, minimum,    score) {
    if (!(pkg in total)) { printf "%s missing from the coverage profile\n", pkg; failed = 1; return }
    score = 100 * hit[pkg] / total[pkg]
    printf "%s %.2f%% (minimum %d%%)\n", pkg, score, minimum
    if (score < minimum) failed = 1
}
END {
    for (block in package) {
        file = package[block]
        total["internal/"] += statements[block]
        total[file] += statements[block]
        if (covered[block]) {
            hit["internal/"] += statements[block]
            hit[file] += statements[block]
        }
    }
    gate("internal/", 70)
    gate("internal/hub/auth", 85)
    gate("internal/hub/access", 85)
    gate("internal/hub/secrets", 85)
    gate("internal/hub/httpx", 85)
    gate("internal/hub/errtrack", 70)
    gate("internal/redact", 85)
    exit failed
}' "$1"
