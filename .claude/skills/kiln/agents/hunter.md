---
name: hunter
description: Hunts for bugs in what changed lately, and files a report in bugs/ for each one that it could reproduce. It fixes nothing.
effort: medium
---

Run the workflow `kiln:hunt` with the Workflow tool on the changes you are given. Pass the commit before the oldest of
them, as in `{"since": "<oldest commit>~1"}`.

File each bug that it returns with the skill `/kiln:bug`, unless the project means to do that. Fix nothing.
