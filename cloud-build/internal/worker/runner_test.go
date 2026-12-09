package worker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/protocol"
)

func setupStarterBase(t *testing.T) string {
	t.Helper()
	base := filepath.Join(t.TempDir(), "starter-base")
	if err := os.MkdirAll(filepath.Join(base, "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(base, "main", "app_case.c"), []byte("// default"), 0o644)
	_ = os.WriteFile(filepath.Join(base, "main", "app_case.h"), []byte("#pragma once\n"), 0o644)
	_ = os.WriteFile(filepath.Join(base, "build", "build.ninja"), []byte("# warm"), 0o644)
	return base
}

func TestRunnerSanitizedEnvAndBuildSuccess(t *testing.T) {
	t.Setenv("WORKER_TOKEN", "top-secret-must-not-leak")
	base := setupStarterBase(t)
	r, err := NewRunner(Config{
		StarterBaseDir: base,
		WorkRoot:       filepath.Join(t.TempDir(), "work"),
		IDFPath:        "/opt/idf",
		ToolchainBin:   "/opt/tc/bin",
		PythonEnvPath:  "/opt/py",
		BuildTimeout:   5 * time.Second,
		Slots:          1,
	})
	if err != nil {
		t.Fatal(err)
	}

	r.execFn = func(ctx context.Context, slotDir string, env []string, onLine func(string)) (string, error) {
		for _, kv := range env {
			if strings.Contains(kv, "WORKER_TOKEN") || strings.Contains(kv, "top-secret") {
				t.Fatalf("secret leaked into compiler env: %s", kv)
			}
		}
		got, err := os.ReadFile(filepath.Join(slotDir, "main", "app_case.c"))
		if err != nil || !strings.Contains(string(got), "HELLO_TEST") {
			t.Fatalf("expected user app_case.c written, got %q err=%v", string(got), err)
		}
		_ = os.WriteFile(filepath.Join(slotDir, "build", "merged.bin"), []byte("MOCK_BIN_DATA"), 0o644)
		onLine("PASS")
		return "PASS\n", nil
	}

	res := r.Build(context.Background(), protocol.ClaimedJob{
		JobID: "bld_test1",
		Files: []protocol.SourceFile{{Path: "main/app_case.c", Content: "// HELLO_TEST\nvoid app_case_start(void) {}"}},
	}, nil)

	if res.Status != protocol.StatusSucceeded || res.VerifyStatus != "PASS" || string(res.Artifact) != "MOCK_BIN_DATA" {
		t.Fatalf("unexpected build result: %+v", res)
	}
}

func TestRunnerParsesCompileErrors(t *testing.T) {
	base := setupStarterBase(t)
	r, err := NewRunner(Config{
		StarterBaseDir: base,
		WorkRoot:       filepath.Join(t.TempDir(), "work"),
		Slots:          1,
	})
	if err != nil {
		t.Fatal(err)
	}
	r.execFn = func(ctx context.Context, slotDir string, env []string, onLine func(string)) (string, error) {
		out := "/tmp/slot-0/main/app_case.c:19:7: error: expected ';' before 'return'\n"
		onLine(out)
		return out, errors.New("exit status 1")
	}

	res := r.Build(context.Background(), protocol.ClaimedJob{
		JobID: "bld_err",
		Files: []protocol.SourceFile{{Path: "main/app_case.c", Content: "int bad() { return 0 }"}},
	}, nil)

	if res.Status != protocol.StatusFailed || res.ErrorCode != "COMPILE_ERROR" || len(res.Diagnostics) != 1 || res.Diagnostics[0].Line != 19 {
		t.Fatalf("unexpected error result: %+v", res)
	}
}
