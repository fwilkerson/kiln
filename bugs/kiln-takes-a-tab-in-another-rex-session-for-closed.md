# A session at work shows as closed when its tab is in another Rex session than kiln

Seen on 2026-12-27 with kiln at e6db9b0, while two jobs ran in a Rex session of their own beside the developer's. Both
were at work, and `rex capture` showed them. The board and `kiln status` said of both: "its tab is closed. kiln goes on
with it at its next look". kiln at f5e8f4e, run at the same moment, showed what each was doing.

Since d8d33df, one `rex do` script asks for the tabs of all Rex sessions (`answers.all` in `internal/rex/rex.go`). Rex
answers such a script only for the session that it is attached to. For each other one, `session.view` and
`session.list_blocks` return no result and this error, which the script drops:

```text
stream response "control-14" failed: stream is not attached to session session:01a2b8bf-… (status=409 code=conflict)
```

To see it, open tabs in two Rex sessions, and run this in one of them:

```sh
rex do -e 'local out = {}
for _, s in ipairs(rex.call("session.list").sessions) do
  local view, err = rex.call("session.view", { session_id = s.session_id })
  out[#out + 1] = s.label .. ": " .. (view and "seen" or tostring(err))
end
return table.concat(out, "\n")'
```

What follows from it, by what was seen or by the code:

- Seen: a job that started then opened in a new Rex session, `kiln-kiln`, though the board was open in the developer's.
- By the code: each scheduled look counts such a tab as closed once more, and after a few the job stops and waits for
  the developer, though its session is at work.
- By the code: the board cannot show the screen of such a session.

kiln should see the tabs of every Rex session, wherever it runs itself: in a tab, in a hook, or from launchd. Where Rex
does not answer for a session, kiln should say so, and never take that for a closed tab. An open board should stay as
quiet as d8d33df made it. A stand-in for `rex` passed all tests while this was broken, so try it with a real Rex and two
sessions.
