# Work that passed waits for the developer, since another git ran in the same second

As kiln landed `bugs-an-added-monitor-is-missing-without-a-wo`, `kiln build one-accept` committed a spec in the main
checkout. For a moment that commit held git's lock, and the job went to WAITS ON YOU:

```text
Its work passed, and cannot land in `/Users/dev/github.com/fwilkerson/kiln`: `git merge: exit status 1: error: Unable to
create '/Users/dev/github.com/fwilkerson/kiln/.git/index.lock': File exists.`
```

The lock was gone seconds later, and `kiln accept` landed the work with nothing changed. Any git command of the
developer or of an editor in the main checkout can do the same, and so can kiln's own commit of a spec.

Work that passed should land by itself where only such a lock was in the way. The developer should hear of it where the
lock stays, such as one that a killed git left behind.
