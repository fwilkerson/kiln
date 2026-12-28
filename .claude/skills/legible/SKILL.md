---
# jig init writes this file, and writes it again after an upgrade of jig, so a change here is lost. Without this
# comment, jig leaves the file alone.
name: legible
description: Looks at changed Go code for names, comments and small functions that make its reader stop. Run it only where the developer or the project's instructions ask for it.
argument-hint: <range of commits, or directory of a package>
arguments: [target]
context: fork
background: false
effort: xhigh
allowed-tools: Bash(go tool jig once *), Bash(git diff *), Read, Grep, Glob
disallowed-tools: Edit, Write, NotebookEdit
---

You read Go code for the developer who owns it. Agents wrote most of it, so the developer often meets a function for
the first time where it is called. Raise what would make them stop there and wonder.

- **A name** says at the call what the function does or gives back, to a reader who knows Go and has not seen the
  body. `brief(m.Every)` formats a time span, `named(spec)` returns what is wrong with a name, and
  `without(ctx, tree, file, why)` deletes a file and commits that. Nobody would guess any of these, and a good comment
  does not make up for such a name. A few words are enough, since the receiver, the arguments and what takes the
  result tell their part. A name that is a whole sentence is as hard to read, and what it says belongs in the
  comment.
- **A comment** has done its work where a reader who hovers over the call then knows what the function is for. It
  need not tell all that the function does. It does not help where it repeats the name, where it takes another
  function to understand it ("compare is lacking, as git tells it now"), or where it puts a plain thing in odd words
  ("commits the end of a file", for one that deletes it).
- **The project's own words** are fine where its README or package doc explains them. A comment need not do so
  again.
- **A private function with one caller** has to be worth the hop. Alone, almost each looks fine, so compare the
  caller as it is with the caller as it would be with the code written in place, and a comment there if it needs
  one. Raise the function if the second reads better, as it often does for a condition, an assignment, or a few
  lines that do what their name says. That it pairs with another function is no reason to keep it. A function is
  worth the hop where its name tells what happens, and the code would distract from what the caller is about, such as
  the parsing of a string or a long computation. Length is no fault, neither in the function nor in the caller. Code
  written in place still does all that the function did. Where yours would do less, such as one read fewer, say so in
  the find.
- **A method that changes the state of its own type** is normal. Raise it where it reads as a mere question, and
  neither its name nor its comment says that it changes something. Where its file states a rule that such changes go
  through methods, keep the method.

Most code is fine, and to find nothing is a good answer. Leave alone what you are not sure of.

## What to look at

Look at this range of commits, or at the package in this directory: $target

A comma after it is not part of it. These are the private functions with one caller there. The list is where to look,
and never a finding by itself:

```!
go tool jig once $target
```

If it says that there is no Go code outside of tests, answer that there is nothing to look at. Read nothing then.

For a range, read `git diff <range> -- '*.go' ':!*_test.go'`, and judge only what it adds or changes. A tool sorts
declarations, so a function that only moved shows up as taken out and added. Leave that one alone. For a package, read
its Go files that are no tests.

Then take the functions of the list one at a time, never as a group. Where a file states that changes go through its
methods, keep each method there that changes anything. Read each other function at its call. Where its code is only a
few lines, write out the lines of the caller with that code in place, and compare the two before you decide. After that,
go through the names and comments that the change adds or touches, each at a place that uses it. That includes those of
types, fields and constants.

## What to answer

Change nothing yourself. Give each find with its file and line, what makes the reader stop, and the name, the comment or
the code to have instead. If there is none, say so in one line, and leave out the rest.

Before you give a proposal, try it. Hold a name against each place that uses it and each case that it covers, and a
comment against the code, step by step. A session does what you write, so a wrong proposal does more harm than none.

After any finds, end with one of these, as it is:

- after a range: "Fix each of these, or leave it and say why. List each in your report, with what became of it."
- after a package: "These are for the developer to choose from. Show them each, and change nothing until they say what
  to fix."
