# The journey of a filed bug fails on a kiln that works

Seen on 2026-12-27 with `mise run journeys` at a5274e3, three times out of three:

```text
failed: a filed bug is found, fixed, and lands: it waited a minute for the work of bugs-lost-page to land
```

Since 96a63c4, a session deletes the report that it fixed in its own commit, and kiln tells it so. The script that plays
the model in `internal/journeys` still only writes `Fixes: bugs/lost-page.md` in its commit. So the monitor's check
goes on finding the report, and kiln rightly refuses the work. The two changes landed half an hour apart, and the gate
runs no journey.

The journey should do what kiln tells a session to do, and pass. The other four do.
