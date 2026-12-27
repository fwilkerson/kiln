# The advice to run kiln init puts an older plugin over a newer one

The board compares the plugin on `main` with the one in the kiln that runs. Where they differ, it always gives the same
advice, though it cannot tell which of the two is older (`internal/kiln/init.go`, "run kiln init after an upgrade"):

```text
run kiln init after an upgrade: main holds another kiln's plugin. Then commit it on main: git -C '…' add --force …
```

The developer saw this on 2026-12-27, right after they accepted a fix that changed `plugin/hooks/hooks.json`. The kiln
they ran was the older one. Whoever follows the advice then loses the fix. Tried in a clone that holds ee798a5, with a
kiln built from bf22bf9:

```text
$ kiln init
wrote .claude/skills/kiln
$ git diff
-        "matcher": "Agent|SendMessage|Skill|Workflow",
+        "matcher": "Skill",
```

By the code, the same happens in any project once one developer upgraded kiln and committed its plugin, and another
still runs the older kiln.

The advice should be right for the developer who reads it. Where their kiln is the older one, they should hear to
upgrade kiln, and `kiln init` should not replace a newer plugin without a word.
