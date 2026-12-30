# A coordinator answers both questions of a job with kiln say, and the job still waits

Seen on 2026-12-29 with kiln v0.9.1-0.20261229174937-8a265a4cf8d3, in the project odh. The job of a monitor with
`agent: kiln:architect` asked two questions in one call of the AskUserQuestion tool, as its text has it do when it finds
two places.

- The first `kiln say architecture-modules <words>` became the answer to the first question. The form went on to the
  second.
- A second `kiln say` became the answer to that one. The form then showed "Review your answers", with "1. Submit
  answers" and "2. Cancel".
- Nothing more happened. `kiln status` went on to say "waits on you", with the first question. The answers reached the
  session only after `rex send-key -b <block> enter` in its tab.

`kiln say` printed nothing, so its caller could not tell that the job still waited.

## What should happen

Once a coordinator has answered all that a job asked with `kiln say`, the job goes on. Where something is still open,
the caller learns what.
