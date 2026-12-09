package worker

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/diagnostics"
	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/protocol"
	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/security"
)

type Config struct {
	StarterBaseDir string        // Pre-warmed project directory (with build/ + managed_components/)
	StarterMainDir string        // Read-only pristine copy of main/ (defaults to StarterBaseDir/main)
	WorkRoot       string        // Writable root for extra slots when Slots > 1
	IDFPath        string        // e.g. /opt/ai-passport-sdk/esp-idf-c3
	ToolchainBin   string        // e.g. /opt/ai-passport-sdk/riscv32-esp-elf-c3/bin
	PythonEnvPath  string        // e.g. /opt/ai-passport-sdk/python_env
	BuildTimeout   time.Duration // Hard timeout per build (default 40s)
	Slots          int
}

type BuildResult struct {
	Status       protocol.JobStatus
	Stage        string
	ElapsedMs    int64
	ErrorCode    string
	ErrorMessage string
	Diagnostics  []protocol.Diagnostic
	LogTail      string
	Artifact     []byte
	SHA256       string
	VerifyStatus string
}

type LogCallback func(stage, line string)

// ExecFn allows injecting a fake compiler in unit tests.
type ExecFn func(ctx context.Context, slotDir string, env []string, onLine func(string)) (string, error)

type Runner struct {
	cfg    Config
	slots  chan int
	execFn ExecFn
}

func NewRunner(cfg Config) (*Runner, error) {
	if cfg.Slots <= 0 {
		cfg.Slots = 1
	}
	if cfg.BuildTimeout <= 0 {
		cfg.BuildTimeout = 40 * time.Second
	}
	if cfg.StarterMainDir == "" {
		cfg.StarterMainDir = filepath.Join(cfg.StarterBaseDir, "main")
	}
	if err := os.MkdirAll(cfg.WorkRoot, 0o755); err != nil {
		return nil, fmt.Errorf("create work root: %w", err)
	}
	r := &Runner{
		cfg:   cfg,
		slots: make(chan int, cfg.Slots),
	}
	r.execFn = r.defaultExecBuild
	for i := 0; i < cfg.Slots; i++ {
		if err := r.prepareSlot(i); err != nil {
			return nil, fmt.Errorf("prepare slot %d: %w", i, err)
		}
		r.slots <- i
	}
	return r, nil
}

func (r *Runner) slotDir(slot int) string {
	// Slot 0 uses StarterBaseDir in-place when StarterMainDir is a separate pristine backup,
	// preserving CMakeCache.txt absolute paths for instant ~3.5s incremental builds.
	if slot == 0 && r.cfg.StarterMainDir != filepath.Join(r.cfg.StarterBaseDir, "main") {
		return r.cfg.StarterBaseDir
	}
	return filepath.Join(r.cfg.WorkRoot, fmt.Sprintf("slot-%d", slot))
}

func (r *Runner) prepareSlot(slot int) error {
	dst := r.slotDir(slot)
	if dst == r.cfg.StarterBaseDir {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dst, "build", "build.ninja")); err == nil {
		return nil
	}
	_ = os.RemoveAll(dst)
	cmd := exec.Command("bash", "-c", fmt.Sprintf(`cp -Rp "%s" "%s" && chmod -R u+w "%s"`, r.cfg.StarterBaseDir, dst, dst))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("copy starter base to slot %d: %v (%s)", slot, err, string(out))
	}
	return nil
}

func writeIfChanged(path string, data []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	return os.WriteFile(path, data, 0o644)
}

// resetSlotMain restores only editable files (main/app_case.c and main/app_case.h)
// from the read-only StarterMainDir, keeping main/CMakeLists.txt and all precompiled
// build/ objects untouched so Ninja executes a ~2-3s single-file incremental rebuild.
func (r *Runner) resetSlotMain(slotDir string) error {
	for _, name := range []string{"app_case.c", "app_case.h"} {
		src := filepath.Join(r.cfg.StarterMainDir, name)
		dst := filepath.Join(slotDir, "main", name)
		data, err := os.ReadFile(src)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("read pristine %s: %w", name, err)
		}
		if err := writeIfChanged(dst, data); err != nil {
			return fmt.Errorf("restore %s: %w", name, err)
		}
	}
	for _, stale := range []string{
		filepath.Join(slotDir, "build", "merged.bin"),
		filepath.Join(slotDir, "build", "FoloToy-AI-Passport-full.bin"),
	} {
		_ = os.Remove(stale)
	}
	return nil
}

