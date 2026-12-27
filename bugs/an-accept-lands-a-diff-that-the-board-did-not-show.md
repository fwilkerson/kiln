# An accept on the board can land another diff than the one it shows

Seen on 2026-12-27 with kiln at be1bf35, on a real board and with a test.

1. The developer reads the diff of work that waits. It changes a file that `"ask"` names.
2. Its session commits a new version, and ends another turn.
3. For up to 1.5 seconds, the board goes on showing the old diff. An `a` in that time lands the new version. It did so in
   6 of 7 tries.

This test in `internal/board` shows it, with the helpers of `land_test.go`:

```go
func TestAcceptLandsOnlyWhatIsShown(t *testing.T) {
	s := build(t)
	s.commit("feat: tax", map[string]string{"billing/tax.go": tax("7")})
	s.turn()
	s.look()
	s.press("d")
	s.commit("feat: tax more", map[string]string{"billing/tax.go": tax("99")})
	s.turn()
	next, _ := s.Update(func() any { m, do := s.model.look(); s.model = m; return do() }())
	s.model = next.(model)
	next, do := s.Update(tea.KeyPressMsg(tea.Key{Text: "a"}))
	s.model = next.(model)
	if do != nil {
		s.Update(do())
	}
	if s.holds("main", "billing/tax.go", "99") {
		t.Error("the accept landed 99, while the board showed the diff with 7")
	}
}
```

An accept should land only the version whose diff or report is on the screen as the developer presses the key. If the
work has changed since, nothing should land, and the board should show the new version and say so.
