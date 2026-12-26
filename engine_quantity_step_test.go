package cql

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/gofhir/cql/compiler"
	"github.com/gofhir/cql/elm"
	"github.com/gofhir/cql/eval"
	"github.com/gofhir/cql/sema"
)

// Plan 033 (docs/plans/033-quantity-step-and-width.md): the step of a Quantity, and
// `width of` and `Size` of a continuous interval with an open boundary.
//
// CQL 1.5.3 (https://cql.hl7.org/N1A/09-b-cqlreference.html):
//   - Successor and Predecessor: "For Quantity values, the successor is equivalent to
//     adding 1 if the quantity is an integer, and the minimum precision value for the
//     Decimal type if the quantity is a decimal. The units are unchanged." The value
//     of a Quantity is always a Decimal (the Quantity type has "a decimal value and a
//     unit"), so the sentence has no reading by type: the plan keeps 1e-8 for every
//     Quantity, as the Java engine and the official test PredecessorOf1QCM
//     (`predecessor of 1.0 'cm'` is `0.99999999 'cm'`) do (D1).
//   - Start and End: the successor of an open low value and the predecessor of an
//     open high value.
//   - Width: "The result of this operator is equivalent to invoking: (end of argument
//     – start of argument)."
//   - Size: "(end of argument – start of argument) + point-size, where point-size is
//     determined by successor of minimum T – minimum T": 1 for Integer and Long, 1e-8
//     for Decimal and Quantity. The unit of a Quantity's point size is the unit of the
//     width (D3).
//
// The expected values come from that text and from the Java engine 5.8.0 (the probe
// tables of the plan), never from running this engine. A row with control: true is
// one the engine already answered as the text says and has to keep answering so; the
// others were wrong before the plan.

// stepRow is an expression and the answer the text gives: "null", "true", "false",
// or "= X" for a value that `expr = (X)` has to hold true. elm is the answer of the
// library the compiler writes and the importer reads back, where it differs: the
// imported library keeps no static type, so a result that is null only for being
// past the 32 bits of an Integer, or that needs the promotion of its bounds, is the
// known defect of the importer (plan 033, "Fuera"), and the row says so.
type stepRow struct {
	expr, want string
	control    bool
	spec       string
	elm        string
	elmWhy     string
	// handOnly is a row the area `quantitysteps` does not hold: a closed null bound,
	// where the text takes the extreme of the type (1c65) and the references answer
	// with a wrapped or an unrelated number.
	handOnly bool
}

const (
	specSuccQ  = "Appendix B, Successor: a Quantity steps by the minimum precision of a Decimal (D1; PredecessorOf1QCM)"
	specStartQ = "Appendix B, Start and End: the successor of an open low value, the predecessor of an open high one"
	specWidth  = "Appendix B, Width: (end of argument – start of argument)"
	specSize   = "Appendix B, Size: (end of argument – start of argument) + point-size"
	specSizeD3 = "Appendix B, Size: the point size of a Quantity is 1e-8 in the unit of the width (D3)"
	specRange  = "Appendix B, Width and Size: a result past the range of its type is null, as the arithmetic is"
	// known defect of the importer: no static type (plan 033, Fuera)
	elmNoType = "elm.Import keeps no static type: no 32-bit check, and the bounds are not promoted"
)