func (r *Runner) Build(ctx context.Context, job protocol.ClaimedJob, onLog LogCallback) BuildResult {
	start := time.Now()
	emit := func(stage, line string) {
		if onLog != nil {
			onLog(stage, line)
		}
	}

	// Re-validate defense-in-depth on the worker side.
	files, err := security.ValidateAndNormalize(job.Files)
	if err != nil {
		return BuildResult{
			Status:       protocol.StatusFailed,
			Stage:        "validating",
			ElapsedMs:    time.Since(start).Milliseconds(),
			ErrorCode:    "SECURITY_REJECTED",
			ErrorMessage: err.Error(),
			Diagnostics:  []protocol.Diagnostic{},
		}
	}

	// Acquire a warm workspace slot.
	var slot int
	select {
	case slot = <-r.slots:
		defer func() { r.slots <- slot }()
	case <-ctx.Done():
		return BuildResult{
			Status:       protocol.StatusFailed,
			Stage:        "cancelled",
			ElapsedMs:    time.Since(start).Milliseconds(),
			ErrorCode:    "CANCELLED",
			ErrorMessage: ctx.Err().Error(),
			Diagnostics:  []protocol.Diagnostic{},
		}
	}

	slotDir := r.slotDir(slot)
	emit("preparing", fmt.Sprintf("[worker] Resetting warm workspace slot-%d", slot))
	if err := r.resetSlotMain(slotDir); err != nil {
		return BuildResult{
			Status:       protocol.StatusFailed,
			Stage:        "preparing",
			ElapsedMs:    time.Since(start).Milliseconds(),
			ErrorCode:    "WORKSPACE_ERROR",
			ErrorMessage: err.Error(),
			Diagnostics:  []protocol.Diagnostic{},
		}
	}

	for _, f := range files {
		target := filepath.Join(slotDir, filepath.FromSlash(f.Path))
		if err := writeIfChanged(target, []byte(f.Content)); err != nil {
			return BuildResult{
				Status:       protocol.StatusFailed,
				Stage:        "preparing",
				ElapsedMs:    time.Since(start).Milliseconds(),
				ErrorCode:    "WRITE_ERROR",
				ErrorMessage: err.Error(),
				Diagnostics:  []protocol.Diagnostic{},
			}
		}
	}

	buildCtx, cancel := context.WithTimeout(ctx, r.cfg.BuildTimeout)
	defer cancel()

	emit("compiling", "[worker] Running incremental ESP-IDF merge-bin + verify_firmware.py ...")
	env := r.sanitizedBuildEnv()
	rawLog, buildErr := r.execFn(buildCtx, slotDir, env, func(line string) {
		stage := "compiling"
		if strings.Contains(line, "verify_firmware") || strings.Contains(line, "PASS") {
			stage = "verifying"
		}
		emit(stage, line)
	})

	diags := diagnostics.ParseCompilerOutput(rawLog)
	logTail := diagnostics.Tail(rawLog, 16*1024)

	if buildErr != nil {
		code := "COMPILE_ERROR"
		msg := "firmware compilation failed"
		if buildCtx.Err() == context.DeadlineExceeded {
			code = "BUILD_TIMEOUT"
			msg = fmt.Sprintf("build exceeded timeout of %s", r.cfg.BuildTimeout)
		} else if strings.Contains(rawLog, "verify_firmware.py") {
			code = "VERIFY_FAILED"
			msg = "firmware failed protected flash layout verification"
		} else if len(diags) > 0 {
			msg = fmt.Sprintf("%s:%d: %s", diags[0].File, diags[0].Line, diags[0].Message)
		}
		return BuildResult{
			Status:       protocol.StatusFailed,
			Stage:        "compiling",
			ElapsedMs:    time.Since(start).Milliseconds(),
			ErrorCode:    code,
			ErrorMessage: msg,
			Diagnostics:  diags,
			LogTail:      logTail,
		}
	}

	mergedPath := filepath.Join(slotDir, "build", "merged.bin")
	artifactBytes, err := os.ReadFile(mergedPath)
	if err != nil {
		return BuildResult{
			Status:       protocol.StatusFailed,
			Stage:        "verifying",
			ElapsedMs:    time.Since(start).Milliseconds(),
			ErrorCode:    "MISSING_ARTIFACT",
			ErrorMessage: "merged.bin not produced: " + err.Error(),
			Diagnostics:  diags,
			LogTail:      logTail,
		}
	}

	sum := sha256.Sum256(artifactBytes)
	sha := hex.EncodeToString(sum[:])
	emit("done", fmt.Sprintf("[worker] Build PASS: %d bytes (SHA-256: %s) in %.1fs", len(artifactBytes), sha[:12], time.Since(start).Seconds()))

	return BuildResult{
		Status:       protocol.StatusSucceeded,
		Stage:        "done",
		ElapsedMs:    time.Since(start).Milliseconds(),
		Diagnostics:  diags,
		LogTail:      logTail,
		Artifact:     artifactBytes,
		SHA256:       sha,
		VerifyStatus: "PASS",
	}
}

