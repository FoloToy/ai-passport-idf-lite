package gateway

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/protocol"
	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/security"
)

type Config struct {
	Region           string
	SDKVersion       string
	PublicOrigin     string // e.g. https://build-ai-passport.folotoy.cn or https://dev-ai-passport.folotoy.cn
	WorkerToken      string
	ArtifactDir      string
	ArtifactTTL      time.Duration
	LeaseTimeout     time.Duration
	WorkerHeartbeat  time.Duration
	MaxRetries       int
	RateLimitPerMin  int
	Templates        []protocol.Template
}

type sseEvent struct {
	Event string
	Data  string
}

type jobRecord struct {
	view          protocol.JobView
	files         []protocol.SourceFile
	cacheKey      string
	attempts      int
	leaseDeadline time.Time
	logs          []string
	subscribers   map[chan sseEvent]struct{}
}

type cacheEntry struct {
	artifact   protocol.Artifact
	templateID string
	createdAt  time.Time
}

type workerRecord struct {
	info         protocol.WorkerInfo
	adminDrained bool
}

type rateBucket struct {
	windowStart time.Time
	count       int
}

type Server struct {
	cfg Config

	mu         sync.Mutex
	jobs       map[string]*jobRecord
	queue      []string
	queueWake  chan struct{}
	cache      map[string]*cacheEntry
	artifacts  map[string]*protocol.Artifact
	workers    map[string]*workerRecord
	rateLimits map[string]*rateBucket

	stopCh chan struct{}
}

func NewServer(cfg Config) (*Server, error) {
	if cfg.SDKVersion == "" {
		cfg.SDKVersion = protocol.DefaultSDKVersion
	}
	if cfg.Region == "" {
		cfg.Region = "cn"
	}
	if cfg.ArtifactTTL <= 0 {
		cfg.ArtifactTTL = 24 * time.Hour
	}
	if cfg.LeaseTimeout <= 0 {
		cfg.LeaseTimeout = 45 * time.Second
	}
	if cfg.WorkerHeartbeat <= 0 {
		cfg.WorkerHeartbeat = 35 * time.Second
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = 2
	}
	if cfg.RateLimitPerMin <= 0 {
		cfg.RateLimitPerMin = 60
	}
	if cfg.ArtifactDir == "" {
		cfg.ArtifactDir = "./data/artifacts"
	}
	if err := os.MkdirAll(cfg.ArtifactDir, 0o755); err != nil {
		return nil, fmt.Errorf("create artifact dir: %w", err)
	}
	cfg.PublicOrigin = strings.TrimRight(cfg.PublicOrigin, "/")

	s := &Server{
		cfg:        cfg,
		jobs:       make(map[string]*jobRecord),
		queue:      make([]string, 0),
		queueWake:  make(chan struct{}, 1),
		cache:      make(map[string]*cacheEntry),
		artifacts:  make(map[string]*protocol.Artifact),
		workers:    make(map[string]*workerRecord),
		rateLimits: make(map[string]*rateBucket),
		stopCh:     make(chan struct{}),
	}
	go s.janitorLoop()
	return s, nil
}

func (s *Server) Close() {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-CSRF-Token, X-Worker-Token")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		p := r.URL.Path
		switch {
		// Public Cloud Build API
		case p == "/api/v1/cloud-build/health" && r.Method == http.MethodGet:
			s.handleHealth(w, r)
		case p == "/api/v1/cloud-build/templates" && r.Method == http.MethodGet:
			s.handleTemplates(w, r)
		case p == "/api/v1/cloud-build/jobs" && r.Method == http.MethodPost:
			s.handleCreateJob(w, r)
		case strings.HasPrefix(p, "/api/v1/cloud-build/jobs/"):
			s.routeJobPublic(w, r, strings.TrimPrefix(p, "/api/v1/cloud-build/jobs/"))
		case strings.HasPrefix(p, "/api/v1/cloud-build/artifacts/"):
			s.handleDownloadArtifact(w, r, strings.TrimPrefix(p, "/api/v1/cloud-build/artifacts/"))

		// Internal Worker & Admin API
		case strings.HasPrefix(p, "/internal/"):
			if !s.authorizeWorker(r) {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid worker token")
				return
			}
			s.routeInternal(w, r, p)
		default:
			writeError(w, http.StatusNotFound, "NOT_FOUND", "endpoint not found")
		}
	})
}

