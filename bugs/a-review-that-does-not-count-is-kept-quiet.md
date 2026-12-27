# A session is not told that its review does not count, and runs a second one

kiln does not count a review that starts before the job's branch holds a commit, since there is nothing to review yet
(`Hook` in `internal/kiln/hook.go`). It says nothing of that. The review runs to its end, and the session acts on what
it found. Only as it ends its turn does it hear that "`/code-review medium` has not run on it", which to the session is
not true. It then runs the whole review again.

It happened to two of the first eight jobs of 2026-12-27, `bugs-a-go-modules-job-is-named-only-v2` and
`bugs-an-added-monitor-is-missing-without-a-wo`. Each committed and started the review in one step. The project's commit
hook refused the commit, and the review started all the same. The second review took over a minute, and tokens.

A session should hear at once that a review it started does not count, and why, while it can still commit and start it
anew. What it hears at the end of its turn should be true as well.
