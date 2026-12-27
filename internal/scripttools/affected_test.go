package scripttools

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// affectedRepo is a repository on a branch off main, with two mutation scripts
// that write their name to log: a names pkg/a.go, b names pkg/b.go.
func affectedRepo(t *testing.T) (repo, log string) {
	t.Helper()
	repo, log = t.TempDir(), filepath.Join(t.TempDir(), "log")
	copyScripts(t, repo, "mutations-affected.py", "run-mutations.py")
	for _, path := range []string{
		"go.mod", "pkg/a.go", "pkg/b.go", "pkg/c.go", "pkg/a_test.go", "testdata/x.tsv",
		"scripts/shared.py", "docs/adr/001-toy.md", "README.md",
	} {
		write(t, filepath.Join(repo, path), "content of "+path+"\n")
	}
	// Plan documents that a test or its data cite, whose content tests read.
	for path, content := range map[string]string{
		"docs/plans/cited-by-a-test.md": "", "docs/plans/cited-by-data.md": "", "docs/plans/cited-by-none.md": "",
		"pkg/cites_test.go":  "// docs/plans/cited-by-a-test.md\n// docs/plans/new-cited.md\n",
		"testdata/cites.tsv": "docs/plans/cited-by-data.md\n",
	} {
		write(t, filepath.Join(repo, path), content)
	}
	for name, file := range map[string]string{"a": "pkg/a.go", "b": "pkg/b.go"} {
		// pkg/c.go is only spoken of, which names nothing.
		write(t, filepath.Join(repo, "scripts", "mutations", name+".sh"),
			"# Not of pkg/c.go.\necho "+name+" >>"+log+"\n: \""+file+"\"\n")
	}
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-qm", "base")
	git(t, repo, "checkout", "-qb", "feature")
	return repo, log
}

func TestMutationsAffected(t *testing.T) {
	edit := func(paths ...string) func(*testing.T, string) {
		return func(t *testing.T, repo string) {
			for _, p := range paths {
				write(t, filepath.Join(repo, p), "changed\n")
			}
		}
	}
	remove := func(path string) func(*testing.T, string) {
		return func(t *testing.T, repo string) {
			if err := os.Remove(filepath.Join(repo, path)); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, b, all, none := []string{"a"}, []string{"b"}, []string{"a", "b"}, []string{}
	for name, c := range map[string]struct {
		change func(*testing.T, string)
		want   []string
		why    string
	}{
		"nothing changed": {edit(), none, "nothing"},
		"modified":        {edit("pkg/a.go"), a, "pkg/a.go"},
		"committed": {func(t *testing.T, repo string) {
			edit("pkg/a.go")(t, repo)
			git(t, repo, "commit", "-qam", "a")
		}, a, "pkg/a.go"},
		"main moved on": {func(t *testing.T, repo string) {
			git(t, repo, "checkout", "-q", "main")
			edit("pkg/b.go")(t, repo)
			git(t, repo, "commit", "-qam", "b")
			git(t, repo, "checkout", "-q", "feature")
			edit("pkg/a.go")(t, repo)
		}, a, "pkg/a.go"},
		"only in the index": {func(t *testing.T, repo string) {
			edit("pkg/b.go")(t, repo)
			git(t, repo, "add", "pkg/b.go")
			write(t, filepath.Join(repo, "pkg", "b.go"), "content of pkg/b.go\n")
		}, b, "pkg/b.go"},
		"new":                   {edit("pkg/new.go"), all, "no script names pkg/new.go"},
		"renamed":               {func(t *testing.T, repo string) { git(t, repo, "mv", "pkg/a.go", "pkg/d.go") }, all, "pkg/d.go"},
		"deleted":               {remove("pkg/a.go"), a, "pkg/a.go"},
		"named only in comment": {edit("pkg/c.go"), all, "no script names pkg/c.go"},
		"prose":                 {edit("README.md"), none, "nothing"},
		"prose and code":        {edit("README.md", "pkg/b.go"), b, "pkg/b.go"},
		"prose nobody cites":    {edit("docs/plans/cited-by-none.md", "docs/plans/new.md"), none, "nothing"},
		"prose a test cites":    {edit("docs/plans/cited-by-a-test.md"), all, "docs/plans/cited-by-a-test.md"},
		"prose data cites":      {edit("docs/plans/cited-by-data.md"), all, "docs/plans/cited-by-data.md"},
		"new cited prose":       {edit("docs/plans/new-cited.md"), all, "docs/plans/new-cited.md"},
		"deleted prose":         {remove("docs/plans/cited-by-none.md"), all, "docs/plans/cited-by-none.md"},
		"a module file":         {edit("go.mod"), all, "go.mod"},
		"a test":                {edit("pkg/a_test.go"), all, "pkg/a_test.go"},
		"test data":             {edit("testdata/x.tsv"), all, "testdata/x.tsv"},
		"a shared script":       {edit("scripts/shared.py"), all, "scripts/shared.py"},
		"an ADR":                {edit("docs/adr/001-toy.md"), all, "docs/adr/001-toy.md"},
		"a deleted script":      {remove("scripts/mutations/b.sh"), a, "scripts/mutations/b.sh"},
		"no base": {func(t *testing.T, repo string) {
			git(t, repo, "branch", "-qm", "main", "trunk")
			edit("pkg/a.go")(t, repo)
		}, all, "no common base with main"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, log := affectedRepo(t)
			c.change(t, repo)
			env := environment("GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
			out, code := run(t, repo, env, "python3", "-I", "scripts/mutations-affected.py")
			if code != 0 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			ran := strings.Fields(read(t, log))
			slices.Sort(ran)
			if !slices.Equal(ran, c.want) {
				t.Errorf("ran %v, want %v:\n%s", ran, c.want, out)
			}
			if !strings.Contains(out, c.why) {
				t.Errorf("does not say %q:\n%s", c.why, out)
			}
		})
	}
}

// An option it does not have is an error, not a run of every script.
func TestMutationsAffectedTakesNoArguments(t *testing.T) {
	repo, log := affectedRepo(t)
	out, code := run(t, repo, environment(), "python3", "-I", "scripts/mutations-affected.py", "--help")
	if code == 0 || !strings.Contains(out, "usage") {
		t.Errorf("exit %d, want an error that says the usage:\n%s", code, out)
	}
	if ran := read(t, log); ran != "" {
		t.Errorf("ran %q", ran)
	}
}
