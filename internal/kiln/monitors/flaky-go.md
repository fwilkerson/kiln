---
# Finds each Go test that fails with the race detector on and the test cache off, each night. It names a package where
# go names no test, such as one that does not build.
check: out=$(go test -race -count=1 ./... 2>&1) && exit; found=$(printf '%s\n' "$out" | LC_ALL=C awk '/^([^ ].*)?--- FAIL: / {sub(/.*--- FAIL: /, ""); tests[$1]} /^(ok  |FAIL)\t/ {n = 0; for (t in tests) {n++; if ($1 == "FAIL") print t " in " $2} if ($1 == "FAIL" && !n) print $2 ($3 ~ /^\[/ ? " " $3 " " $4 : ""); split("", tests)}' | LC_ALL=C sort); [ -n "$found" ] || { printf '%s\n' "$out" >&2; exit 1; }; printf '%s\n' "$found"
every: 20h
between: 1-6
agent: kiln:fixer
---
These fail on main under `go test -race -count=1 ./...`, though they may pass in the gate:

{{found}}

Run each test 20 times to show that the fix holds.
