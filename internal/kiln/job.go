package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/rex"
)

const (
	specs = ".kiln/specs"
	// work holds each job's worktree. It lies in the repository, since Claude Code trusts what the developer trusted.
	work = ".kiln/work"
	// reports holds a file for each bug that somebody filed.
	reports = "bugs"
	// reopens is how often kiln goes on with a session whose tab closed before it waits for the developer.
	reopens = 3
	// settles is how long a landed job's tab stays open, for whoever is reading it. A job that is just starting has no
	// tab for a moment either.
	settles = time.Minute
	// voice starts each message that kiln itself writes to a session. All others are a person's words, so it is nothing
	// that a person would type, as they may "kiln: do not land this".
	voice  = "This is kiln, and not the developer: "
	cutOff = voice + "You were cut off. Go on from where you stopped."
	// submits is the choice of a question's last step that sends off the answers.
	submits = "Submit answers"
	// saidMore is why accepted work did not land, until the session ends its turn.
	saidMore = "you told its session more, so what you accepted did not land"
)

// drawn is the most that Claude Code may take to show what a key or a paste did. A test shortens it.
var drawn = time.Second

// ruler matches the line across the whole tab that Claude Code draws above a question, and below it around the input.
// Rules within a question are indented. inputTop matches the one above the input, which may also hold how many lines
// are scrolled out of it, and the name of the session. That one stays on the screen below a question too.
var (
	ruler    = regexp.MustCompile(`(?m)^[─▔]{10,}$`)
	inputTop = regexp.MustCompile(`^(?:─{10,}|─{3,} .* ─+)$`)
)

// suggested matches what Claude Code itself suggests in an input that is empty, which it draws dim. scrolled matches
// the line above an input that shows only the end of its text, and folded what stands there for a long paste.
var (
	suggested = regexp.MustCompile(`\x1b\[2m[^\n]*?\x1b\[0m`)
	scrolled  = regexp.MustCompile(`^─{3,} ↑ \d+ more `)
	folded    = regexp.MustCompile(`\[Pasted text #\d+`)
)

// mark matches a line that Claude Code marks, as the choice of a question that a return would take. choice matches what
// stands between the mark and the text of a numbered answer.
var (
	mark   = regexp.MustCompile(`(?m)^[ \t]*❯`)
	choice = regexp.MustCompile(`^ \d+\. (?:\[.\] )?`)
)

// next matches the line that goes on from a part with several choices, where a return would take it.
var next = regexp.MustCompile(`(?m)^ *❯ +Next$`)

// report matches the path of a report.
var report = regexp.MustCompile(`^` + reports + `/[^/\n]+\.md$`)

// firstChoice matches the first of a question's numbered answers.
var firstChoice = regexp.MustCompile(`(?m)^[ ❯]*1\. `)

// submitStep matches the last step of a question in Claude Code, where the screen ends with it. One paragraph on the
// keys follows it, and the line with the name of a session that has one.
var submitStep = regexp.MustCompile(
	`^1\. Submit answers[ \t\r]*\n[ \t❯]*2\. Cancel[ \t\r]*\n[ \t\r]*\n(?:[ \t\r]*[^\s][^\n]*\n?)*` +
		`\s*(?:─{10,} .* ─+\s*)?$`)

var unsafe = regexp.MustCompile(`[^a-z0-9]+`)

// nameable matches the name of a monitor or a spec that git takes for a branch, since a job may have it for its ID.
var nameable = regexp.MustCompile(`^[\pL\pM\pN_-]+(\.[\pL\pM\pN_-]+)*$`)

// errUnread is why kiln does not delete a file that main holds in another version than the session read.
var errUnread = errors.New("its session has not read what main holds")

// field is where a session takes words: its input, or the marked choice of a question.
type field struct {
	text  string
	input bool
	cut   bool // whether text does not show all that the input holds
}

// first is what a session is told as its tab opens: the job, where the session never started, and otherwise words.
func (j *Job) first(words string) string {
	switch {
	case j.Session != "":
		return words
	case words == "" || words == cutOff:
		return j.Prompt
	}

	return j.Prompt + "\n\n" + words
}

// spoken notes that a person said something about a job. kiln may send its work back as often as at first, and what
// they accepted before no longer counts.
func (j *Job) spoken() { j.Rounds, j.Told, j.Reopened, j.Accepted = 0, "", 0, "" }