func quantityStepRows() []stepRow {
	var rows []stepRow
	add := func(expr, want, spec string, control bool) {
		rows = append(rows, stepRow{expr: expr, want: want, control: control, spec: spec})
	}
	// Successor and Predecessor of a Quantity: every one adds or subtracts 1e-8,
	// whatever the number looks like. Java 5.8.0 agrees on every row.
	for _, r := range [][2]string{
		{"successor of 4 'mg'", "4.00000001 'mg'"},
		{"successor of 4.0 'mg'", "4.00000001 'mg'"},
		{"successor of 4.5 'mg'", "4.50000001 'mg'"},
		{"successor of 4.00000000 'mg'", "4.00000001 'mg'"},
		{"successor of 0 'mg'", "0.00000001 'mg'"},
		{"successor of -3 'mg'", "-2.99999999 'mg'"},
		{"successor of 4 days", "4.00000001 days"},
		{"successor of 4 '1'", "4.00000001 '1'"},
		{"successor of ToQuantity(4)", "4.00000001 '1'"},
		{"successor of ToQuantity(4.0)", "4.00000001 '1'"},
		{"successor of (2 'mg' * 2)", "4.00000001 'mg'"},
		{"predecessor of 4 'mg'", "3.99999999 'mg'"},
		{"predecessor of 4.0 'mg'", "3.99999999 'mg'"},
		{"predecessor of 1.0 'cm'", "0.99999999 'cm'"},
		{"predecessor of 0 'mg'", "-0.00000001 'mg'"},
		{"predecessor of 4 days", "3.99999999 days"},
		{"predecessor of (2 'mg' * 2)", "3.99999999 'mg'"},
		// The Decimal and the Integer around them.
		{"successor of 4.0", "4.00000001"},
		{"predecessor of 4.0", "3.99999999"},
		{"successor of 4", "5"},
		{"predecessor of 4", "3"},
	} {
		add(r[0], "= "+r[1], specSuccQ, true)
	}
	// Start, End, = and meets of Quantity intervals written without a decimal point.
	for _, r := range [][2]string{
		{"start of Interval(4 'mg', 8 'mg']", "= 4.00000001 'mg'"},
		{"end of Interval[4 'mg', 8 'mg')", "= 7.99999999 'mg'"},
		{"start of Interval[4 'mg', 8 'mg']", "= 4 'mg'"},
		{"end of Interval[4 'mg', 8 'mg']", "= 8 'mg'"},
		{"Interval(4 'mg', 8 'mg') = Interval[4.00000001 'mg', 7.99999999 'mg']", "true"},
		{"Interval(4 'mg', 8 'mg') = Interval[5 'mg', 7 'mg']", "false"},
		{"Interval[1 'mg', 4 'mg') meets Interval[4 'mg', 8 'mg']", "true"},
		{"Interval[1 'mg', 4 'mg'] meets Interval[4.00000001 'mg', 8 'mg']", "true"},
		{"Interval[1 'mg', 4 'mg'] meets Interval[5 'mg', 8 'mg']", "false"},
		{"Interval[4.00000001 'mg', 8 'mg'] meets Interval[1 'mg', 4 'mg']", "true"},
		{"Interval(1 'mg', 4 'mg'] contains 1.00000001 'mg'", "true"},
		{"Interval(1 'mg', 4 'mg'] contains 1 'mg'", "false"},
	} {
		add(r[0], r[1], specStartQ, true)
	}

	// width of a Decimal or Quantity interval with an open boundary: the successor
	// and the predecessor first, then the subtraction (Java 5.8.0 gives each value;
	// the engine subtracted the bounds as written).
	for _, r := range [][2]string{
		{"Interval[1.0, 4.0)", "2.99999999"},
		{"Interval(1.0, 4.0]", "2.99999999"},
		{"Interval(1.0, 4.0)", "2.99999998"},
		{"Interval[1.5, 2.5)", "0.99999999"},
		{"Interval[-1.0, 1.0)", "1.99999999"},
		{"Interval(1.00000000, 4.00000000)", "2.99999998"},
		{"Interval(1.0, 1.00000002)", "0.00000000"},
		{"Interval[1 'mg', 4 'mg')", "2.99999999 'mg'"},
		{"Interval(1 'mg', 4 'mg']", "2.99999999 'mg'"},
		{"Interval(1 'mg', 4 'mg')", "2.99999998 'mg'"},
		{"Interval[5.0 'g', 10.0 'g')", "4.99999999 'g'"},
		{"Interval[100 'cm', 2 'm')", "0.99999999 'm'"},
		{"Interval(100 'cm', 2 'm']", "0.9999999999 'm'"},
		{"Interval[4 days, 8 days)", "3.99999999 days"},
		// Integer bounds promoted to the Decimal of the other: the step is the
		// Decimal's (Java 5.8.0: 2.99999999).
		{"Interval[1, 4.0)", "2.99999999"},
		{"Interval(1, 4.0]", "2.99999999"},
		{"Interval(1.0, 4)", "2.99999998"},
	} {
		rows = append(rows,
			stepRow{expr: "width of " + r[0], want: "= " + r[1], spec: specWidth},
			stepRow{expr: "Width(" + r[0] + ")", want: "= " + r[1], spec: specWidth + " (function form)"})
	}
	// The equality that read the subtraction of the bounds as written.
	add("width of Interval[1.0, 4.0) = 2.99999999", "true", specWidth, false)
	add("width of Interval[1 'mg', 4 'mg') = 2.99999999 'mg'", "true", specWidth, false)
	add("width of Interval[1.0, 4.0) = 3", "false", specWidth, false)
	// Controls: the closed ones and the Integer and Long ones, which already stepped.
	for _, r := range [][2]string{
		{"Interval[1.0, 4.0]", "3.0"},
		{"Interval[1 'mg', 4 'mg']", "3 'mg'"},
		{"Interval[1, 4)", "2"},
		{"Interval(1, 4]", "2"},
		{"Interval(1, 4)", "1"},
		{"Interval[1, 4]", "3"},
		{"Interval[1L, 4L)", "2"},
		{"Interval(1L, 4L)", "1"},
		{"Interval[1L, 4L]", "3"},
	} {
		add("width of "+r[0], "= "+r[1], specWidth, true)
		add("Width("+r[0]+")", "= "+r[1], specWidth+" (function form)", true)
	}
	// A null bound, open or closed, is still null: the closed one by the 1c65
	// follow-up (Start and End at a closed null bound), where the text takes the
	// extreme of the type.
	for _, e := range []string{
		"Interval[0, null)", "Interval(null, 5)", "Interval[1.0, null)", "Interval(null, 5.0]",
		"Interval[1 'mg', null)", "Interval[0, null]", "Interval[null, 5]", "Interval[0.0, null]",
		"Interval[null, 5.0 'mg']",
	} {
		closed := strings.HasSuffix(e, "]") && (strings.Contains(e, "null]") || strings.HasPrefix(e, "Interval[null"))
		for _, expr := range []string{"width of " + e, "Width(" + e + ")", "Size(" + e + ")"} {
			rows = append(rows, stepRow{expr: expr, want: "null", control: true, handOnly: closed,
				spec: "Appendix B, Width and Size: a null bound; held at null until 1c65"})
		}
	}

	// The range of the type. Integer is 32 bits, known by the static type, so the
	// imported library, which has none, keeps answering 2147483648.
	rows = append(rows,
		stepRow{expr: "width of Interval[-1, 2147483647]", want: "null", spec: specRange, elm: "2147483648", elmWhy: elmNoType},
		stepRow{expr: "Width(Interval[-1, 2147483647])", want: "null", spec: specRange, elm: "2147483648", elmWhy: elmNoType},
		stepRow{expr: "width of Interval[0, 2147483647]", want: "= 2147483647", spec: specRange, control: true},
		stepRow{expr: "width of Interval[-1, 2147483646]", want: "= 2147483647", spec: specRange, control: true},
		stepRow{expr: "width of Interval[-2147483648, 0]", want: "null", spec: specRange, elm: "2147483648", elmWhy: elmNoType},
		stepRow{expr: "width of Interval[-2147483647, 0]", want: "= 2147483647", spec: specRange, control: true},
		// A Long is 64 bits, and null by every path.
		stepRow{expr: "width of Interval[-1L, 9223372036854775807L]", want: "null", spec: specRange},
		stepRow{expr: "Width(Interval[-1L, 9223372036854775807L])", want: "null", spec: specRange},
		stepRow{expr: "width of Interval[minimum Long, 0L]", want: "null", spec: specRange},
		stepRow{expr: "width of Interval[0L, 9223372036854775807L]", want: "= 9223372036854775807L", spec: specRange, control: true},
		stepRow{expr: "width of Interval[-1L, 9223372036854775806L]", want: "= 9223372036854775807L", spec: specRange, control: true},
		stepRow{expr: "width of Interval[minimum Long + 1L, 0L]", want: "= 9223372036854775807L", spec: specRange, control: true},
		stepRow{expr: "width of Interval[3000000000L, 5000000000L]", want: "= 2000000000L", spec: specRange, control: true},
	)

	// A step past maximum Decimal, in the unit of the bound, is null as `start of` is. Only
	// a Quantity with two units witnesses it: the high bound of a Decimal pair would have
	// to pass the maximum itself, which the literal does not allow.
	for _, e := range []string{
		"Interval(99999999999999999999.99999999 'cm', 1000000000000000001 'm']",
		"Interval[-1000000000000000001 'm', -99999999999999999999.99999999 'cm')",
	} {
		for _, expr := range []string{"width of " + e, "Width(" + e + ")", "Size(" + e + ")"} {
			rows = append(rows, stepRow{expr: expr, want: "null", spec: specRange + ": a step past maximum Decimal"})
		}
	}
	// Its neighbors, which step within the range.
	for _, r := range [][2]string{
		{"width of Interval(99999999999999999998.0, 99999999999999999999.0]", "= 0.99999999"},
		{"width of Interval[99999999999999999998.0 'cm', 99999999999999999999.0 'cm')", "= 0.99999999 'cm'"},
	} {
		rows = append(rows, stepRow{expr: r[0], want: r[1], spec: specRange, control: true})
	}
	// Size: the width plus the point size, 1 for Integer and Long and 1e-8 for
	// Decimal and Quantity.
	for _, r := range [][2]string{
		{"Interval[1.0, 4.0)", "3.0"},
		{"Interval[1.0, 4.0]", "3.00000001"},
		{"Interval(1.0, 4.0]", "3.0"},
		{"Interval(1.0, 4.0)", "2.99999999"},
		{"Interval[1.5, 2.5]", "1.00000001"},
		{"Interval[1 'mg', 4 'mg')", "3 'mg'"},
		{"Interval[1 'mg', 4 'mg']", "3.00000001 'mg'"},
		{"Interval(1 'mg', 4 'mg')", "2.99999999 'mg'"},
		{"Interval[4 days, 8 days]", "4.00000001 days"},
	} {
		rows = append(rows, stepRow{expr: "Size(" + r[0] + ")", want: "= " + r[1], spec: specSize})
	}
	// The bounds are promoted before the step: Interval(1, 4.0] steps its low bound
	// as the Decimal 1.0, so its size is 3.0, and Interval[1, 4.0] adds the Decimal
	// point size to 3.
	rows = append(rows,
		stepRow{expr: "Size(Interval(1, 4.0])", want: "= 3.0", spec: specSize + ": the bounds are promoted before the step"},
		stepRow{expr: "Size(Interval[1, 4.0])", want: "= 3.00000001", spec: specSize + ": the bounds are promoted before the step"},
		stepRow{expr: "Size(Interval[1, 4.0))", want: "= 3.0", spec: specSize + ": the bounds are promoted before the step"},
		stepRow{expr: "Size(Interval[1.0, 4])", want: "= 3.00000001", spec: specSize + ": the bounds are promoted before the step"},
		// D3: the unit of the point size of a Quantity is the unit of the width, in
		// both orders of the bounds.
		stepRow{expr: "Size(Interval[100 'cm', 2 'm'])", want: "= 100.00000001 'cm'", spec: specSizeD3},
		stepRow{expr: "Size(Interval[2 'm', 300 'cm'])", want: "= 100.00000001 'cm'", spec: specSizeD3},
		stepRow{expr: "width of Interval[100 'cm', 2 'm']", want: "= 100 'cm'", spec: specSizeD3, control: true},
		stepRow{expr: "width of Interval[2 'm', 300 'cm']", want: "= 100 'cm'", spec: specSizeD3, control: true},
		stepRow{expr: "Size(Interval[1 'cm', 1 's'])", want: "null", spec: specSizeD3 + "; Java rejects the interval, an invalid one the engine builds (1c66)", control: true},
	)
	// Controls of Size: the discrete types.
	for _, r := range [][2]string{
		{"Interval[1, 4]", "4"}, {"Interval[1, 4)", "3"}, {"Interval(1, 4)", "2"},
		{"Interval[1L, 4L]", "4"}, {"Interval(1L, 4L)", "2"},
		{"Interval[0, 2147483646]", "2147483647"},
		{"Interval[0L, 9223372036854775806L]", "9223372036854775807L"},
	} {
		add("Size("+r[0]+")", "= "+r[1], specSize, true)
	}
	// Past the range: the sum of the point size is the one checked.
	rows = append(rows,
		stepRow{expr: "Size(Interval[0, 2147483647])", want: "null", spec: specRange, elm: "2147483648", elmWhy: elmNoType},
		stepRow{expr: "Size(Interval[-1, 2147483646])", want: "null", spec: specRange, elm: "2147483648", elmWhy: elmNoType},
		stepRow{expr: "Size(Interval[0L, 9223372036854775807L])", want: "null", spec: specRange},
		stepRow{expr: "Size(Interval[-1L, 9223372036854775806L])", want: "null", spec: specRange},
	)
	return rows
}

