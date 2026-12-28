// Package jobtest puts jobs in any state for tests. Other code changes a job only by what happened to it.
package jobtest

import (
	"encoding/json"
	"testing"

	"github.com/fwilkerson/kiln/internal/job"
)

// New is a job that stands as the facts say, and has nothing for the log.
func New(t *testing.T, is job.Facts) *job.Job {
	t.Helper()

	j := new(job.Job)
	Set(t, j, func(f *job.Facts) { *f = is })

	return j
}

// Set changes where a job stands, as no rule would, and adds nothing to the log.
func Set(t *testing.T, j *job.Job, change func(*job.Facts)) {
	t.Helper()

	is := j.Facts()
	change(&is)

	text, err := json.Marshal(is)
	if err == nil {
		err = json.Unmarshal(text, j)
	}

	if err != nil {
		t.Fatal(err)
	}
}