func (s *Server) routeJobPublic(w http.ResponseWriter, r *http.Request, tail string) {
	if strings.HasSuffix(tail, "/logs") && r.Method == http.MethodGet {
		jobID := strings.TrimSuffix(tail, "/logs")
		s.handleJobLogsSSE(w, r, jobID)
		return
	}
	if !strings.Contains(tail, "/") && r.Method == http.MethodGet {
		s.handleGetJob(w, r, tail)
		return
	}
	writeError(w, http.StatusNotFound, "NOT_FOUND", "unknown job route")
}

func (s *Server) routeInternal(w http.ResponseWriter, r *http.Request, p string) {
	switch {
	case p == "/internal/workers/register" && r.Method == http.MethodPost:
		s.handleWorkerRegister(w, r)
	case p == "/internal/workers/heartbeat" && r.Method == http.MethodPost:
		s.handleWorkerHeartbeat(w, r)
	case p == "/internal/workers/deregister" && r.Method == http.MethodPost:
		s.handleWorkerDeregister(w, r)
	case p == "/internal/workers/claim" && r.Method == http.MethodPost:
		s.handleWorkerClaim(w, r)
	case strings.HasPrefix(p, "/internal/workers/jobs/") && strings.HasSuffix(p, "/log") && r.Method == http.MethodPost:
		jobID := strings.TrimSuffix(strings.TrimPrefix(p, "/internal/workers/jobs/"), "/log")
		s.handleWorkerLog(w, r, jobID)
	case strings.HasPrefix(p, "/internal/workers/jobs/") && strings.HasSuffix(p, "/complete") && r.Method == http.MethodPost:
		jobID := strings.TrimSuffix(strings.TrimPrefix(p, "/internal/workers/jobs/"), "/complete")
		s.handleWorkerComplete(w, r, jobID)
	case p == "/internal/admin/workers" && r.Method == http.MethodGet:
		s.handleAdminListWorkers(w, r)
	case strings.HasPrefix(p, "/internal/admin/workers/") && strings.HasSuffix(p, "/drain") && r.Method == http.MethodPost:
		workerID := strings.TrimSuffix(strings.TrimPrefix(p, "/internal/admin/workers/"), "/drain")
		s.handleAdminDrainWorker(w, r, workerID)
	default:
		writeError(w, http.StatusNotFound, "NOT_FOUND", "unknown internal route")
	}
}