// checkStep holds a row to its answer, compiled or through the imported ELM.
func checkStep(t *testing.T, r stepRow, imported bool) {
	t.Helper()
	want := r.want
	if imported && r.elm != "" {
		want = r.elm
	}
	if rest, ok := strings.CutPrefix(want, "= "); ok {
		if got := millisAt(t, minus0300, "(("+r.expr+") = ("+rest+"))", imported); got != "true" {
			t.Errorf("imported %v: %s is not %s (%s)\n  %s", imported, r.expr, rest,
				millisAt(t, minus0300, r.expr, imported), r.spec)
		}
		return
	}
	if got := millisAt(t, minus0300, r.expr, imported); got != want {
		t.Errorf("imported %v: %s = %s, want %s\n  %s", imported, r.expr, got, want, r.spec)
	}
}

// TestQuantityStepByHand holds every row to the answer of the text, compiled. The
// rows the plan corrects and the controls are separate subtests.
func TestQuantityStepByHand(t *testing.T) {
	for _, kind := range []struct {
		name    string
		control bool
	}{{"corrected", false}, {"control", true}} {
		t.Run(kind.name, func(t *testing.T) {
			for _, r := range quantityStepRows() {
				if r.control == kind.control {
					checkStep(t, r, false)
				}
			}
		})
	}
}

