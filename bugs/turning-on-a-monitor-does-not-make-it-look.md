# A developer who turns a monitor on is not told that it still does not look

A monitor looks by itself only where launchd runs kiln, which `kiln on` sets up, and where the monitor itself is not
off. kiln shows and switches the two apart, and never says how they add up:

- `kiln on bugs` lifts an earlier `kiln off bugs`, prints nothing and exits with 0, also where launchd runs nothing. The
  developer took the bugs monitor for on and waited for it to pick up work. No launchd file was there, `.git/kiln` had
  no `tick.log`, and `kiln status` ended with "No monitor looks by itself. Next: kiln on". The developer saw the same on
  the board: "it also currently says monitors are off even though i turned bugs on".
- With `monitors off: kiln on` in the head of the board, the foot offers `o turn off` for a selected monitor. The
  developer's words: "command says turn off, the monitor is already off".
- The row of such a monitor says "has not looked yet", as it does for one that is about to look.

Wherever a monitor is shown or switched, the developer should be able to tell whether it will look by itself, and if
not, what is left to do. Nothing should offer to turn off what does not run.
