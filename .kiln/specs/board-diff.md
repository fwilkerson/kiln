# The board shows a diff that one can read and move around in

## Overview

The board shows the diff of work that waits for an accept as one long text, with no way to see which files it holds or
to go to one of them. Work that landed has no diff there at all. Afterwards the developer opens the diff of either with
`e`, picks files in a panel over it, and reads with the keys that their hands know from bat and delta. Those keys do the
same wherever the board shows a text.

## Goals

- The developer sees which files a job changed and by how much, and goes to one of them in a few keys.
- The diff is as easy to read as the one that `git diff` shows them.
- Work that landed has a diff too, also when it landed long ago.
- A key that scrolls, searches or leaves in bat does the same in every text on the board.
- Nothing that git tells of a change is missing or hidden.

## Non-goals

- A diff of work that a session still builds.
- Two versions side by side, comments on a line, or an accept of single files.
- Folders that open and close, or a filter, in the panel.
- Keys with `ctrl` or `cmd`, or keys that one can set. The plain ones are enough.

## The look

The developer tried a sketch on 28 December 2026 and liked it. It is a program of its own, and its code is no model:
`~/Library/Caches/kiln-trial/board-diff/main.go`. `go build -o try . && ./try job-cost` starts it in a tab of Rex.

The diff takes the whole width of the board, also over the list. As it opens, the panel of files floats over its right
side, and has the keys:

```text
 job-cost  landed · 33 files +1132 −62

  .claude/skills/kiln/agents/coordinator.md           ╭─ Files 4 of 33 ────────────────────────────────╮
 •  As you begin, read `.kiln/coordinating.md`, which  │ .golangci.yml                          +10 −1  │
  21 ⋮ 21 │  Answer a session with `kiln say <job> <w │ ARCHITECTURE.md                         +2 −1  │
  22 ⋮ 22 │- **Do not read landed work again**: it pa │ README.md                              +31 −9  │
  23 ⋮ 23 │  the report surprises you. Work that waits│ .claude/skills/kiln/agents/                    │
     ⋮ 24 │- **What the work cost stands in `.git/kil │   coordinator.md                        +2 −0  │
     ⋮ 25 │  lines of a time is what was spent in it, │ cmd/kiln/                                      │
  24 ⋮ 26 │- **Tell the developer results, surprises a│   main.go                              +22 −3  │
                                                      ╰────────────────────────────────────────────────╯
 ↑ ↓ pick a file · ⏎ e read it · q back to where you were
```

Without the panel, the foot says `e files · d u half a page · n N next and previous change · q back`.

## The keys

In every text on the board, which is the report or the screen beside the list, the diff, the spec and the help:

| Key             | Does                                                  |
|-----------------|-------------------------------------------------------|
| `d` `u`         | half a page down, up                                  |
| `space` `f`     | a page down                                           |
| `b`             | a page up                                             |

In the diff and the spec, or the bug that stands in its place:

| Key             | Does                                                                                    |
|-----------------|-----------------------------------------------------------------------------------------|
| `j` `k` `↑` `↓` | a line, and `⏎` a line down                                                             |
| `g` `G`         | the start, the end                                                                      |
| `/`             | searches the text as one types. `⏎` keeps the search, and `esc` ends it                 |
| `n` `N`         | the next and previous match during a search. Else, in the diff, the next change or file |
| `q` `esc`       | back to the list                                                                        |

In the diff, `e` opens the panel and closes it. While it is open:

| Key             | Does                                                  |
|-----------------|-------------------------------------------------------|
| `↑` `↓` `j` `k` | pick a file. The diff behind the panel goes there     |
| `⏎` `e`         | close the panel, and read on at that file             |
| `q` `esc`       | close it, and go back to where one was reading before |

On the list, `e` opens the diff, `esc` ends a search and never quits, and `q` quits. Every other key stays as it is.

## Acceptance tests

### 1. Look at work that waits