func (s *Server) authorizeWorker(r *http.Request) bool {
	if s.cfg.WorkerToken == "" {
		return true
	}
	tok := strings.TrimSpace(r.Header.Get("X-Worker-Token"))
	if tok == "" {
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(auth, "Bearer ") {
			tok = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
	}
	return subtle.ConstantTimeCompare([]byte(tok), []byte(s.cfg.WorkerToken)) == 1
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	s.mu.Lock()
	onlineWorkers := 0
	readySlots := 0
	activeJobs := 0
	for _, wr := range s.workers {
		if now.Sub(wr.info.LastHeartbeat) <= s.cfg.WorkerHeartbeat {
			onlineWorkers++
			activeJobs += wr.info.ActiveJobs
			if !wr.info.Draining && !wr.adminDrained {
				avail := wr.info.Slots - wr.info.ActiveJobs
				if avail > 0 {
					readySlots += avail
				}
			}
		}
	}
	resp := protocol.HealthResponse{
		OK:           true,
		Region:       s.cfg.Region,
		SDKVersion:   s.cfg.SDKVersion,
		PublicOrigin: s.resolvePublicOrigin(r),
		OnlineWorker: onlineWorkers,
		ReadySlots:   readySlots,
		ActiveJobs:   activeJobs,
		QueueDepth:   len(s.queue),
		CacheEntries: len(s.cache),
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleTemplates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, protocol.TemplatesResponse{
		SDKVersion: s.cfg.SDKVersion,
		Region:     s.cfg.Region,
		Templates:  s.cfg.Templates,
	})
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	if !s.allowRequest(clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "too many build requests; please wait a moment")
		return
	}

	var req protocol.CreateJobRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid request body: "+err.Error())
		return
	}

	files, err := security.ValidateAndNormalize(req.Files)
	if err != nil {
		var ve *security.ValidationError
		if errors.As(err, &ve) {
			writeError(w, http.StatusBadRequest, ve.Code, ve.Message)
			return
		}
		writeError(w, http.StatusBadRequest, "VALIDATION_FAILED", err.Error())
		return
	}

	sdkVersion := strings.TrimSpace(req.SDKVersion)
	if sdkVersion == "" {
		sdkVersion = s.cfg.SDKVersion
	}
	templateID := strings.TrimSpace(req.TemplateID)
	if templateID == "" {
		templateID = "starter"
	}

	cacheKey := computeCacheKey(sdkVersion, files)
	now := time.Now().UTC()
	jobID := "bld_" + randomHex(8)
	publicOrigin := s.resolvePublicOrigin(r)

	s.mu.Lock()
	if ce, ok := s.cache[cacheKey]; ok && ce.artifact.ExpiresAt.After(now) {
		if _, statErr := os.Stat(s.artifactPath(ce.artifact.ArtifactID)); statErr == nil {
			art := ce.artifact
			art.DownloadURL = s.buildDownloadURL(publicOrigin, art.ArtifactID)
			view := protocol.JobView{
				JobID:       jobID,
				TemplateID:  templateID,
				SDKVersion:  sdkVersion,
				Status:      protocol.StatusSucceeded,
				Stage:       "done",
				CacheHit:    true,
				ElapsedMs:   1,
				Diagnostics: []protocol.Diagnostic{},
				Artifact:    &art,
				CreatedAt:   now,
				UpdatedAt:   now,
			}
			s.jobs[jobID] = &jobRecord{
				view:        view,
				files:       files,
				cacheKey:    cacheKey,
				logs:        []string{"[cloud-build] Cache hit! Returning verified merged.bin immediately."},
				subscribers: make(map[chan sseEvent]struct{}),
			}
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, view)
			return
		}
		delete(s.cache, cacheKey)
	}

	view := protocol.JobView{
		JobID:         jobID,
		TemplateID:    templateID,
		SDKVersion:    sdkVersion,
		Status:        protocol.StatusQueued,
		Stage:         "queued",
		CacheHit:      false,
		QueuePosition: len(s.queue) + 1,
		Diagnostics:   []protocol.Diagnostic{},
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	s.jobs[jobID] = &jobRecord{
		view:        view,
		files:       files,
		cacheKey:    cacheKey,
		logs:        []string{"[cloud-build] Job queued, waiting for an available warm worker..."},
		subscribers: make(map[chan sseEvent]struct{}),
	}
	s.queue = append(s.queue, jobID)
	s.mu.Unlock()

	s.signalQueue()
	writeJSON(w, http.StatusAccepted, view)
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request, jobID string) {
	publicOrigin := s.resolvePublicOrigin(r)
	s.mu.Lock()
	jr, ok := s.jobs[jobID]
	if !ok {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "JOB_NOT_FOUND", "job not found")
		return
	}
	view := s.snapshotViewLocked(jr, publicOrigin)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleJobLogsSSE(w http.ResponseWriter, r *http.Request, jobID string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "SSE_UNSUPPORTED", "streaming unsupported")
		return
	}
	publicOrigin := s.resolvePublicOrigin(r)

	s.mu.Lock()
	jr, exists := s.jobs[jobID]
	if !exists {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "JOB_NOT_FOUND", "job not found")
		return
	}
	backlog := append([]string(nil), jr.logs...)
	view := s.snapshotViewLocked(jr, publicOrigin)
	terminal := view.Status == protocol.StatusSucceeded || view.Status == protocol.StatusFailed
	var ch chan sseEvent
	if !terminal {
		ch = make(chan sseEvent, 128)
		jr.subscribers[ch] = struct{}{}
	}
	s.mu.Unlock()

	if ch != nil {
		defer func() {
			s.mu.Lock()
			delete(jr.subscribers, ch)
			s.mu.Unlock()
		}()
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeSSE(w, "stage", mustJSON(map[string]any{"status": view.Status, "stage": view.Stage, "queue_position": view.QueuePosition}))
	for _, line := range backlog {
		writeSSE(w, "log", mustJSON(map[string]string{"line": line}))
	}
	if terminal {
		writeSSE(w, "result", mustJSON(view))
		flusher.Flush()
		return
	}
	flusher.Flush()

	pingTicker := time.NewTicker(15 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-pingTicker.C:
			_, _ = io.WriteString(w, ": ping\n\n")
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			// Re-resolve download_url dynamically on result events.
			if ev.Event == "result" {
				s.mu.Lock()
				latest := s.snapshotViewLocked(jr, publicOrigin)
				s.mu.Unlock()
				writeSSE(w, "result", mustJSON(latest))
				flusher.Flush()
				return
			}
			writeSSE(w, ev.Event, ev.Data)
			flusher.Flush()
		}
	}
}

