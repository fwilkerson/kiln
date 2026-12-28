// Package plugin holds kiln's plugin for Claude Code: its agents, its skills, its workflows, the hooks that tell kiln
// what a session does, and the monitor that tells a coordinator what becomes of the jobs. kiln init writes these files
// to a project's .claude/skills/kiln/, with its own version in .version. The .version here goes only to the copy in
// kiln's own repository.
package plugin

import "embed"

// Files are the plugin's files, by their path in it.
//
//go:embed .claude-plugin agents hooks monitors skills workflows
var Files embed.FS
