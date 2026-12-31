package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/fixture"
)

// TestZshAsksKiln checks that zsh offers what kiln names for the words before the cursor, whatever stands at the cursor
// or after it, and prints no error. A function stands in for the one of zsh that draws the choices.
func TestZshAsksKiln(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("zsh"); err != nil {
		t.Skip("there is no zsh here")
	}

	top, env := project(t, "")
	fixture.Write(t, filepath.Join(top, ".kiln/specs/cart.md"), "# Cart\n")
	fixture.Write(t, filepath.Join(top, ".kiln/specs/tax.md"), "# Tax\n")

	const press = `compdef() { [[ $* == "_kiln kiln" ]] }
_describe() { print -r -- "${(j:, :)${(P)2}}" }
source <(kiln zsh)
tab() { words=("$@"); _kiln }
CURRENT=3 tab kiln build c --later
CURRENT=4 tab kiln build cart ''
cd /; CURRENT=3 tab kiln build ''
CURRENT=2 tab kiln '' | grep -o 'status:[a-z ]*'`
	fixture.Write(t, filepath.Join(top, "press.zsh"), press)

	if got, want := sh(t, top, env, "zsh -f press.zsh"), "cart, tax\n\n\nstatus:print the board once\n"; got != want {
		t.Errorf("zsh offers %q, want %q", got, want)
	}
}

// TestZshOffersEachCommand checks that each command that kiln takes is offered with what it does, also outside of a
// repository.
func TestZshOffersEachCommand(t *testing.T) {
	var out bytes.Buffer
	if err := run(t.Context(), t.TempDir(), []string{"zsh", "kiln"}, &out); err != nil {
		t.Fatal(err)
	}

	for name := range commands {
		if name != "" && !strings.Contains("\n"+out.String(), "\n"+name+":") {
			t.Errorf("kiln %s is not among what zsh offers:\n%s", name, out.String())
		}
	}
}
