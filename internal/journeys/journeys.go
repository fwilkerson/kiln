package main

import (
	"path/filepath"
	"strings"
)

// The parts of the board that a journey reads.
const (
	waiting = "WAITS ON YOU"
	working = "AT WORK"
	past    = "LATELY"
)

var journeys = []journey{
	{
		name:    "an approved spec is built, and lands",
		scripts: []script{{{hears: "specs/cart.md", turns: work("The cart is there.", "cart.go", "feat: add a cart")}}},
		steps: func(s *stage) {
			s.openBoard()
			s.writeSpec("cart")
			s.run(s.kiln, "build", "cart")
			s.lands("cart", "cart.go", ".kiln/specs/cart.md")
		},
	},
	{
		name: "a filed bug is found, fixed, and lands",
		scripts: []script{{{hears: "bugs/lost-page.md",
			turns: work("The page is back.", "page.go", "fix: keep the last page", "bugs/lost-page.md")}}},
		steps: func(s *stage) {
			s.openBoard()
			s.write(filepath.Join(s.repo, "bugs/lost-page.md"), "# The last page is lost\n")
			s.commit("docs(bugs): report the lost page")
			s.pick("bugs")
			s.press("r")
			s.lands("bugs-lost-page", "page.go", "bugs/lost-page.md")
		},
	},
	{
		name:    "work on a file that \"ask\" names waits, and one accept on the board lands it",
		scripts: []script{{{hears: "specs/tax.md", turns: work("The tax is there.", "billing/tax.go", "feat: add a tax")}}},
		steps: func(s *stage) {
			s.write(filepath.Join(s.repo, ".kiln/kiln.json"),
				`{"gate": ["make test"], "review": ["/code-review medium"], "ask": ["billing/"]}`)
			s.commit("chore: ask for billing")
			s.openBoard()
			s.writeSpec("tax")
			s.run(s.kiln, "build", "tax")
			s.wait("the work on tax to wait for an accept", func(board string) bool {
				return strings.Contains(under(board, waiting), " tax ") && !s.holds("billing/tax.go")
			})

			s.pick("tax")
			s.wait("the board to show the report on tax", func(board string) bool {
				_, below, _ := strings.Cut(board, "───")
				return strings.Contains(below, "The tax is there.")
			})

			s.press("a")
			s.lands("tax", "billing/tax.go", ".kiln/specs/tax.md")
		},
	},
	{
		name: "a session whose tab was closed goes on where it was, and its work lands",
		scripts: []script{{
			{hears: "specs/cart.md", turns: append(writeAndCommit("cart.go", "feat: add a cart"),
				turn{says: "I count the carts.", stays: true})},
			// Only a session that still has the words above gets here.
			{hears: "You were cut off.", turns: work("The carts are counted.", "count.go", "feat: count the carts")},
		}},
		steps: func(s *stage) {
			s.openBoard()
			s.writeSpec("cart")
			s.run(s.kiln, "build", "cart")
			s.shows("cart", "I count the carts.")
			s.run("rex", "block", "close", "-s", home, "cart")
			s.wait("the board to say that the tab of cart is closed", func(board string) bool {
				return strings.Contains(under(board, waiting), "its tab is closed")
			})

			s.pick("cart")
			s.press("enter")
			s.lands("cart", "count.go", ".kiln/specs/cart.md")

			if s.err == nil && !s.holds("cart.go") {
				s.wait("main to hold what the session did before its tab closed", func(string) bool { return false })
			}
		},
	},
	{
		name: "a session that a restart of Rex cut off goes on where it was, and its work lands",
		scripts: []script{{
			{hears: "specs/cart.md", turns: append(writeAndCommit("cart.go", "feat: add a cart"),
				turn{says: "I count the carts.", stays: true})},
			{hears: "You were cut off.", turns: work("The carts are counted.", "count.go", "feat: count the carts")},
		}},
		steps: func(s *stage) {
			s.openBoard()
			s.writeSpec("cart")
			s.run(s.kiln, "build", "cart")
			s.shows("cart", "I count the carts.")
			s.restartRex()
			s.openBoard()
			s.wait("the board to say that the tab of cart is closed", func(board string) bool {
				return strings.Contains(under(board, waiting), "its tab is closed")
			})

			s.pick("cart")
			s.press("enter")
			s.lands("cart", "count.go", ".kiln/specs/cart.md")
		},
	},
	{
		name: "two jobs in two Rex sessions both show on the board as at work, with their screens",
		scripts: []script{
			{{hears: "specs/cart.md", turns: []turn{{says: "I count the carts.", stays: true}}}},
			{{hears: "specs/tax.md", turns: []turn{{says: "I add up the taxes.", stays: true}}}},
		},
		steps: func(s *stage) {
			s.writeSpec("cart")
			s.writeSpec("tax")
			s.commit("docs: write two specs")
			// The first job opens beside the shell, and the second beside the board.
			s.open("shell")
			s.run(s.kiln, "build", "cart")
			s.openBoard()
			s.pick("tax")
			s.press("enter")
			s.wait("both jobs to be at work on the board", func(board string) bool {
				rows := under(board, working)
				return strings.Contains(rows, " cart ") && strings.Contains(rows, " tax ")
			})

			s.run("rex", "block", "inspect", "-s", "shell", "cart")
			s.run("rex", "block", "inspect", "-s", home, "tax")
			s.shows("cart", "I count the carts.")
			s.shows("tax", "I add up the taxes.")
			// The tab of tax gets the room that a larger window leaves beside the edge of the board.
			s.run("rex", "block", "call", "-b", s.board, "resize", `{"columns": 138, "rows": 39}`)
			s.wait("the session of tax to be as wide as the board", func(board string) bool {
				_, screen, _ := strings.Cut(board, "\n"+strings.Repeat("─", 138)+"\n")
				return strings.Contains(screen, "\n "+strings.Repeat("─", 137)+"\n")
			})
		},
	},
}