func (s *Server) handleDownloadArtifact(w http.ResponseWriter, r *http.Request, tail string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "only GET and HEAD are supported")
		return
	}
	parts := strings.Split(tail, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] != "merged.bin" {
		writeError(w, http.StatusNotFound, "ARTIFACT_NOT_FOUND", "invalid artifact path")
		return
	}
	artifactID := parts[0]
	if !isSafeID(artifactID) {
		writeError(w, http.StatusBadRequest, "INVALID_ARTIFACT_ID", "invalid artifact id")
		return
	}

	s.mu.Lock()
	art, ok := s.artifacts[artifactID]
	s.mu.Unlock()
	if !ok || time.Now().After(art.ExpiresAt) {
		writeError(w, http.StatusNotFound, "ARTIFACT_EXPIRED", "artifact not found or expired")
		return
	}

	fp := s.artifactPath(artifactID)
	f, err := os.Open(fp)
	if err != nil {
		writeError(w, http.StatusNotFound, "ARTIFACT_MISSING", "artifact file missing")
		return
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "STAT_FAILED", "cannot stat artifact")
		return
	}

	// Explicit 200 OK + exact Content-Length for ESP32-C3 Recovery v4 compatibility.
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	w.Header().Set("Content-Disposition", `attachment; filename="merged.bin"`)
	w.Header().Set("ETag", `"`+art.SHA256+`"`)
	w.Header().Set("X-Firmware-SHA256", art.SHA256)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("Accept-Ranges", "none")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, f)
}

// --- Internal Worker Handlers ---