// TestQuantityStepThroughImportedELM holds every row to its own answer when the
// library is the ELM the compiler writes and the importer reads back. The importer
// keeps no static type (plan 033, "Fuera"): the rows that need it carry the answer
// the importer gives, as a known defect, and the 64-bit rows are null by this path
// too.
func TestQuantityStepThroughImportedELM(t *testing.T) {
	for _, kind := range []struct {
		name    string
		control bool
	}{{"corrected", false}, {"control", true}} {
		t.Run(kind.name, func(t *testing.T) {
			for _, r := range quantityStepRows() {
				if r.control == kind.control {
					checkStep(t, r, true)
				}
			}
		})
	}
}

// TestWidthAndSizeTypesInSema holds the type sema infers for `width of I`, Width(I)
// and Size(I) to the point type of the interval: the result of a subtraction of two
// points is a point, and the size adds the point size of that type to it. sema fixed
// Width to Quantity and Size to Integer.
func TestWidthAndSizeTypesInSema(t *testing.T) {
	points := []struct{ point, bounds, want string }{
		{"Integer", "1, 4", "System.Integer"},
		{"Long", "1L, 4L", "System.Long"},
		{"Decimal", "1.0, 4.0", "System.Decimal"},
		{"Quantity", "1 'mg', 4 'mg'", "System.Quantity"},
	}
	for _, p := range points {
		for _, form := range []struct{ name, expr string }{
			{"width of", "width of Interval[" + p.bounds + "]"},
			{"Width(I)", "Width(Interval[" + p.bounds + "])"},
			{"Size(I)", "Size(Interval[" + p.bounds + "])"},
		} {
			t.Run(p.point+"/"+form.name, func(t *testing.T) {
				lib, err := compiler.Compile("library T version '1.0'\ndefine R: " + form.expr + "\n")
				if err != nil {
					t.Fatal(err)
				}
				result := sema.Check(lib, nil)
				got := result.TypeOf(lib.Statements[0].Expression)
				if got == nil || got.String() != p.want {
					t.Errorf("%s: sema types it %v, want %s", form.expr, got, p.want)
				}
			})
		}
	}
}

