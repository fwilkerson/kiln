---
# Hunts for bugs in what landed since the last hunt, each night. It files reports in bugs/, which the monitor bugs fixes.
# The first hunt takes the last 30 commits.
check: git log --oneline "${KILN_SINCE:--30}${KILN_SINCE:+..HEAD}" -- . ':!bugs' ':!*.md'
every: 20h
between: 1-6
agent: kiln:hunter
recheck: false
review: false
---
Hunt for bugs in these commits:

{{found}}
