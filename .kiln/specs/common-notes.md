# Put what every coordinator needs in kiln's texts, and not in each project's notes

## Goals

The notes of a coordinator, `.kiln/coordinating.md`, have at most 700 words, and each new coordinator reads them. The
developer wants them to hold less of what is common to all coordinators. The notes of three projects, kiln, odh and jig,
were compared: these stand in more than one of them, or went wrong in more than one, and move to the texts in `plugin/`.

- **Other projects have coordinators too.** A coordinator finds them with ListAgents, under the name that kiln gives
  them. What it finds wrong in another project goes to that one's coordinator, or as a report into that project's
  `bugs/`. All three notes have their own form of this.
- **A spec or a task says how many paid sessions its build may start to try things.** kiln's and jig's notes both have
  this, since a build whose spec did not say it cost $45.
- **Bugs that likely have one cause go in one report.** odh's notes have this, since a fixer reaches only the source
  that its report shows. In kiln, one session filed two reports with one source, and two sessions then built nearly the
  same fix.
- **A coordinator deletes from the notes what its own instructions say by now**, as it does with what the code or a spec
  says. So each project's notes shrink by themselves after an upgrade of kiln.

## Acceptance tests

- The first and the last stand in `plugin/agents/coordinator.md`, the second in `/kiln:spec` and `/kiln:task`, and the
  third in `/kiln:bug`. Each takes a sentence or two, with its reason.
- They name no project and no person, since `plugin/` ships to every project.
- Nothing that these texts say today is lost.

## Constraints

- Leave `.kiln/coordinating.md` alone, here and in other projects. Each coordinator trims its own.
- Three other jobs change `plugin/agents/coordinator.md` at this time, or wait to land there: `job-order`, a fix on what
  is handed over for the notes, and soon `job-effort`. Change only the sentences that these goals need.
- What only one project needed so far, and what is the developer's own taste, stays in the notes. Lift nothing else.
- Change texts alone, and no code. Try it with no paid session.
- Ask before you change anything else, and file what else you find wrong with `/kiln:bug`.
