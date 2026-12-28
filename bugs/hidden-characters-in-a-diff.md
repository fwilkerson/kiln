# The diff that the developer accepts can hide characters from them

Work that waits for the developer lands once they accept it, and they read its diff on the board first. That diff is to
show a sign for each character that a terminal acts on or does not show, so that a file cannot hide what it holds. Some
characters still come through as they are, and the developer sees nothing there, or a blank.

## How I saw it

`landing.Way.Diff` passes the diff through `plain.Visible`. I called that with one character at a time. These came back
unchanged:

- U+E0100 and U+FE0F, two variation selectors. A row of them can carry a whole hidden text
- U+2028 and U+2029, which separate lines and paragraphs
- U+3164, U+115F and U+FFA0, the Hangul fillers. Go and JavaScript take the first for a letter, so a name may hold it
- U+034F, the combining grapheme joiner

U+200B and U+202E did come back as `◌`. The code was the same before it moved from `landing` to `plain`.

## What should happen

The developer sees a sign wherever the diff holds a character that the terminal does not show. An emoji often ends in
U+FE0F for a good reason, and its line should stay readable.
