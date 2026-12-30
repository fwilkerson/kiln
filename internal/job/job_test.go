package job

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestATabOpens checks what a job says of its tab from before that opens until after. A session may start in between. It
// names its tab, and leaves Changed alone.
func TestATabOpens(t *testing.T) {
	t.Parallel()

	j := &Job{is: Facts{State: Working, Block: "old"}}
	start := time.Now()

	j.Opens()

	if is := j.Facts(); is.Block != "" || !is.Starts || is.Changed.Before(start) {
		t.Errorf("as its tab is about to open, the job is\n%+v, want no tab, a session that starts, and a change now", is)
	}

	j.is.Changed = time.Time{}
	j.SessionStarted("s1", "new", false)

	if is := j.Facts(); is.Block != "new" || is.Starts || !is.Changed.IsZero() {
		t.Errorf("once its session started, the job is\n%+v, want its tab, and no change now", is)
	}

	j.Opened("new")

	if is := j.Facts(); is.Block != "new" || is.Changed.Before(start) {
		t.Errorf("once its tab is open, the job is\n%+v, want its tab, and a change now", is)
	}
}

// TestAllReportsStay checks that each line on a job holds all that its session reported of the work, also where kiln sent
// that back, and how much of it the developer had as the work last waited. What is reported of later work is apart.
func TestAllReportsStay(t *testing.T) {
	t.Parallel()

	refused := func(j *Job) {
		j.ReportedEarly("early")
		j.Decide(Verdict{Note: "the gate failed", Tell: "repair it", Said: "built"}, "c1", j.is.Prompts, false, 3)
	}
	ends := func(j *Job, said string, v Verdict) {
		j.TurnEnded("c2", said, j.is.Prompts)
		j.Decide(v, "c2", j.is.Prompts, true, 3)
	}
	lands := func(j *Job, said string) { ends(j, said, Verdict{Landed: "main1", Took: "c2"}) }
	waits := func(j *Job, said string) { ends(j, said, Verdict{Note: "see it", Held: &Change{}}) }
	told := func(j *Job) { j.Told(true, "c2") }
	asks := func(j *Job) { j.Decide(Verdict{Said: "which?"}, "c2", j.is.Prompts, false, 3) }

	for name, c := range map[string]struct {
		does func(*Job)
		want Reported // in the last line of the log
		note string
	}{
		"it lands": {func(j *Job) { refused(j); lands(j, "repaired") },
			Reported{Reports: []string{"early", "built", "repaired"}}, ""},
		"it waits": {func(j *Job) { refused(j); waits(j, "repaired") },
			Reported{Reports: []string{"early", "built", "repaired"}}, "see it"},
		"it waits again": {func(j *Job) { refused(j); waits(j, "repaired"); told(j); waits(j, "renamed") },
			Reported{Reports: []string{"early", "built", "repaired", "renamed"}, Known: 3}, "see it"},
		"it waits again, and nobody spoke": {func(j *Job) { refused(j); waits(j, "repaired"); waits(j, "renamed") },
			Reported{Reports: []string{"early", "built", "repaired", "renamed"}, Known: 3}, "see it"},
		"it says the same of more work": {func(j *Job) { waits(j, "done"); told(j); waits(j, "done") },
			Reported{Reports: []string{"done", "done"}, Known: 1}, "see it"},
		"it gets stuck": {func(j *Job) { refused(j); j.getStuck("its session was closed") },
			Reported{Reports: []string{"early", "built"}}, "its session was closed"},
		"more lands": {func(j *Job) { refused(j); lands(j, "repaired"); told(j); lands(j, "more") },
			Reported{Reports: []string{"more"}}, ""},
		"more lands, and nobody spoke": {func(j *Job) { refused(j); lands(j, "repaired"); lands(j, "more") },
			Reported{Reports: []string{"more"}}, ""},
		"more is refused, and nobody spoke": {func(j *Job) { lands(j, "first"); refused(j); lands(j, "repaired") },
			Reported{Reports: []string{"built", "repaired"}}, ""},
		"it was not needed": {func(j *Job) { refused(j); j.NothingToLand("no need"); j.StaysOver("I am done") },
			Reported{Reports: []string{"early", "built", "no need", "I am done"}}, ""},
		"it was taken back": {func(j *Job) { refused(j); asks(j) },
			Reported{Reports: []string{"early", "built", "which?"}}, ""},
		"other work lands after that": {func(j *Job) { refused(j); asks(j); told(j); lands(j, "other") },
			Reported{Reports: []string{"other"}}, ""},
		"it is dropped": {func(j *Job) { refused(j); j.Drop() },
			Reported{Reports: []string{"early", "built"}}, "the gate failed"},
		"it lands as the developer says more": {
			func(j *Job) {
				refused(j)
				j.TurnEnded("c2", "repaired", j.is.Prompts)
				told(j)
				j.Decide(Verdict{Landed: "main1", Took: "c2"}, "c2", 0, true, 3)
			}, Reported{Reports: []string{"early", "built", "repaired"}}, ""},
		"it lands once accepted": {
			func(j *Job) {
				waits(j, "built")

				if err := j.Accept(); err != nil {
					t.Error(err)
				}

				j.Decide(Verdict{Landed: "main1"}, j.is.Work, j.is.Prompts, true, 3)
			}, Reported{Reports: []string{"built"}, Known: 1}, ""},
	} {
		j := New(Task{ID: "tax"}, nil)
		c.does(j)

		l := j.lines[len(j.lines)-1]
		if !reflect.DeepEqual(l.Reported, c.want) || l.Note != c.note {
			t.Errorf("%s: the log says %q, and tells of %+v, want %q and %+v", name, l.Note, l.Reported, c.note, c.want)
		}
	}
}

