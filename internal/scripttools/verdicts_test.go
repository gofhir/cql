package scripttools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The command of 031 that checks the verdicts of the divergences detects a
// mutation only when they moved or the classifier's self-test says so: a step
// that fails on its own gives no text a mutation expects.
func TestOpenBoundsVerdictsCommandDoesNotTakeAnErrorForADetection(t *testing.T) {
	// The command as the script defines it, and the interpreter it runs with.
	const read031 = `
import json, sys
source = open(sys.argv[1], encoding="utf-8").read()
names = {}
exec(source[source.index("\nVERDICTS = "):source.index("\nFROM_SCRIPT = ")], names)
print(json.dumps([sys.executable] + names["VERDICTS"]))
`
	out, code := run(t, ".", environment(), "python3", "-I", "-c", read031,
		filepath.Join(repoRoot, "scripts", "mutations", "031-open-bounds.sh"))
	var command []string
	if err := json.Unmarshal([]byte(out), &command); err != nil || code != 0 {
		t.Fatalf("%v: %s", err, out)
	}
	python, command := command[0], command[1:]

	// The generator stands for scripts/openbounds-area.py --verdicts FILE.
	const generator = `
import os, sys
area = sys.argv[sys.argv.index("--area") + 1]
if os.environ["GENERATOR"] == "moves" or os.environ["GENERATOR"] == "moves the second" and area == "openboundsoffset":
    open(sys.argv[-1], "a").write("another verdict\n")
if os.environ["GENERATOR"] == "selftest":
    sys.exit("selftest: the classifier is wrong")
`
	for name, c := range map[string]struct {
		generator string
		without   string // a tool that is not on the PATH
		cmp       string // a cmp in place of the system's
		noFile    bool
		want      string // the text a mutation expects, if the command may give one
	}{
		"unmoved":               {generator: "keeps"},
		"moved":                 {generator: "moves", want: "verdicts moved: unexplained"},
		"only the second moved": {generator: "moves the second", want: "verdicts moved: unexplained"},
		"the self-test fails":   {generator: "selftest", want: "selftest: "},
		"no cp":                 {generator: "moves", without: "cp"},
		"no verdicts file":      {generator: "moves", noFile: true},
		"cmp fails":             {generator: "moves", cmp: "#!/bin/sh\nexit 2\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, bin := t.TempDir(), t.TempDir()
			if !c.noFile {
				for _, area := range []string{"openbounds", "openboundsoffset"} {
					write(t, filepath.Join(dir, "testdata", "snapshots", area+".divergences.tsv"), "D1\n")
				}
			}
			write(t, filepath.Join(dir, "scripts", "openbounds-area.py"), generator)
			link(t, python, filepath.Join(bin, "python3"))
			for _, tool := range []string{"cp", "cmp"} {
				switch {
				case tool == c.without:
				case tool == "cmp" && c.cmp != "":
					write(t, filepath.Join(bin, tool), c.cmp)
					if err := os.Chmod(filepath.Join(bin, tool), 0o755); err != nil {
						t.Fatal(err)
					}
				default:
					path, _ := run(t, ".", environment(), "sh", "-c", "command -v "+tool)
					link(t, strings.TrimSpace(path), filepath.Join(bin, tool))
				}
			}
			out, code := run(t, dir, environment("PATH="+bin, "GENERATOR="+c.generator), command[0], command[1:]...)
			if (code == 0) != (c.generator == "keeps") {
				t.Errorf("exit %d:\n%s", code, out)
			}
			for _, text := range []string{"verdicts moved", "selftest: "} {
				if expected := strings.HasPrefix(c.want, text); strings.Contains(out, text) != expected {
					t.Errorf("says %q: %v, want %v:\n%s", text, !expected, expected, out)
				}
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("no %q in:\n%s", c.want, out)
			}
		})
	}
}

func link(t *testing.T, from, to string) {
	t.Helper()
	if err := os.Symlink(from, to); err != nil {
		t.Fatal(err)
	}
}