// journey is something that kiln's users do. steps carries it out on a stage where the model follows the scripts.
type journey struct {
	name    string
	scripts []script
	steps   func(s *stage)
}

// lands waits until a job's work is on main, without what it settled, and the board says so.
func (s *stage) lands(job, file, settled string) {
	s.wait("the work of "+job+" to land", func(board string) bool {
		return strings.Contains(under(board, past), " "+job+" ") && s.holds(file) && !s.holds(settled)
	})
}

// shows waits until a job is at work on the board, and its screen there holds some words.
func (s *stage) shows(job, words string) {
	s.pick(job)
	s.wait("the board to show the screen of "+job+" at work", func(board string) bool {
		_, screen, _ := strings.Cut(board, "───")
		return strings.Contains(under(board, working), " "+job+" ") && strings.Contains(screen, words)
	})
}

// writeSpec writes a spec into the checkout of main.
func (s *stage) writeSpec(name string) {
	s.write(filepath.Join(s.repo, ".kiln/specs", name+".md"), "# Add the "+name+"\n")
}

// work is what a session does from its first turn to its report: it commits a file, and has it reviewed. The commit
// deletes the bug reports in settled.
func work(report, file, message string, settled ...string) []turn {
	return append(writeAndCommit(file, message, settled...),
		turn{says: "I have it reviewed.", tool: "Skill", input: map[string]string{"skill": "code-review"}},
		turn{says: report})
}

// writeAndCommit returns the turns in which a session writes a file and commits it. The commit also deletes the bug
// reports in settled.
func writeAndCommit(file, message string, settled ...string) []turn {
	command := "git add " + file
	if len(settled) > 0 {
		command += " && git rm --quiet " + strings.Join(settled, " ")
	}

	command += " && git commit --quiet -m '" + message + "'"

	return []turn{
		{says: "I write it.", tool: "Write", input: map[string]string{"file_path": file, "content": "package shop\n"}},
		{says: "I commit it.", tool: "Bash", input: map[string]string{"description": "Commit it", "command": command}},
	}
}
