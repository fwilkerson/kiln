---
# Finds the Go packages whose tests run again in each new checkout though nothing changed, each night. Go cannot take
# their results from its cache, so each session and each gate waits for them. It leaves out those that take under a second.
# It is of use where your gate and your sessions run the tests with -trimpath. Go shares no result between checkouts
# without that.
# If your tests need another command, name it. It has to print what go test does for each package that passes:
# check: kiln uncached 'go test -trimpath -tags integration ./...'
# To leave a package out, name a command that does not test it.
check: kiln uncached
every: 20h
between: 1-6
agent: kiln:fixer
---
The tests of these packages run again in each new checkout, though nothing changed, since Go cannot take their results
from its cache:

{{found}}

Each session works in a checkout of its own, and so does the gate, so all of them wait for these tests. Find why each
package runs again, and fix that in its tests. They have to prove no less than before.

Go counts a result for one checkout alone where a test opens a file of the module by its path, also a relative one, or
changes its folder. What helps:

- Embed a file that the test only reads.
- Pass a folder along in place of `t.Chdir`.
- Move a test that needs the whole checkout to a small package of its own. One that takes under a second is not found.

The `check` in `.kiln/monitors/uncached-go.md` shows whether your fix holds. It looks at what is committed.

If a test needs the whole checkout and takes longer, ask the developer with the AskUserQuestion tool what to do. They
can leave its package out, with a `check` that does not test it. kiln reads that file from main alone, so your work
lands only once they have committed the new `check` there.
