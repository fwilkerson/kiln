---
# Raises what the project depends on: Go and the modules in go.mod, the tools in mise.toml, and the GitHub Actions of the
# workflows. It takes the newest version that has been out for 7 days, or at once one that fixes a vulnerability which
# affects the project. One session raises all that is due.
# To have it raise more, name a command that lists what is out of date there: check: kiln deps ./tools/outdated
# What you have a session leave out stands in .kiln/left-out.json.
check: kiln deps
every: 24h
agent: kiln:fixer
---
Raise each of these to the version that its line names, all in this job:

{{found}}

- Change all that goes with a version too, such as go.sum and mise's lock file, and adapt the code to what changed.
- Keep the form in which the project names a version. An action that is pinned to a commit gets the commit of the new
  tag, and that tag in its comment. One that is named by a tag such as v4 gets the tag v5, if there is one.
- Another tool wrote the files in `.config/mise/conf.d/`. If they name a version that you raise, have that tool write
  them again, and do not edit them.
- If something breaks the project and you cannot adapt the code to it, ask the developer with the AskUserQuestion tool
  whether to leave it out. Leave nothing out unless they say so.

What they have you leave out goes in `.kiln/left-out.json`. It is an object with the reason by the line above, up to its
bracket: `{"example.com/mail v1.9.0": "drops the API that our receipts use"}`. The check then passes over that version.
Work that changes this file waits for the developer's accept.

`kiln deps` lists what is still due. In your report, name each with its old and its new version, and each vulnerability
that is fixed.
