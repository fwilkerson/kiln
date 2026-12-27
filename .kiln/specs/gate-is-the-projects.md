# kiln init leaves the gate to the project

## Goals

- `kiln init` guesses no gate. What it means that a project works is for the project to say. Whoever sets kiln up,
  mostly an agent, can read the project and its CI, while kiln sees only that a file such as `package.json` is there.
- Whoever sets kiln up learns what a good gate has, without asking.

## Acceptance tests

### 1. A project of any kind

- **Given**: a repository with a `go.mod`, a `package.json` or none of these, and no `.kiln/kiln.json`.
- **When**: someone runs `kiln init`.
- **Then**: the gate that it writes fails until they name their commands, as it does today where kiln does not know the
  project. What `kiln init` prints says that this is theirs to do next, and what a good gate has: the checks that CI
  runs, and the installation of all that they need, since the gate starts from only what git holds. The README says the
  same.
