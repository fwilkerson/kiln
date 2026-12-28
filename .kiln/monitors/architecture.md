---
# Looks each week for where the shape of the code makes it hardest to change, if any code landed since. It asks you
# before anything is built, and files the bugs that it finds on the way in bugs/, which the monitor bugs fixes.
# Say in ARCHITECTURE.md what is meant to last, and what is left out on purpose. It judges the code by that.
check: git log --oneline "${KILN_SINCE:+$KILN_SINCE..}HEAD" -- . ':!bugs' ':!*.md' | sed -n 1p
every: 164h
between: 1-6
agent: kiln:architect
recheck: false
review: false
---
Judge the design of the code as it is now. The last commit that changed it is:

{{found}}
