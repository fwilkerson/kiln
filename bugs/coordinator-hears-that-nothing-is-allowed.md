# A coordinator hears that the developer allows nothing, though kiln.json lists entries

A coordinator that started before the developer committed `"allow"` to `.kiln/kiln.json` is told after each compaction:

> The developer has listed nothing in .kiln/kiln.json that you may do unasked.

That is untrue once the list is on main. The coordinator is told to go by the list, so it asks the developer for what
they allowed already, such as an accept. Neither of them learns why, or that a new session would have the list.

## How it was seen

In the project odh, on 2026-12-30:

- Its coordinator started on 2026-12-28 at 23:26. The `--settings` of that process hold no `autoMode`.
- The first two entries of `"allow"` came to main on 2026-12-29 at 12:30, in e511a964.
- After a compaction on 2026-12-30, kiln's hook said the sentence above.

`HookCoordinator` in `internal/kiln/coordinate.go` hands `permissionsMessage` what `KILN_SETTINGS` holds. That is what
auto mode got as the session started. The message says that it is what stands in `kiln.json`, which may differ by then.
The same goes for a list that changed since: an entry that is new is missing without a word, and one that the developer
took out is still told as theirs.

## What should happen

What a coordinator hears of the list is true at that moment. Where auto mode in its session goes by another list than
main holds, the coordinator can tell the developer so, and what brings the two together.
