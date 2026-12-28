# Work that was asked for after the review still lands without one

What a session adds once the developer asked for more, or once its spec or its report changed, needs another review. The
README says so. There are four ways in which it lands with none. Each began with work that was reviewed, on 0ff4aa5.

- **The developer answers a question.** The session asks with the AskUserQuestion tool, such as "Shall I add a menu
  too?", and the developer picks yes. kiln does not hear of that: Claude Code 2.1.358 sends no `UserPromptSubmit` for an
  answer, only a `PostToolUse` of the tool `AskUserQuestion`, and `plugin/hooks/hooks.json` does not ask for that one. I
  saw this by logging the hooks of a real session. kiln itself tells sessions to ask with this tool.
- **The review runs again before the new work is there.** The developer says "review it again, then add a menu". The
  session runs the review on the same commit, and then commits the menu. kiln takes the new review to cover all that
  follows.
- **The session builds what is new in the spec before kiln tells it to read that.** The spec changes on main. The
  session rebases by itself, or to repair a conflict, sees the change, builds it and ends its turn. kiln has it read the
  spec, and takes the review to cover the commit that already holds the new work.
- **`kiln done` says that the report changed.** It fails, and tells the session to see to what is new. The session does
  so, and commits.

I made the last three happen in tests with the hooks of `claudetest`: `menu.go` came to main, and no review had seen it.
The same work after the developer's plain words, or after kiln had the session read the changed spec, waited for a
review as it should.

## What should happen

In each of the four, the new work lands only once a review has seen it. What costs no other review today still costs
none: fixes of what a review found, repairs of what kiln sent back, and an answer or a changed spec that leads to
nothing new.
