# The board freezes for whoever selects a text with a line of many `>` marks

A line that begins with about as many `>` as the details are wide takes the board seconds to draw, and each mark more
takes longer still. Until then it takes no key. The text may be a session's report, a bug report or what a check found,
where none of that stands in a code block.

Seen on 2026-12-28 with `theme.page` in `internal/board/theme.go`, for a line of so many marks and a few words:

| Width of the details | Marks | Time  | Lines drawn |
|----------------------|-------|-------|-------------|
| 60                   | 40    | 5 ms  | 121         |
| 60                   | 60    | 0.7 s | 30,194      |
| 60                   | 80    | 8.5 s | 365,994     |
| 90                   | 80    | 0.1 s | 2,365       |
| 90                   | 92    | 7.3 s | 165,968     |

The review of the update of goldmark to v1.8.8 found it first. The version before does the same.

The board should draw any text without a wait that a person notices, and show all of its words.
