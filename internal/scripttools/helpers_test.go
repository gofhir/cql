// Package scripttools holds the tests of the scripts that run the oracle
// mutations (docs/plans/035-adr-verification-time.md), on toy scripts and toy
// git repositories.
package scripttools

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const repoRoot = "../.."

// environment is this process's, without what would change how the scripts
// under test behave, plus extra.
func environment(extra ...string) []string {
	var env []string
	for _, v := range os.Environ() {
		name, _, _ := strings.Cut(v, "=")
		switch {
		case name == "CI", name == "MUTATION_JOBS", strings.HasPrefix(name, "GIT_"),
			// make check runs these tests, and the toy repositories run make.
			name == "MAKEFLAGS", name == "MFLAGS", name == "MAKELEVEL", name == "MAKEOVERRIDES":
		default:
			env = append(env, v)
		}
	}
	return append(env, extra...)
}

// run runs a command to its end and returns its output and exit code.
func run(t *testing.T, dir string, env []string, name string, args ...string) (output string, code int) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// read is a file's content, empty when it is not there.
func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(raw)
}

// copyScripts copies scripts of this repository into a toy one.
func copyScripts(t *testing.T, repo string, names ...string) {
	t.Helper()
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(repoRoot, "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(repo, "scripts", name), string(raw))
	}
}

// git runs git in a toy repository, apart from the user's configuration.
func git(t *testing.T, repo string, args ...string) {
	t.Helper()
	env := environment("GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	args = append([]string{"-c", "user.email=t@t", "-c", "user.name=t"}, args...)
	if out, code := run(t, repo, env, "git", args...); code != 0 {
		t.Fatalf("git %v: %s", args, out)
	}
}
