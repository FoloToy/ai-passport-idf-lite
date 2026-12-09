package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/protocol"
	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/worker"
)

func main() {
	gatewayURL := strings.TrimRight(envOr("GATEWAY_URL", "http://gateway:8795"), "/")
	workerToken := os.Getenv("WORKER_TOKEN")
	region := envOr("REGION", "cn")
	sdkVersion := envOr("SDK_VERSION", protocol.DefaultSDKVersion)
	slots := envInt("WORKER_SLOTS", 1)
	timeoutSec := envInt("BUILD_TIMEOUT_SEC", 40)

	hostname, _ := os.Hostname()
	workerID := os.Getenv("WORKER_ID")
	if workerID == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		workerID = fmt.Sprintf("wrk-%s-%s", sanitizeHost(hostname), hex.EncodeToString(b))
	}

	runner, err := worker.NewRunner(worker.Config{
		StarterBaseDir: envOr("STARTER_BASE_DIR", "/opt/starter-base"),
		StarterMainDir: envOr("STARTER_MAIN_DIR", "/opt/starter-base-main"),
		WorkRoot:       envOr("WORK_ROOT", "/tmp/cloud-build-work"),
		IDFPath:        envOr("IDF_PATH", "/opt/ai-passport-sdk/esp-idf-c3"),
		ToolchainBin:   envOr("TOOLCHAIN_BIN", "/opt/ai-passport-sdk/riscv32-esp-elf-c3/bin"),
		PythonEnvPath:  envOr("IDF_PYTHON_ENV_PATH", "/opt/ai-passport-sdk/python_env"),
		BuildTimeout:   time.Duration(timeoutSec) * time.Second,
		Slots:          slots,
	})
	if err != nil {
		log.Fatalf("[worker] init runner: %v", err)
	}

	client := &http.Client{Timeout: 40 * time.Second}
	var activeJobs atomic.Int32
	var draining atomic.Bool

	// Graceful drain on SIGTERM / SIGINT: stop claiming new jobs, wait for active builds to finish!
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		sig := <-sigCh
		log.Printf("[worker] received %s: entering graceful drain mode...", sig)
		draining.Store(true)
	}()

	// Register with retry until gateway is reachable
	for !draining.Load() {
		err := postWorkerJSON(client, gatewayURL+"/internal/workers/register", workerToken, protocol.WorkerRegisterRequest{
			WorkerID:   workerID,
			Hostname:   hostname,
			Arch:       runtime.GOARCH,
			Region:     region,
			SDKVersion: sdkVersion,
			Slots:      slots,
		}, nil)
		if err == nil {
			log.Printf("[worker] registered as %s (slots=%d, gateway=%s)", workerID, slots, gatewayURL)
			break
		}
		log.Printf("[worker] waiting for gateway (%v)...", err)
		time.Sleep(2 * time.Second)
	}

	// Heartbeat loop
	hbStop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-hbStop:
				return
			case <-ticker.C:
				var resp struct {
					Draining bool `json:"draining"`
				}
				err := postWorkerJSON(client, gatewayURL+"/internal/workers/heartbeat", workerToken, protocol.WorkerHeartbeatRequest{
					WorkerID:   workerID,
					ActiveJobs: int(activeJobs.Load()),
					Draining:   draining.Load(),
				}, &resp)
				if err == nil && resp.Draining && !draining.Load() {
					log.Printf("[worker] gateway requested drain; stopping new claims...")
					draining.Store(true)
				}
			}
		}
	}()

	// Spawn `slots` concurrent consumer loops
	var wg sync.WaitGroup
	for i := 0; i < slots; i++ {
		wg.Add(1)
		go func(slotIdx int) {
			defer wg.Done()
			for !draining.Load() {
				job, shouldDrain, err := claimNext(client, gatewayURL, workerToken, workerID)
				if shouldDrain {
					log.Printf("[worker] gateway signaled drain on claim; exiting consumer %d", slotIdx)
					draining.Store(true)
					return
				}
				if err != nil {
					log.Printf("[worker] claim error: %v", err)
					time.Sleep(2 * time.Second)
					continue
				}
				if job == nil {
					continue
				}

				activeJobs.Add(1)
				log.Printf("[worker] slot-%d building job %s (template=%s)", slotIdx, job.JobID, job.TemplateID)
				res := runner.Build(context.Background(), *job, func(stage, line string) {
					_ = postWorkerJSON(client, gatewayURL+"/internal/workers/jobs/"+job.JobID+"/log", workerToken, protocol.WorkerLogEvent{
						WorkerID: workerID,
						Stage:    stage,
						Line:     line,
					}, nil)
				})

				comp := protocol.WorkerCompleteRequest{
					WorkerID:     workerID,
					Status:       res.Status,
					Stage:        res.Stage,
					ElapsedMs:    res.ElapsedMs,
					ErrorCode:    res.ErrorCode,
					ErrorMessage: res.ErrorMessage,
					Diagnostics:  res.Diagnostics,
					LogTail:      res.LogTail,
					SHA256:       res.SHA256,
					SizeBytes:    int64(len(res.Artifact)),
					VerifyStatus: res.VerifyStatus,
				}
				if len(res.Artifact) > 0 {
					comp.ArtifactB64 = base64.StdEncoding.EncodeToString(res.Artifact)
				}
				if err := postWorkerJSON(client, gatewayURL+"/internal/workers/jobs/"+job.JobID+"/complete", workerToken, comp, nil); err != nil {
					log.Printf("[worker] report complete failed for %s: %v", job.JobID, err)
				} else {
					log.Printf("[worker] finished job %s: status=%s elapsed=%dms", job.JobID, res.Status, res.ElapsedMs)
				}
				activeJobs.Add(-1)
			}
		}(i)
	}

	wg.Wait()
	close(hbStop)
	_ = postWorkerJSON(client, gatewayURL+"/internal/workers/deregister", workerToken, map[string]string{"worker_id": workerID}, nil)
	log.Printf("[worker] %s drained and exited cleanly.", workerID)
}

func claimNext(client *http.Client, gatewayURL, token, workerID string) (*protocol.ClaimedJob, bool, error) {
	b, _ := json.Marshal(protocol.ClaimJobRequest{WorkerID: workerID, WaitSec: 12})
	req, err := http.NewRequest(http.MethodPost, gatewayURL+"/internal/workers/claim", bytes.NewReader(b))
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Worker-Token", token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()

	if resp.Header.Get("X-Worker-Drain") == "1" {
		return nil, true, nil
	}
	if resp.StatusCode == http.StatusNoContent {
		return nil, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, false, fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var job protocol.ClaimedJob
	if err := json.NewDecoder(resp.Body).Decode(&job); err != nil {
		return nil, false, err
	}
	return &job, false, nil
}

func postWorkerJSON(client *http.Client, url, token string, payload any, out any) error {
	b, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Worker-Token", token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func sanitizeHost(h string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(h) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
		if b.Len() >= 16 {
			break
		}
	}
	if b.Len() == 0 {
		return "node"
	}
	return b.String()
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}
