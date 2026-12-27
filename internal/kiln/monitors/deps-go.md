---
# Raises each Go module that the project requires itself and that has a newer version which is at least 7 days old, one
# module at a time. Of a module with no tagged versions, only the newest commit counts.
# The check asks how old the lowest newer version is, so a fresh patch of an old release can hold a module up for a week.
# A module that you drop stays back until kiln run deps-go.
check: set -e; day=$(date -v-7d +%F 2>/dev/null || date -d '7 days ago' +%F); all=$(go list -mod=readonly -m -f '{{if not (or .Main .Indirect .Replace)}}{{.Path}}{{end}}' all); [ -n "$all" ] || exit 0; next=$(go list -mod=readonly -m -u -versions -f '{{if .Update}}{{.Path}}@{{if .Versions}}>{{.Version}}{{else}}{{.Update.Version}}{{end}}{{end}}' $all); [ -z "$next" ] || go list -mod=readonly -m -f '{{if le (.Time.Format "2006-01-02") "'$day'"}}{{.Path}}{{end}}' $next
every: 24h
each: line
agent: kiln:fixer
---
Raise the Go module {{found}} to its newest version that is at least 7 days old, and adapt the code to what changed.
`go list -m -versions {{found}}` lists the versions, and `go list -m -json {{found}}@<version>` says when one came out.