// Accept lands the work of a job that is [Ready], and ends the job. It covers the change as it was when the job began
// to wait, also where the session first has to repair the work. It ends once kiln stops for any other reason, or a
// person says more to the session. seen is the job as the developer saw it.
//
// A process of its own lands the work, so it lands also where Accept is cut off. Accept only waits for it, and says why
// the work did not land.
func (r *Repo) Accept(ctx context.Context, seen Job) error {
	// A second accept of the same job waits here until the first has ended the job.
	unlock, err := r.claim(ctx, accepting(seen.ID), "the accept of "+seen.ID)
	if err != nil {
		return err
	}

	defer unlock()

	var was Job
	err = r.update(ctx, func(b *book) error {
		if b.Jobs[seen.ID] == nil {
			return fmt.Errorf("%s is over, so there is nothing to accept", seen.ID)
		}

		kept, err := b.unchanged(seen)
		if err != nil {
			return err
		}

		if kept.State != Ready {
			return fmt.Errorf("%s is %s, so there is nothing to accept", kept.ID, kept.State)
		}

		kept.spoken()
		kept.Accepted, kept.Lands = kept.Held, kept.Work
		b.to(kept, Working, "", kept.Said)
		was = *kept
		return nil
	})
	if err != nil {
		return err
	}

	var tried time.Time
	for ; ; time.Sleep(50 * time.Millisecond) {
		b, err := r.read()
		if err != nil {
			return err
		}

		// Until the kiln at it lets go, the session may still have to hear of it.
		if over, err := r.arrived(b.Jobs[was.ID], &was); over || err != nil {
			if err == nil && b.Jobs[was.ID] != nil {
				err = r.settle(ctx, was.ID)
			}

			return err
		}

		if time.Since(tried) > time.Second {
			tried = time.Now()
			if err := r.resume(b); err != nil {
				return err
			}
		}

		if ctx.Err() != nil {
			return fmt.Errorf("%s goes on landing without this: %w", was.ID, ctx.Err())
		}
	}
}

// Build starts a session on a spec. To build a spec is to approve it, so Build first commits what the main checkout
// holds of it. Where the spec has a job already, the session of that one hears that the spec changed.
func (r *Repo) Build(ctx context.Context, spec string) (*Job, error) {
	file := path.Join(specs, spec+".md")
	if err := named(spec); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}

	if err := r.approve(ctx, spec, file); err != nil {
		return nil, err
	}

	now, err := r.version(ctx, trunkRef, file)
	if err != nil {
		return nil, err
	}

	if now == "" {
		return nil, fmt.Errorf("neither main nor its checkout holds %s", file)
	}

	b, err := r.read()
	if err != nil {
		return nil, err
	}

	if j := b.Jobs[spec]; j != nil && j.Spec && j.Read[file] != now {
		if err := r.Say(ctx, spec, reread(r.rebase(ctx, j, ref(spec)), file)); err != nil {
			return j, fmt.Errorf("main holds the changed spec, and its session has not heard of it: %w", err)
		}

		return j, r.update(ctx, func(b *book) error {
			j, err := b.job(spec)
			if err == nil {
				j.Read[file] = now
			}

			return err
		})
	}

	return r.start(ctx, Job{ID: spec, From: spec, Spec: true, Agent: "kiln:builder",
		Prompt: "Build the spec " + file + "."}, true)
}

// Done records that the job's session found nothing to land, and why.
//
// It refuses while the worktree holds work, which would be lost. A report that needs no fix goes from main, and Done
// refuses once where the session has not read what main holds of it. The monitor leaves all else that its check found
// alone, as after [Repo.Drop], or it would start a session on it at each look.
func (r *Repo) Done(ctx context.Context, id, why string) error {
	b, err := r.read()
	if err != nil {
		return err
	}

	j, err := b.job(id)
	if err != nil {
		return err
	}

	left, ahead, err := r.unlanded(ctx, j)
	if err != nil {
		return err
	}

	if left+ahead != "" || j.Lands != "" {
		return errors.New("this worktree holds work to land. Commit it, and end your turn")
	}

	if j.Source() != "" && !j.Spec {
		unlock, err := r.claim(ctx, "land.lock", "the landing of "+j.ID)
		if err != nil {
			return err
		}

		why := "docs(bugs): delete a report that needs no fix\n\n" + why
		read, err := r.discard(ctx, j.Source(), j.Read[j.Source()], why)
		unlock()
		if errors.Is(err, errUnread) {
			return errors.Join(errors.New(reread("git rebase main", j.Source())), r.update(ctx, func(b *book) error {
				j, err := b.job(id)
				if err == nil {
					j.Read[j.Source()] = read
				}

				return err
			}))
		}

		if err != nil {
			return err
		}
	}

	return r.update(ctx, func(b *book) error {
		j, err := b.job(id)
		if err != nil {
			return err
		}

		b.leave(j)
		b.to(j, Done, "", why)
		return nil
	})
}

// Drop closes a job's tab, and deletes its work. seen is the job as the developer saw it. A monitor then leaves what
// its check found alone, for as long as the check goes on finding it.
func (r *Repo) Drop(ctx context.Context, seen Job) error {
	b, err := r.read()
	if err != nil {
		return err
	}

	if _, err := b.unchanged(seen); err != nil {
		return err
	}

	return r.end(ctx, seen.ID, Dropped)
}

// Focus shows the tab of a job, and opens it again if it was closed. id may be a session's tab too.
func (r *Repo) Focus(ctx context.Context, id string) error {
	if rex.IsBlock(id) {
		return rex.Focus(ctx, id)
	}

	b, err := r.read()
	if err != nil {
		return err
	}

	j, err := b.job(id)
	if err != nil {
		return err
	}

	here, err := rex.Here(ctx, j.Block)
	if err != nil {
		return err
	}

	if !here {
		prompt := ""
		if j.State == Working && j.Lands == "" {
			prompt = cutOff
		}

		if err := r.open(ctx, j, prompt); err != nil {
			return err
		}
	}

	return rex.Focus(ctx, j.Block)
}

