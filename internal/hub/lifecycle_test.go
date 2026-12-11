package hub

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/store"
)

func TestReportJobsExpireAndCap(t *testing.T) {
	j := newReportJobs()
	now := time.Unix(1000, 0)
	j.now = func() time.Time { return now }

	first := j.add()
	j.finish(first, nil, nil)
	now = now.Add(jobTTL + time.Second)
	second := j.add()
	if _, ok := j.get(first.ID); ok {
		t.Fatal("expired job is still served")
	}
	if _, ok := j.get(second.ID); !ok {
		t.Fatal("fresh job was pruned")
	}

	capped := newReportJobs()
	cappedNow := time.Unix(1500, 0)
	capped.now = func() time.Time { return cappedNow }
	var jobs []*reportJob
	for i := 0; i < maxReportJobs; i++ {
		job := capped.add()
		capped.finish(job, nil, nil)
		jobs = append(jobs, job)
		cappedNow = cappedNow.Add(time.Second)
	}
	extra := capped.add()
	capped.mu.Lock()
	size := len(capped.jobs)
	_, oldestPresent := capped.jobs[jobs[0].ID]
	capped.mu.Unlock()
	if size != maxReportJobs {
		t.Fatalf("job map size = %d, want %d", size, maxReportJobs)
	}
	if oldestPresent {
		t.Fatal("oldest finished job was not evicted")
	}
	if _, ok := capped.get(extra.ID); !ok {
		t.Fatal("new job is missing")
	}
}

func TestReportJobsNeverEvictRunning(t *testing.T) {
	j := newReportJobs()
	now := time.Unix(2000, 0)
	j.now = func() time.Time { return now }

	running := j.add()
	for i := 0; i < maxReportJobs-1; i++ {
		job := j.add()
		j.finish(job, nil, nil)
	}
	// Expire everything that can expire; the running job must survive.
	now = now.Add(jobTTL + time.Minute)
	job, ok := j.get(running.ID)
	if !ok || job.Status != jobStatusRunning {
		t.Fatalf("running job was pruned after TTL: %+v %v", job, ok)
	}
	j.mu.Lock()
	size := len(j.jobs)
	j.mu.Unlock()
	if size != 1 {
		t.Fatalf("expired finished jobs were not pruned: %d entries", size)
	}
}

func TestUpdatePushedExpiresAndCaps(t *testing.T) {
	u := newUpdateState()
	now := time.Unix(3000, 0)
	u.now = func() time.Time { return now }

	if !u.markPushed("node-a") {
		t.Fatal("first push should be allowed")
	}
	if u.markPushed("node-a") {
		t.Fatal("repeated push inside the window should be throttled")
	}
	now = now.Add(updatePushTTL)
	if !u.markPushed("node-a") {
		t.Fatal("expired throttle entry was not pruned")
	}

	capped := newUpdateState()
	capped.now = func() time.Time { return now }
	var lastID string
	for i := 0; i < maxPushedNodes+25; i++ {
		lastID = fmt.Sprintf("n%04d", i)
		capped.markPushed(lastID)
	}
	capped.mu.Lock()
	size := len(capped.pushed)
	_, lastPresent := capped.pushed[lastID]
	capped.mu.Unlock()
	if size > maxPushedNodes {
		t.Fatalf("pushed map grew past cap: %d", size)
	}
	if !lastPresent {
		t.Fatal("newest entry was evicted instead of the oldest")
	}

	capped.forgetPushed(lastID)
	if !capped.markPushed(lastID) {
		t.Fatal("forgetPushed left throttling residue")
	}
}

func TestNodePersistThrottle(t *testing.T) {
	tr := newNodePersistThrottle()
	now := time.Unix(4000, 0)
	tr.now = func() time.Time { return now }
	tr.interval = time.Minute

	if !tr.allow("n1") {
		t.Fatal("first hello must persist immediately")
	}
	for i := 0; i < 5; i++ {
		if tr.allow("n1") {
			t.Fatalf("hello %d inside the window persisted again", i)
		}
	}
	now = now.Add(59 * time.Second)
	if tr.allow("n1") {
		t.Fatal("hello before the interval persisted")
	}
	now = now.Add(time.Second)
	if !tr.allow("n1") {
		t.Fatal("hello after the interval was throttled")
	}
	tr.forget("n1")
	tr.mu.Lock()
	_, present := tr.last["n1"]
	tr.mu.Unlock()
	if present {
		t.Fatal("forget left state behind")
	}
	if !tr.allow("n1") {
		t.Fatal("hello after forget was throttled")
	}
}

