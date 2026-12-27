package scripttools

import (
	"path/filepath"
	"strings"
	"testing"
)

// report is the one report evidence.sh wrote.
func report(t *testing.T, repo string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(repo, "docs", "evidence", "*.md"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("reports %v, %v", paths, err)
	}
	return read(t, paths[0])
}

// The evidence is the tests the ADRs name: a failing one fails it, and no
// mutation script runs.
func TestEvidenceRunsTheNamedTestsAndNoMutation(t *testing.T) {
	repo, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	copyScripts(t, repo, "evidence.sh")
	write(t, filepath.Join(repo, "go.mod"), "module toy\n\ngo 1.24\n")
	test := func(body string) {
		write(t, filepath.Join(repo, "toy_test.go"), "package toy\n\nimport \"testing\"\n\nfunc TestToy(t *testing.T) {"+body+"}\n")
	}
	write(t, filepath.Join(repo, "docs", "adr", "001-toy.md"), "# Toy\n\n## Verificación\n\n- `TestToy`\n")
	write(t, filepath.Join(repo, "scripts", "mutations", "a.sh"), "echo a >>"+log+"\nexit 1\n")
	git(t, repo, "init", "-q")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-qm", "toy")

	evidence := func(wantCode int, row string) string {
		t.Helper()
		out, code := run(t, repo, environment("GOWORK=off"), "sh", "scripts/evidence.sh")
		if code != wantCode {
			t.Fatalf("exit %d, want %d:\n%s", code, wantCode, out)
		}
		got := report(t, repo)
		if !strings.Contains(got, row) {
			t.Errorf("no %q in:\n%s", row, got)
		}
		if strings.Contains(got, "mutation") {
			t.Errorf("speaks of mutations:\n%s", got)
		}
		return got
	}
	test("")
	evidence(0, "| `TestToy` | 1 | 1 | 0 | 0 |")
	test(` t.Error("no") `)
	if got := evidence(1, "| `TestToy` | 1 | 0 | 0 | 1 |"); !strings.Contains(got, "`TestToy` failed") {
		t.Errorf("the problem is not in:\n%s", got)
	}
	if ran := read(t, log); ran != "" {
		t.Errorf("ran %q", ran)
	}
}
