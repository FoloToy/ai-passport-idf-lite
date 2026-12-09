package diagnostics

import "testing"

func TestParseCompilerOutput(t *testing.T) {
	log := `
[1/4] Building C object esp-idf/main/CMakeFiles/__idf_main.dir/app_case.c.obj
/tmp/slot-0/main/app_case.c: In function 'app_case_start':
/tmp/slot-0/main/app_case.c:42:15: error: expected ';' before 'lv_label_set_text'
../main/app_case.c:12:9: warning: unused variable 'foo' [-Wunused-variable]
/tmp/slot-0/main/app_case.h:5:10: fatal error: nonexistent.h: No such file or directory
ninja: build stopped: subcommand failed.
`
	got := ParseCompilerOutput(log)
	if len(got) != 3 {
		t.Fatalf("expected 3 diagnostics, got %d: %+v", len(got), got)
	}
	if got[0].File != "main/app_case.c" || got[0].Line != 42 || got[0].Column != 15 || got[0].Severity != "error" {
		t.Fatalf("unexpected diag[0]: %+v", got[0])
	}
	if got[1].File != "main/app_case.c" || got[1].Line != 12 || got[1].Severity != "warning" {
		t.Fatalf("unexpected diag[1]: %+v", got[1])
	}
	if got[2].File != "main/app_case.h" || got[2].Severity != "error" {
		t.Fatalf("unexpected diag[2]: %+v", got[2])
	}
}
