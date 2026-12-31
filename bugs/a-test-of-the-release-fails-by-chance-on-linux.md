# A test of the release fails by chance on Linux, with "text file busy"

CI failed on main at cf0b0c8, a commit that changed only notes:

```
--- FAIL: TestWorksFindsABrokenKiln/another_version (0.01s)
    release_test.go:113: works gives /tmp/TestWorksFindsABrokenKilnanother_version1935814104/001/kiln help:
        fork/exec /tmp/TestWorksFindsABrokenKilnanother_version1935814104/001/kiln: text file busy
        , want "v0.1.0"
```

The run is https://github.com/fwilkerson/kiln/actions/runs/53008434711. The runs before it passed on the same test.

The test writes a script with `os.WriteFile` and runs it at once, while its other cases do the same side by side. The
likely cause, which nobody has reproduced yet: a process that another case starts in that moment still holds the script
open for writing, and Linux runs no file that someone has open so. macOS does not refuse it, so `flaky-go` on this
laptop cannot find it.

Other tests write a program and run it from the same process, and may fail in the same way, such as those in
`internal/rex`, `internal/claude`, `internal/launchd`, `internal/deps`, `internal/git`, `internal/kiln` and
`internal/board`.

## What should happen instead

No test fails because a program that it has just written is still open elsewhere, whichever tests run beside it.