- **Given**: work that waits for an accept, since it changes a file that the developer wants to see first.
- **When**: they press `e`, go down the panel to a file, and press `⏎`.
- **Then**: the panel stood open at once, with each file under its folder, its lines added and deleted, and first those
  that the work waits for, marked as such. The diff now stands at the picked file. `a` accepts the work from there, as
  it does today.

### 2. Look at work that landed

- **Given**: a job under LATELY, and one that `/` finds and that landed weeks ago.
- **When**: they press `e` on each.
- **Then**: each shows its own diff, without the commit in which kiln deleted the spec. The report of a bug stays in it
  as deleted, since the session did that in its own commit.

### 3. A job that landed twice

- **Given**: a job that landed, whose session was then told more and landed again, with work of another job in between.
- **When**: they open its diff.
- **Then**: it holds what that job changed, and nothing of the other.

### 4. Go back to where one was

- **Given**: the middle of a long diff.
- **When**: they press `e`, go through some files, and press `q`.
- **Then**: the diff stands where it stood. One more `q` leads to the list, on the same row, and does not quit.

### 5. The keys of bat

- **Given**: a report beside the list, a diff, a spec and the help, each longer than the screen.
- **When**: they press `d`, `u`, `f`, `space` and `b`.
- **Then**: each scrolls by half a page or a page. None opens the diff, and none leaves the text.

### 6. Search

- **Given**: a diff with a word in several files.
- **When**: they press `/`, type it in small letters, press `⏎`, and then `n` and `N`.
- **Then**: the text went to the first match while they typed, whatever its case. Each match is marked, and the keys go
  from one to the next. With a capital in what they typed, case counts. After `esc`, `n` goes to the next change again.

### 7. Colors as in git diff

- **Given**: a developer whose pager in git is delta, with colors, line numbers and links of their own.
- **When**: they open a diff on the board.
- **Then**: it has those colors and line numbers, and a click on a line's number opens what their link says, in the
  job's worktree for work that waits. Without delta, the diff has the colors of today, and the same panel and keys.

### 8. Nothing is hidden

- **Given**: work that waits, with a file that was renamed, one that became executable, one that is binary, one that is
  new and empty, a line of 5,000 letters, and a file with escape sequences and invisible characters, also in its name.
- **When**: they read its diff.
- **Then**: the panel or the title of each file says what became of it, the long line stands there to its end, and the
  escape sequences and invisible characters show as signs, and do nothing.

### 9. A gesture on the trackpad

- **Given**: a diff of 33 files, with and without the panel.
- **When**: they scroll with one gesture, which sends some forty events.
- **Then**: the text moves by a line for each and stops with the fingers. Over the panel, the wheel picks files, and a
  click picks the file under it.

### 10. No diff to show

- **Given**: a job that landed nothing, and one whose commits git no longer has.
- **When**: they press `e`.
- **Then**: the foot says why there is no diff, and the board stays as it was.

## Constraints

- **Decision:** `e` opens the diff and its files, since the developer knows it as the key for a file tree, and `d` has
  to scroll. Where a key of the board meets one of bat, bat's wins, as the board is newer than their habits.
- **Decision:** the panel is open at the start. The developer did not find the key for the files in the first sketch.
- **Decision:** kiln runs delta only where git's own configuration names it as the pager, and then with all that the
  developer set there. Nobody needs delta to use kiln.
- **Fact:** delta 0.25 cuts each line after 3,000 letters, unless it gets `--max-line-length=0`. With
  `--file-style=omit`, as in the sketch, it says nothing of a rename, a new mode or a binary file.
- **Fact:** delta drops the escape sequences in a file without a trace, and passes on a carriage return and invisible
  characters. So the signs of `plain.Visible` go in before delta runs.
- **Fact:** with a delta per file, all at once, the sketch showed 33 files in 0.2 seconds. The board looks at everything
  anew each second, and the diff of the same commits stays the same.
- **Limit:** no paid sessions. A script can play the session of a job. The log of this repository has some 60 landings
  to look at: copy `.git/kiln/log.jsonl` to a clone, and never run the new kiln on the real one, which the kiln in use
  writes to.
