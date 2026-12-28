---
# Has /legible look each week at the Go code that landed since the last time, and mends what would make a reader stop.
# The first look starts after the pass over all of kiln, which landed as 6ad43fcd0e05.
check: since="${KILN_SINCE:-6ad43fcd0e05}"; git diff --name-only "$since..HEAD" -- '*.go' ':!*_test.go' | sed -n "1s/.*/$since..$(git rev-parse HEAD)/p"
every: 164h
between: 1-6
agent: kiln:fixer
recheck: false
---
Run `/legible {{found}}` once, and fix each find, or leave it and say why.

Only names, comments and where code stands may change, so this needs no new test. Code that you write in place keeps
each effect that it had. In your report, list what was raised and what became of it.