// Job returns a job as it is now.
func (r *Repo) Job(id string) (Job, error) {
	b, err := r.read()
	if err != nil {
		return Job{}, err
	}

	j, err := b.job(id)
	if err != nil {
		return Job{}, err
	}

	return *j, nil
}

// Press presses a key in a session's tab, such as "2" for the second answer to a question. It returns once the tab
// shows what the key did.
//
// asked is what the session asked when the developer chose the key, and saw is what [Repo.Screen] returned then. The
// key must not answer anything else that the session asks by now. Its status says so before its screen does, but does
// not tell two parts of a question apart. So both have to be as they were.
func (r *Repo) Press(ctx context.Context, block, key string, asked rex.Status, saw string) error {
	p, err := r.claude(ctx, block)
	if err != nil {
		return err
	}

	screen, err := r.rex.Screen(ctx, block)
	if err != nil {
		return err
	}

	shown := Question(saw)
	if p.State != rex.Blocked || !p.Same(asked) || shown == "" || Question(screen) != shown {
		return errors.New("the session no longer asks what the board showed, so the key was not sent")
	}

	if err := rex.Key(ctx, block, key); err != nil {
		return err
	}

	r.moves(ctx, block, shown)
	return nil
}

// Say sends the developer's words to the session of a job, and opens its tab again if it was closed. id may be a
// session's tab too. A session that asks a question takes the words for the answer. Say fails where the session shows
// something that takes no words, such as a permission to give.
func (r *Repo) Say(ctx context.Context, id, words string) error {
	if strings.TrimSpace(words) == "" {
		return errors.New("there are no words to send") // return alone would pick a choice
	}

	if rex.IsBlock(id) {
		return r.tell(ctx, id, words)
	}

	b, err := r.read()
	if err != nil {
		return err
	}

	j, err := b.job(id)
	if err != nil {
		return err
	}

	limit := 5 * drawn
	err = r.tell(ctx, j.Block, words)
	if errors.Is(err, rex.ErrGone) {
		limit = 20 * drawn // Claude Code has to start first
		err = r.open(ctx, j, words)
	}

	// The session's hook puts the job back to work. Until then, whoever looks would find that it still waits. No error
	// comes of that, since the words have arrived.
	for start := time.Now(); err == nil && j.State != Working && time.Since(start) < limit; {
		time.Sleep(50 * time.Millisecond)
		if now, err := r.Job(id); err != nil || now.Prompts != j.Prompts {
			break
		}
	}

	return err
}

// Settle ends each job that has been over for a minute: it closes the tab and deletes the worktree. A job whose
// worktree holds work after all waits for the developer. A landing that was cut off goes on. Once the last tab is
// closed, by whomever, the Rex session that kiln made for them goes too.
func (r *Repo) Settle(ctx context.Context) error {
	b, err := r.read()
	if err != nil {
		return err
	}

	var failed []error
	for id, j := range b.Jobs {
		if j.Over() && time.Since(j.Changed) > settles {
			failed = append(failed, r.settle(ctx, id))
		}
	}

	failed = append(failed, r.resume(b))
	if b.Place != "" {
		// The board settles before each look, and must not wait here while a job opens.
		unlock, err := tryLock(ctx, r.path("tabs.lock"))
		if err == nil && unlock != nil {
			err = r.vacate(ctx)
			unlock()
		}

		failed = append(failed, err)
	}

	return errors.Join(failed...)
}

// Tree is the job's worktree.
func (r *Repo) Tree(id string) string { return filepath.Join(r.Top, work, id) }

// answer presses return on a question, and returns once the tab shows what that did, or soon after.
func (r *Repo) answer(ctx context.Context, block string) error {
	screen, err := r.rex.Screen(ctx, block)
	if err != nil {
		return err
	}

	if err := rex.Key(ctx, block, "enter"); err != nil {
		return err
	}

	r.moves(ctx, block, Question(screen))
	return nil
}

// approve commits a spec as the main checkout holds it, unless main holds that.
func (r *Repo) approve(ctx context.Context, spec, file string) error {
	if _, err := os.Stat(filepath.Join(r.Top, file)); err != nil {
		return nil // main may hold it, while another branch is checked out
	}

	return patiently(ctx, func() error {
		left, err := gitNow(ctx, r.Top, "status", "--porcelain", "--untracked-files=all", "--", file)
		if err != nil || left == "" {
			return err
		}

		if on, err := gitNow(ctx, r.Top, "symbolic-ref", "--quiet", "HEAD"); err != nil || on != trunkRef {
			return fmt.Errorf("%s is not committed, and %s is not on main: commit the spec on main first", file, r.Top)
		}

		if _, err := gitNow(ctx, r.Top, "add", "--", file); err != nil {
			return err
		}

		// The path leaves out what else the developer has staged.
		_, err = gitNow(ctx, r.Top, "commit", "--quiet", "-m", "docs("+spec+"): approve the spec", "--", file)
		return err
	})
}

