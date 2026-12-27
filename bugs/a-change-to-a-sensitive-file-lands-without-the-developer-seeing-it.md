# A change to a sensitive file can land without the developer seeing it

Seen on 2026-12-27 with kiln at e5e1e2d, with the two tests below. Git has settings that hide a change, a project can
hold them in its own files, and kiln goes by them when it asks git what changed.

**The diff leaves the change out.** Where `.gitattributes` marks a sensitive file `-diff`, as projects do for lock files
and generated code, the work waits as it should. But `d` on the board shows only this, and the developer accepts what
they could not read:

```text
Binary files a/billing/tax.go and b/billing/tax.go differ
```

A session can add that line to `.gitattributes` itself. Unless `"ask"` names the file, that lands without waiting.

**The work does not wait at all.** Where `.gitmodules` says `ignore = all` for a submodule in a sensitive folder, work
that moves the submodule to another commit lands by itself, and nothing says so.

These tests in `internal/board` show both, with the helpers of `land_test.go`:

```go
func TestTheDiffShowsAllThatLands(t *testing.T) {
	s := newShop(t)
	s.change("chore: attributes", map[string]string{".gitattributes": "billing/* -diff\n"})
	if _, err := s.repo.Build(t.Context(), "checkout"); err != nil {
		t.Fatal(err)
	}
	s.job = "checkout"
	s.commit("feat: tax", map[string]string{"billing/tax.go": tax("7")})
	s.turn()
	j, _ := s.repo.Job(s.job)
	if d, err := s.repo.Diff(t.Context(), j); !strings.Contains(d, "const Rate = 7") {
		t.Errorf("the diff hides the new rate (%v):\n%s", err, d)
	}
}

func TestASensitiveSubmoduleWaits(t *testing.T) {
	s := newShop(t)
	tip := s.git("rev-parse", "main")
	s.git("update-index", "--add", "--cacheinfo", "160000,"+tip+",billing/lib")
	s.put(s.repo.Top, map[string]string{
		".gitmodules": "[submodule \"billing/lib\"]\n\tpath = billing/lib\n\turl = ./x\n\tignore = all\n",
	})
	s.git("add", ".gitmodules")
	s.git("commit", "--quiet", "-m", "chore: lib")
	if _, err := s.repo.Build(t.Context(), "checkout"); err != nil {
		t.Fatal(err)
	}
	s.job = "checkout"
	s.in(s.tree(), "update-index", "--cacheinfo", "160000,"+s.in(s.tree(), "rev-parse", "HEAD")+",billing/lib")
	s.in(s.tree(), "commit", "--quiet", "-m", "feat: newer lib")
	s.turn()
	if j, _ := s.repo.Job(s.job); j.State != kiln.Ready {
		t.Errorf("the job is %s, want it to wait", j.State)
	}
}
```

Work that changes a sensitive path should wait, and the developer should be able to read on the board what an accept
lands, whatever the project's files tell git to hide. A file that really is binary can stay as it is. Other settings of
git that hide a change, such as those in the developer's own git config, were not tried.
