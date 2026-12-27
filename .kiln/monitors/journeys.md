---
# Takes kiln through its main journeys in the real Rex and Claude Code each night, since an update of either may break it.
# What does not start with "failed:" may change from run to run. Where no such line is there, the check itself is broken.
check: out=$(MISE_CEILING_PATHS="$(dirname "$PWD")" mise run --locked journeys 2>&1) || printf '%s\n' "$out" | grep '^failed: ' || { printf '%s\n' "$out" >&2; exit 1; }
every: 20h
between: 1-6
agent: kiln:fixer
---
These journeys of kiln fail in the real Rex and Claude Code on this Mac:

{{found}}

`mise run journeys` runs them again in seconds, at no cost, and prints what the board and each session's tab showed.
Either kiln changed, or an update of Rex or Claude Code broke it. Where the update broke only how `internal/journeys`
drives them, and kiln still works for its users, mend that, and have each journey go on showing what it is named for.
