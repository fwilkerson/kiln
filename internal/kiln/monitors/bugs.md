---
# Fixes each bug reported in bugs/, two at a time. /kiln:bug files one.
check: git ls-files 'bugs/*.md'
every: 1h
each: line
sessions: 2
agent: kiln:fixer
---
Fix the bug reported in {{found}}.
