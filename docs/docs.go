// Package docs holds the README's picture for the board's test. That test does not take it from the top of the
// repository, since each change of the README would then run it again.
package docs

import _ "embed"

// Board is the README's picture of the board.
//
//go:embed board.svg
var Board string