// sanitizedBuildEnv builds a minimal clean environment for the compiler subprocess,
// ensuring WORKER_TOKEN / GATEWAY_URL and host secrets are NEVER exposed to user code.
func (r *Runner) sanitizedBuildEnv() []string {
	pathParts := []string{}
	if r.cfg.ToolchainBin != "" {
		pathParts = append(pathParts, r.cfg.ToolchainBin)
	}
	if r.cfg.PythonEnvPath != "" {
		pathParts = append(pathParts, filepath.Join(r.cfg.PythonEnvPath, "bin"))
	}
	pathParts = append(pathParts, "/usr/local/bin", "/usr/bin", "/bin")

	idfToolsPath := filepath.Join(filepath.Dir(r.cfg.IDFPath), "idf-tools")
	return []string{
		"PATH=" + strings.Join(pathParts, ":"),
		"HOME=/tmp",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"IDF_PATH=" + r.cfg.IDFPath,
		"IDF_TOOLS_PATH=" + idfToolsPath,
		"IDF_PYTHON_ENV_PATH=" + r.cfg.PythonEnvPath,
		"IDF_TARGET=esp32c3",
		"IDF_SKIP_CHECK_SUBMODULES=1",
		"IDF_COMPONENT_CHECK_NEW_VERSION=0",
		"IDF_COMPONENT_STRICT_CHECKSUM=0",
	}
}

func (r *Runner) defaultExecBuild(ctx context.Context, slotDir string, env []string, onLine func(string)) (string, error) {
	pyBin := filepath.Join(r.cfg.PythonEnvPath, "bin", "python3")
	// Direct ninja incremental build + esptool merge_bin + mandatory verify_firmware.py.
	// Skips CMake/idf.py startup overhead so single-file edits compile & verify in ~2-4s.
	script := fmt.Sprintf(`set -euo pipefail
ulimit -f 32768 || true
ninja -C build
(cd build && "%s" -m esptool --chip esp32c3 merge_bin -o FoloToy-AI-Passport-full.bin -f raw @flash_args)
"%s" tools/verify_firmware.py build
cp -f build/FoloToy-AI-Passport-full.bin build/merged.bin
`, pyBin, pyBin)

	cmd := exec.CommandContext(ctx, "bash", "-c", script)
	cmd.Dir = slotDir
	cmd.Env = env

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		return "", err
	}

	var buf bytes.Buffer
	doneRead := make(chan struct{})
	go func() {
		defer close(doneRead)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for sc.Scan() {
			line := sc.Text()
			if buf.Len() < 512*1024 {
				buf.WriteString(line)
				buf.WriteByte('\n')
			}
			if onLine != nil {
				onLine(line)
			}
		}
	}()

	waitErr := cmd.Wait()
	_ = pw.Close()
	<-doneRead
	return buf.String(), waitErr
}
