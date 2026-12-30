# `TestSayLosesNoWords` fails at times, since its stand-in for Rex can be read while it writes

The cases of `TestSayLosesNoWords` in `internal/claude/say_test.go` run side by side and share one stand-in for Rex.
Its `send-key` writes `"$3/status"` with `echo … >`, which empties the file first. Its `all` reads the status of
every tab. Where that falls between the two, the JSON holds `"app":"claude-code",}`, and each case that looked just
then fails, also those of other tabs.

## How it was seen

- CI on main, run 52799668216 on Linux, for b5a1840: three cases failed at once, each with
  `Say returns rex do: invalid character '}' looking for beginning of object key string`. The code of `Say` had no part
  in it, and the stand-in is as it was since f9fa611.
- On this Mac, `go test -count=40 -run TestSayLosesNoWords -cpu 16 ./internal/claude` showed the same error once.

## What should happen

A look sees each tab as it was before a key or after it, and nothing between. The test passes on a busy machine as often
as it is run. The same goes for any other stand-in here that one call writes while another may read it.