// arrived is whether a job that the developer accepted has landed. now is the job at the moment, or nil. The error says
// why its work did not land.
func (r *Repo) arrived(now, was *Job) (bool, error) {
	switch {
	case now == nil || !now.Started.Equal(was.Started) || now.State == Landed || now.Landed != was.Landed:
		return true, nil
	case now.lands(was.Lands):
		return false, nil
	case now.State != Working:
		return false, errors.New(cmp.Or(now.Note, fmt.Sprintf("%s did not land, and is %s now", now.ID, now.State)))
	case now.Accepted == "":
		return false, errors.New(saidMore)
	}

	if busy, err := r.busy(now.ID); err != nil || busy {
		return false, err // its session is yet to hear what is missing
	}

	return false, fmt.Errorf("the work no longer passes, so its session was told to see to it: %s", now.Note)
}

// checkout makes the worktree of a job on its branch, from main's tip, unless it is there.
func (r *Repo) checkout(ctx context.Context, id string) error {
	if r.has(id) {
		return nil
	}

	if err := r.clear(ctx, id); err != nil {
		return err
	}

	if err := r.hideWork(); err != nil {
		return err
	}

	at := trunkRef
	if _, err := git(ctx, r.Top, "rev-parse", "--verify", "--quiet", ref(id)); err == nil {
		at = ref(id) // the worktree was deleted, and its branch was not
	}

	_, err := git(ctx, r.Top, "worktree", "add", "--force", "-B", "kiln/"+id, r.Tree(id), at)
	return err
}

// claude returns what Claude Code says in a tab. Once it has ended there, a shell may be left, which would run what
// kiln types.
func (r *Repo) claude(ctx context.Context, block string) (rex.Program, error) {
	programs, err := r.rex.All(ctx)
	if err != nil {
		return rex.Program{}, err
	}

	at := slices.IndexFunc(programs, func(p rex.Program) bool { return p.Block == block })
	if at < 0 {
		return rex.Program{}, rex.ErrGone
	}

	if programs[at].App != rex.ClaudeCode {
		return rex.Program{}, errors.New("no Claude Code runs in that tab")
	}

	return programs[at], nil
}

// clear deletes the worktree of a job, or what is left of it, and has git forget it.
func (r *Repo) clear(ctx context.Context, id string) error {
	if err := remove(r.Tree(id)); err != nil {
		return err
	}

	list, err := git(ctx, r.Top, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}

	// git worktree prune would forget the developer's own worktrees too, where one is on a disk that is not there now.
	if slices.Contains(strings.Split(list, "\n"), "worktree "+r.Tree(id)) {
		_, err = git(ctx, r.Top, "worktree", "remove", "--force", "--force", r.Tree(id))
	}

	return err
}

// demand is [Repo.Say] for what a job has to do before its work can land. was is the job before kiln noted that. Where
// the session does not hear it, the board says so, and kiln has to say it anew.
func (r *Repo) demand(ctx context.Context, was *Job, words string) error {
	failed := r.Say(ctx, was.ID, voice+words)
	if failed == nil {
		return nil
	}

	return errors.Join(failed, r.update(context.WithoutCancel(ctx), func(b *book) error {
		j, err := b.job(was.ID)
		if err != nil {
			return err
		}

		j.Read, j.Told = was.Read, ""
		if j.State == Working && j.Lands == "" {
			b.to(j, Stuck, quoted("its session has to see to its work, and could not be told", failed)+
				"\n\nWhat it has to do:\n\n"+strings.TrimPrefix(words, voice), "")
		}

		return nil
	}))
}

// discard deletes a file from main, in a commit of its own that says why. Where main holds another version than read,
// it fails with errUnread, and returns that one. The caller holds land.lock.
func (r *Repo) discard(ctx context.Context, file, read, why string) (now string, err error) {
	for {
		tree, err := r.clean(ctx, gateID, trunkRef)
		if err != nil {
			return "", err
		}

		// What landWithout lands stands on this commit, so main cannot get another version meanwhile.
		tip, err := git(ctx, tree, "rev-parse", "HEAD")
		if err != nil {
			return "", err
		}

		now, err := r.version(ctx, tip, file)
		if err != nil || now == "" {
			return "", err // it is gone already, as where kiln was cut off here
		}

		if now != read {
			return now, errUnread
		}

		if landed, err := r.landWithout(ctx, tree, file, why); err != nil || landed {
			return "", err
		}
	}
}

// end closes a job's tab, deletes its worktree and its branch, and forgets the job.
func (r *Repo) end(ctx context.Context, id, what string) error {
	return patiently(ctx, func() error {
		unlock, err := lock(ctx, r.path("tabs.lock"))
		if err != nil {
			return err
		}

		defer unlock()
		return r.endLocked(ctx, id, what)
	})
}

