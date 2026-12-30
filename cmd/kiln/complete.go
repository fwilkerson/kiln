package main

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/fwilkerson/kiln/internal/plain"
)

// zshScript has zsh ask kiln at each press of tab what may come next. Whoever has zsh run it need not have loaded zsh's
// completion before. kiln gets the words before the one that the cursor is in, and zsh picks from what it prints.
const zshScript = `(( $+functions[compdef] )) || { autoload -Uz compinit && compinit -i }

_kiln() {
  local -a choices
  choices=(${(f)"$(command kiln zsh kiln "${(@)words[2,CURRENT-1]}" 2>/dev/null)"})
  _describe 'kiln' choices
}

compdef _kiln kiln
`

// commandLine matches the line of a command in the usage: its name, and what it does.
var commandLine = regexp.MustCompile(`(?m)^  kiln (\w+).*?  +(\S.*)$`)

// complete prints zshScript, or, for the words that someone typed so far, a line for each word that may come next. It
// offers names only for the first word after a command.
func complete(ctx context.Context, dir string, typed []string, out io.Writer) error {
	switch len(typed) {
	case 0:
		fmt.Fprint(out, zshScript)
	case 1:
		for _, line := range commandLine.FindAllStringSubmatch(usage, -1) {
			printChoice(out, line[1], line[2])
		}
	case 2:
		c := commands[typed[1]]
		if c.names == nil {
			return nil
		}

		r, err := open(ctx, dir, typed[1])
		if err != nil {
			return err
		}

		choices, err := c.names(r, ctx)
		for _, choice := range choices {
			printChoice(out, choice.Name, choice.What)
		}

		return err
	}

	return nil
}

// printChoice prints a word as zsh's _describe takes it, which splits a line at its first colon.
func printChoice(out io.Writer, word, what string) {
	what = strings.Join(strings.Fields(plain.Visible(what)), " ")
	fmt.Fprintln(out, strings.TrimSuffix(strings.ReplaceAll(word, ":", "\\:")+":"+what, ":"))
}