func (s *Server) handleWorkerRegister(w http.ResponseWriter, r *http.Request) {
	var req protocol.WorkerRegisterRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if strings.TrimSpace(req.WorkerID) == "" {
		writeError(w, http.StatusBadRequest, "MISSING_WORKER_ID", "worker_id is required")
		return
	}
	if req.Slots <= 0 {
		req.Slots = 1
	}
	now := time.Now().UTC()
	s.mu.Lock()
	existing := s.workers[req.WorkerID]
	adminDrained := existing != nil && existing.adminDrained
	status := "online"
	if adminDrained {
		status = "draining"
	}
	s.workers[req.WorkerID] = &workerRecord{
		info: protocol.WorkerInfo{
			WorkerID:      req.WorkerID,
			Hostname:      req.Hostname,
			Arch:          req.Arch,
			Region:        req.Region,
			SDKVersion:    req.SDKVersion,
			Slots:         req.Slots,
			ActiveJobs:    0,
			Draining:      adminDrained,
			Status:        status,
			LastHeartbeat: now,
			RegisteredAt:  now,
		},
		adminDrained: adminDrained,
	}
	s.mu.Unlock()
	log.Printf("[gateway] worker registered: id=%s host=%s arch=%s slots=%d", req.WorkerID, req.Hostname, req.Arch, req.Slots)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "draining": adminDrained})
}

func (s *Server) handleWorkerHeartbeat(w http.ResponseWriter, r *http.Request) {
	var req protocol.WorkerHeartbeatRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	now := time.Now().UTC()
	s.mu.Lock()
	wr, ok := s.workers[req.WorkerID]
	if !ok {
		wr = &workerRecord{
			info: protocol.WorkerInfo{
				WorkerID:     req.WorkerID,
				Slots:        1,
				RegisteredAt: now,
			},
		}
		s.workers[req.WorkerID] = wr
	}
	wr.info.LastHeartbeat = now
	wr.info.ActiveJobs = req.ActiveJobs
	wr.info.Draining = req.Draining || wr.adminDrained
	if wr.info.Draining {
		wr.info.Status = "draining"
	} else {
		wr.info.Status = "online"
	}
	draining := wr.info.Draining
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "draining": draining})
}