// endLocked is end for a caller that holds tabs.lock. It does not wait for another git, since the board settles before
// each look. A later try goes on from where this one stopped.
func (r *Repo) endLocked(ctx context.Context, id, what string) error {
	b, err := r.read()
	if err != nil {
		return err
	}

	j, err := b.job(id)
	if err != nil {
		return err
	}

	// The developer may accept a job in its own tab. This process ends with that tab, so it closes last.
	own := j.Block != "" && j.Block == os.Getenv("KILN_BLOCK")
	if j.Block != "" && !own {
		if err := rex.Close(ctx, j.Block); err != nil {
			return err
		}
	}

	if err := r.clear(ctx, id); err != nil {
		return err
	}

	for _, name := range []string{ref(id), kept(id)} {
		// update-ref takes a branch that is gone already for deleted.
		if _, err := gitNow(ctx, r.Top, "update-ref", "-d", name); err != nil {
			return err
		}
	}

	for _, name := range []string{landing(id), accepting(id)} {
		if err := os.Remove(r.path(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	err = r.update(ctx, func(b *book) error {
		delete(b.Jobs, id)
		if what != "" {
			b.log(Event{What: what, Job: id, From: j.From, Note: j.Report()})
		}

		if what == Dropped {
			b.leave(j)
		}

		return nil
	})
	if err != nil {
		return err
	}

	if !own {
		return r.vacate(ctx)
	}

	// What is left to do once this tab is closed takes a process that outlives it.
	return errors.Join(r.soon(j), rex.Close(ctx, j.Block))
}

// has is whether the worktree of a job is there. A directory without .git is no worktree: git would take the checkout
// around it for one, which is the developer's.
func (r *Repo) has(id string) bool {
	_, err := os.Stat(filepath.Join(r.Tree(id), ".git"))
	return err == nil
}

// hideWork has git ignore the worktrees, with no change to the project's own .gitignore.
func (r *Repo) hideWork() error {
	dir := filepath.Join(r.Top, work)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o644)
}

// landWithout commits the end of a file in a worktree, and lands that unless main moved.
func (r *Repo) landWithout(ctx context.Context, tree, file, why string) (landed bool, err error) {
	if err := r.without(ctx, tree, file, why); err != nil {
		return false, err
	}

	head, err := git(ctx, tree, "rev-parse", "HEAD")
	if err != nil {
		return false, err
	}

	landed, refused, err := r.move(ctx, head)
	if refused != "" {
		return false, errors.New(refused)
	}

	return landed, err
}

// moves returns once a tab no longer shows a question, or soon after. The key that leads on from it has arrived by
// then, so a look that fails is no error.
func (r *Repo) moves(ctx context.Context, block, shown string) {
	for start := time.Now(); time.Since(start) < drawn; {
		time.Sleep(50 * time.Millisecond)
		if screen, err := r.rex.Screen(ctx, block); err != nil || Question(screen) != shown {
			return
		}
	}
}

// open opens a tab for a job, and starts its session there or goes on with it. Another kiln may have opened it since
// the caller looked. Then the session there gets the words.
func (r *Repo) open(ctx context.Context, j *Job, words string) error {
	c, err := r.Config(ctx)
	if err != nil {
		return err
	}

	unlock, err := lock(ctx, r.path("tabs.lock"))
	if err != nil {
		return err
	}

	defer unlock()

	b, err := r.read()
	if err != nil {
		return err
	}

	kept, err := b.job(j.ID)
	if err != nil {
		return err
	}

	if here, err := rex.Here(ctx, kept.Block); err != nil {
		return err
	} else if here {
		j.Block = kept.Block
		if words == "" || words == cutOff {
			return nil
		}

		return r.tell(ctx, j.Block, words)
	}

	if err := r.checkout(ctx, j.ID); err != nil {
		return err
	}

	place, err := r.place(ctx, b)
	if err != nil {
		return err
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	// The session may start before Open returns, and its first event names its tab. A kiln that is killed in between
	// leaves the job without a tab for a minute, and not with the old one.
	err = r.update(ctx, func(b *book) error {
		kept, err := b.job(j.ID)
		if err == nil {
			kept.Block, kept.Starts, kept.Changed = "", true, time.Now()
		}

		return err
	})
	if err != nil {
		return err
	}

	// By REX_BLOCK, a hook of Rex tells each Claude Code session to rename the Rex session, and rex finds the one to
	// rename. That one is the developer's, or is shared with other jobs. So Claude Code does not get to know its tab.
	// [Repo.Hook] tells the session's own shell, where rex would otherwise act on a tab of the developer's.
	tab := rex.Tab{Place: place, Label: j.ID, Dir: r.Tree(j.ID),
		Command: `PATH="${KILN%/*}:$PATH"; KILN_BLOCK="$REX_BLOCK"; export PATH KILN_BLOCK; unset REX_BLOCK; (` +
			c.Session + "\n) || echo '" + died + `' | "$KILN" hook`,
		Env: map[string]string{"KILN": self, "KILN_REPO": r.Top, "KILN_JOB": j.ID, "KILN_TITLE": j.ID,
			"KILN_AGENT": j.Agent, "KILN_EFFORT": r.effort(ctx, j.Agent), "KILN_SESSION": j.Session, "KILN_PROMPT": j.first(words)}}
	// Once Rex has opened the tab, the book has to say so, even where the developer stops this kiln.
	ctx = context.WithoutCancel(ctx)
	made := b.Place
	if place == "" {
		made, j.Block, err = rex.New(ctx, "kiln-"+r.Name(), tab)
	} else {
		j.Block, err = rex.Open(ctx, tab)
	}

	if err != nil {
		return err
	}

	return r.update(ctx, func(b *book) error {
		b.Place = made
		kept, err := b.job(j.ID)
		if err == nil {
			kept.Block, kept.Changed = j.Block, time.Now()
		}

		return err
	})
}

// place is the ID of the Rex session where a job's tab opens, or "" where kiln has to make one. The board comes first,
// then the developer's other work on this repository, then its other jobs, then the session that kiln made.
func (r *Repo) place(ctx context.Context, b *book) (string, error) {
	programs, err := r.rex.All(ctx)
	if err != nil {
		return "", err
	}

	ours := map[string]bool{}
	for _, j := range b.Jobs {
		ours[j.Block] = true
	}

	const jobs, theirs, board = 1, 2, 4
	holds := map[string]int{}
	for _, p := range programs {
		switch {
		case ours[p.Block] || strings.HasPrefix(p.Dir, r.Tree("")+"/"): // a job may open more tabs in its worktree
			holds[p.Place] |= jobs
		case !r.holds(ctx, p.Dir):
		case p.App == App:
			holds[p.Place] |= board
		default:
			holds[p.Place] |= theirs
		}
	}

	best := ""
	for _, p := range programs { // in Rex's order, of which the first counts
		if holds[p.Place] > holds[best] {
			best = p.Place
		}
	}

	if best != "" {
		return best, nil
	}

	here, err := rex.Here(ctx, b.Place)
	if err != nil || !here {
		return "", err
	}

	return b.Place, nil
}

// revive goes on with each session that was at work when its tab closed, as when the laptop restarts.
func (r *Repo) revive(ctx context.Context) error {
	b, err := r.read()
	if err != nil {
		return err
	}

	var failed []error
	for id, j := range b.Jobs {
		if j.State != Working || j.Lands != "" || time.Since(j.Changed) < settles {
			continue
		}

		// A rex that fails says nothing of the tab. A second session in the same worktree would do harm.
		if here, err := rex.Here(ctx, j.Block); err != nil || here {
			failed = append(failed, err)
			continue
		}

		if j.Reopened < reopens {
			if err := r.open(ctx, j, cutOff); err != nil {
				failed = append(failed, fmt.Errorf("%s: %w", id, err))
				continue
			}
		}

		failed = append(failed, r.update(ctx, func(b *book) error {
			kept, err := b.job(id)
			if err != nil {
				return err
			}

			if kept.Reopened++; kept.Reopened > reopens {
				note := fmt.Sprintf("its tab closed %d times", kept.Reopened)
				if kept.Note != "" {
					note += ". It said last:\n\n" + kept.Note
				}

				b.to(kept, Stuck, note, "")
			}

			return nil
		}))
	}

	return errors.Join(failed...)
}

// settle ends a job that is over, unless its worktree holds work.
func (r *Repo) settle(ctx context.Context, id string) error {
	unlock, err := lock(ctx, r.path("tabs.lock"))
	if err != nil {
		return err
	}

	defer unlock()

	// Another kiln may have settled the job meanwhile, or the developer gave its session more to do.
	b, err := r.read()
	if err != nil {
		return err
	}

	j := b.Jobs[id]
	if j == nil || !j.Over() {
		return nil
	}

	if r.has(id) {
		left, ahead, err := r.unlanded(ctx, j)
		if err != nil {
			return err
		}

		if left+ahead != "" {
			return r.update(ctx, func(b *book) error {
				if j, err := b.job(id); err == nil && j.Over() {
					b.to(j, Stuck, "it is over, and its worktree still holds work that main lacks. Tell its session "+
						"to finish that, or drop the job", "")
				}

				return nil
			})
		}
	}

	return r.endLocked(ctx, id, "")
}

// start enters a job in the book, and opens its tab. A job that cannot open leaves nothing behind.
func (r *Repo) start(ctx context.Context, j Job, review bool) (*Job, error) {
	c, err := r.Config(ctx)
	if err != nil {
		return nil, err
	}

	tip, err := r.tip(ctx)
	if err != nil {
		return nil, err
	}

	if j.Read, err = r.versions(ctx, tip, specs, reports); err != nil {
		return nil, err
	}

	j.Prompt += "\n\n" + howItLands(j)
	if review && c.Review != "" {
		j.Prompt += "\n\n" + askReview(c, tip, j)
	}

	j.State, j.Started, j.Changed = Working, time.Now(), time.Now()
	err = r.update(ctx, func(b *book) error {
		if there := b.Jobs[j.ID]; there != nil {
			return fmt.Errorf("%s has a job already, which is %s: drop it, or tell its session what you want",
				j.ID, there.State)
		}

		b.Jobs[j.ID] = &j
		b.log(Event{What: Started, Job: j.ID, From: j.From, Note: j.Item})
		return nil
	})
	if err != nil {
		return nil, err
	}

	if err := r.open(ctx, &j, ""); err != nil {
		return nil, errors.Join(err, r.end(context.WithoutCancel(ctx), j.ID, ""))
	}

	return &j, nil
}

// step presses what leads on from a part of a question, where words name just that. It is Next below several choices,
// or Submit answers on the last step. Whoever answered each part by words could not send the answers off otherwise.
func (r *Repo) step(ctx context.Context, block, words string) (pressed bool, err error) {
	key := ""
	var shows func(question string) bool
	switch words = strings.TrimSpace(words); {
	case strings.EqualFold(words, submits):
		key, shows = "1", Submits
	case strings.EqualFold(words, "Next"):
		key, shows = "enter", next.MatchString
	default:
		return false, nil
	}

	p, err := r.claude(ctx, block)
	if err != nil {
		return false, err
	}

	screen, err := r.rex.Screen(ctx, block)
	if err != nil || p.State != rex.Blocked || p.Kind != rex.Question || !shows(Question(screen)) {
		return false, err
	}

	return true, r.Press(ctx, block, key, p.Status, screen)
}

// takes returns the field of a session, and whether it takes words. The status says that a session asks before the
// screen does, so the two have to agree.
func (r *Repo) takes(ctx context.Context, block string) (f field, ok bool, err error) {
	p, err := r.claude(ctx, block)
	if err != nil {
		return field{}, false, err
	}

	screen, err := r.rex.Screen(ctx, block)
	if err != nil {
		return field{}, false, err
	}

	f, ok = fieldOf(suggested.ReplaceAllString(screen, ""))
	if p.State == rex.Blocked {
		return f, ok && p.Kind == rex.Question && !f.input, nil
	}

	return f, ok && f.input, nil
}

// tell sends words to a session's tab. A return may also allow a command, submit the answers to a question or pick from
// a menu. So tell presses it only once the screen shows that it sends the words.
func (r *Repo) tell(ctx context.Context, block, words string) error {
	if pressed, err := r.step(ctx, block, words); err != nil || pressed {
		return err
	}

	was, ok, err := r.takes(ctx, block)
	if err != nil {
		return err
	}

	if !ok {
		return errors.New("the session shows something that takes no words, such as a permission to give: " +
			"see to that first. The last step of a question takes only these: " + submits)
	}

	if was.cut {
		return errors.New("the session's input holds a long text already: send or clear that in its tab first")
	}

	if was.input && strings.HasPrefix(strings.TrimSpace(words), "!") {
		return errors.New("Claude Code would run words that start with ! as a command: do that in its tab")
	}

	left := words
	if was.input {
		left = unsaid(words, was.text)
	}

	if left != "" {
		if err := rex.Paste(ctx, block, left); err != nil {
			return err
		}
	}

	for start := time.Now(); time.Since(start) < drawn; time.Sleep(50 * time.Millisecond) {
		now, ok, err := r.takes(ctx, block)
		if err != nil {
			return err
		}

		if ok && now.input == was.input && (left == "" || now.took(words, was)) {
			if was.input {
				return rex.Key(ctx, block, "enter")
			}

			return r.answer(ctx, block)
		}
	}

	return errors.New("the session shows something that takes no words, so return was not pressed. " +
		"Go to its tab, where your words may stand")
}

// vacate ends the Rex session that kiln made, once no tab is left in it. The caller holds tabs.lock, so that no tab is
// about to open there.
func (r *Repo) vacate(ctx context.Context) error {
	b, err := r.read()
	if err != nil || b.Place == "" {
		return err
	}

	if gone, err := r.rex.Clear(ctx, b.Place); err != nil || !gone {
		return err
	}

	return r.update(ctx, func(b *book) error { b.Place = ""; return nil })
}

// took is whether the field, which was another before a paste, holds the words now. The input may show only a part of
// them, or a note in their place. A paste marks the choice that takes words, and that shows them whole.
func (f field) took(words string, was field) bool {
	if f.text == was.text || f.input {
		return f.text != was.text
	}

	first, _, _ := strings.Cut(strings.TrimSpace(plain(words)), "\n\n")
	return strings.Contains(squeezed(f.text), squeezed(first))
}

// Question is the part of a session's screen that asks, without colors, or "" where it shows no numbered answers. What
// stands above it, such as how long a command has run, changes while the question stays.
func Question(screen string) string {
	text := strings.TrimSpace(plain(screen))
	if rules := ruler.FindAllStringIndex(text, -1); len(rules) > 0 {
		text = text[rules[len(rules)-1][1]:]
	}

	if !firstChoice.MatchString(text) {
		return ""
	}

	return text
}

// Submits is whether a session's screen, without colors, ends with the last step of a question. That step only submits
// the answers or cancels, so it drops words. The session's status names the question's first part throughout, so only
// the screen tells.
func Submits(screen string) bool {
	at := strings.LastIndex(screen, "1. "+submits)
	return at >= 0 && submitStep.MatchString(screen[at:])
}

// accepting is the lock that a kiln holds while it waits for the accepted work of a job to land.
func accepting(id string) string { return "accept-" + id + ".lock" }

// askReview is the part of a session's first message that asks for the review. A session may decline a review that only
// a hook asks for. So this names the developer's setting where the session takes its task from.
func askReview(c Config, base string, j Job) string {
	skill, args := c.reviewer()
	args = strings.TrimSpace(args + " " + base + "...HEAD")
	if j.Spec {
		args += ", which builds the spec " + j.Source() +
			": report too where it does not do what the spec says"
	}

	return fmt.Sprintf("Once your work is committed, run the skill `%s` on it with the args `%s`. The developer asks "+
		"for this review in .kiln/kiln.json. Fix what it finds, unless you know that a finding is wrong or not "+
		"worth a change, and commit.", skill, args)
}

// fieldOf finds where a return would go on a session's screen. ok is false where that is no place for words, such as a
// menu.
func fieldOf(screen string) (f field, ok bool) {
	lines := strings.Split(plain(screen), "\n")
	end := len(lines) - 1
	for end >= 0 && !ruler.MatchString(lines[end]) {
		end--
	}

	top := end - 1
	for top >= 0 && !inputTop.MatchString(lines[top]) {
		top--
	}

	below := strings.Join(lines[end+1:], "\n")
	marks := mark.FindAllStringIndex(below, -1)
	// Below the input stands the developer's status line, which may start with the same sign.
	if top >= 0 && !firstChoice.MatchString(below) {
		text, open := strings.CutPrefix(strings.Join(lines[top+1:end], "\n"), "❯")
		tail := scrolled.MatchString(lines[top])
		if open || tail {
			return field{text: strings.TrimSpace(text), input: true, cut: tail || folded.MatchString(text)}, true
		}
	}

	if len(marks) == 0 || Submits(below) {
		return field{}, false
	}

	marked := below[marks[len(marks)-1][1]:]
	if at := choice.FindStringIndex(marked); at != nil {
		marked, _, _ = strings.Cut(marked[at[1]:], "\n\n")
		return field{text: marked}, true
	}

	return field{}, true // a line of a question without a number, such as the one that goes on
}

// howItLands is the part of a session's first message that tells what kiln does with its work, whatever agent it runs.
// Only a session that works on a report hears how to settle one. A build always has something to land, so only a
// monitor's session hears of kiln done. One that is stuck must not run it, since its monitor would then leave the
// problem alone.
func howItLands(j Job) string {
	text := "When you end your turn, kiln takes over: in a checkout of its own, it puts your commits on main, runs " +
		"the project's gate, and lands them. What fails comes back to you as your next message. So commit your work, " +
		"and never push or merge it yourself. End with a report for the developer, who did not watch you work. Its " +
		"first sentence stands alone on their board."
	if name := j.Source(); name != "" && !j.Spec {
		text += " In your commit, delete `" + name + "`, and any other report in `" + reports +
			"/` that your work settles."
	}

	if !j.Spec {
		text += " Where nothing needs doing, run `kiln done \"<why>\"` in the shell before you end, which closes the " +
			"job for good. Where you are stuck, end with a report of what stopped you, and the job waits for the " +
			"developer."
	}

	return text
}

// named says what is wrong with the name of a monitor or a spec.
func named(name string) error {
	if !nameable.MatchString(name) || strings.HasSuffix(name, ".lock") {
		return errors.New("its name may hold only letters, digits, -, _ and single dots between them, " +
			"and not end in .lock")
	}

	return nil
}

// plain is a screen without colors, and without the spaces that end its lines.
func plain(screen string) string {
	lines := strings.Split(Unstyled(screen), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t\r")
	}

	return strings.Join(lines, "\n")
}

// ref is the full name of a job's branch, which no tag can stand in for.
func ref(id string) string { return "refs/heads/kiln/" + id }

// remove deletes a worktree, also where a program left a directory in it that cannot be written, such as Go's module
// cache.
func remove(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}

	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, _ error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(path, 0o700)
		}

		return nil
	})

	return os.RemoveAll(dir)
}

