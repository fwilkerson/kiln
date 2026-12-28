package kiln

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestRules checks what becomes of a job's accept, its landing and its review with each thing that happens to it. Each
// case names all that changes. The rest has to stay as it was.
func TestRules(t *testing.T) {
	t.Parallel()

	change := func(sum string) *guarded { return &guarded{Files: []string{sum}, Sum: sum} }
	refusal := verdict{state: Stuck, note: "it conflicts", tell: "rebase", read: map[string]string{"a.md": "2"}}
	landed := verdict{state: Landed, landed: "main1", commits: []string{"m1"}, root: "r1", said: "built"}
	told := "it conflicts map[a.md:2] at c1"
	landing := func(j *Job) { j.Accepted, j.Lands = change("sum"), "c1" }
	waits := func(j *Job) { j.State = Ready }
	stuck := func(j *Job) { j.State = Stuck }
	decided := func(v verdict, prompts int, lands bool, tell string) func(*testing.T, *book, *Job) {
		return func(t *testing.T, b *book, j *Job) {
			if got := b.decided(j, v, "c1", prompts, lands, 3); got != tell {
				t.Errorf("the session is told %q, want %q", got, tell)
			}
		}
	}

	spoke := func(person bool) func(*testing.T, *book, *Job) {
		return func(_ *testing.T, b *book, j *Job) { b.spoke(j, person, "c3") }
	}

	anew := func(j *Job) { j.Rounds, j.Told, j.Reopened = 0, "", 0 }

	asked := func(j *Job) { anew(j); j.Reviewed = &vetted{Until: "c3"} }

	ended := func(j *Job) { j.Accepted, j.Lands = nil, "" }
	moved := func(j *Job, s State, note, said string) { j.State, j.Note, j.Said, j.Accepted = s, note, said, nil }
	for name, c := range map[string]struct {
		is   func(*Job) // what sets the job apart from one at work, with a review, a held change and an accept
		does func(*testing.T, *book, *Job)
		want func(*Job)
		logs string
	}{
		"an accept lands what waits, and has kiln count anew": {
			waits,
			func(t *testing.T, b *book, j *Job) {
				if err := b.accept(j); err != nil {
					t.Error(err)
				}
			},
			func(j *Job) { moved(j, Working, "", "said"); anew(j); j.Accepted, j.Lands = change("held"), "c1" }, "working",
		},
		"only work that waits can be accepted": {
			nil,
			func(t *testing.T, b *book, j *Job) {
				if b.accept(j) == nil {
					t.Error("the accept counts")
				}
			}, nil, "",
		},

		"a person's words end an accept and its landing, and say so": {
			landing, spoke(true), func(j *Job) { ended(j); asked(j); j.Prompts, j.Note = 2, saidMore }, "refused",
		},
		"a person's words end a landing that needed no accept": {
			func(j *Job) { ended(j); j.Lands = "c1" }, spoke(true), func(j *Job) { ended(j); asked(j); j.Prompts = 2 }, "",
		},
		"a person's words end an accept while the session repairs the work": {
			nil, spoke(true), func(j *Job) { ended(j); asked(j); j.Prompts = 2 }, "",
		},
		"a person's words put a job back to work": {
			stuck, spoke(true), func(j *Job) { moved(j, Working, "", ""); asked(j); j.Prompts = 2 }, "working",
		},
		"kiln's words end neither an accept nor a landing": {landing, spoke(false), func(j *Job) { j.Prompts = 2 }, ""},
		"kiln's words put a job back to work, with no accept": {
			stuck, spoke(false), func(j *Job) { moved(j, Working, "", ""); j.Prompts = 2 }, "working",
		},

		"kiln's words that put a job back to work leave its landing": {
			func(j *Job) { stuck(j); j.Lands = "c1" }, spoke(false),
			func(j *Job) { moved(j, Working, "", ""); j.Prompts = 2 }, "working",
		},

		"a turn that ends with work begins its landing, and an accept lasts": {
			nil, func(_ *testing.T, b *book, j *Job) { b.turned(j, "c2", "built", 1) },
			func(j *Job) { j.Lands, j.Said = "c2", "built" }, "",
		},
		"words that came just as a turn ended keep its work from landing": {
			landing, func(_ *testing.T, b *book, j *Job) { b.turned(j, "c2", "built", 0) },
			func(j *Job) { j.Lands, j.Said = "", "built" }, "",
		},

		"work that passes goes on landing": {
			landing,
			func(t *testing.T, b *book, j *Job) {
				if err := b.passed(&Job{ID: j.ID, Base: "m", Work: "c1", Moved: "x", Passed: "y"}, "c1"); err != nil {
					t.Error(err)
				}
			},
			func(j *Job) { j.Base, j.Work, j.Moved, j.Passed = "m", "c1", "x", "y" }, "",
		},
		"work that passes does not land once it was called off": {
			nil,
			func(t *testing.T, b *book, j *Job) {
				if err := b.passed(&Job{ID: j.ID, Passed: "y"}, "c1"); !errors.Is(err, errEnded) {
					t.Errorf("the landing goes on: %v", err)
				}
			}, nil, "",
		},

		"a landing ends the accept and the review": {
			landing, decided(landed, 1, true, ""),
			func(j *Job) {
				moved(j, Landed, "", "built")
				j.Lands, j.Held, j.Reviewed = "", nil, nil
				j.Landed, j.Took, j.Root, j.Commits = "main1", "c1", "r1", []string{"m1"}
			}, "landed",
		},
		"work that lands just as a person speaks leaves the job at work, and owes a review": {
			ended, decided(landed, 1, true, ""),
			func(j *Job) {
				j.Note, j.Held, j.Reviewed = "", nil, nil
				j.Landed, j.Took, j.Root, j.Commits = "main1", "c1", "r1", []string{"m1"}
			}, "landed",
		},
		"work that lands as kiln's own words arrive leaves the job at work": {
			landing, decided(landed, 0, true, ""),
			func(j *Job) {
				ended(j)
				j.Held, j.Reviewed = nil, nil
				j.Landed, j.Took, j.Root, j.Commits = "main1", "c1", "r1", []string{"m1"}
			}, "",
		},
		"work that lands late leaves alone what the developer accepted since": {
			func(j *Job) { j.Lands = "c2" }, decided(landed, 1, true, ""),
			func(j *Job) {
				j.Note, j.Held, j.Reviewed = "", nil, nil
				j.Landed, j.Took, j.Root, j.Commits = "main1", "c1", "r1", []string{"m1"}
			}, "landed",
		},
		"nothing comes of a verdict on work that was called off": {nil, decided(refusal, 1, true, ""), nil, ""},

		"a refusal ends the landing, and the accept lasts while the session repairs the work": {
			landing, decided(refusal, 1, true, "rebase"),
			func(j *Job) {
				j.Lands, j.Rounds, j.Told, j.Note, j.Said = "", 3, told, "it conflicts", ""
				j.Read, j.Reviewed = map[string]string{"a.md": "2"}, &vetted{Until: "c1"}
			}, "refused",
		},
		"a refusal puts a job back to work, with no accept": {
			stuck, decided(refusal, 1, false, "rebase"),
			func(j *Job) {
				moved(j, Working, "it conflicts", "")
				j.Rounds, j.Told, j.Read = 3, told, map[string]string{"a.md": "2"}
				j.Reviewed = &vetted{Until: "c1"}
			}, "working refused",
		},
		"a session is told the same of the same work once": {
			func(j *Job) { landing(j); j.Told = told }, decided(refusal, 1, true, ""),
			func(j *Job) { ended(j); moved(j, Stuck, "it conflicts", "") }, "stuck",
		},
		"a job that was refused too often gets stuck, and its accept ends": {
			func(j *Job) { landing(j); j.Rounds = 3 }, decided(refusal, 1, true, ""),
			func(j *Job) { ended(j); moved(j, Stuck, "it conflicts", "") }, "stuck",
		},
		"work that the developer has to see waits for another accept, with its review": {
			landing, decided(verdict{state: Ready, note: "see it", held: change("new")}, 1, true, ""),
			func(j *Job) { ended(j); moved(j, Ready, "see it", ""); j.Held = change("new") }, "ready",
		},
		"a turn with nothing to land ends the accept and the review": {
			landing, decided(verdict{state: Asks, said: "which?"}, 1, false, ""),
			func(j *Job) { ended(j); moved(j, Asks, "", "which?"); j.Held, j.Reviewed = nil, nil }, "asks",
		},
		"a verdict ends the accept also where the session was told more": {
			nil, decided(verdict{state: Asks}, 0, false, ""),
			func(j *Job) { ended(j); j.Held, j.Reviewed = nil, nil }, "",
		},

		"a session that cannot be told leaves its job stuck, with no accept": {
			nil, func(_ *testing.T, b *book, j *Job) { b.untold(j, map[string]string{"a.md": "0"}, "rex fails") },
			func(j *Job) {
				moved(j, Stuck, "rex fails", "")
				j.Told, j.Read = "", map[string]string{"a.md": "0"}
			}, "stuck",
		},
		"a landing goes on though the session could not be told": {
			landing, func(_ *testing.T, b *book, j *Job) { b.untold(j, j.Read, "rex fails") },
			func(j *Job) { j.Told = "" }, "",
		},
		"a job whose session is closed gets stuck, with no accept": {
			nil, func(_ *testing.T, b *book, j *Job) { b.closed(j) },
			func(j *Job) { moved(j, Stuck, "its session was closed", "") }, "stuck",
		},
		"a landing goes on though the session is closed": {
			landing, func(_ *testing.T, b *book, j *Job) { b.closed(j) }, nil, "",
		},
		"a job that waits goes on waiting though its session is closed": {
			waits, func(_ *testing.T, b *book, j *Job) { b.closed(j) }, nil, "",
		},
		"a job whose session does not start gets stuck, with no accept": {
			func(j *Job) { j.Starts = true },
			func(_ *testing.T, b *book, j *Job) { b.died(j, "no trust", "broke off") },
			func(j *Job) { moved(j, Stuck, "no trust", "") }, "stuck",
		},
		"a landing goes on though no session starts": {
			func(j *Job) { landing(j); j.Starts = true },
			func(_ *testing.T, b *book, j *Job) { b.died(j, "no trust", "broke off") },
			func(j *Job) { j.Note = "broke off" }, "",
		},
		"a job whose session broke off stays at work, and its accept lasts": {
			nil, func(_ *testing.T, b *book, j *Job) { b.died(j, "no trust", "broke off") },
			func(j *Job) { j.Note = "broke off" }, "",
		},
		"an accept lasts while kiln opens the tab again": {
			nil, func(_ *testing.T, b *book, j *Job) { b.reopened(j) }, func(j *Job) { j.Reopened = 2 }, "",
		},
		"a job whose tab keeps closing gets stuck, with no accept": {
			func(j *Job) { landing(j); j.Reopened = reopens }, func(_ *testing.T, b *book, j *Job) { b.reopened(j) },
			func(j *Job) {
				moved(j, Stuck, "its tab closed 4 times. It said last:\n\nnote", "")
				j.Reopened = reopens + 1
			}, "stuck",
		},
		"a job with nothing to land is done, with no accept, and no review, also from one that still runs": {
			func(j *Job) { j.Unheard = map[string]*vetted{"a1": {}} },
			func(t *testing.T, b *book, j *Job) {
				if err := b.done(j, "no bug"); err != nil {
					t.Error(err)
				}
			},
			func(j *Job) {
				moved(j, Done, "", "no bug")
				j.Held, j.Reviewed, j.Unheard = nil, nil, map[string]*vetted{"a1": nil}
			}, "done",
		},
		"a job whose work is landing is not done": {
			landing,
			func(t *testing.T, b *book, j *Job) {
				if b.done(j, "no bug") == nil {
					t.Error("the job is done")
				}
			}, nil, "",
		},

		"an accept frees just the change that was accepted": {
			nil,
			func(t *testing.T, _ *book, j *Job) {
				if !j.frees(*change("sum"), false) || j.frees(*change("new"), false) || j.frees(guarded{}, false) ||
					j.frees(guarded{Files: []string{"sum"}, Sum: "sum", Gone: []string{"b.go"}}, false) {
					t.Error("another change lands than the one accepted, or not that one")
				}
			}, nil, "",
		},
		"with no accept, only work with nothing to see lands": {
			func(j *Job) { j.Accepted = nil },
			func(t *testing.T, _ *book, j *Job) {
				if !j.frees(guarded{}, false) || j.frees(*change("new"), false) {
					t.Error("work lands that the developer wants to see, or other work does not")
				}
			}, nil, "",
		},
		"accepted work that main moved under brings no other file to see": {
			nil,
			func(t *testing.T, _ *book, j *Job) {
				if !j.frees(guarded{Files: []string{"sum"}, Sum: "new"}, true) || !j.frees(guarded{}, true) ||
					j.frees(*change("new"), true) {
					t.Error("the accept ends with a rebase, or covers a file that the developer never saw")
				}
			}, nil, "",
		},
		"an accept of work with nothing to see is one too": {
			func(j *Job) { waits(j); j.Held = &guarded{} },
			func(t *testing.T, b *book, j *Job) {
				if err := b.accept(j); err != nil || !j.accepted() || j.frees(*change("new"), false) {
					t.Errorf("the accept does not count, or covers more than it did (%v)", err)
				}
			},
			func(j *Job) { moved(j, Working, "", "said"); anew(j); j.Accepted, j.Lands = &guarded{}, "c1" }, "working",
		},
		"an accept covers the change as it is once it was cleared": {
			landing, func(_ *testing.T, _ *book, j *Job) { j.cleared(*change("new")) }, func(j *Job) { j.Accepted = change("new") }, "",
		},
		"the word that an accept was taken back goes with the note": {
			func(j *Job) { j.Note = saidMore },
			func(t *testing.T, _ *book, j *Job) {
				was := j.tookBack()
				if j.Note = "note"; !was || j.tookBack() {
					t.Error("the job does not say so, or goes on saying so")
				}
			}, func(j *Job) { j.Note = "note" }, "",
		},
		"a session is told once of commands that run": {
			nil,
			func(t *testing.T, _ *book, j *Job) {
				if !j.tellsOnce("running") || j.tellsOnce("running") {
					t.Error("the session is told twice, or not at all")
				}
			}, func(j *Job) { j.Told = "running" }, "",
		},

		"a review counts once the session ran it": {
			func(j *Job) { j.Reviewed = nil }, func(_ *testing.T, _ *book, j *Job) { j.ranSkill("", true) },
			func(j *Job) { j.Reviewed = &vetted{} }, "",
		},
		"another skill is no review, and takes none back": {
			nil, func(_ *testing.T, _ *book, j *Job) { j.ranSkill("", false) }, nil, "",
		},
		"a review in the background does not count yet": {
			func(j *Job) { j.Reviewed = nil }, func(_ *testing.T, _ *book, j *Job) { j.ranSkill("a1", true) },
			func(j *Job) { j.Unheard = map[string]*vetted{"a1": {}} }, "",
		},
		"a review in the background counts once the session hears that it completed": {
			func(j *Job) { j.Reviewed, j.Unheard = nil, map[string]*vetted{"a1": {}, "a2": {}} },
			func(_ *testing.T, _ *book, j *Job) { j.heardFrom("a1", true) },
			func(j *Job) { j.Reviewed, j.Unheard = &vetted{}, map[string]*vetted{"a2": {}} }, "",
		},
		"an agent that completed is no review": {
			func(j *Job) { j.Reviewed, j.Unheard = nil, map[string]*vetted{"a2": nil} },
			func(_ *testing.T, _ *book, j *Job) { j.heardFrom("a2", true) },
			func(j *Job) { j.Unheard = map[string]*vetted{} }, "",
		},
		"a review that was stopped does not count": {
			func(j *Job) { j.Reviewed, j.Unheard = nil, map[string]*vetted{"a1": {}} },
			func(_ *testing.T, _ *book, j *Job) { j.heardFrom("a1", false) },
			func(j *Job) { j.Unheard = map[string]*vetted{} }, "",
		},
		"a session that starts hears of no review from before": {
			func(j *Job) { j.Starts, j.Unheard = true, map[string]*vetted{"a1": {}} },
			func(_ *testing.T, _ *book, j *Job) { j.startsAnew("s2", false) },
			func(j *Job) { j.Starts, j.Unheard, j.Session = false, nil, "s2" }, "",
		},
		"a session that is compacted still hears of its review": {
			func(j *Job) { j.Unheard = map[string]*vetted{"a1": {}} },
			func(_ *testing.T, _ *book, j *Job) { j.startsAnew("s2", true) },
			func(j *Job) { j.Session = "s2" }, "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Reviewed and with an accept, as while the session repairs what the developer accepted.
			made := func() *Job {
				j := &Job{ID: "tax", State: Working, Note: "note", Said: "said", Prompts: 1, Reviewed: &vetted{}, Rounds: 2,
					Told: "told", Reopened: 1, Work: "c1", Held: change("held"), Accepted: change("sum")}
				if c.is != nil {
					c.is(j)
				}

				return j
			}

			got, want := made(), made()
			if c.want != nil {
				c.want(want)
			}

			b := &book{Jobs: map[string]*Job{got.ID: got}, Monitors: map[string]*Watch{}}
			c.does(t, b, got)

			got.Changed = time.Time{}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("the job is\n%+v, want\n%+v", *got, *want)
			}

			var logs []string
			for _, e := range b.events {
				logs = append(logs, e.What)
			}

			if got := strings.Join(logs, " "); got != c.logs {
				t.Errorf("the log says %q, want %q", got, c.logs)
			}
		})
	}
}
