package hub

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/protocol"
)

// fakeReleaseServer returns a GitHub releases API stub advertising v9.9.9 with
// a node binary for the runner platform and a valid checksums file.
func fakeReleaseServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v9.9.9", "body": "notes", "html_url": "https://example/release",
			"published_at": time.Now().Format(time.RFC3339),
			"assets": []map[string]string{
				{"name": "neu-" + runtime.GOOS + "-" + runtime.GOARCH, "url": srv.URL + "/bin"},
				{"name": "checksums.txt", "url": srv.URL + "/sums"},
			},
		})
	})
	srv = httptest.NewServer(mux)
	return srv
}

func TestUpdateStatusAndNodeUpgrade(t *testing.T) {
	s, ts, client := testServer(t)
	login(t, ts, client)
	gh := fakeReleaseServer(t)
	defer gh.Close()
	t.Setenv("NEUTRINO_UPDATE_API", gh.URL)
	t.Setenv("NEUTRINO_UPDATE_REPO", "o/r")
	oldVersion := protocol.Version
	protocol.Version = "v0.1.0"
	t.Cleanup(func() { protocol.Version = oldVersion })

	// The hub must be able to serve the node's platform for the upgrade to work.
	dist := filepath.Join(s.cfg.DataDir, "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	// fakeNode enrolls as linux/amd64.
	if err := os.WriteFile(filepath.Join(dist, "neu-linux-amd64"), []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}

	nodeID, _ := fakeNode(t, ts, client, "v0.1.0")

	resp, err := client.Get(ts.URL + "/api/update?refresh=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw struct {
		Hub   map[string]any `json:"hub"`
		Nodes []nodeUpdate   `json:"nodes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if raw.Hub["latest"] != "v9.9.9" || raw.Hub["available"] != true {
		t.Fatalf("hub status: %+v", raw.Hub)
	}
	if len(raw.Nodes) != 1 || !raw.Nodes[0].Update || !raw.Nodes[0].Carried {
		t.Fatalf("node status: %+v", raw.Nodes)
	}
	resp2, err := client.Post(ts.URL+"/api/nodes/"+nodeID+"/update", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp2.Body).Decode(&e)
		t.Fatalf("node update status %d: %s", resp2.StatusCode, e.Error)
	}
	var ok struct {
		OK      bool   `json:"ok"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&ok); err != nil {
		t.Fatal(err)
	}
	if !ok.OK || ok.Version != "9.9.9" {
		t.Fatalf("bad node update response: %+v", ok)
	}
}

func TestUpdateMissingRepoRelease(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer gh.Close()
	t.Setenv("NEUTRINO_UPDATE_API", gh.URL)
	t.Setenv("NEUTRINO_UPDATE_REPO", "o/r")

	resp, err := client.Get(ts.URL + "/api/update?refresh=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var data struct {
		Error string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		t.Fatal(err)
	}
	if data.Error == "" {
		t.Fatalf("expected an error for a repo without releases: %+v", data)
	}
}
