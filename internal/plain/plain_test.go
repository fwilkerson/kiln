package plain

import "testing"

// TestColoredKeepsOnlyColors checks that what a program printed cannot move the cursor, or change the terminal otherwise,
// where it is shown with its colors.
func TestColoredKeepsOnlyColors(t *testing.T) {
	const printed = "\r\x1b[2K\x1b[1;38:5:4mshop\x1b[0m\t\x1b]8;;https://a.example\x1b\\$1\x1b]8;;\x1b\\\x1b[>4;2m\x1b[3A\a é漢👩‍👩‍👧\n"
	if got, want := Colored(printed), "\x1b[1;38:5:4mshop\x1b[0m $1 é漢👩‍👩‍👧\n"; got != want {
		t.Errorf("%q is shown as %q, want %q", printed, got, want)
	}
}

// TestVisibleHidesNothing checks that a file holds no character that the developer cannot see, and that what they can
// see stays as it is.
func TestVisibleHidesNothing(t *testing.T) {
	for _, c := range []rune{
		0x200b, 0x202e, // of no width, and one that turns the direction
		0x034f, 0x180b, 0xfe0f, 0xe0100, // joined to what stands before them
		0x115f, 0x1160, 0x3164, 0xffa0, // letters without a shape
		0x00a0, 0x2003, 0x3000, 0x2028, 0x2029, // spaces and breaks
		0x2800, 0xfffc, 0x13441, 0x13442, 0x16fe4, 0x1d159, // drawn as a blank
		0x2065, 0xe0fff, // not assigned
	} {
		if got := Visible("a" + string(c) + "b"); got != "a◌b" {
			t.Errorf("%U is shown as %+q", c, got)
		}
	}

	for _, c := range []struct{ text, want string }{
		{"\tif a != 'é e\u0301 漢字 한글 नमस्ते' { // → 😀\n", "\tif a != 'é e\u0301 漢字 한글 नमस्ते' { // → 😀\n"},
		{"I \u2764\ufe0f tea\r\n", "I \u2764◌ tea␍\n"},
	} {
		if got := Visible(c.text); got != c.want {
			t.Errorf("%+q is shown as %+q, want %+q", c.text, got, c.want)
		}
	}
}