// TestQuantityStepRowsAreInTheArea holds the corpus of the area `quantitysteps` to
// the rows of the hand tests: every expression of a row is a definition of the
// corpus.
func TestQuantityStepRowsAreInTheArea(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "snapshots", "quantitysteps.cql"))
	if err != nil {
		t.Fatal(err)
	}
	inArea := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^define D\d+: (.*)$`).FindAllStringSubmatch(string(raw), -1) {
		inArea[m[1]] = true
	}
	for _, r := range quantityStepRows() {
		if r.handOnly {
			if inArea[r.expr] {
				t.Errorf("%s is a row of the hand tests only, and a definition of quantitysteps.cql", r.expr)
			}
			continue
		}
		if !inArea[r.expr] {
			t.Errorf("%s is a row of the hand tests and not a definition of quantitysteps.cql", r.expr)
		}
	}
}

// TestQuantityStepFromTheReferenceELM evaluates the ELM the Java translator 5.8.0
// writes for testdata/quantitysteps/cases.cql, read back by the importer. The width
// rows are the positive control: the importer reads Width as the AST's own call.
// The rows with a known defect are the ones the importer reads as null today, and
// each holds that answer until its fix (backlog 4 of docs/plans/README.md: the ELM
// reader does not take the Size node nor the ToDecimal the translator writes for a
// promotion); the text answer is in wantText.
//
// Regenerate the ELM with sh scripts/references.sh write.
func TestQuantityStepFromTheReferenceELM(t *testing.T) {
	raw, err := os.ReadFile("testdata/quantitysteps/cases.elm.json")
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Library json.RawMessage `json:"library"`
	}
	if err = json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	read, err := elm.UnmarshalLibrary(envelope.Library)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := elm.Import(read)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, want string
		// known is the answer the importer gives today where it is not the text's:
		// backlog 4.
		known string
	}{
		{name: "W1", want: "2.99999999"},         // width of Interval[1.0, 4.0)
		{name: "W3", want: "1"},                  // width of Interval(1L, 4L)
		{name: "W4", want: "null"},               // past the 64 bits
		{name: "W5", want: "2"},                  // width of Interval[1, 4)
		{name: "S1", want: "3.0", known: "null"}, // backlog 4: the Size node
		{name: "S2", want: "4", known: "null"},   // backlog 4: the Size node
		// The overflow of the type. O1 is past the 32 bits of an Integer, which only the static
		// type knows and the imported ELM does not keep (backlog 4): it gives 2147483648, and
		// null by the compiled library. O3 and O4 are Size, which imports as null (backlog 4),
		// so they say nothing about the 64-bit check; the 64-bit one is held by the compiled
		// rows and by W4.
		{name: "O1", want: "null", known: "2147483648"},
		{name: "O2", want: "2147483647"},
		{name: "O3", want: "null", known: "null"},
		{name: "O4", want: "9223372036854775807", known: "null"},
		{name: "X1", want: "2.99999999", known: "null"}, // backlog 4: the ToDecimal of the promotion
	} {
		ctx := eval.NewContext(context.Background(), imported)
		got, err := eval.NewEvaluator(ctx).EvaluateExpression(tt.name)
		text := "error: "
		if err == nil {
			text = answerText(got)
		} else {
			text += err.Error()
		}
		want := tt.want
		if tt.known != "" {
			want = tt.known
		}
		if !sameQuantityStepAnswer(text, want) {
			t.Errorf("%s from the Java ELM = %s, want %s (the text gives %s)", tt.name, text, want, tt.want)
		}
	}
}

// sameQuantityStepAnswer compares two answers as numbers where both are, so 3.0 and
// 3 are the same answer.
func sameQuantityStepAnswer(a, b string) bool {
	if a == b {
		return true
	}
	na, ua, _ := strings.Cut(a, " ")
	nb, ub, _ := strings.Cut(b, " ")
	da, err1 := decimal.NewFromString(na)
	db, err2 := decimal.NewFromString(nb)
	return err1 == nil && err2 == nil && ua == ub && da.Equal(db)
}
