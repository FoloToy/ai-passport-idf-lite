package protocol

import "time"

const (
	DefaultSDKVersion = "v5.5.3-c3-lite.1"
	TargetChip        = "esp32c3"
)

type SourceFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type Template struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	NameEn        string       `json:"name_en"`
	Description   string       `json:"description"`
	DescriptionEn string       `json:"description_en"`
	EditableFiles []string     `json:"editable_files"`
	Files         []SourceFile `json:"files"`
}

type TemplatesResponse struct {
	SDKVersion string     `json:"sdk_version"`
	Region     string     `json:"region"`
	Templates  []Template `json:"templates"`
}

type ClientMeta struct {
	Platform   string `json:"platform,omitempty"`
	AppVersion string `json:"app_version,omitempty"`
}

type CreateJobRequest struct {
	TemplateID string       `json:"template_id"`
	SDKVersion string       `json:"sdk_version,omitempty"`
	Files      []SourceFile `json:"files"`
	Client     *ClientMeta  `json:"client,omitempty"`
}

type Diagnostic struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Column   int    `json:"column,omitempty"`
	Severity string `json:"severity"` // error | warning | note
	Message  string `json:"message"`
}

type Artifact struct {
	ArtifactID   string    `json:"artifact_id"`
	Filename     string    `json:"filename"`
	DownloadURL  string    `json:"download_url"`
	SizeBytes    int64     `json:"size_bytes"`
	SHA256       string    `json:"sha256"`
	Target       string    `json:"target"`
	VerifyStatus string    `json:"verify_status"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type JobStatus string

const (
	StatusQueued    JobStatus = "queued"
	StatusRunning   JobStatus = "running"
	StatusSucceeded JobStatus = "succeeded"
	StatusFailed    JobStatus = "failed"
)

type JobView struct {
	JobID         string       `json:"job_id"`
	TemplateID    string       `json:"template_id"`
	SDKVersion    string       `json:"sdk_version"`
	Status        JobStatus    `json:"status"`
	Stage         string       `json:"stage"`
	CacheHit      bool         `json:"cache_hit"`
	QueuePosition int          `json:"queue_position,omitempty"`
	WorkerID      string       `json:"worker_id,omitempty"`
	ElapsedMs     int64        `json:"elapsed_ms,omitempty"`
	ErrorCode     string       `json:"error_code,omitempty"`
	ErrorMessage  string       `json:"error_message,omitempty"`
	Diagnostics   []Diagnostic `json:"diagnostics"`
	Artifact      *Artifact    `json:"artifact,omitempty"`
	LogTail       string       `json:"log_tail,omitempty"`
	CreatedAt     time.Time    `json:"created_at"`
	UpdatedAt     time.Time    `json:"updated_at"`
}

// --- Internal Worker Protocol ---

type WorkerRegisterRequest struct {
	WorkerID   string   `json:"worker_id"`
	Hostname   string   `json:"hostname"`
	Arch       string   `json:"arch"`
	Region     string   `json:"region"`
	SDKVersion string   `json:"sdk_version"`
	Slots      int      `json:"slots"`
	Tags       []string `json:"tags,omitempty"`
}

type WorkerHeartbeatRequest struct {
	WorkerID   string `json:"worker_id"`
	ActiveJobs int    `json:"active_jobs"`
	Draining   bool   `json:"draining"`
}

type WorkerInfo struct {
	WorkerID      string    `json:"worker_id"`
	Hostname      string    `json:"hostname"`
	Arch          string    `json:"arch"`
	Region        string    `json:"region"`
	SDKVersion    string    `json:"sdk_version"`
	Slots         int       `json:"slots"`
	ActiveJobs    int       `json:"active_jobs"`
	Draining      bool      `json:"draining"`
	Status        string    `json:"status"` // online | draining | offline
	LastHeartbeat time.Time `json:"last_heartbeat"`
	RegisteredAt  time.Time `json:"registered_at"`
}

type ClaimJobRequest struct {
	WorkerID string `json:"worker_id"`
	WaitSec  int    `json:"wait_sec,omitempty"`
}

type ClaimedJob struct {
	JobID      string       `json:"job_id"`
	TemplateID string       `json:"template_id"`
	SDKVersion string       `json:"sdk_version"`
	Files      []SourceFile `json:"files"`
	LeaseSec   int          `json:"lease_sec"`
}

type WorkerLogEvent struct {
	WorkerID string `json:"worker_id"`
	Stage    string `json:"stage,omitempty"`
	Line     string `json:"line,omitempty"`
}

type WorkerCompleteRequest struct {
	WorkerID     string       `json:"worker_id"`
	Status       JobStatus    `json:"status"` // succeeded | failed
	Stage        string       `json:"stage"`
	ElapsedMs    int64        `json:"elapsed_ms"`
	ErrorCode    string       `json:"error_code,omitempty"`
	ErrorMessage string       `json:"error_message,omitempty"`
	Diagnostics  []Diagnostic `json:"diagnostics,omitempty"`
	LogTail      string       `json:"log_tail,omitempty"`
	ArtifactB64  string       `json:"artifact_b64,omitempty"`
	SHA256       string       `json:"sha256,omitempty"`
	SizeBytes    int64        `json:"size_bytes,omitempty"`
	VerifyStatus string       `json:"verify_status,omitempty"`
}

type HealthResponse struct {
	OK           bool   `json:"ok"`
	Region       string `json:"region"`
	SDKVersion   string `json:"sdk_version"`
	PublicOrigin string `json:"public_origin"`
	OnlineWorker int    `json:"online_workers"`
	ReadySlots   int    `json:"ready_slots"`
	ActiveJobs   int    `json:"active_jobs"`
	QueueDepth   int    `json:"queue_depth"`
	CacheEntries int    `json:"cache_entries"`
}
