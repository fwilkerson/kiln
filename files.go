// Package files holds the files of this repository that its tests check. Where a test opens one by its path, Go takes
// the result for this checkout alone. What is embedded counts by what it holds, so the gate can take the result of a
// session.
package files

import "embed"

// All are those files, by their path in the repository. The pattern *.json also finds a package.json, which must not be
// there.
//
//go:embed README.md CLAUDE.md docs all:plugin all:.claude/skills/kiln .kiln/kiln.json
//go:embed *.json .oxlintrc.json go.mod go.sum lefthook.yml mise.lock mise.toml internal/checks/workflow.d.ts
var All embed.FS
