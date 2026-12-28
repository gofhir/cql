package cql

import (
	"flag"
	"strings"
	"testing"
)

// parallelUnlessRewriting is t.Parallel, unless a flag that rewrites the
// manifests (-update-*, -classify-*) is set: then the tests run one by one, and
// none reads a file that another is writing.
func parallelUnlessRewriting(t *testing.T) {
	t.Helper()
	rewriting := false
	flag.Visit(func(f *flag.Flag) {
		if strings.HasPrefix(f.Name, "update-") || strings.HasPrefix(f.Name, "classify-") {
			rewriting = rewriting || f.Value.String() == "true"
		}
	})
	if !rewriting {
		t.Parallel()
	}
}

// The helper runs a test together with others only when none of the flags that
// rewrite the manifests is set.
func TestNoTestRunsInParallelWhileManifestsAreRewritten(t *testing.T) {
	var rewriting []string
	flag.VisitAll(func(f *flag.Flag) {
		if strings.HasPrefix(f.Name, "update-") || strings.HasPrefix(f.Name, "classify-") {
			rewriting = append(rewriting, f.Name)
		}
	})
	if len(rewriting) < 10 {
		t.Fatalf("only the flags %v", rewriting)
	}
	for _, name := range rewriting {
		set := func(v string) {
			if err := flag.Set(name, v); err != nil {
				t.Fatal(err)
			}
		}
		was := flag.Lookup(name).Value.String()
		set("true")
		// A parallel subtest goes on only after its parent has: one that was not
		// made parallel ends first. One that a filter left out says nothing.
		var goesOn, parallel bool
		t.Run(name, func(t *testing.T) {
			t.Run("one", func(t *testing.T) {
				parallelUnlessRewriting(t)
				parallel = goesOn
			})
			goesOn = true
		})
		set(was)
		if parallel {
			t.Errorf("-%s: the test was made parallel", name)
		}
	}
}
