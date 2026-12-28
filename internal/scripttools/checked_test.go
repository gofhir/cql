package scripttools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// checkedRepo is a repository with this one's make check, whose steps only
// write their name to log, and its hooks, installed, over a bare remote. A step
// also runs the script <repo>.<step>, when there is one.
func checkedRepo(t *testing.T) (repo, log string) {
	t.Helper()
	repo, log = t.TempDir(), filepath.Join(t.TempDir(), "log")
	copyScripts(t, repo, "checked.sh", "hooks/pre-push", "hooks/pre-commit")
	for _, hook := range []string{"pre-push", "pre-commit"} {
		if err := os.Chmod(filepath.Join(repo, "scripts", "hooks", hook), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	makefile := read(t, filepath.Join(repoRoot, "Makefile"))
	for _, step := range []string{"fmt", "lint", "test", "zones", "mutations"} {
		script := repo + "." + step
		makefile += "\n" + step + ":\n\t@echo " + step + " >>" + log + "\n" +
			"\t@if [ -e " + script + " ]; then sh -e " + script + "; fi\n"
	}
	write(t, filepath.Join(repo, "Makefile"), makefile)
	write(t, filepath.Join(repo, "go.mod"), "module toy\n\ngo 1.24\n")
	write(t, filepath.Join(repo, "toy.go"), "package toy\n")
	write(t, filepath.Join(repo, ".gitignore"), "ignored\n*.tmp\n")
	write(t, filepath.Join(repo, "ignored"), "kept by hand\n")
	write(t, filepath.Join(repo, "docs", "plans", "001.md"), "plan\n")
	remote := t.TempDir()
	git(t, remote, "init", "-q", "--bare")
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "-A")
	git(t, repo, "add", "-f", "ignored") // tracked, although ignored
	git(t, repo, "commit", "-qm", "toy")
	git(t, repo, "remote", "add", "origin", remote)
	// The check has to need no identity of the user's.
	git(t, repo, "config", "user.useConfigOnly", "true")
	if out, code := inRepo(t, repo, "make", "install-hooks"); code != 0 {
		t.Fatalf("install-hooks: %s", out)
	}
	return repo, log
}

// step is what a step of the check runs, in the copy that is checked.
func step(t *testing.T, repo, name, script string) {
	t.Helper()
	path := repo + "." + name
	write(t, path, script)
	t.Cleanup(func() { _ = os.Remove(path) })
}

func repoEnvironment(extra ...string) []string {
	return environment(append([]string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GOWORK=off"}, extra...)...)
}

// inRepo runs a command in a toy repository, apart from the user's git
// configuration.
func inRepo(t *testing.T, repo, name string, args ...string) (out string, code int) {
	t.Helper()
	return run(t, repo, repoEnvironment(), name, args...)
}

func must(t *testing.T, repo, name string, args ...string) string {
	t.Helper()
	out, code := inRepo(t, repo, name, args...)
	if code != 0 {
		t.Fatalf("%s %v: exit %d:\n%s", name, args, code, out)
	}
	return out
}

// pushes pushes the branch and says whether the hook let it through.
func pushes(t *testing.T, repo string, want bool) {
	t.Helper()
	out, code := inRepo(t, repo, "git", "push", "-f", "origin", "HEAD:refs/heads/main")
	if (code == 0) != want {
		t.Fatalf("push exit %d, want it %v:\n%s", code, want, out)
	}
	if !want && (!strings.Contains(out, "make check") || !strings.Contains(out, "--no-verify")) {
		t.Errorf("does not say what to do:\n%s", out)
	}
}

func commit(t *testing.T, repo, path, content string) {
	t.Helper()
	write(t, filepath.Join(repo, path), content)
	git(t, repo, "add", path)
	git(t, repo, "commit", "-qm", path)
}

func record(t *testing.T, repo string) string {
	t.Helper()
	return read(t, filepath.Join(repo, strings.TrimSpace(must(t, repo, "git", "rev-parse", "--git-common-dir")), "checked-tree"))
}

func TestPushTakesOnlyWhatMakeCheckPassed(t *testing.T) {
	t.Parallel()
	repo, log := checkedRepo(t)
	pushes(t, repo, false)

	// Checked before it is committed, with a new file and a change to the index
	// only in part: what is recorded is the content, and what is the user's is
	// not touched.
	write(t, filepath.Join(repo, "toy.go"), "package toy\n\nconst A = 1\n")
	must(t, repo, "git", "add", "toy.go")
	write(t, filepath.Join(repo, "toy.go"), "package toy\n\nconst A = 2\n")
	write(t, filepath.Join(repo, "new.go"), "package toy\n")
	write(t, filepath.Join(repo, "left.tmp"), "ignored\n")
	// The copy has the history, the plans, the tracked files that are ignored and
	// the new ones, and none of the other ignored ones.
	step(t, repo, "test", "test \"$(git rev-list --count HEAD)\" = 2\ntest -f docs/plans/001.md\n"+
		"test -f ignored\ntest -f new.go\ngrep -q 'A = 2' toy.go\ntest ! -e left.tmp\n")
	state := func() string {
		status := must(t, repo, "git", "status", "--porcelain", "--ignored")
		return status + must(t, repo, "git", "for-each-ref") + must(t, repo, "git", "rev-parse", "HEAD") +
			read(t, filepath.Join(repo, "toy.go")) + read(t, filepath.Join(repo, ".git", "index")) // status may rewrite it
	}
	before := state()
	write(t, log, "")
	must(t, repo, "make", "check")
	if got := strings.Join(strings.Fields(read(t, log)), " "); got != "fmt lint test zones mutations" {
		t.Errorf("steps %q", got)
	}
	if after := state(); after != before {
		t.Errorf("the check changed the repository:\n%s\n%s", before, after)
	}
	if err := os.Remove(repo + ".test"); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-qm", "checked")
	pushes(t, repo, true)

	// A plan document, committed or not, is not part of what is checked.
	commit(t, repo, "docs/plans/001.md", "plan, further\n")
	pushes(t, repo, true)
	write(t, filepath.Join(repo, "docs", "plans", "002.md"), "uncommitted\n")
	commit(t, repo, "docs/plans/001.md", "plan, and further\n")
	pushes(t, repo, true)

	commit(t, repo, "toy.go", "package toy\n\nconst A = 3\n")
	pushes(t, repo, false)
	// A tag and a deletion are not commits to check.
	must(t, repo, "git", "tag", "v1")
	must(t, repo, "git", "push", "origin", "v1")
	must(t, repo, "git", "push", "origin", ":refs/tags/v1")
	must(t, repo, "git", "push", "origin", "HEAD~1:refs/heads/other")
	must(t, repo, "git", "push", "origin", ":refs/heads/other")
}

func TestMakeCheckRecordsNothingItDidNotPass(t *testing.T) {
	for name, c := range map[string]struct {
		fail    bool
		command []string
		code    int
	}{
		"a step fails":                     {true, []string{"make", "check"}, 2},
		"a step fails and make ignores it": {true, []string{"make", "-i", "check"}, 0},
		"a dry run":                        {false, []string{"make", "-n", "check"}, 0},
		"steps of the caller's choice":     {false, []string{"sh", "scripts/checked.sh", "run", "fmt"}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, log := checkedRepo(t)
			if c.fail {
				step(t, repo, "test", "exit 1\n")
			}
			out, code := inRepo(t, repo, c.command[0], c.command[1:]...)
			if code != c.code {
				t.Errorf("exit %d, want %d:\n%s", code, c.code, out)
			}
			if len(c.command) > 3 && read(t, log) != "" {
				t.Errorf("ran %q", read(t, log))
			}
			if got := record(t, repo); got != "" {
				t.Errorf("recorded %q:\n%s", got, out)
			}
		})
	}
}

// What is checked is the content at the start: the user may go on editing.
func TestMakeCheckChecksACopyOfTheContent(t *testing.T) {
	for name, revert := range map[string]bool{"an edit": false, "an edit that is reverted": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, _ := checkedRepo(t)
			toy := filepath.Join(repo, "toy.go")
			start := must(t, repo, "sh", "scripts/checked.sh", "id")
			step(t, repo, "lint", "echo 'broken' >>"+toy+"\n")
			script := "if grep -q broken toy.go; then exit 1; fi\n"
			if revert {
				script += "cp toy.go " + toy + "\n"
			}
			step(t, repo, "test", script)
			must(t, repo, "make", "check")
			if got := record(t, repo); got != start {
				t.Errorf("recorded %q, want the content at the start, %q", got, start)
			}
			if edited := strings.Contains(read(t, toy), "broken"); edited == revert {
				t.Errorf("toy.go is %q", read(t, toy))
			}
		})
	}
}

