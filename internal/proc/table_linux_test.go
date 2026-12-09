package proc

import "testing"

// TestParseStat holds how a line of /proc/<pid>/stat reads as a Process.
func TestParseStat(t *testing.T) {
	tail := " 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 4242 0 0"
	for _, tc := range []struct {
		name, stat string
		want       Process
		fails      bool
	}{
		{name: "a plain name", stat: "7 (sleep) S 3 5 5" + tail,
			want: Process{PID: 7, Parent: 3, Group: 5, Born: 4242}},
		{name: "a name that holds spaces and parentheses", stat: "7 (a) b) S 9 9 (c) R 3 5 5" + tail,
			want: Process{PID: 7, Parent: 3, Group: 5, Born: 4242}},
		{name: "a zombie", stat: "7 (sh) Z 3 5 5" + tail,
			want: Process{PID: 7, Parent: 3, Group: 5, Born: 4242, Zombie: true}},
		{name: "a line cut short", stat: "7 (sh) S 3 5", fails: true},
		{name: "a line with no name", stat: "7 sh S 3 5 5" + tail, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseStat(7, []byte(tc.stat))
			if (err != nil) != tc.fails || got != tc.want {
				t.Errorf("parseStat(%q) = %+v, %v; want %+v, failing %t", tc.stat, got, err, tc.want, tc.fails)
			}
		})
	}
}
