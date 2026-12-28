# The tab of a job suggests no next prompt

## Goals

- Claude Code draws no grey suggestion in the tab of a job, and so makes no request for one. After a turn, it reads the
  whole conversation again to guess what the developer types next. In 86 jobs that cost $5.79, and in a job's tab hardly
  anyone types. The developer wants each such saving, since they add up.

## Acceptance tests

1. A session that kiln starts for a spec, a bug or a monitor shows no suggestion after its turn, also one that
   kiln or Rex resumed after Rex or the laptop restarted. Show it once in the real Claude Code.
2. The developer's own sessions suggest as before, also in a project that has kiln.

## Constraints

- **Fact**: `CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION=false` in the session's environment turns them off, and wins over the
  developer's setting (<https://code.claude.com/docs/en/env-vars.md>). `efficiency-c` saw the cost of such sessions
  agree to the cent with their transcripts, which hold no such request.
- **Fact**: after a restart, Rex resumes the session of a tab by itself. It does so without the tab's command, and keeps
  only the variables that it was given with the tab. So kiln has to set the variable there.
- **Decision**: it is no setting of kiln's.
- **Limit**: two real sessions at most, each with a word or two to do.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
