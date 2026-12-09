package hub

import (
	"sync"
	"time"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/store"
)

const (
	jobStatusRunning = "running"
	jobStatusDone    = "done"
	jobStatusError   = "error"
	jobTTL           = time.Hour
)

// reportJob is one background Claude run for a daily report. The hub keeps it
// in memory: a report takes a minute or two, and the browser polls for it so a
// locked phone or a slow reverse proxy cannot kill the generation.
type reportJob struct {
	ID        string
	Status    string
	Report    *store.Report
	Error     string
	StartedAt time.Time
}

type reportJobs struct {
	mu   sync.Mutex
	jobs map[string]*reportJob
}

func newReportJobs() *reportJobs {
	return &reportJobs{jobs: map[string]*reportJob{}}
}

func (j *reportJobs) add() *reportJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	for id, job := range j.jobs {
		if now.Sub(job.StartedAt) > jobTTL {
			delete(j.jobs, id)
		}
	}
	job := &reportJob{ID: auth.RandomToken(9), Status: jobStatusRunning, StartedAt: now}
	j.jobs[job.ID] = job
	return job
}

func (j *reportJobs) finish(job *reportJob, rep *store.Report, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err != nil {
		job.Status = jobStatusError
		job.Error = err.Error()
		return
	}
	job.Status = jobStatusDone
	job.Report = rep
}

func (j *reportJobs) get(id string) (reportJob, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	job, ok := j.jobs[id]
	if !ok {
		return reportJob{}, false
	}
	return *job, true
}
