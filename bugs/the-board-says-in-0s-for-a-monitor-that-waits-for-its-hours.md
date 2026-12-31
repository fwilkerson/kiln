# The board says "in 0s" for a monitor that is hours from its next look

A monitor with `between` looks only within those hours. The board counts down to the end of its `every` alone. So a
nightly monitor reads "in 0s" from then until its hours begin, as if it were about to look, or stuck.

## Seen

In odh on 2026-12-30, at 21:14. The monitor `uncached-go` has `every: 20h` and `between: 1-6`, and had looked at 01:05
that day. The board said "in 0s", and the next look can start at 01:00 at the earliest. The developer asked
whether it had run.

`Now` in `internal/kiln/look.go` sets `MonitorNow.Next` to `last.At.Add(m.Every)`, and `monitor` in
`internal/board/draw.go` cuts what is below 0 off to 0. `Due` in `internal/monitor/due.go` knows the hours.

## Instead

The board gives the time until the monitor can look next, by the same rules as `Due`. In the case above, that is about 4
hours.
