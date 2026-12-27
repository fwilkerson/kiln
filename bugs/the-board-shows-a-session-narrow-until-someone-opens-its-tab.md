# The board shows a session at 80 columns until someone opens its tab

On the board, the details of some sessions fill the pane, and others use only its left part. Their text wraps early
though there is room beside it, and less of it fits.

The developer saw this on 2026-12-27, with one session as wide as the board and the job `events` far narrower. Rex gives
a tab the size of the window that shows it. A tab that nobody has looked at yet has 80 columns and 24 rows, and kiln
opens the tab of each job behind the others. At that moment, `rex block call -b <block> size` gave:

```text
the board's own tab      138 columns, 39 rows
a session they talk to   138 columns, 39 rows
events                    80 columns, 24 rows, viewed by nobody
claude-package            80 columns, 24 rows, viewed by nobody
find-a-job                80 columns, 24 rows, viewed by nobody
```

A session should use the width that the board has for it, whether or not anyone opened its tab, and also after the
developer changes the size of their window. A tab that someone looks at keeps the size that fits them.
