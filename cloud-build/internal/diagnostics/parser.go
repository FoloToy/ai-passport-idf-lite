package diagnostics

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/protocol"
)

// Matches GCC / Clang diagnostics like:
//   /work/main/app_case.c:42:15: error: expected ';' before 'lv_label_set_text'
//   ../main/app_case.c:10:5: warning: unused variable 'x' [-Wunused-variable]
var gccDiagRe = regexp.MustCompile(`^([^:\n]+):(\d+):(?:(\d+):)?\s*(fatal error|error|warning|note):\s*(.+)$`)

// ParseCompilerOutput extracts structured diagnostics from GCC/CMake build logs.
func ParseCompilerOutput(output string) []protocol.Diagnostic {
	diags := make([]protocol.Diagnostic, 0)
	seen := make(map[string]bool)
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		m := gccDiagRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		file := normalizeFile(m[1])
		lineNum, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		colNum := 0
		if m[3] != "" {
			colNum, _ = strconv.Atoi(m[3])
		}
		sev := m[4]
		if sev == "fatal error" {
			sev = "error"
		}
		msg := strings.TrimSpace(m[5])
		key := file + ":" + m[2] + ":" + m[3] + ":" + sev + ":" + msg
		if seen[key] {
			continue
		}
		seen[key] = true
		diags = append(diags, protocol.Diagnostic{
			File:     file,
			Line:     lineNum,
			Column:   colNum,
			Severity: sev,
			Message:  msg,
		})
		if len(diags) >= 50 {
			break
		}
	}
	return diags
}

func normalizeFile(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if idx := strings.Index(p, "/main/"); idx >= 0 {
		return p[idx+1:]
	}
	if strings.HasPrefix(p, "../main/") {
		return strings.TrimPrefix(p, "../")
	}
	if strings.HasPrefix(p, "./main/") {
		return strings.TrimPrefix(p, "./")
	}
	return p
}

// Tail returns the last maxBytes of s, preserving line boundaries when possible.
func Tail(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := s[len(s)-maxBytes:]
	if nl := strings.IndexByte(cut, '\n'); nl >= 0 && nl < len(cut)-1 {
		return cut[nl+1:]
	}
	return cut
}