// reread tells a session of specs and reports that main holds in a version it has not read. The session may have
// deleted them in its worktree. rebase is the command by which it puts its work on main.
func reread(rebase string, files ...string) string {
	return "Main holds a version of " + strings.Join(files, ", ") + " that you have not read, and it goes from " +
		"main once you are done. Run `" + rebase + "`, read what `git show 'main:" +
		strings.Join(files, "' 'main:") + "'` prints, and see to what is new."
}

// slug makes a job's ID of a monitor's name and what it found. It keeps all of that, since only the check knows which
// part tells one item from the next. An ID of more than 48 characters loses its middle, since Claude Code draws it into
// a line that [submitStep] has to know. taken are the IDs in use.
func slug(monitor, item string, taken func(id string) bool) string {
	const half = 24
	name := unsafe.ReplaceAllString(strings.ToLower(strings.TrimSuffix(item, ".md")), "-")
	// The monitor bugs finds bugs/a-report.md, and one bugs in the name is enough.
	name = strings.TrimPrefix(strings.Trim(name, "-"), monitor+"-")
	id := strings.Trim(monitor+"-"+name, "-")
	if all := []rune(id); len(all) > 2*half {
		id = strings.Trim(string(all[:half]), "-") + "-" + strings.Trim(string(all[len(all)-half+1:]), "-")
	}

	if !taken(id) {
		return id
	}

	for n := 2; ; n++ {
		if next := fmt.Sprintf("%s-%d", id, n); !taken(next) {
			return next
		}
	}
}

// squeezed is text without its spaces and line breaks, since Claude Code wraps what it shows.
func squeezed(text string) string { return strings.Join(strings.Fields(text), "") }

// unsaid is what is left of words after those that the input holds, where an earlier try pasted them and pressed no
// return. Where the input holds anything else, that is all of them.
func unsaid(words, held string) string {
	held = squeezed(held)
	for i := range words {
		if squeezed(words[:i]) == held {
			return words[i:]
		}
	}

	if squeezed(words) == held {
		return ""
	}

	return words
}