// TestFactsShareNothing checks that whoever changes the facts of a job changes no job, however deep they reach.
func TestFactsShareNothing(t *testing.T) {
	t.Parallel()

	made := func() Facts {
		return Facts{Read: map[string]string{"a.md": "1"}, Had: []string{"0"}, Commits: []string{"m1"},
			Reviews: map[string]*Review{"look": {Until: "c1"}}, Unheard: map[string]*Review{"a1": {Until: "c1"}},
			Held: &Change{Files: []string{"a.go"}, Gone: []string{"b.go"}}, Accepted: &Change{Files: []string{"a.go"}},
			Unsaid: &Unsaid{Read: map[string]string{"a.md": "2"}}}
	}
	j := &Job{is: made()}

	f := j.Facts()
	f.Read["a.md"], f.Had[0], f.Commits[0], f.Unsaid.Read["a.md"] = "x", "x", "x", "x"
	f.Reviews["look"].Until, f.Reviews["read"], f.Unheard["a1"].Until, f.Unheard["a2"] = "x", nil, "x", nil
	f.Held.Files[0], f.Held.Gone[0], f.Accepted.Files[0], f.Accepted.Sum = "x", "x", "x", "x"

	if !reflect.DeepEqual(j.is, made()) {
		t.Errorf("the job is\n%+v, want it as it was\n%+v", j.is, made())
	}
}

// TestNeeds checks whom a job waits for. What its tab says counts only while the job is at work or lands, and a landing
// goes on without a session that stopped.
func TestNeeds(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		state     State
		lands     string
		tab, want string
	}{
		{Working, "", "", ""},
		{Working, "", Permission, Permission},
		{Working, "", Stopped, Stopped},
		{Working, "c1", Stopped, ""},
		{Working, "c1", Permission, Permission},
		{Stuck, "c1", string(Asks), string(Asks)}, // the landing may yet get it out of there
		{Stuck, "", Permission, string(Stuck)},
		{Ready, "", Stopped, string(Ready)},
		{Landed, "", Permission, ""},
		{Done, "", string(Asks), ""},
	} {
		if got := (Facts{State: c.state, Lands: c.lands}).Needs(c.tab); got != c.want {
			t.Errorf("a job that is %s, lands %q and has a tab that says %q needs the developer for %q, want %q", c.state,
				c.lands, c.tab, got, c.want)
		}
	}
}

