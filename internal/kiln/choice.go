package kiln

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

// Choice is a name that a command can take now. What says what it stands for, where the name does not tell. The methods
// that return choices change nothing, and return those they found beside an error for the rest.
type Choice struct{ Name, What string }

// CanAccept names what [Repo.Accept] can land.
func (r *Repo) CanAccept(context.Context) ([]Choice, error) { return r.jobsThat(job.Facts.MayAccept) }

// CanAdd names what [Repo.Add] can copy.
func (r *Repo) CanAdd(context.Context) ([]Choice, error) {
	var can []Choice

	for _, name := range Shipped() {
		if _, err := os.Lstat(filepath.Join(r.Top, settings.Monitors, name+".md")); err != nil {
			can = append(can, Choice{Name: name})
		}
	}

	return can, nil
}

// CanBuild names the specs that [Repo.Build] can start a session on, or tell one of.
func (r *Repo) CanBuild(ctx context.Context) ([]Choice, error) {
	b, err := r.book.Read()
	if err != nil {
		return nil, err
	}

	specs, err := r.git.Versions(ctx, git.Main, settings.Specs)
	if err != nil {
		return nil, err
	}

	changed, err := r.git.Uncommitted(ctx, settings.Specs)

	offMain := errors.Is(err, git.ErrOffMain)
	if err != nil && !offMain {
		return nil, err
	}

	for _, file := range changed {
		if _, err := os.Stat(filepath.Join(r.Top, file)); err != nil {
			continue // Build takes what main holds of a spec that is deleted here
		}

		if offMain {
			delete(specs, file) // which Build cannot commit
		} else {
			specs[file] = "not committed"
		}
	}

	var (
		can  []Choice
		news []string // the jobs that a build tells of their spec
	)

	for _, file := range slices.Sorted(maps.Keys(specs)) {
		name, ok := strings.CutSuffix(strings.TrimPrefix(file, settings.Specs+"/"), ".md")
		if !ok || git.ValidateName(name) != nil {
			continue
		}

		if j, _ := b.Facts(name); j == nil || j.State == job.Queued {
			can = append(can, Choice{Name: name})
		} else if isNews(j, file, specs[file]) {
			news = append(news, name)
		}
	}

	if news == nil {
		return can, nil
	}

	jobs, _, blind, err := r.hearing(ctx)
	for _, j := range jobs {
		if slices.Contains(news, j.ID) {
			can = append(can, Choice{Name: j.ID})
		}
	}

	return can, errors.Join(blind, err)
}

// CanDrop names what [Repo.Drop] can take away.
func (r *Repo) CanDrop(context.Context) ([]Choice, error) {
	return r.jobsThat(func(j job.Facts) bool { return j.State != job.Dropped })
}

// CanRun names the monitors that [Repo.Run] can have look.
func (r *Repo) CanRun(ctx context.Context) ([]Choice, error) {
	return r.monitorsThat(ctx, func(bool) bool { return true })
}

// CanSay names whom [Repo.Say] can tell something: the jobs, and the sessions that are no job.
func (r *Repo) CanSay(ctx context.Context) ([]Choice, error) {
	b, err := r.book.Read()
	if err != nil {
		return nil, err
	}

	jobs, others, blind, err := r.hearing(ctx)

	var can []Choice

	for _, j := range jobs {
		can = append(can, Choice{Name: j.ID})
	}

	for _, t := range r.tabs(ctx, b, others) {
		if claude.TakesWords(t.Live) {
			can = append(can, Choice{Name: t.Block, What: t.Name})
		}
	}

	return can, errors.Join(blind, err)
}

// CanTurnOff names the monitors that look by themselves until [Repo.Off].
func (r *Repo) CanTurnOff(ctx context.Context) ([]Choice, error) {
	return r.monitorsThat(ctx, func(on bool) bool { return on })
}

// CanTurnOn names the monitors that do not look by themselves until [Repo.On].
func (r *Repo) CanTurnOn(ctx context.Context) ([]Choice, error) {
	return r.monitorsThat(ctx, func(on bool) bool { return !on })
}

// CanWait names the jobs of which [Repo.Wait] has an end to wait for.
func (r *Repo) CanWait(context.Context) ([]Choice, error) {
	return r.jobsThat(func(j job.Facts) bool { return !j.Over() })
}

// hearing is each job that [Repo.Say] may get words to now, and the programs that are no job's. Someone waits for this,
// so Rex gets only a second to answer. Where it does not, blind says why, and jobs that would take no words are there
// too.
func (r *Repo) hearing(ctx context.Context) (jobs []JobNow, others []rex.Program, blind, err error) {
	soon, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()

	programs, blind := r.rex.All(soon)

	b, err := r.book.Read()
	if err != nil {
		return nil, nil, blind, err
	}

	jobs, others = jobsNow(b, programs, func() bool { return false })
	deaf := func(j JobNow) bool {
		return j.State == job.Dropped || j.State == job.Queued || !claude.TakesWords(j.Live)
	}

	return slices.DeleteFunc(jobs, deaf), others, blind, nil
}

func (r *Repo) jobsThat(can func(job.Facts) bool) ([]Choice, error) {
	b, err := r.book.Read()
	if err != nil {
		return nil, err
	}

	var those []Choice

	for _, j := range b.Jobs() {
		if can(j) {
			those = append(those, Choice{Name: j.ID})
		}
	}

	return those, nil
}

// monitorsThat names the monitors that a command can take, by whether each looks by itself.
func (r *Repo) monitorsThat(ctx context.Context, can func(on bool) bool) ([]Choice, error) {
	b, err := r.book.Read()
	if err != nil {
		return nil, err
	}

	scheduled := r.scheduled(ctx, b)
	all, err := r.Monitors(ctx)

	var those []Choice

	for _, m := range all {
		if can(scheduled && b.On[m.Name]) {
			those = append(those, Choice{Name: m.Name})
		}
	}

	return those, err
}

// isNews is whether the job of a spec has a session that is yet to read a version of the spec.
func isNews(j *job.Facts, file, version string) bool { return j.Spec && j.Read[file] != version }
