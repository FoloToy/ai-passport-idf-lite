package security

import (
	"strings"
	"testing"

	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/protocol"
)

func TestValidateAllowedSource(t *testing.T) {
	files := []protocol.SourceFile{
		{
			Path: "main/app_case.c",
			Content: `#include "app_case.h"
#include "lvgl.h"
#include "esp_log.h"
void app_case_start(void) {}
void app_case_on_key(bsp_btn_t b, bsp_btn_ev_t e) { (void)b; (void)e; }
`,
		},
	}
	out, err := ValidateAndNormalize(files)
	if err != nil {
		t.Fatalf("expected valid source, got error: %v", err)
	}
	if len(out) != 1 || out[0].Path != "main/app_case.c" {
		t.Fatalf("unexpected normalized output: %+v", out)
	}
}

func TestBlocksDisallowedPaths(t *testing.T) {
	cases := []string{
		"CMakeLists.txt",
		"sdkconfig.defaults",
		"partitions.csv",
		"main/main.c",
		"../main/app_case.c",
		"/etc/passwd",
		"tools/verify_firmware.py",
	}
	for _, p := range cases {
		_, err := ValidateAndNormalize([]protocol.SourceFile{{Path: p, Content: "x"}})
		if err == nil {
			t.Errorf("expected path %q to be rejected", p)
		}
	}
}

func TestBlocksMaliciousIncludesAndEmbed(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"abs_include", `#include "/etc/passwd"`},
		{"traversal_include", `#include "../../../etc/shadow"`},
		{"angle_traversal", `#include <../secret.h>`},
		{"include_next_abs", `#include_next "/etc/hosts"`},
		{"c23_embed", `#embed "/etc/passwd"`},
		{"asm_incbin", `__asm__(".incbin \"/etc/passwd\"");`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateAndNormalize([]protocol.SourceFile{
				{Path: "main/app_case.c", Content: tc.src},
			})
			if err == nil {
				t.Fatalf("expected %s to be rejected", tc.name)
			}
		})
	}
}

func TestBlocksOversizedAndBinaryFiles(t *testing.T) {
	huge := strings.Repeat("a", MaxFileBytes+1)
	if _, err := ValidateAndNormalize([]protocol.SourceFile{{Path: "main/app_case.c", Content: huge}}); err == nil {
		t.Fatal("expected oversized file to be rejected")
	}
	if _, err := ValidateAndNormalize([]protocol.SourceFile{{Path: "main/app_case.c", Content: "abc\x00def"}}); err == nil {
		t.Fatal("expected NUL byte content to be rejected")
	}
}
