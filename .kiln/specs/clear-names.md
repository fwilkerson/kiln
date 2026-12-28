# Names that say at the call what a function does

## Goals

- Someone who reads code that calls one of the functions below can tell from the name what it does or gives back, and
  opens it only for the detail. The developer read them that way, and could not tell.
- Someone who hovers over the call learns from the comment what the function is for, without reading another function
  first.
- Two small methods that say no more than their own code are written out where they are used.
- Nothing changes for the developer or a session.

## Acceptance tests

### 1. The names

- **Given**: `compare` and `lacking` in `look.go`, `without` and `landWithout` for the deletion of a file, `named`,
  `unborn`, `untold`, `heardFrom`, `heard`, `cleared` and `breaks` in `internal/kiln`, and `look_` and `brief` in
  `internal/board`.
- **When**: an agent that has not seen this code gets only the lines that call each one, with its new name.
- **Then**: it says roughly what each does. The report lists each old name with the new one, and what the agent said.

### 2. The comments

- **Given**: the comments on `compare`, `without`, `landWithout`, `breaks`, `heardFrom`, `heard` and `cleared`.
- **When**: someone reads one alone, as an editor shows it at the call.
- **Then**: they know what the function is for. Where it changes a job in a way that the name does not say, the comment
  does: `heardFrom` also has a review count, without which work does not land.

### 3. The two methods

- **Given**: `tellsOnce` and `tookBack`, which have one caller each.
- **When**: someone reads `still` and `Says`.
- **Then**: the check stands there, as `decided` has its own check of `Told`, and the methods are gone. What the comment
  on `tookBack` explains is still said where a reader needs it.

### 4. Nothing else changed

- **Given**: the tests as they are before this work.
- **When**: they run on the finished code.
- **Then**: all pass, with no change but the names, and the cases in `rules_test.go` that called the two methods. If
  such a case was the only one to fail once that check breaks, another test takes its place.

## Constraints

- **Decision**: `untold` and `cleared` stay methods in `rules.go`, though each has one caller. They change a job's
  accept, and that file holds each rule for it. Before it did, three callers forgot a part, and work landed that the
  developer had not accepted.
- **Decision**: a name that needs its comment to be understood is not good enough, also where the comment is good. A
  longer name is fine.
- **Fact**: what the developer said of some. `brief` was a shock for something that formats a time span. `named` returns
  what is wrong with a name. `repo.unborn(said)` reads as if a repository were unborn. "Commits the end of a file" was
  read as its last lines, and means that the file is deleted. An underscore at the end of a name is unusual in Go.
- **Limit**: `meets` and the fates keep their names, and so does every function that is not named here.
- **Limit**: ask the developer before you change anything else. File what else you find wrong with `/kiln:bug`.
