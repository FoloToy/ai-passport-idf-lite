package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/protocol"
)

func newTestServer(t *testing.T, leaseTimeout time.Duration) (*Server, *httptest.Server) {
	t.Helper()
	srv, err := NewServer(Config{
		Region:          "cn-test",
		SDKVersion:      protocol.DefaultSDKVersion,
		WorkerToken:     "secret-worker-tok",
		ArtifactDir:     t.TempDir(),
		ArtifactTTL:     time.Hour,
		LeaseTimeout:    leaseTimeout,
		WorkerHeartbeat: 5 * time.Second,
		MaxRetries:      2,
		Templates: []protocol.Template{
			{
				ID:            "badge",
				Name:          "电子工卡",
				NameEn:        "Name Badge",
				EditableFiles: []string{"main/app_case.c", "main/app_case.h"},
				Files:         []protocol.SourceFile{{Path: "main/app_case.c", Content: "void app_case_start(void) {}"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

func postJSON(t *testing.T, url, token string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Worker-Token", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return resp
}

func TestEndToEndBuildCacheAndArtifactHeaders(t *testing.T) {
	_, ts := newTestServer(t, 5*time.Second)

	// 1. Register a worker
	r := postJSON(t, ts.URL+"/internal/workers/register", "secret-worker-tok", protocol.WorkerRegisterRequest{
		WorkerID: "w-1", Hostname: "node-1", Arch: "amd64", Region: "cn-test", Slots: 2,
	})
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("register status=%d", r.StatusCode)
	}

	// 2. Reject malicious submission
	bad := postJSON(t, ts.URL+"/api/v1/cloud-build/jobs", "", protocol.CreateJobRequest{
		TemplateID: "badge",
		Files:      []protocol.SourceFile{{Path: "main/app_case.c", Content: `#include "/etc/passwd"`}},
	})
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for malicious include, got %d", bad.StatusCode)
	}

	// 3. Submit valid job
	src := "void app_case_start(void) {}\nvoid app_case_on_key(int b, int e) {}"
	createResp := postJSON(t, ts.URL+"/api/v1/cloud-build/jobs", "", protocol.CreateJobRequest{
		TemplateID: "badge",
		Files:      []protocol.SourceFile{{Path: "main/app_case.c", Content: src}},
	})
	var job protocol.JobView
	_ = json.NewDecoder(createResp.Body).Decode(&job)
	createResp.Body.Close()
	if createResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", createResp.StatusCode)
	}

	// 4. Worker claims job
	claimResp := postJSON(t, ts.URL+"/internal/workers/claim", "secret-worker-tok", protocol.ClaimJobRequest{
		WorkerID: "w-1", WaitSec: 2,
	})
	var claimed protocol.ClaimedJob
	_ = json.NewDecoder(claimResp.Body).Decode(&claimed)
	claimResp.Body.Close()
	if claimResp.StatusCode != http.StatusOK || claimed.JobID != job.JobID {
		t.Fatalf("unexpected claim: status=%d claimed=%+v", claimResp.StatusCode, claimed)
	}

	// 5. Worker completes job with dummy merged.bin
	payload := []byte("ESP32C3_MERGED_IMAGE_BYTES_FOR_TEST")
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])

	compResp := postJSON(t, ts.URL+"/internal/workers/jobs/"+job.JobID+"/complete", "secret-worker-tok", protocol.WorkerCompleteRequest{
		WorkerID:     "w-1",
		Status:       protocol.StatusSucceeded,
		Stage:        "done",
		ElapsedMs:    3400,
		ArtifactB64:  base64.StdEncoding.EncodeToString(payload),
		SHA256:       sha,
		SizeBytes:    int64(len(payload)),
		VerifyStatus: "PASS",
	})
	compResp.Body.Close()
	if compResp.StatusCode != http.StatusOK {
		t.Fatalf("complete status=%d", compResp.StatusCode)
	}

	// 6. Query job and download artifact (must be 200 OK + exact Content-Length)
	getResp, err := http.Get(ts.URL + "/api/v1/cloud-build/jobs/" + job.JobID)
	if err != nil {
		t.Fatal(err)
	}
	var finished protocol.JobView
	_ = json.NewDecoder(getResp.Body).Decode(&finished)
	getResp.Body.Close()
	if finished.Status != protocol.StatusSucceeded || finished.Artifact == nil {
		t.Fatalf("expected succeeded job with artifact: %+v", finished)
	}

	dlResp, err := http.Get(finished.Artifact.DownloadURL)
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, _ := io.ReadAll(dlResp.Body)
	dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK for artifact, got %d", dlResp.StatusCode)
	}
	if dlResp.ContentLength != int64(len(payload)) {
		t.Fatalf("expected Content-Length=%d, got %d", len(payload), dlResp.ContentLength)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatal("downloaded artifact bytes mismatch")
	}

	// 7. Identical submission hits cache immediately (200 OK, cache_hit=true)
	cachedResp := postJSON(t, ts.URL+"/api/v1/cloud-build/jobs", "", protocol.CreateJobRequest{
		TemplateID: "badge",
		Files:      []protocol.SourceFile{{Path: "main/app_case.c", Content: src}},
	})
	var cachedJob protocol.JobView
	_ = json.NewDecoder(cachedResp.Body).Decode(&cachedJob)
	cachedResp.Body.Close()
	if cachedResp.StatusCode != http.StatusOK || !cachedJob.CacheHit {
		t.Fatalf("expected cache hit 200, got status=%d job=%+v", cachedResp.StatusCode, cachedJob)
	}
}

func TestDynamicWorkerDrainAndLeaseRecovery(t *testing.T) {
	srv, ts := newTestServer(t, 120*time.Millisecond)

	// Register 2 workers
	for _, id := range []string{"w-1", "w-2"} {
		r := postJSON(t, ts.URL+"/internal/workers/register", "secret-worker-tok", protocol.WorkerRegisterRequest{
			WorkerID: id, Hostname: id, Arch: "amd64", Slots: 1,
		})
		r.Body.Close()
	}

	// Drain w-1 dynamically
	dr := postJSON(t, ts.URL+"/internal/admin/workers/w-1/drain", "secret-worker-tok", nil)
	dr.Body.Close()
	if dr.StatusCode != http.StatusOK {
		t.Fatalf("drain status=%d", dr.StatusCode)
	}

	// Submit a job
	cr := postJSON(t, ts.URL+"/api/v1/cloud-build/jobs", "", protocol.CreateJobRequest{
		TemplateID: "badge",
		Files:      []protocol.SourceFile{{Path: "main/app_case.c", Content: "int x = 1;"}},
	})
	var job protocol.JobView
	_ = json.NewDecoder(cr.Body).Decode(&job)
	cr.Body.Close()

	// Drained w-1 gets 204 + X-Worker-Drain: 1
	c1 := postJSON(t, ts.URL+"/internal/workers/claim", "secret-worker-tok", protocol.ClaimJobRequest{WorkerID: "w-1", WaitSec: 1})
	c1.Body.Close()
	if c1.StatusCode != http.StatusNoContent || c1.Header.Get("X-Worker-Drain") != "1" {
		t.Fatalf("expected drained worker to get 204 with drain header, got %d (%q)", c1.StatusCode, c1.Header.Get("X-Worker-Drain"))
	}

	// Healthy w-2 claims it, then simulates crash (does not complete)
	c2 := postJSON(t, ts.URL+"/internal/workers/claim", "secret-worker-tok", protocol.ClaimJobRequest{WorkerID: "w-2", WaitSec: 1})
	var claimed protocol.ClaimedJob
	_ = json.NewDecoder(c2.Body).Decode(&claimed)
	c2.Body.Close()
	if c2.StatusCode != http.StatusOK || claimed.JobID != job.JobID {
		t.Fatalf("expected w-2 to claim job, got %d", c2.StatusCode)
	}

	// Simulate lease expiration recovery
	time.Sleep(150 * time.Millisecond)
	srv.reapAndRecover(time.Now().UTC())

	// Register w-3 dynamically and verify it picks up the re-queued job
	r3 := postJSON(t, ts.URL+"/internal/workers/register", "secret-worker-tok", protocol.WorkerRegisterRequest{
		WorkerID: "w-3", Hostname: "w-3", Arch: "amd64", Slots: 1,
	})
	r3.Body.Close()

	c3 := postJSON(t, ts.URL+"/internal/workers/claim", "secret-worker-tok", protocol.ClaimJobRequest{WorkerID: "w-3", WaitSec: 1})
	var claimed3 protocol.ClaimedJob
	_ = json.NewDecoder(c3.Body).Decode(&claimed3)
	c3.Body.Close()
	if c3.StatusCode != http.StatusOK || claimed3.JobID != job.JobID {
		t.Fatalf("expected dynamically added w-3 to claim recovered job, got status=%d id=%q", c3.StatusCode, claimed3.JobID)
	}

	// Verify SSE streams buffered log + works
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/internal/admin/workers", nil)
	req.Header.Set("X-Worker-Token", "secret-worker-tok")
	listResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(listResp.Body)
	listResp.Body.Close()
	if !strings.Contains(string(raw), `"w-3"`) || !strings.Contains(string(raw), `"draining"`) {
		t.Fatalf("unexpected worker list: %s", string(raw))
	}
}
