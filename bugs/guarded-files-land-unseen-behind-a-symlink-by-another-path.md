# A change to files the developer asked to see lands unseen, where a symlink leads to them by another path of the repository

A developer names paths in `"ask"` in `.kiln/kiln.json`, and work that changes them has to wait for their accept. The
same holds for anything in `.kiln/` and `.claude/`, and for what a symlink there leads to. But where such a symlink
leaves the repository and comes back through a folder that is itself a symlink outside of it, the change lands on main
with no question.

An example: the repository is in `/Volumes/work/shop`, `~/code` is a symlink to `/Volumes/work`, and the repository
holds the symlink `.claude/skills/ours -> /Users/me/code/shop/skills/ours`. The system, and so Claude Code, follows it
to `skills/ours` in the checkout. On a Mac, a target below `/tmp` or `/var` is such a path too, since these are
symlinks to `/private/tmp` and `/private/var`.

## How it was seen

On commit 7d4ad68, with this file as `internal/board/alias_test.go`:

```go
package board

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAskBehindALinkByAnotherPath(t *testing.T) {
	s := newShop(t)
	parent := filepath.Dir(s.repo.Top)
	alias := filepath.Join(t.TempDir(), "code") // another path to the folder that holds the repository

	if err := os.Symlink(parent, alias); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(s.repo.Top, "a")
	if err := os.Symlink(filepath.Join(alias, filepath.Base(s.repo.Top), "rates"), link); err != nil {
		t.Fatal(err)
	}

	s.change("chore: link", map[string]string{".kiln/kiln.json": kilnJSON("a/"), "rates/tax.go": tax("5")})

	if _, err := os.Stat(filepath.Join(link, "tax.go")); err != nil {
		t.Fatal(err) // the link does lead to the file
	}

	if _, err := s.repo.Build(t.Context(), "checkout"); err != nil {
		t.Fatal(err)
	}

	s.job = "checkout"
	s.commit("feat: change it", map[string]string{"rates/tax.go": tax("7")})
	s.turn()

	if s.holds("main", "rates/tax.go", "7") {
		t.Error("the change to rates/tax.go landed, and nobody was asked")
	}
}
```

`go test ./internal/board -run TestAskBehindALinkByAnotherPath -count=3` fails each time:

```text
alias_test.go:38: the change to rates/tax.go landed, and nobody was asked
```

The same happens with a relative target (`a -> ../alias/<repo>/rates`, where `../alias` is a symlink to the folder that
holds the repository), and with the symlink at `.claude/skills/ours` instead of `a`. Where the target spells the path of
the main checkout as git does, relative (`../<repo>/rates`) or absolute, the work waits as it should.

`Config.Sensitive` in `internal/settings/ask.go` follows only the symlinks that the commit holds. It takes a place for
inside the repository only where its path starts with `repo.Top`, the path that git gives for the main checkout:

```go
inside := func(place string) bool { return place == top || strings.HasPrefix(place, top+"/") }
```

## What should happen

Work that changes a file which a guarded name leads to on this machine waits for the developer, and the board names that
file, by whatever path the symlink gets there.
