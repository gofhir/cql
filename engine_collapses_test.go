package cql

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestTheCollapsesAreTheirOracle holds the snapshot area `collapses` to
// testdata/collapses/oracle.tsv, which scripts/collapses-area.py writes with
// `--oracle` and which shares nothing with the engine: collapse … per by CQL
// 1.5.3, Collapse, as plan 027 reads it (docs/plans/027-collapse-per-precision.md),
// over ordinals of the calendar and exact fractions. The rows are
// counted by kind and overload, and each has to be well represented.
func TestTheCollapsesAreTheirOracle(t *testing.T) {
	raw, err := os.ReadFile("testdata/collapses/oracle.tsv")
	if err != nil {
		t.Fatal(err)
	}
	cql, err := os.ReadFile("testdata/snapshots/collapses.cql")
	if err != nil {
		t.Fatal(err)
	}
	asked := map[string]string{}
	for _, m := range snapshotDefine.FindAllStringSubmatch(string(cql), -1) {
		asked[m[1]] = strings.TrimPrefix(m[0], "define "+m[1]+": ")
	}
	answers := readSnapshot(t, "testdata/snapshots/collapses.answers.tsv")
	classes := map[string]int{}
	checked := 0
	for _, line := range strings.Split(string(raw), "\n") {
		name, want, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		expr, found := asked[name]
		if !found {
			t.Errorf("%s is in the oracle and not in the area", name)
			continue
		}
		if got := canonicalExpansion(answers[name]); got != canonicalExpansion(want) {
			t.Errorf("%s: %s = %s, the oracle gives %s", name, expr, answers[name], want)
		}
		class := "list"
		switch {
		case strings.Contains(expr, "@T"):
			class += " Time"
		case regexp.MustCompile(`@\d{4}(?:-\d\d){0,2}T`).MatchString(expr):
			class += " DateTime"
		case strings.Contains(expr, "@"):
			class += " Date"
		default:
			class += " number"
		}
		classes[class]++
		checked++
	}
	if checked < 550 {
		t.Fatalf("only %d definitions of the area were checked against the oracle", checked)
	}
	for class, least := range map[string]int{
		"list DateTime": 150, "list Date": 60, "list Time": 25, "list number": 200,
	} {
		if classes[class] < least {
			t.Errorf("only %d %s rows were checked against the oracle, want at least %d", classes[class], class, least)
		}
	}
	t.Logf("%d rows against the oracle: %v", checked, classes)
}