// Nothing of the working tree runs after the start: it may move to a branch
// that has no scripts/checked.sh, and the pass is still recorded.
func TestMakeCheckRecordsAfterTheTreeHasMoved(t *testing.T) {
	t.Parallel()
	repo, _ := checkedRepo(t)
	start := must(t, repo, "sh", "scripts/checked.sh", "id")
	git(t, repo, "checkout", "-qb", "without")
	git(t, repo, "rm", "-q", "scripts/checked.sh")
	git(t, repo, "commit", "-qm", "without")
	git(t, repo, "checkout", "-q", "main")
	step(t, repo, "test", "git -C "+repo+" checkout -q without\n")
	must(t, repo, "make", "check")
	git(t, repo, "checkout", "-q", "main")
	if got := record(t, repo); got != start {
		t.Errorf("recorded %q, want %q", got, start)
	}
}

// A linked worktree shares the record: what passes in one is pushed from any.
func TestMakeCheckInALinkedWorktree(t *testing.T) {
	t.Parallel()
	repo, _ := checkedRepo(t)
	linked := filepath.Join(t.TempDir(), "linked")
	git(t, repo, "worktree", "add", "-q", "-b", "other", linked)
	pushes(t, repo, false)
	must(t, linked, "make", "check")
	pushes(t, repo, true)
}

