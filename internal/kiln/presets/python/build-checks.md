- Format each Python file with `uv run ruff format`.
- Before you end your turn, run `uv run ruff check` and `uv run ty check`. Run `uv run pytest` on the test files that
  cover what you changed.
- Never run `uv run pytest` with no path. The gate runs it whole once you end your turn, and a failure comes back to
  you.
