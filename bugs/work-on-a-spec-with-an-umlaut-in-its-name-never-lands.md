# The work on a spec never lands if its name has a letter such as ü or 日

Seen on 2026-12-27 with kiln at be1bf35, on the board and with a test, on macOS.

`kiln build größe` starts a session as usual. When the work has passed, the job is stuck:

```text
kiln could not go on with its work: git --literal-pathspecs: exit status 128: fatal: pathspec
'".kiln/specs/gr\303\266\303\237e.md"' did not match any files
```

An accept does not help, and neither does another turn of the session. The path in the message is the one that git quotes
in its output, with its quote marks. The kiln before 8eb601d landed such a spec.

This test in `internal/board` shows it, with the helpers of `land_test.go`:

```go
func TestSpecWithAnyNameLands(t *testing.T) {
	s := newShop(t)
	s.change("docs: spec", map[string]string{".kiln/specs/größe.md": "# X\n"})
	if _, err := s.repo.Build(t.Context(), "größe"); err != nil {
		t.Fatal(err)
	}
	s.job = "größe"
	s.commit("feat: list carts", map[string]string{"cart.go": "package cart\n"})
	s.turn()
	if j, _ := s.repo.Job(s.job); j.State != kiln.Landed {
		t.Errorf("the job is %s, want it landed: %s", j.State, j.Note)
	}
}
```

The work on a spec or a bug report should land whatever letters its file's name has. The same may be true of other places
that read paths from git, such as the names in `"ask"` and the files of a diff. That was not tried.