// A plan document that differs in the index, the commit and the file.
func TestCheckedIDWithAPlanStagedAndChanged(t *testing.T) {
	t.Parallel()
	repo, _ := checkedRepo(t)
	plan := filepath.Join(repo, "docs", "plans", "001.md")
	want := must(t, repo, "sh", "scripts/checked.sh", "id")
	write(t, plan, "staged\n")
	git(t, repo, "add", "docs/plans/001.md")
	write(t, plan, "on disk\n")
	if got := must(t, repo, "sh", "scripts/checked.sh", "id"); got != want {
		t.Errorf("id %q, want %q", got, want)
	}
	must(t, repo, "make", "check")
	if got := record(t, repo); got != want {
		t.Errorf("recorded %q, want %q", got, want)
	}
}

// An interrupted check ends what runs in its copy and removes the copy.
func TestMakeCheckInterrupted(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			t.Parallel()
			repo, _ := checkedRepo(t)
			temp, pid := t.TempDir(), filepath.Join(t.TempDir(), "pid")
			step(t, repo, "test", "sh -c 'trap \"\" TERM; exec sleep 60' &\necho $! >"+pid+".new\nmv "+pid+".new "+pid+"\nwait\n")
			cmd := exec.CommandContext(t.Context(), "sh", "scripts/checked.sh", "run")
			cmd.Dir, cmd.Env = repo, repoEnvironment("TMPDIR="+temp)
			interrupt(t, cmd, sig, temp, pid)
			if got := record(t, repo); got != "" {
				t.Errorf("recorded %q", got)
			}
		})
	}
}

func TestPreCommitChecksFormatAndVet(t *testing.T) {
	t.Parallel()
	repo, _ := checkedRepo(t)
	rejects := func(content, says string) {
		t.Helper()
		write(t, filepath.Join(repo, "toy.go"), content)
		must(t, repo, "git", "add", "toy.go")
		out, code := inRepo(t, repo, "git", "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "bad")
		if code == 0 || !strings.Contains(out, says) {
			t.Errorf("exit %d, want a rejection that says %q:\n%s", code, says, out)
		}
	}
	rejects("package toy\n\nconst  A = 1\n", "toy.go")
	rejects("package toy\n\nimport \"fmt\"\n\nfunc F() { fmt.Printf(\"%d\", \"x\") }\n", "Printf")
	// What is judged is what is staged, not what is on disk.
	write(t, filepath.Join(repo, "toy.go"), "package toy\n\nconst  A = 1\n")
	must(t, repo, "git", "add", "toy.go")
	write(t, filepath.Join(repo, "toy.go"), "package toy\n\nconst A = 1\n")
	if out, code := inRepo(t, repo, "git", "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "bad"); code == 0 {
		t.Errorf("committed an unformatted staged file:\n%s", out)
	}
	commit(t, repo, "toy.go", "package toy\n\nconst A = 1\n")
}

// A name is read as it is, and a link holds a path, not Go.
func TestPreCommitReadsEveryNameAndNoLink(t *testing.T) {
	t.Parallel()
	for _, name := range []string{`a"b.go`, "a b.go", "a\nb.go", "a*.go"} {
		repo, _ := checkedRepo(t)
		write(t, filepath.Join(repo, name), "package toy\n\nconst  B = 1\n")
		git(t, repo, "add", "-A")
		out, code := inRepo(t, repo, "sh", "scripts/hooks/pre-commit")
		if code == 0 || !strings.Contains(out, "pre-commit: gofmt:\n"+name) {
			t.Errorf("%q: exit %d:\n%s", name, code, out)
		}
	}
	repo, _ := checkedRepo(t)
	write(t, filepath.Join(repo, "testdata", "other.go"), "package toy\n")
	link(t, "testdata/other.go", filepath.Join(repo, "link.go"))
	git(t, repo, "add", "-A")
	if out, code := inRepo(t, repo, "sh", "scripts/hooks/pre-commit"); code != 0 {
		t.Errorf("a link: exit %d:\n%s", code, out)
	}
}
