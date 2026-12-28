// Package checks tests what this repository itself checks beside jig: the tasks of mise.toml, and the hooks of
// lefthook.yml. Nothing of it is in kiln. The gate of a project and the check of a monitor run by the package shell.
//
// Its folders pre-push and repair hold the programs that those hooks run. workflow.d.ts has the types of a workflow in
// plugin/workflows/.
package checks