// TestRules checks what becomes of a job's accept, its landing and its review with each thing that happens to it. Each
// case names all that changes. The rest has to stay as it was.
func TestRules(t *testing.T) {
	t.Parallel()

	change := func(sum string) *Change { return &Change{Files: []string{sum}, Sum: sum} }
	refusal := Verdict{Note: "it conflicts", Tell: "rebase", Read: map[string]string{"a.md": "2"}}
	landed := Verdict{Landed: "main1", Took: "c1", Commits: []string{"m1"}, Root: "r1", Said: "built"}
	told := "it conflicts map[a.md:2] at c1"
	unsaid := func(j *Facts) {
		j.Unsaid = &Unsaid{Note: "it conflicts", Tell: "rebase", Read: map[string]string{"a.md": "2"}, Work: "c1"}
	}
	landing := func(j *Facts) { j.Accepted, j.Lands = change("sum"), "c1" }
	waits := func(j *Facts) { j.State = Ready }
	stuck := func(j *Facts) { j.State = Stuck }
	decided := func(v Verdict, prompts int, lands bool, tell string) func(*testing.T, *Job) {
		return func(t *testing.T, j *Job) {
			if got := j.Decide(v, "c1", prompts, lands, 3); got != tell {
				t.Errorf("the session is told %q, want %q", got, tell)
			}
		}
	}

	spoke := func(person bool) func(*testing.T, *Job) {
		return func(_ *testing.T, j *Job) { j.Told(person, "c3") }
	}

	anew := func(j *Facts) { j.Rounds, j.Told, j.Reopened = 0, "", 0 }

	// reviews are those of a project that asks for two.
	reviews := func(until string) map[string]*Review {
		return map[string]*Review{"look": {Skill: "look", Until: until}, "read": {Skill: "read", Until: until}}
	}
	again := ReviewStart{Review: "look", Head: "c2", At: time.Unix(1, 0)}
	lacksLook := func(j *Facts) { delete(j.Reviews, "look") }
	asked := func(j *Facts) { anew(j); j.Reviews = reviews("c3") }

	ended := func(j *Facts) { j.Accepted, j.Lands = nil, "" }
	moved := func(j *Facts, s State, note string) { j.State, j.Note, j.Accepted = s, note, nil }
	for name, c := range map[string]struct {
		is   func(*Facts) // what sets the job apart from one at work, with its reviews, a held change and an accept
		does func(*testing.T, *Job)
		want func(*Facts)
		logs string
	}{
		"an accept lands what waits, and has kiln count anew": {
			waits,
			func(t *testing.T, j *Job) {
				if err := j.Accept(); err != nil {
					t.Error(err)
				}
			},
			func(j *Facts) { moved(j, Working, ""); anew(j); j.Accepted, j.Lands = change("held"), "c1" }, "working",
		},
		"only work that waits can be accepted": {
			nil,
			func(t *testing.T, j *Job) {
				if j.Accept() == nil {
					t.Error("the accept counts")
				}
			}, nil, "",
		},

		"a person's words end an accept and its landing, and say so": {
			landing, spoke(true), func(j *Facts) { ended(j); asked(j); j.Prompts, j.Note = 2, SaidMore }, "refused",
		},
		"a person's words end a landing that needed no accept": {
			func(j *Facts) { ended(j); j.Lands = "c1" }, spoke(true), func(j *Facts) { ended(j); asked(j); j.Prompts = 2 }, "",
		},
		"a person's words end an accept while the session repairs the work, and leave nothing to say of that": {
			unsaid, spoke(true), func(j *Facts) { ended(j); asked(j); j.Prompts, j.Unsaid = 2, nil }, "",
		},
		"a person's words put a job back to work": {
			stuck, spoke(true), func(j *Facts) { moved(j, Working, ""); asked(j); j.Prompts = 2 }, "working",
		},
		"kiln's words end neither an accept nor a landing": {landing, spoke(false), func(j *Facts) { j.Prompts = 2 }, ""},
		"kiln's words put a job back to work, with no accept": {
			stuck, spoke(false), func(j *Facts) { moved(j, Working, ""); j.Prompts = 2 }, "working",
		},

		"kiln's words that put a job back to work leave its landing": {
			func(j *Facts) { stuck(j); j.Lands = "c1" }, spoke(false),
			func(j *Facts) { moved(j, Working, ""); j.Prompts = 2 }, "working",
		},

		"a turn that ends with work begins its landing, and an accept lasts": {
			nil, func(_ *testing.T, j *Job) { j.TurnEnded("c2", "built", 1) },
			func(j *Facts) { j.Lands = "c2" }, "",
		},
		"words that came just as a turn ended keep its work from landing": {
			landing, func(_ *testing.T, j *Job) { j.TurnEnded("c2", "built", 0) },
			func(j *Facts) { j.Lands = "" }, "",
		},

		"work that passes goes on landing": {
			landing,
			func(t *testing.T, j *Job) {
				if !j.Passed(Pass{Base: "m", Work: "c1", Moved: "x", Passed: "y"}) {
					t.Error("the landing does not go on")
				}
			},
			func(j *Facts) { j.Base, j.Work, j.Moved, j.Passed = "m", "c1", "x", "y" }, "",
		},
		"work that passes does not land once it was called off": {
			nil,
			func(t *testing.T, j *Job) {
				if j.Passed(Pass{Work: "c1", Passed: "y"}) {
					t.Error("the landing goes on")
				}
			}, nil, "",
		},

		"a landing ends the accept and the reviews": {
			landing, decided(landed, 1, true, ""),
			func(j *Facts) {
				moved(j, Landed, "")
				j.Lands, j.Held, j.Reviews = "", nil, nil
				j.Landed, j.Took, j.Root, j.Commits = "main1", "c1", "r1", []string{"m1"}
			}, "landed",
		},
		"work that lands just as a person speaks leaves the job at work, and owes a review": {
			ended, decided(landed, 1, true, ""),
			func(j *Facts) {
				j.Note, j.Held, j.Reviews = "", nil, nil
				j.Landed, j.Took, j.Root, j.Commits = "main1", "c1", "r1", []string{"m1"}
			}, "landed",
		},
		"work that lands as kiln's own words arrive leaves the job at work": {
			landing, decided(landed, 0, true, ""),
			func(j *Facts) {
				ended(j)
				j.Held, j.Reviews = nil, nil
				j.Landed, j.Took, j.Root, j.Commits = "main1", "c1", "r1", []string{"m1"}
			}, "",
		},
		"work that lands late leaves alone what the developer accepted since": {
			func(j *Facts) { j.Lands = "c2" }, decided(landed, 1, true, ""),
			func(j *Facts) {
				j.Note, j.Held, j.Reviews = "", nil, nil
				j.Landed, j.Took, j.Root, j.Commits = "main1", "c1", "r1", []string{"m1"}
			}, "landed",
		},
		"work that is found on main adds nothing to the log, and the landing goes on": {
			func(j *Facts) {
				landing(j)
				j.OnMain = OnMain{Landed: "main0", Took: "c0", Root: "r0", Commits: []string{"m0"}, Settled: "s0"}
			},
			func(t *testing.T, j *Job) {
				if !j.WasOnMain(OnMain{Landed: "main1", Took: "c1", Commits: []string{"m1"}}, "c1") {
					t.Error("the landing does not go on")
				}
			},
			func(j *Facts) { j.Landed, j.Took, j.Commits = "main1", "c1", []string{"m0", "m1"} }, "",
		},
		"work that is found on main changes nothing once the landing was called off": {
			nil,
			func(t *testing.T, j *Job) {
				if j.WasOnMain(OnMain{Landed: "main1", Took: "c0"}, "c1") {
					t.Error("the landing goes on")
				}
			}, nil, "",
		},
		"nothing comes of a verdict on work that was called off": {nil, decided(refusal, 1, true, ""), nil, ""},

		"a refusal ends the landing, and the accept lasts while the session repairs the work": {
			landing, decided(refusal, 1, true, "rebase"),
			func(j *Facts) {
				unsaid(j)
				j.Lands, j.Note = "", "it conflicts"
			}, "refused",
		},
		"a refusal puts a job back to work, with no accept": {
			stuck, decided(refusal, 1, false, "rebase"),
			func(j *Facts) {
				moved(j, Working, "it conflicts")
				unsaid(j)
			}, "working refused",
		},
		"a refusal counts once the session heard it, which then has the versions to read": {
			unsaid, func(_ *testing.T, j *Job) { j.Heard("rebase") },
			func(j *Facts) {
				j.Unsaid, j.Rounds, j.Told = nil, 3, told
				j.Read, j.Had, j.Reviews = map[string]string{"a.md": "2"}, []string{""}, reviews("c1")
			}, "",
		},
		"a session that was only reminded has yet to hear why its work was refused": {
			unsaid, func(_ *testing.T, j *Job) { j.Heard("your server still runs") }, unsaid, "",
		},
		"a session is told the same of the same work once": {
			func(j *Facts) { landing(j); j.Told = told }, decided(refusal, 1, true, ""),
			func(j *Facts) { ended(j); moved(j, Stuck, "it conflicts") }, "stuck",
		},
		"a job that was refused too often gets stuck, and its accept ends": {
			func(j *Facts) { landing(j); j.Rounds = 3 }, decided(refusal, 1, true, ""),
			func(j *Facts) { ended(j); moved(j, Stuck, "it conflicts") }, "stuck",
		},
		"work that the developer has to see waits for another accept, with its review": {
			landing, decided(Verdict{Note: "see it", Held: change("new")}, 1, true, ""),
			func(j *Facts) { ended(j); moved(j, Ready, "see it"); j.Held = change("new") }, "ready",
		},
		"work with nothing to see that main refuses waits for an accept too": {
			landing, decided(Verdict{Note: "main has changes", Held: &Change{}}, 1, true, ""),
			func(j *Facts) { ended(j); moved(j, Ready, "main has changes"); j.Held = &Change{} }, "ready",
		},
		"a turn with nothing to land ends the accept and the review": {
			landing, decided(Verdict{Said: "which?"}, 1, false, ""),
			func(j *Facts) { ended(j); moved(j, Asks, ""); j.Held, j.Reviews = nil, nil }, "asks",
		},
		"a verdict ends the accept also where the session was told more": {
			nil, decided(Verdict{}, 0, false, ""),
			func(j *Facts) { ended(j); j.Held, j.Reviews = nil, nil }, "",
		},

		"what a session says after it had nothing to land stands with why": {
			func(j *Facts) { j.State = Done }, func(_ *testing.T, j *Job) { j.StaysOver("I looked twice") },
			nil, "done",
		},

		"a session that cannot be told leaves its job stuck, with no accept": {
			unsaid, func(_ *testing.T, j *Job) { j.NotTold("rebase", "rex fails") },
			func(j *Facts) { moved(j, Stuck, "rex fails"); j.Unsaid = nil }, "stuck",
		},
		"a session that cannot be told is at work on what a person said meanwhile": {
			nil, func(_ *testing.T, j *Job) { j.NotTold("rebase", "rex fails") }, nil, "",
		},
		"a landing goes on though the session could not be told": {
			func(j *Facts) { landing(j); unsaid(j) }, func(_ *testing.T, j *Job) { j.NotTold("rebase", "rex fails") },
			func(j *Facts) { j.Unsaid = nil }, "",
		},
		"a job whose session is closed gets stuck, with no accept": {
			nil, func(_ *testing.T, j *Job) { j.Closed() },
			func(j *Facts) { moved(j, Stuck, "its session was closed") }, "stuck",
		},
		"kiln goes on with a job whose session is closed before it heard why its work was refused": {
			unsaid, func(_ *testing.T, j *Job) { j.Closed() }, nil, "",
		},
		"a landing goes on though the session is closed": {
			landing, func(_ *testing.T, j *Job) { j.Closed() }, nil, "",
		},
		"a job that waits goes on waiting though its session is closed": {
			waits, func(_ *testing.T, j *Job) { j.Closed() }, nil, "",
		},
		"a job whose session does not start gets stuck, with no accept": {
			func(j *Facts) { j.Starts = true },
			func(_ *testing.T, j *Job) { j.Died("no trust", "broke off") },
			func(j *Facts) { moved(j, Stuck, "no trust") }, "stuck",
		},
		"a job whose tab breaks off as its session is cleared stays at work": {
			func(j *Facts) { j.Session = "s1" },
			func(_ *testing.T, j *Job) { j.Left(); j.Died("no trust", "broke off") },
			func(j *Facts) { j.Session, j.Note = "", "broke off" }, "",
		},
		"a landing goes on though no session starts": {
			func(j *Facts) { landing(j); j.Starts = true },
			func(_ *testing.T, j *Job) { j.Died("no trust", "broke off") },
			func(j *Facts) { j.Note = "broke off" }, "",
		},
		"a job whose session broke off stays at work, and its accept lasts": {
			nil, func(_ *testing.T, j *Job) { j.Died("no trust", "broke off") },
			func(j *Facts) { j.Note = "broke off" }, "",
		},
		"a job that waits goes on saying why though its session broke off": {
			waits, func(_ *testing.T, j *Job) { j.Died("no trust", "broke off") }, nil, "",
		},
		"a job whose turn broke off says why, and its landing goes on": {
			landing, func(_ *testing.T, j *Job) { j.BrokeOff("no network") }, func(j *Facts) { j.Note = "no network" }, "",
		},
		"an accept lasts while kiln opens the tab again": {
			nil, func(_ *testing.T, j *Job) { j.Reopened() }, func(j *Facts) { j.Reopened = 2 }, "",
		},
		"a job whose tab keeps closing gets stuck, with no accept": {
			func(j *Facts) { landing(j); j.Reopened = maxReopens },
			func(t *testing.T, j *Job) {
				if j.is.MayReopen() {
					t.Error("kiln opens the tab once more")
				}

				j.Reopened()
			},
			func(j *Facts) {
				moved(j, Stuck, "its tab closed 4 times. It said last:\n\nnote")
				j.Reopened = maxReopens + 1
			}, "stuck",
		},
		"a job that is over waits for the developer where it left work behind": {
			func(j *Facts) { j.State = Landed }, func(_ *testing.T, j *Job) { j.LeftWork("work is left") },
			func(j *Facts) { moved(j, Stuck, "work is left") }, "stuck",
		},
		"a job that went back to work meanwhile has left nothing behind": {
			nil, func(_ *testing.T, j *Job) { j.LeftWork("work is left") }, nil, "",
		},
		"a job with nothing to land is done, with no accept, and no review, also from one that still runs": {
			func(j *Facts) { j.Unheard = map[string]*Review{"a1": {}} },
			func(t *testing.T, j *Job) {
				if !j.NothingToLand("no bug") {
					t.Error("the job is not done")
				}
			},
			func(j *Facts) {
				moved(j, Done, "")
				j.Held, j.Reviews, j.Unheard = nil, nil, map[string]*Review{"a1": nil}
			}, "done",
		},
		"a job whose work is landing is not done": {
			landing,
			func(t *testing.T, j *Job) {
				if j.NothingToLand("no bug") {
					t.Error("the job is done")
				}
			}, nil, "",
		},

		"a drop ends all that was to come of a job": {
			func(j *Facts) { landing(j); unsaid(j) }, func(_ *testing.T, j *Job) { j.Drop() },
			func(j *Facts) { ended(j); anew(j); j.State, j.Held, j.Reviews, j.Unsaid = Dropped, nil, nil, nil }, "dropped",
		},
		"a job that was dropped stays so, whatever its session and a landing still say": {
			func(j *Facts) { *j = Facts{State: Dropped} },
			func(t *testing.T, j *Job) {
				j.Told(true, "c1")
				j.TurnEnded("c1", "", 1)
				j.Died("no trust", "")
				j.LeftWork("work is left")

				if tell := j.Decide(refusal, "c1", 1, false, 3); j.Drop() || tell != "" {
					t.Errorf("it is dropped once more, or its session is told %q", tell)
				}
			}, func(j *Facts) { j.Prompts = 1 }, "",
		},

		"an accept frees just the change that was accepted": {
			nil,
			func(t *testing.T, j *Job) {
				if !j.is.MayLand(*change("sum"), false) || j.is.MayLand(*change("new"), false) || j.is.MayLand(Change{}, false) ||
					j.is.MayLand(Change{Files: []string{"sum"}, Sum: "sum", Gone: []string{"b.go"}}, false) {
					t.Error("another change lands than the one accepted, or not that one")
				}
			}, nil, "",
		},
		"with no accept, only work with nothing to see lands": {
			func(j *Facts) { j.Accepted = nil },
			func(t *testing.T, j *Job) {
				if !j.is.MayLand(Change{}, false) || j.is.MayLand(*change("new"), false) {
					t.Error("work lands that the developer wants to see, or other work does not")
				}
			}, nil, "",
		},
		"accepted work that main moved under brings no other file to see": {
			nil,
			func(t *testing.T, j *Job) {
				if !j.is.MayLand(Change{Files: []string{"sum"}, Sum: "new"}, true) || !j.is.MayLand(Change{}, true) ||
					j.is.MayLand(*change("new"), true) {
					t.Error("the accept ends with a rebase, or covers a file that the developer never saw")
				}
			}, nil, "",
		},
		"an accept of work with nothing to see is one too": {
			func(j *Facts) { waits(j); j.Held = &Change{} },
			func(t *testing.T, j *Job) {
				if err := j.Accept(); err != nil || j.is.Accepted == nil || j.is.MayLand(*change("new"), false) {
					t.Errorf("the accept does not count, or covers more than it did (%v)", err)
				}
			},
			func(j *Facts) { moved(j, Working, ""); anew(j); j.Accepted, j.Lands = &Change{}, "c1" }, "working",
		},
		"an accept covers the change as it is once it was cleared": {
			landing, func(_ *testing.T, j *Job) { j.is.Accepted = j.is.AcceptCovers(*change("new")) },
			func(j *Facts) { j.Accepted = change("new") }, "",
		},

		"a review counts beside the others once the session ran it": {
			lacksLook, func(_ *testing.T, j *Job) { j.RanSkill("", &Review{Skill: "look"}) },
			func(j *Facts) { j.Reviews = reviews("") }, "",
		},
		"another skill is no review, and takes none back": {
			nil, func(_ *testing.T, j *Job) { j.RanSkill("", nil) }, nil, "",
		},
		"a review in the background does not count yet": {
			lacksLook, func(_ *testing.T, j *Job) { j.RanSkill("a1", &Review{}) },
			func(j *Facts) { j.Unheard = map[string]*Review{"a1": {}} }, "",
		},
		"a review in the background counts once the session hears that it completed": {
			func(j *Facts) { lacksLook(j); j.Unheard = map[string]*Review{"a1": {Skill: "look"}, "a2": {}} },
			func(_ *testing.T, j *Job) { j.HeardBack("a1", true) },
			func(j *Facts) { j.Reviews, j.Unheard = reviews(""), map[string]*Review{"a2": {}} }, "",
		},
		"a review that ran again saw what is committed since": {
			func(j *Facts) { j.Unheard = map[string]*Review{"a1": {Skill: "look", ReviewStart: again}} },
			func(_ *testing.T, j *Job) { j.HeardBack("a1", true) },
			func(j *Facts) { j.Reviews["look"].ReviewStart, j.Unheard = again, map[string]*Review{} }, "",
		},
		"an agent that completed is no review": {
			func(j *Facts) { lacksLook(j); j.Unheard = map[string]*Review{"a2": nil} },
			func(_ *testing.T, j *Job) { j.HeardBack("a2", true) },
			func(j *Facts) { j.Unheard = map[string]*Review{} }, "",
		},
		"a review that was stopped does not count": {
			func(j *Facts) { lacksLook(j); j.Unheard = map[string]*Review{"a1": {Skill: "look"}} },
			func(_ *testing.T, j *Job) { j.HeardBack("a1", false) },
			func(j *Facts) { j.Unheard = map[string]*Review{} }, "",
		},
		"a session that starts hears of no review from before": {
			func(j *Facts) { j.Starts, j.Unheard = true, map[string]*Review{"a1": {}} },
			func(_ *testing.T, j *Job) { j.SessionStarted("s2", "", false) },
			func(j *Facts) { j.Starts, j.Unheard, j.Session = false, nil, "s2" }, "",
		},
		"a session that is compacted still hears of its review": {
			func(j *Facts) { j.Session, j.Unheard = "s1", map[string]*Review{"a1": {}} },
			func(_ *testing.T, j *Job) { j.SessionStarted("s1", "", true) }, nil, "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Reviewed and with an accept, as while the session repairs what the developer accepted.
			made := func() *Facts {
				j := &Facts{ID: "tax", State: Working, Note: "note", Reports: []string{"said"}, Prompts: 1, Reviews: reviews(""), Rounds: 2,
					Told: "told", Reopened: 1, Work: "c1", Held: change("held"), Accepted: change("sum")}
				if c.is != nil {
					c.is(j)
				}

				return j
			}

			got, want := &Job{is: *made()}, made()
			if c.want != nil {
				c.want(want)
			}

			c.does(t, got)

			// What the session reported is in the log, or still to come there.
			told := got.is.Reports
			for _, l := range got.lines {
				told = append(told, l.Reports...)
			}

			if is := made(); !is.Over() && is.State != Asks && len(is.Reports) > 0 && !slices.Contains(told, "said") {
				t.Errorf("the report is gone, and only this is left: %q", told)
			}

			// TestAllReportsStay checks what becomes of the reports.
			got.is.Changed, got.is.Reported, got.is.Saw, want.Reported = time.Time{}, Reported{}, nil, Reported{}
			if !reflect.DeepEqual(got.is, *want) {
				t.Errorf("the job is\n%+v, want\n%+v", got.is, *want)
			}

			var logs []string
			for _, e := range got.lines {
				logs = append(logs, e.What)
			}

			if got := strings.Join(logs, " "); got != c.logs {
				t.Errorf("the log says %q, want %q", got, c.logs)
			}
		})
	}
}