func TestHandleNodeHelloPersistsOnThrottle(t *testing.T) {
	s, _, _ := testServer(t)
	now := time.Unix(5000, 0)
	s.nodeWrites.now = func() time.Time { return now }
	s.nodeWrites.interval = time.Minute

	if err := s.st.PutNode(&store.NodeRecord{ID: "n1", Name: "old", TokenHash: "h"}); err != nil {
		t.Fatal(err)
	}
	hello := protocol.NodeHello{Name: "new", Hostname: "host", Version: "v1", Metrics: protocol.Metrics{Sessions: 2}}
	s.handleNodeHello("n1", hello)
	rec, err := s.st.GetNode("n1")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Name != "new" || rec.Version != "v1" || rec.Metrics.Sessions != 2 {
		t.Fatalf("first hello was not persisted: %+v", rec)
	}

	hello.Version = "v2"
	s.handleNodeHello("n1", hello)
	rec, _ = s.st.GetNode("n1")
	if rec.Version != "v1" {
		t.Fatal("repeated hello inside the window wrote the node record")
	}

	now = now.Add(time.Minute)
	hello.Version = "v3"
	s.handleNodeHello("n1", hello)
	rec, _ = s.st.GetNode("n1")
	if rec.Version != "v3" {
		t.Fatal("hello after the throttle window was not persisted")
	}

	if err := s.st.DeleteNode("n1"); err != nil {
		t.Fatal(err)
	}
	s.handleNodeHello("n1", hello)
	s.nodeWrites.mu.Lock()
	_, present := s.nodeWrites.last["n1"]
	s.nodeWrites.mu.Unlock()
	if present {
		t.Fatal("node deletion left throttle state behind")
	}
}

func TestDigestParamsUseHubLocalDay(t *testing.T) {
	oldLocal := time.Local
	time.Local = time.FixedZone("UTC+8", 8*3600)
	t.Cleanup(func() { time.Local = oldLocal })

	p, err := digestParamsForDate("2026-12-05")
	if err != nil {
		t.Fatal(err)
	}
	if p.From != "2026-12-05" || p.To != "2026-12-05" {
		t.Fatalf("legacy fields not preserved: %+v", p)
	}
	if p.FromMS == nil || p.ToMS == nil {
		t.Fatal("explicit boundaries missing")
	}
	start := time.UnixMilli(*p.FromMS).In(time.Local)
	end := time.UnixMilli(*p.ToMS).In(time.Local)
	if start.Year() != 2026 || start.Month() != 12 || start.Day() != 5 || start.Hour() != 0 || start.Minute() != 0 {
		t.Fatalf("start boundary = %s, want local midnight", start)
	}
	if end.Year() != 2026 || end.Month() != 12 || end.Day() != 5 || end.Hour() != 23 ||
		end.Minute() != 59 || end.Second() != 59 || end.Nanosecond() != 999000000 {
		t.Fatalf("end boundary = %s, want local end of day", end)
	}
}

func TestMalformedJSONReturnsBadRequest(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)

	post := func(path, body string) int {
		t.Helper()
		resp, err := client.Post(ts.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}

	cases := []struct {
		path string
		body string
	}{
		{"/api/reports/generate", `{"date":`},
		{"/api/update/apply", `not-json`},
		{"/api/nodes/unknown/update", `{"force":tru}`},
	}
	for _, tc := range cases {
		if got := post(tc.path, tc.body); got != http.StatusBadRequest {
			t.Fatalf("%s with malformed JSON = %d, want 400", tc.path, got)
		}
	}

	// A rejected generate request must not persist its (zero) settings.
	resp, err := client.Get(ts.URL + "/api/reports/settings")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var settings store.ReportSettings
	if err := json.NewDecoder(resp.Body).Decode(&settings); err != nil {
		t.Fatal(err)
	}
	if settings.NodeID != "" || settings.Prompt != "" {
		t.Fatalf("malformed request had side effects: %+v", settings)
	}
	reportsResp, err := client.Get(ts.URL + "/api/reports")
	if err != nil {
		t.Fatal(err)
	}
	defer reportsResp.Body.Close()
	var reports struct {
		Reports []store.Report `json:"reports"`
	}
	if err := json.NewDecoder(reportsResp.Body).Decode(&reports); err != nil {
		t.Fatal(err)
	}
	if len(reports.Reports) != 0 {
		t.Fatalf("malformed request created reports: %d", len(reports.Reports))
	}
}
