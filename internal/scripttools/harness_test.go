package scripttools

import (
	"path/filepath"
	"regexp"
	"testing"
)

// A narrowed command detects a mutation only by the leaf it names saying what
// the mutation expects: a leaf that is skipped, another one that fails and the
// same one failing on its own leave the mutation alive. The harness and the
// command's helper are the scripts' own, run over a toy repository.
func TestNarrowedCommandsDetectOnlyForTheirReason(t *testing.T) {
	const toyTest = `package toy

import (
	"os"
	"strings"
	"testing"
)

func TestAreas(t *testing.T) {
	for _, area := range []string{"target", "other", "sibling"} {
		t.Run(area, func(t *testing.T) {
			raw, err := os.ReadFile(area + ".txt")
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != "1\n" {
				// The sibling says what the target says: only the filter tells them apart.
				t.Errorf("answers moved in %s", strings.Replace(area, "sibling", "target", 1))
			}
		})
	}
}
`
	// The script's helper area_test and its harness, over mutations of the toy.
	const runHarness = `
import ast, os, shutil, subprocess, sys
script, repo, work, form = sys.argv[1:]
source = open(script, encoding="utf-8").read()
body = source[source.index("<<'PY'\n") + 7:source.rindex("\nPY\n") + 1]
helper = next(n for n in ast.parse(body).body if getattr(n, "name", "") == "area_test")
exec(ast.get_source_segment(body, helper))
files = ["go.mod", "toy_test.go", "target.txt", "other.txt", "sibling.txt"]
WRITE, DELETE, APPEND = "write", "delete", "append"
mutations = []
for name, path, old, new in [
    ("the leaf moves", "target.txt", "1", "2"),
    ("the leaf is skipped", "toy_test.go", "raw, err :=", "t.Skip()\n\t\t\traw, err :="),
    ("another leaf fails", "other.txt", "1", "2"),
    ("a sibling says the same", "sibling.txt", "1", "2"),
    ("the leaf cannot read its file", "toy_test.go", 'area + ".txt"', 'area + ".gone"'),
]:
    edit = (path, old, new) if form == "one" else [(path, old, new)]
    mutations.append((name, edit, area_test("TestAreas", "target"), "answers moved in target"))
exec(body[body.index("\nCLEAN_ENV ="):])
`
	// 003 applies a list of edits; the other scripts, one.
	for script, form := range map[string]string{"001-decimal-division.sh": "one", "003-evidence.sh": "list"} {
		t.Run(script, func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			write(t, filepath.Join(repo, "go.mod"), "module toy\n\ngo 1.24\n")
			write(t, filepath.Join(repo, "toy_test.go"), toyTest)
			write(t, filepath.Join(repo, "target.txt"), "1\n")
			write(t, filepath.Join(repo, "other.txt"), "1\n")
			write(t, filepath.Join(repo, "sibling.txt"), "1\n")
			path, err := filepath.Abs(filepath.Join(repoRoot, "scripts", "mutations", script))
			if err != nil {
				t.Fatal(err)
			}
			out, code := run(t, repo, environment("GOWORK=off"), "python3", "-I", "-c", runHarness, path, repo, t.TempDir(), form)
			if code != 1 {
				t.Errorf("exit %d, want 1:\n%s", code, out)
			}
			for _, want := range []string{
				`(?m)^caught\s+the leaf moves$`, `(?m)^SURVIVED\s+the leaf is skipped:`,
				`(?m)^SURVIVED\s+another leaf fails:`, `(?m)^SURVIVED\s+a sibling says the same:`, `(?m)^SURVIVED\s+the leaf cannot read its file:`,
			} {
				if !regexp.MustCompile(want).MatchString(out) {
					t.Errorf("no line %s in:\n%s", want, out)
				}
			}
		})
	}
}
