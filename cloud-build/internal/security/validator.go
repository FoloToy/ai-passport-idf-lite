package security

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/FoloToy/ai-passport-idf-lite/cloud-build/internal/protocol"
)

const (
	MaxFileBytes  = 256 * 1024 // 256 KiB per file
	MaxTotalBytes = 512 * 1024 // 512 KiB per submission
)

var allowedPaths = map[string]bool{
	"main/app_case.c": true,
	"main/app_case.h": true,
}

var (
	// Matches #include or #include_next directives (ignoring leading whitespace).
	includeRe = regexp.MustCompile(`(?m)^\s*#\s*(?:include|include_next)\s*([<"])([^>"]+)[>"]`)
	// Matches C23 #embed or GCC #pragma push_macro/etc. dangerous file reads.
	embedRe = regexp.MustCompile(`(?m)^\s*#\s*embed\b`)
	// Matches raw asm .incbin which can read arbitrary host files into the binary.
	incbinRe = regexp.MustCompile(`(?i)\.incbin\b`)
)

type ValidationError struct {
	Code    string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

// ValidateAndNormalize checks the submitted files against the strict allowlist
// and static safety rules, returning normalized SourceFile entries.
func ValidateAndNormalize(files []protocol.SourceFile) ([]protocol.SourceFile, error) {
	if len(files) == 0 {
		return nil, &ValidationError{Code: "EMPTY_FILES", Message: "at least one source file (main/app_case.c) is required"}
	}
	if len(files) > len(allowedPaths) {
		return nil, &ValidationError{Code: "TOO_MANY_FILES", Message: "too many files submitted"}
	}

	seen := make(map[string]bool, len(files))
	out := make([]protocol.SourceFile, 0, len(files))
	totalBytes := 0
	hasAppCaseC := false

	for _, f := range files {
		rawPath := strings.ReplaceAll(strings.TrimSpace(f.Path), "\\", "/")
		if strings.HasPrefix(rawPath, "/") || strings.Contains(rawPath, "..") {
			return nil, &ValidationError{
				Code:    "INVALID_PATH",
				Message: fmt.Sprintf("disallowed file path: %q", f.Path),
			}
		}
		clean := path.Clean(rawPath)
		if !allowedPaths[clean] {
			return nil, &ValidationError{
				Code:    "DISALLOWED_FILE",
				Message: fmt.Sprintf("file %q is not editable; only main/app_case.c and main/app_case.h are allowed", f.Path),
			}
		}
		if seen[clean] {
			return nil, &ValidationError{
				Code:    "DUPLICATE_FILE",
				Message: fmt.Sprintf("duplicate file entry: %q", clean),
			}
		}
		seen[clean] = true
		if clean == "main/app_case.c" {
			hasAppCaseC = true
		}

		if len(f.Content) > MaxFileBytes {
			return nil, &ValidationError{
				Code:    "FILE_TOO_LARGE",
				Message: fmt.Sprintf("file %q exceeds maximum size of %d bytes", clean, MaxFileBytes),
			}
		}
		totalBytes += len(f.Content)
		if totalBytes > MaxTotalBytes {
			return nil, &ValidationError{
				Code:    "PAYLOAD_TOO_LARGE",
				Message: fmt.Sprintf("total source size exceeds %d bytes", MaxTotalBytes),
			}
		}
		if strings.IndexByte(f.Content, 0) >= 0 || !utf8.ValidString(f.Content) {
			return nil, &ValidationError{
				Code:    "INVALID_ENCODING",
				Message: fmt.Sprintf("file %q must be valid UTF-8 text without NUL bytes", clean),
			}
		}
		if err := inspectCSource(clean, f.Content); err != nil {
			return nil, err
		}
		out = append(out, protocol.SourceFile{
			Path:    clean,
			Content: f.Content,
		})
	}

	if !hasAppCaseC {
		return nil, &ValidationError{
			Code:    "MISSING_APP_CASE",
			Message: "main/app_case.c is required",
		}
	}
	return out, nil
}

func inspectCSource(filePath, content string) error {
	if embedRe.MatchString(content) {
		return &ValidationError{
			Code:    "UNSAFE_DIRECTIVE",
			Message: fmt.Sprintf("%s: #embed directive is not permitted in cloud builds", filePath),
		}
	}
	if incbinRe.MatchString(content) {
		return &ValidationError{
			Code:    "UNSAFE_DIRECTIVE",
			Message: fmt.Sprintf("%s: .incbin assembly directive is not permitted in cloud builds", filePath),
		}
	}
	matches := includeRe.FindAllStringSubmatch(content, -1)
	for _, m := range matches {
		target := strings.TrimSpace(m[2])
		if target == "" {
			continue
		}
		if strings.HasPrefix(target, "/") || strings.HasPrefix(target, "\\") ||
			strings.Contains(target, "..") || strings.Contains(target, ":") {
			return &ValidationError{
				Code:    "UNSAFE_INCLUDE",
				Message: fmt.Sprintf("%s: unsafe #include target %q is blocked", filePath, target),
			}
		}
	}
	return nil
}
