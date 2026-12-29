// Package githooks tests what this repository itself checks beside jig: the hooks of lefthook.yml, and the tasks of
// mise.toml that they run. Nothing of it is in kiln. The gate of a project and the check of a monitor run by the
// package shell.
//
// Its folders elsewhere, pre-push and repair hold the programs that those hooks run, and staged what two of them share.
// workflow.d.ts has the types of a workflow in plugin/workflows/.
package githooks