func (s *Server) handleWorkerDeregister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkerID string `json:"worker_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	s.mu.Lock()
	delete(s.workers, req.WorkerID)
	s.mu.Unlock()
	log.Printf("[gateway] worker deregistered: id=%s", req.WorkerID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleWorkerClaim(w http.ResponseWriter, r *http.Request) {
	var req protocol.ClaimJobRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if req.WorkerID == "" {
		writeError(w, http.StatusBadRequest, "MISSING_WORKER_ID", "worker_id is required")
		return
	}
	waitSec := req.WaitSec
	if waitSec <= 0 {
		waitSec = 10
	}
	if waitSec > 25 {
		waitSec = 25
	}
	deadline := time.NewTimer(time.Duration(waitSec) * time.Second)
	defer deadline.Stop()

	for {
		s.mu.Lock()
		if wr, ok := s.workers[req.WorkerID]; ok {
			wr.info.LastHeartbeat = time.Now().UTC()
			if wr.adminDrained || wr.info.Draining {
				s.mu.Unlock()
				w.Header().Set("X-Worker-Drain", "1")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if len(s.queue) > 0 {
			jobID := s.queue[0]
			s.queue = s.queue[1:]
			jr, ok := s.jobs[jobID]
			if !ok || jr.view.Status != protocol.StatusQueued {
				s.mu.Unlock()
				continue
			}
			now := time.Now().UTC()
			jr.attempts++
			jr.view.Status = protocol.StatusRunning
			jr.view.Stage = "compiling"
			jr.view.QueuePosition = 0
			jr.view.WorkerID = req.WorkerID
			jr.view.UpdatedAt = now
			jr.leaseDeadline = now.Add(s.cfg.LeaseTimeout)
			if wr, ok := s.workers[req.WorkerID]; ok {
				wr.info.ActiveJobs++
			}
			line := fmt.Sprintf("[cloud-build] Claimed by worker %s (attempt %d)", req.WorkerID, jr.attempts)
			jr.logs = append(jr.logs, line)
			s.broadcastLocked(jr, sseEvent{Event: "stage", Data: mustJSON(map[string]any{"status": jr.view.Status, "stage": jr.view.Stage, "worker_id": req.WorkerID})})
			s.broadcastLocked(jr, sseEvent{Event: "log", Data: mustJSON(map[string]string{"line": line})})

			claimed := protocol.ClaimedJob{
				JobID:      jr.view.JobID,
				TemplateID: jr.view.TemplateID,
				SDKVersion: jr.view.SDKVersion,
				Files:      append([]protocol.SourceFile(nil), jr.files...),
				LeaseSec:   int(s.cfg.LeaseTimeout.Seconds()),
			}
			s.mu.Unlock()
			writeJSON(w, http.StatusOK, claimed)
			return
		}
		s.mu.Unlock()

		select {
		case <-r.Context().Done():
			return
		case <-s.stopCh:
			w.WriteHeader(http.StatusNoContent)
			return
		case <-deadline.C:
			w.WriteHeader(http.StatusNoContent)
			return
		case <-s.queueWake:
			// Try claiming again
		}
	}
}

func (s *Server) handleWorkerLog(w http.ResponseWriter, r *http.Request, jobID string) {
	var ev protocol.WorkerLogEvent
	if err := json.NewDecoder(io.LimitReader(r.Body, 64*1024)).Decode(&ev); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	s.mu.Lock()
	jr, ok := s.jobs[jobID]
	if !ok {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "JOB_NOT_FOUND", "job not found")
		return
	}
	if jr.view.Status == protocol.StatusRunning && jr.view.WorkerID == ev.WorkerID {
		now := time.Now().UTC()
		jr.leaseDeadline = now.Add(s.cfg.LeaseTimeout)
		jr.view.UpdatedAt = now
		if ev.Stage != "" && ev.Stage != jr.view.Stage {
			jr.view.Stage = ev.Stage
			s.broadcastLocked(jr, sseEvent{Event: "stage", Data: mustJSON(map[string]any{"status": jr.view.Status, "stage": jr.view.Stage})})
		}
		if ev.Line != "" {
			if len(jr.logs) < 2000 {
				jr.logs = append(jr.logs, ev.Line)
			}
			s.broadcastLocked(jr, sseEvent{Event: "log", Data: mustJSON(map[string]string{"line": ev.Line})})
		}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleWorkerComplete(w http.ResponseWriter, r *http.Request, jobID string) {
	// Limit artifact upload to 16 MB (base64 of <= 8 MB merged.bin is ~11 MB)
	var req protocol.WorkerCompleteRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	var savedArtifact *protocol.Artifact
	if req.Status == protocol.StatusSucceeded {
		raw, err := base64.StdEncoding.DecodeString(req.ArtifactB64)
		if err != nil || len(raw) == 0 {
			writeError(w, http.StatusBadRequest, "INVALID_ARTIFACT", "missing or invalid base64 artifact")
			return
		}
		sum := sha256.Sum256(raw)
		actualSHA := hex.EncodeToString(sum[:])
		if req.SHA256 != "" && !strings.EqualFold(req.SHA256, actualSHA) {
			writeError(w, http.StatusBadRequest, "SHA_MISMATCH", "artifact sha256 mismatch")
			return
		}
		if req.VerifyStatus != "PASS" {
			writeError(w, http.StatusBadRequest, "VERIFY_NOT_PASS", "artifact must pass verify_firmware.py")
			return
		}

		artifactID := "art_" + randomHex(12)
		dst := s.artifactPath(artifactID)
		tmp := dst + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o644); err != nil {
			writeError(w, http.StatusInternalServerError, "ARTIFACT_WRITE_FAILED", err.Error())
			return
		}
		if err := os.Rename(tmp, dst); err != nil {
			_ = os.Remove(tmp)
			writeError(w, http.StatusInternalServerError, "ARTIFACT_RENAME_FAILED", err.Error())
			return
		}
		savedArtifact = &protocol.Artifact{
			ArtifactID:   artifactID,
			Filename:     "merged.bin",
			DownloadURL:  s.buildDownloadURL(s.resolvePublicOrigin(r), artifactID),
			SizeBytes:    int64(len(raw)),
			SHA256:       actualSHA,
			Target:       protocol.TargetChip,
			VerifyStatus: "PASS",
			ExpiresAt:    time.Now().UTC().Add(s.cfg.ArtifactTTL),
		}
	}

	now := time.Now().UTC()
	s.mu.Lock()
	jr, ok := s.jobs[jobID]
	if !ok {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "JOB_NOT_FOUND", "job not found")
		return
	}
	if jr.view.Status == protocol.StatusSucceeded || jr.view.Status == protocol.StatusFailed {
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	jr.view.Status = req.Status
	jr.view.Stage = req.Stage
	jr.view.ElapsedMs = req.ElapsedMs
	jr.view.ErrorCode = req.ErrorCode
	jr.view.ErrorMessage = req.ErrorMessage
	if req.Diagnostics != nil {
		jr.view.Diagnostics = req.Diagnostics
	} else {
		jr.view.Diagnostics = []protocol.Diagnostic{}
	}
	jr.view.LogTail = req.LogTail
	jr.view.UpdatedAt = now
	if wr, ok := s.workers[req.WorkerID]; ok && wr.info.ActiveJobs > 0 {
		wr.info.ActiveJobs--
	}
	if savedArtifact != nil {
		jr.view.Artifact = savedArtifact
		s.artifacts[savedArtifact.ArtifactID] = savedArtifact
		s.cache[jr.cacheKey] = &cacheEntry{
			artifact:   *savedArtifact,
			templateID: jr.view.TemplateID,
			createdAt:  now,
		}
	}
	s.broadcastLocked(jr, sseEvent{Event: "result", Data: mustJSON(jr.view)})
	s.mu.Unlock()

	log.Printf("[gateway] job %s finished: status=%s elapsed=%dms worker=%s", jobID, req.Status, req.ElapsedMs, req.WorkerID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminListWorkers(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	s.mu.Lock()
	out := make([]protocol.WorkerInfo, 0, len(s.workers))
	for _, wr := range s.workers {
		info := wr.info
		if now.Sub(info.LastHeartbeat) > s.cfg.WorkerHeartbeat {
			info.Status = "offline"
		} else if wr.adminDrained || info.Draining {
			info.Status = "draining"
		} else {
			info.Status = "online"
		}
		out = append(out, info)
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].WorkerID < out[j].WorkerID })
	writeJSON(w, http.StatusOK, map[string]any{"workers": out})
}

func (s *Server) handleAdminDrainWorker(w http.ResponseWriter, r *http.Request, workerID string) {
	s.mu.Lock()
	wr, ok := s.workers[workerID]
	if !ok {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, "WORKER_NOT_FOUND", "worker not found")
		return
	}
	wr.adminDrained = true
	wr.info.Draining = true
	wr.info.Status = "draining"
	s.mu.Unlock()
	log.Printf("[gateway] admin requested drain for worker %s", workerID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "worker_id": workerID, "status": "draining"})
}

// --- Background Maintenance ---

func (s *Server) janitorLoop() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.reapAndRecover(time.Now().UTC())
		}
	}
}

func (s *Server) reapAndRecover(now time.Time) {
	requeued := false
	s.mu.Lock()
	// 1. Recover expired job leases
	for _, jr := range s.jobs {
		if jr.view.Status != protocol.StatusRunning {
			continue
		}
		if !jr.leaseDeadline.IsZero() && now.After(jr.leaseDeadline) {
			if jr.attempts < s.cfg.MaxRetries {
				log.Printf("[gateway] lease expired for job %s (worker %s), re-queueing", jr.view.JobID, jr.view.WorkerID)
				jr.view.Status = protocol.StatusQueued
				jr.view.Stage = "queued"
				jr.view.WorkerID = ""
				jr.view.UpdatedAt = now
				jr.leaseDeadline = time.Time{}
				line := "[cloud-build] Worker lease expired; re-queueing job to another worker..."
				jr.logs = append(jr.logs, line)
				s.broadcastLocked(jr, sseEvent{Event: "log", Data: mustJSON(map[string]string{"line": line})})
				s.queue = append(s.queue, jr.view.JobID)
				requeued = true
			} else {
				jr.view.Status = protocol.StatusFailed
				jr.view.Stage = "failed"
				jr.view.ErrorCode = "WORKER_TIMEOUT"
				jr.view.ErrorMessage = "build timed out after retries"
				jr.view.UpdatedAt = now
				s.broadcastLocked(jr, sseEvent{Event: "result", Data: mustJSON(jr.view)})
			}
		}
	}

	// 2. Clean expired artifacts & cache entries
	for id, art := range s.artifacts {
		if now.After(art.ExpiresAt) {
			_ = os.Remove(s.artifactPath(id))
			delete(s.artifacts, id)
		}
	}
	for k, ce := range s.cache {
		if now.After(ce.artifact.ExpiresAt) {
			delete(s.cache, k)
		}
	}
	s.mu.Unlock()

	if requeued {
		s.signalQueue()
	}
}

// --- Helpers ---

func (s *Server) snapshotViewLocked(jr *jobRecord, publicOrigin string) protocol.JobView {
	v := jr.view
	if v.Status == protocol.StatusQueued {
		for idx, id := range s.queue {
			if id == v.JobID {
				v.QueuePosition = idx + 1
				break
			}
		}
	}
	if v.Artifact != nil {
		artCopy := *v.Artifact
		artCopy.DownloadURL = s.buildDownloadURL(publicOrigin, artCopy.ArtifactID)
		v.Artifact = &artCopy
	}
	return v
}

func (s *Server) broadcastLocked(jr *jobRecord, ev sseEvent) {
	for ch := range jr.subscribers {
		select {
		case ch <- ev:
		default:
			// Drop slow consumer log line; result event gets retried by draining 1 element
			if ev.Event == "result" {
				select {
				case <-ch:
				default:
				}
				select {
				case ch <- ev:
				default:
				}
			}
		}
	}
}

func (s *Server) signalQueue() {
	select {
	case s.queueWake <- struct{}{}:
	default:
	}
}

func (s *Server) allowRequest(ip string) bool {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.rateLimits[ip]
	if !ok || now.Sub(b.windowStart) >= time.Minute {
		s.rateLimits[ip] = &rateBucket{windowStart: now, count: 1}
		return true
	}
	if b.count >= s.cfg.RateLimitPerMin {
		return false
	}
	b.count++
	return true
}

func (s *Server) artifactPath(artifactID string) string {
	return filepath.Join(s.cfg.ArtifactDir, artifactID+".bin")
}

func (s *Server) resolvePublicOrigin(r *http.Request) string {
	if s.cfg.PublicOrigin != "" {
		return s.cfg.PublicOrigin
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Host
	if xfHost := r.Header.Get("X-Forwarded-Host"); xfHost != "" {
		host = xfHost
	}
	return scheme + "://" + host
}

func (s *Server) buildDownloadURL(origin, artifactID string) string {
	return strings.TrimRight(origin, "/") + "/api/v1/cloud-build/artifacts/" + artifactID + "/merged.bin"
}

func computeCacheKey(sdkVersion string, files []protocol.SourceFile) string {
	sorted := append([]protocol.SourceFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	h := sha256.New()
	h.Write([]byte(sdkVersion))
	h.Write([]byte{0})
	for _, f := range sorted {
		h.Write([]byte(f.Path))
		h.Write([]byte{0})
		h.Write([]byte(f.Content))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func isSafeID(s string) bool {
	if len(s) < 4 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return strings.TrimSpace(xri)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{
		"error_code": code,
		"error":      msg,
	})
}

func writeSSE(w io.Writer, event, data string) {
	_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
