# A change to files the developer asked to see lands unseen on a Mac, where their accented name is spelled in another Unicode form

Unicode has two forms of a letter such as é: one character, or an e with a combining accent. A Mac's disk takes them for
the same name, and they look the same. Where `"ask"` in `.kiln/kiln.json` names `café/` in one form and git holds it in
the other, work that changes a file there lands on main with no question. The same happens where a guarded symlink
leads to `café` in the other form.

## How it was seen

On commit 14fc660, on a Mac, with this file as `internal/board/unicode_test.go`:

```go
package board

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAskInAnotherUnicodeForm(t *testing.T) {
	const composed, decomposed = "caf\xc3\xa9", "cafe\xcc\x81" // both are shown as café

	for name, ask := range map[string]string{"the setting": decomposed + "/", "a symlink": "a/"} {
		t.Run(name, func(t *testing.T) {
			s := newShop(t)
			if err := os.Symlink(decomposed, filepath.Join(s.repo.Top, "a")); err != nil {
				t.Fatal(err)
			}

			s.change("chore: link", map[string]string{".kiln/kiln.json": kilnJSON(ask), composed + "/tax.go": tax("5")})

			if _, err := os.Stat(filepath.Join(s.repo.Top, "a/tax.go")); err != nil {
				t.Skip("this disk tells the two forms apart")
			}

			if _, err := s.repo.Build(t.Context(), "checkout"); err != nil {
				t.Fatal(err)
			}

			s.job = "checkout"
			s.commit("feat: change it", map[string]string{composed + "/tax.go": tax("7")})
			s.turn()

			if s.holds("main", composed+"/tax.go", "7") {
				t.Error("the change landed, and nobody was asked")
			}
		})
	}
}
```

`go test ./internal/board -run TestAskInAnotherUnicodeForm` fails for both:

```text
--- FAIL: TestAskInAnotherUnicodeForm/a_symlink
    unicode_test.go:34: the change landed, and nobody was asked
--- FAIL: TestAskInAnotherUnicodeForm/the_setting
    unicode_test.go:34: the change landed, and nobody was asked
```

`Under` in `internal/settings/ask.go`, and the maps of `checkout` there, compare names in lower case, but otherwise byte
by byte.

## What should happen

Work that changes a file which a guarded name leads to on this machine waits for the developer, in whichever form the
name is written.
