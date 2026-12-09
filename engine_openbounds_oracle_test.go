package cql

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofhir/cql/internal/referenceharness/evaloffset"
)

// TestTheOpenBoundsAreTheirOracle holds the snapshot areas `openbounds` and
// `openboundsoffset` to testdata/openbounds/oracle*.tsv, which
// scripts/openbounds-area.py writes with `--oracle` and which shares nothing
// with the engine: includes, included in, during, properly, starts, ends and
// except by the starting and ending points of CQL 1.5.3, Appendix B (plan 031,
// docs/plans/031-open-bounds-by-start-and-end.md), over spans on a line, with
// the two comparisons of an operator as the arguments of And. An answer that is
// an interval is held by equality, which compares the starting and ending
// points of the two, whatever way their bounds are written.
func TestTheOpenBoundsAreTheirOracle(t *testing.T) {
	for _, a := range []struct {
		area, file string
		least      int
	}{{"openbounds", "oracle.tsv", 2000}, {"openboundsoffset", "oracle-offset.tsv", 800}} {
		t.Run(a.area, func(t *testing.T) {
			raw, err := os.ReadFile("testdata/openbounds/" + a.file)
			if err != nil {
				t.Fatal(err)
			}
			corpus, err := os.ReadFile("testdata/snapshots/" + a.area + ".cql")
			if err != nil {
				t.Fatal(err)
			}
			src := string(corpus)
			header := src[:snapshotDefine.FindStringIndex(src)[0]]
			asked := map[string]string{}
			for _, m := range snapshotDefine.FindAllStringSubmatch(src, -1) {
				asked[m[1]] = strings.TrimPrefix(m[0], "define "+m[1]+": ")
			}
			got := readSnapshot(t, "testdata/snapshots/"+a.area+".answers.tsv")
			engine := NewEngine(WithEvaluationTimestamp(time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("", evaloffset.Seconds(a.area)))))
			ops := map[string]int{}
			values := map[string]int{}
			rows := 0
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
				if literal, isInterval := strings.CutPrefix(want, "cql:"); isInterval {
					def := "define Same: (" + expr + ") = (" + literal + ")\n"
					if r := snapshotEngineAnswer(engine, header+def, "Same", nil); r.Text != "true" && r.Text != "Boolean true" {
						t.Errorf("%s: %s = %s, the oracle gives the interval %s (equal: %s)", name, expr, got[name], literal, r.Text)
					}
				} else if got[name] != want {
					t.Errorf("%s: %s = %s, the oracle gives %s", name, expr, got[name], want)
				}
				for _, op := range []string{"properly included in", "properly includes", "included in", "includes", "during", "starts", "ends", "except"} {
					if strings.Contains(expr, " "+op+" ") {
						ops[op]++
						break
					}
				}
				values[strings.Fields(want + " ")[0]]++
				rows++
			}
			if rows < a.least {
				t.Fatalf("only %d definitions of %s were checked against the oracle", rows, a.area)
			}
			for op, n := range ops {
				if n < rows/30 {
					t.Errorf("only %d %s rows of %d", n, op, rows)
				}
			}
			// An answer that is mostly one of the kinds checks little of the others.
			for _, v := range []string{"Boolean", "null"} {
				if values[v] < rows/12 {
					t.Errorf("the oracle answers %s to only %d of %d rows", v, values[v], rows)
				}
			}
			if a.area == "openbounds" {
				classes := map[string]int{}
				for _, expr := range asked {
					switch {
					case strings.Contains(expr, "@T"):
						classes["Time"]++
					case regexp.MustCompile(`@\d{4}(?:-\d\d){0,2}T`).MatchString(expr) || strings.Contains(expr, "Interval[P") || strings.Contains(expr, "Interval(P"):
						classes["DateTime"]++
					case strings.Contains(expr, "@"):
						classes["Date"]++
					case strings.Contains(expr, "'"):
						classes["Quantity"]++
					case strings.Contains(expr, "L,") || strings.Contains(expr, "L]") || strings.Contains(expr, "L)"):
						classes["Long"]++
					case strings.Contains(expr, "."):
						classes["Decimal"]++
					default:
						classes["Integer"]++
					}
				}
				for class, least := range map[string]int{"Integer": 150, "Long": 60, "Decimal": 100, "Quantity": 100, "Date": 150, "Time": 100, "DateTime": 500} {
					if classes[class] < least {
						t.Errorf("only %d %s rows, want at least %d", classes[class], class, least)
					}
				}
			}
			t.Logf("%d rows of %s against the oracle: %v", rows, a.area, ops)
		})
	}
}
