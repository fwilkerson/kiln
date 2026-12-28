// Package files holds the files of this repository that its tests check. Where a test opens one by its path, Go takes
// the result for this checkout alone. What is embedded counts by what it holds, so the gate can take the result of a
// session.
package files

import "embed"

// All are those files, by their path in the repository. The pattern *.json also finds a package.json, which must not be
// there.
//
//go:embed README.md CLAUDE.md docs all:.config all:plugin all:.claude/skills/kiln .kiln/kiln.json
//go:embed *.json .oxlintrc.json .rumdl.toml go.mod go.sum lefthook.yml mise.lock mise.toml
//go:embed internal/githooks/workflow.d.ts internal/githooks/pre-push/journeys.go internal/githooks/repair/main.go
var All embed.FS
