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
	maxReportJobs    = 100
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
	// now is injectable so tests can drive expiry without sleeping.
	now func() time.Time
}

func newReportJobs() *reportJobs {
	return &reportJobs{jobs: map[string]*reportJob{}, now: time.Now}
}

func (j *reportJobs) clock() time.Time {
	if j.now != nil {
		return j.now()
	}
	return time.Now()
}

// pruneLocked drops finished jobs past their TTL. Running jobs are never
// removed: the report goroutine still owns the pointer and the UI is polling.
func (j *reportJobs) pruneLocked(now time.Time) {
	for id, job := range j.jobs {
		if job.Status == jobStatusRunning {
			continue
		}
		if now.Sub(job.StartedAt) > jobTTL {
			delete(j.jobs, id)
		}
	}
}

// evictOldestFinishedLocked keeps the in-memory map bounded by removing the
// oldest finished job. If every job is still running the cap is deliberately
// exceeded: dropping a running job would leak its result and break polling.
func (j *reportJobs) evictOldestFinishedLocked() {
	var oldestID string
	var oldest time.Time
	for id, job := range j.jobs {
		if job.Status == jobStatusRunning {
			continue
		}
		if oldestID == "" || job.StartedAt.Before(oldest) {
			oldestID, oldest = id, job.StartedAt
		}
	}
	if oldestID != "" {
		delete(j.jobs, oldestID)
	}
}

func (j *reportJobs) add() *reportJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.clock()
	j.pruneLocked(now)
	if len(j.jobs) >= maxReportJobs {
		j.evictOldestFinishedLocked()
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
	j.pruneLocked(j.clock())
	job, ok := j.jobs[id]
	if !ok {
		return reportJob{}, false
	}
	return *job, true
}
