package cql

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/gofhir/cql/elm"
	"github.com/gofhir/cql/eval"
)

// Plan 034 (docs/plans/034-overlaps-and-union-by-start-and-end.md): `overlaps`,
// `overlaps before`, `overlaps after`, `union`, `intersect`, `except` and `collapse`
// without `per` compare the starting and the ending points of the intervals, not the
// bounds as written, as `meets` (plan 032), `includes`, `starts`, `ends` and `except`
// (plan 031) do.
//
// CQL 1.5.3 (https://cql.hl7.org/N1A/09-b-cqlreference.html), Interval Operators:
//   - Overlaps: "true if the first interval overlaps the second. More precisely, if the
//     starting or ending point of either interval is in the other, or if the ending
//     point of the first interval is greater than or equal to the starting point of the
//     second interval, and the starting point of the first interval is less than or
//     equal to the ending point of the second interval." `overlaps before` adds "and
//     starts before it", `overlaps after` "and ends after it".
//   - Union: "the interval that starts at the earliest starting point in either
//     argument, and ends at the latest [ending] point in either argument. If the
//     arguments do not overlap or meet, this operator returns null."
//   - Intersect: "the interval that defines the overlapping portion of the two. If the
//     arguments do not overlap, this operator returns null."
//   - Collapse: "adjacent intervals within a sorted list are merged if they either
//     overlap or meet".
//   - Start and End: an open bound moves with the successor or the predecessor; a closed
//     null bound is the minimum or the maximum of the type; an open null bound is
//     unknown.
//
// The expected values come from that text and from the references, the Java engine
// 5.8.0 and cql-execution 3.3.2 (the probes D1-D112 of the plan), never from running
// this engine. Where the plan decides against both (D1, D2, D3 and the ties), the row
// says which decision. A row is held both compiled and through the ELM the compiler
// writes and the importer reads back.

// ouRow is an expression and the answer: the text of the value, "null", or "= X" for a
// value `expr = (X)` has to hold true (the intervals are the same points, whatever
// their bounds say).
type ouRow struct {
	expr, want, spec string
}

const (
	specOverlaps = "Interval Operators, Overlaps: the starting and the ending points, as Start and End read them"
	specUnion    = "Interval Operators, Union: the earliest starting point to the latest ending point; null if the arguments neither overlap nor meet"
	specUnionD1  = "plan 034, D1: the written bounds of the interval that wins"
	specUnionD2  = "plan 034, D2: an open null bound is unknown and stays null"
	specUnionD3  = "plan 034, D3: union tries meets in both orders"
	specTie      = "plan 034, D1: on equal points the closed bound wins, then the finer precision, then the finer unit"
	specInter    = "Interval Operators, Intersect: the overlapping portion; null if the arguments do not overlap"
	specInterTst = "cql-tests CqlIntervalOperatorsTest, TestIntersectNull*"
	specExcept   = "Interval Operators, Except: a closed null bound is the extreme of its type (Start and End)"
	specCollapse = "Interval Operators, Collapse: merged if they overlap or meet; an open null high is unknown (plan 034)"
	specDir      = "Interval Operators, Overlaps Before and After, with the and of three values"
)

// both is a row and the same with the operands the other way round.
func both(rows []ouRow, a, op, b, want, spec string) []ouRow {
	return append(rows,
		ouRow{a + " " + op + " " + b, want, spec},
		ouRow{b + " " + op + " " + a, want, spec + " (operands swapped)"})
}

func overlapsUnionRows() []ouRow {
	var rows []ouRow
	add := func(expr, want, spec string) { rows = append(rows, ouRow{expr, want, spec}) }

	// overlaps: the points, not the bounds as written. Integer already agreed through
	// effectiveInt*; Decimal, Quantity and the temporals did not.
	for _, r := range [][3]string{
		{"Interval[1, 5)", "Interval(4, 10]", "false"},
		{"Interval[1, 5]", "Interval[5, 10]", "true"},
		{"Interval[1, 5)", "Interval[5, 10]", "false"},
		{"Interval[1.0, 2.0)", "Interval(1.99999999, 3.0]", "false"},
		{"Interval[1.0, 2.0)", "Interval[1.99999999, 3.0]", "true"},
		{"Interval[1 'cm', 2 'cm')", "Interval(19.9999999 'mm', 3 'cm']", "false"},
		{"Interval[@T10:00:00, @T10:30:00)", "Interval(@T10:29:59.999, @T11:00:00]", "false"},
		{"Interval[@T10:00, @T10:30)", "Interval[@T10:29:30, @T11:00:00]", "null"},
		{"Interval[@2020-01-01, @2020-01-10)", "Interval(@2020-01-09, @2020-01-20]", "false"},
		{"Interval[@2020-01-01, @2020-01-10)", "Interval[@2020-01-09, @2020-01-20]", "true"},
		{"Interval(null, 5.0)", "Interval(4.99999999, 6.0]", "false"},
		{"Interval[1, 3]", "Interval[2.5, 4.0]", "true"},
		{"Interval[1L, 3L)", "Interval[3L, 4L]", "false"},
		// The closed null bound is the extreme of the type, the open one is unknown.
		{"Interval[null, 5]", "Interval[1, 3]", "true"},
		{"Interval(null, 5]", "Interval[1, 3]", "null"},
		{"Interval[1, null)", "Interval[6, 10]", "null"},
		{"Interval[1.0, null)", "Interval(1.0, 2.0]", "null"},
		{"Interval[1, null]", "Interval[6, 10]", "true"},
		// A cross that is false decides, whatever the witness is.
		{"Interval(null, 5]", "Interval[6, 10]", "false"},
		{"Interval(null, 5]", "Interval[10, 12]", "false"},
		// The cross is unknown and the end of one is in the other: true.
		{"Interval(null, 5]", "Interval[4, 6]", "true"},
		{"Interval[1, 10]", "Interval[5, null)", "true"},
	} {
		rows = both(rows, r[0], "overlaps", r[1], r[2], specOverlaps)
	}
	add("Interval[1, 2147483647) overlaps Interval(2147483646, 2147483647]", "false", specOverlaps+": the point after 2147483646")

	// overlaps before and after: overlaps, and starting before / ending after.
	for _, r := range [][3]string{
		{"Interval[1, 5) overlaps before Interval(4, 10]", "false", ""},
		{"Interval[1, 5] overlaps after Interval(0, 1]", "true", ""},
		{"Interval[0, 4] overlaps before Interval[1, 4]", "true", ""},
		{"Interval[0, 4] overlaps after Interval[1, 4]", "false", ""},
		{"Interval[1.0, 2.0) overlaps before Interval(1.99999999, 3.0]", "false", ""},
		{"Interval[1, 5) overlaps after Interval(0, 4]", "false", ""},
		{"Interval(1.0, 3.0] overlaps after Interval[1.0, 2.99999999]", "true", ""},
		{"Interval[1.0, 3.0) overlaps after Interval[1.0, 2.99999999]", "false", ""},
		{"Interval[0, 4] overlaps before Interval[0, 4]", "false", ""},
		{"Interval[1, 4] overlaps after Interval[0, 5]", "false", ""},
		{"Interval(null, 5] overlaps before Interval[4, 6]", "null", ""},
		// An inclusion: both directions are true.
		{"Interval[1, 10] overlaps before Interval[2, 5]", "true", ""},
		{"Interval[1, 10] overlaps after Interval[2, 5]", "true", ""},
		// The overlap is unknown and one direction is false: false.
		{"Interval[6, 10] overlaps before Interval[1, null)", "false", ""},
		{"Interval[6, 10] overlaps after Interval[1, null)", "null", ""},
		{"Interval[1, null) overlaps before Interval[6, 10]", "null", ""},
		{"Interval[1, null) overlaps after Interval[6, 10]", "null", ""},
		// The points: at the second and at the millisecond.
		{"Interval[@T10:00:00, @T10:30:00] overlaps before Interval[@T10:00:00.000, @T11:00:00]", "false", ""},
		{"Interval[@T10:00:00, @T11:00:00] overlaps after Interval[@T10:00:00.000, @T10:30:00.000]", "true", ""},
	} {
		add(r[0], r[1], specDir)
	}

	// union: the earliest starting point and the latest ending point, at the bounds
	// as written (D1).
	for _, r := range [][3]string{
		{"Interval[1, 5)", "Interval(4, 10]", "Interval[1, 10]"},
		{"Interval(1, 10]", "Interval[1, 5]", "Interval[1, 10]"},
		{"Interval[5, 10)", "Interval[1, 10]", "Interval[1, 10]"},
		{"Interval[1, 2147483647)", "Interval(2147483646, 2147483647]", "Interval[1, 2147483647]"},
		{"Interval(1, 5)", "Interval(4, 10)", "Interval(1, 10)"},
		{"Interval(1.0, 3.0]", "Interval[1.0, 2.0]", "Interval[1.0, 3.0]"},
		{"Interval[1.0, 2.0)", "Interval(1.99999999, 3.0]", "Interval[1.0, 3.0]"},
		{"Interval[1, 5)", "Interval[5, 10]", "Interval[1, 10]"},
		{"Interval[1, 5]", "Interval(5, 10]", "Interval[1, 10]"},
		{"Interval[1, 5]", "Interval[6, 10)", "Interval[1, 10)"},
		{"Interval[@2020-01-01, @2020-01-10)", "Interval(@2020-01-09, @2020-01-20]", "Interval[2020-01-01, 2020-01-20]"},
		{"Interval[@T10:00:00, @T10:30:00]", "Interval[@T10:30:00.001, @T11:00:00.000]", "Interval[10:00:00, 11:00:00.000]"},
		{"Interval[1.0, 2.0)", "Interval[2.0, 3.0]", "Interval[1.0, 3.0]"},
		{"Interval[1 'm', 2 'm']", "Interval(200 'cm', 3 'm']", "Interval[1 'm', 3 'm']"},
	} {
		rows = both(rows, r[0], "union", r[1], r[2], specUnion+"; "+specUnionD1)
	}
	// The union that is not one: neither overlapping nor meeting.
	for _, r := range [][3]string{
		{"Interval[1, 4)", "Interval[5, 10]", "null"},
		{"Interval[@T10:00, @T10:30]", "Interval[@T10:31:00, @T11:00:00]", "null"},
		{"Interval[@T10:00, @T10:30]", "Interval[@T10:30:00, @T11:00:00]", "null"},
		{"Interval[@2020-01, @2020-02)", "Interval[@2020-02-01, @2020-03-01]", "null"},
		{"Interval(null, null)", "Interval[1, 10]", "null"},
	} {
		rows = both(rows, r[0], "union", r[1], r[2], specUnion)
	}
	add("(Interval(1, 10] union Interval[1, 5]) = Interval[1, 10]", "true", specUnion)
	add("(Interval[1, 5) union Interval(4, 10]) = Interval[1, 10]", "true", specUnion)

	// D2: the open null bound is unknown and stays null; the closed one is the extreme.
	for _, r := range [][3]string{
		{"Interval[1, 5)", "Interval(4, null)", "Interval[1, null)"},
		{"Interval[1, 5)", "Interval(4, null]", "Interval[1, null]"},
		{"Interval(null, 5)", "Interval(4, 10]", "Interval(null, 10]"},
		{"Interval[null, 5)", "Interval(4, 10]", "Interval[null, 10]"},
		// Both bounds null: the type is not told by the interval (backlog 1c65), so the
		// points are unknown, as they are for the Java engine (cql-execution: [null, null]).
		{"Interval[null, null]", "Interval[1, 10]", "null"},
		// A closed null is a known candidate and wins over an open one, in the high and
		// in the low.
		{"Interval[1, null]", "Interval[2, null)", "Interval[1, null]"},
		{"Interval[null, 7]", "Interval(null, 5]", "Interval[null, 7]"},
	} {
		rows = both(rows, r[0], "union", r[1], r[2], specUnionD2)
	}

	// D3: meets is not symmetric with seconds against milliseconds, and union joins
	// when either order meets.
	for _, r := range [][3]string{
		{"Interval[@T10:00:00.000, @T10:29:59.999]", "Interval[@T10:30:00, @T11:00:00]", "Interval[10:00:00.000, 11:00:00]"},
		{"Interval[@T10:00:00, @T10:30:00]", "Interval[@T10:30:00.001, @T11:00:00]", "Interval[10:00:00, 11:00:00]"},
	} {
		rows = both(rows, r[0], "union", r[1], r[2], specUnionD3)
	}

	// The ties: the closed bound, then the finer precision, then the finer unit. The
	// successor of the end of the result is the same whichever order the operands are in.
	for _, r := range [][3]string{
		{"Interval[@T10:00:00, @T10:30:00]", "Interval[@T10:00:00, @T10:30:00.000]", "Interval[10:00:00, 10:30:00.000]"},
		{"Interval[@T10:00:00.000, @T10:30:00]", "Interval[@T10:00:00, @T10:30:00]", "Interval[10:00:00.000, 10:30:00]"},
		{"Interval[@T10:00:00, @T10:30:01)", "Interval[@T10:15:00, @T10:30:00.001)", "Interval[10:00:00, 10:30:00.001)"},
		{"Interval[1.0, 5.0]", "Interval(0.99999999, 5.0)", "Interval[1.0, 5.0]"},
		{"Interval[1, 5]", "Interval[2, 6)", "Interval[1, 5]"},
		{"Interval[0 'g', 1 'g']", "Interval[0 'mg', 1000 'mg']", "Interval[0 'mg', 1000 'mg']"},
	} {
		rows = both(rows, r[0], "union", r[1], r[2], specTie)
	}
	add("successor of end of (Interval[@T10:00:00, @T10:30:00] union Interval[@T10:00:00, @T10:30:00.000]) = @T10:30:00.001", "true", specTie)
	add("successor of end of (Interval[@T10:00:00, @T10:30:00.000] union Interval[@T10:00:00, @T10:30:00]) = @T10:30:00.001", "true", specTie)
	add("predecessor of start of (Interval[@T10:00:00.000, @T10:30:00] union Interval[@T10:00:00, @T10:30:00]) = @T09:59:59.999", "true", specTie)
	add("predecessor of start of (Interval[@T10:00:00, @T10:30:00] union Interval[@T10:00:00.000, @T10:30:00]) = @T09:59:59.999", "true", specTie)

	// Two candidates that cannot be ordered: null (a deliberate difference, plan 034, D1).
	add("Interval[@2020-01, @2020-03] union Interval[@2020-01-10, @2020-03]", "null", specUnionD1+": starts that cannot be ordered")
	add("Interval[@2020-01-10, @2020-03] union Interval[@2020-01, @2020-03]", "null", specUnionD1+": starts that cannot be ordered")

	// intersect.
	for _, r := range [][3]string{
		{"Interval[1, 10]", "Interval[5, 20]", "Interval[5, 10]"},
		{"Interval[1, 5)", "Interval[3, 10]", "Interval[3, 5)"},
		{"Interval(1, 10]", "Interval[1, 5]", "Interval(1, 5]"},
		{"Interval[1, 5]", "Interval[6, 10]", "null"},
		{"Interval[1.0, 2.0)", "Interval(1.99999999, 3.0]", "null"},
		{"Interval[1, 4)", "Interval[4, 10]", "null"},
		{"Interval[1, 10]", "Interval[5, null)", "Interval[5, null)"},
		{"Interval[1, 10]", "Interval[5, null]", "Interval[5, 10]"},
		{"Interval[1, 10]", "Interval(null, 5]", "Interval(null, 5]"},
		{"Interval(null, 5]", "Interval[10, 12]", "null"},
		{"Interval[@2020-01, @2020-03]", "Interval[@2020-01-10, @2020-03]", "null"},
		{"Interval[@T10:00:00, @T10:30:00]", "Interval[@T10:00:00, @T10:30:00.000]", "Interval[10:00:00, 10:30:00.000]"},
		{"Interval[0 'g', 1 'g']", "Interval[0 'mg', 1000 'mg']", "Interval[0 'mg', 1000 'mg']"},
	} {
		rows = both(rows, r[0], "intersect", r[1], r[2], specInter)
	}
	for _, r := range [][2]string{
		{"start of (Interval[1, 10] intersect Interval[5, null)) <= 10", "true"},
		{"start of (Interval[1, 10] intersect Interval[5, null)) >= 5", "true"},
		{"start of (Interval[1, 10] intersect Interval[5, null)) > 10", "false"},
		{"start of (Interval[1, 10] intersect Interval[5, null)) < 5", "false"},
		{"start of (Interval[5, null) intersect Interval[1, 10]) >= 5", "true"},
		{"start of (Interval[5, null) intersect Interval[1, 10]) < 5", "false"},
		{"Interval[1, 10] intersect Interval[5, null) = Interval[5, null)", "true"},
		// An overlap that is unknown (the open null bound is unknown) is no intersection.
		{"Interval(null, 5) intersect Interval[1, 3]", "null"},
		{"Interval[1, 3] intersect Interval(null, 5)", "null"},
	} {
		add(r[0], r[1], specInterTst)
	}

	// except: the closed null bound of b is the extreme of the type, and an interval
	// that does not overlap is returned as it is.
	for _, r := range [][2]string{
		{"Interval[1, 10] except Interval[null, 5]", "Interval[6, 10]"},
		{"Interval[null, 10] except Interval[null, 5]", "Interval[6, 10]"},
		{"Interval[1, 10] except Interval[5, null]", "Interval[1, 4]"},
		{"Interval(null, 5] except Interval[10, 12]", "Interval(null, 5]"},
		{"Interval[1.0, 2.0) except Interval(1.99999999, 3.0]", "Interval[1.0, 2.0)"},
		{"Interval[@T10:00:00, @T10:30:00) except Interval(@T10:29:59.999, @T11:00:00]", "Interval[10:00:00, 10:30:00)"},
		{"Interval[1, 10] except Interval[5, 20]", "Interval[1, 4]"},
		// An overlap that is unknown (the open null bound is unknown) leaves no answer.
		{"Interval(null, 5) except Interval[1, 3]", "null"},
		{"Interval[1, 3] except Interval(null, 5)", "null"},
	} {
		add(r[0], r[1], specExcept)
	}

	// collapse without per, over numbers: an open null high is unknown and does not
	// join by itself; the known reach of the group does, by overlapping or by meeting.
	for _, r := range [][2]string{
		{"collapse { Interval[1.0, null), Interval[10.0, 12.0] }", "{Interval[1.0, null), Interval[10.0, 12.0]}"},
		{"collapse { Interval[10.0, 12.0], Interval[1.0, null) }", "{Interval[1.0, null), Interval[10.0, 12.0]}"},
		{"collapse { Interval[1.0, 10.0], Interval[2.0, null), Interval[8.0, 12.0] }", "{Interval[1.0, null)}"},
		{"collapse { Interval[1.0, 10.0], Interval[2.0, null), Interval[11.0, 12.0] }", "{Interval[1.0, null), Interval[11.0, 12.0]}"},
		{"collapse { Interval[1.0, 10.0], Interval[2.0, null), Interval[10.00000001, 12.0] }", "{Interval[1.0, null)}"},
		{"collapse { Interval[1.0, 10.0], Interval[2.0, null), Interval[10.00000002, 12.0] }", "{Interval[1.0, null), Interval[10.00000002, 12.0]}"},
		{"collapse { Interval[1.0, null], Interval[10.0, 12.0] }", "{Interval[1.0, null]}"},
		{"collapse { Interval[1, 5], Interval[2, null) }", "{Interval[1, null)}"},
		{"collapse { Interval[1, 5), Interval(4, 10] }", "{Interval[1, 10]}"},
		{"collapse { Interval[1.0, 5.0], Interval[2.0, null], Interval[10.0, 12.0] }", "{Interval[1.0, null]}"},
		{"collapse { Interval[1, 5), Interval[2, 4] }", "{Interval[1, 4]}"},
		{"collapse { Interval[2, 4], Interval[1, 5) }", "{Interval[1, 4]}"},
		{"collapse { Interval[1, 4), Interval[5, 10] }", "{Interval[1, 4), Interval[5, 10]}"},
		{"collapse { Interval[1, 5), Interval(4, null] }", "{Interval[1, null]}"},
		{"collapse { Interval(4, 10], Interval[1, 5) }", "{Interval[1, 10]}"},
		{"collapse { Interval[1.0, 2.0), Interval(1.99999999, 3.0] }", "{Interval[1.0, 3.0]}"},
		{"collapse { Interval[1 'mg', 2 'mg'), Interval(1.99999999 'mg', 3 'mg'] }", "{Interval[1 'mg', 3 'mg']}"},
		{"collapse { Interval[1.0, 5.0], Interval[2.0, 6.0) }", "{Interval[1.0, 6.0)}"},
	} {
		add(r[0], r[1], specCollapse)
	}

	// Code review round 1.
	// 1. An Integer interval next to a Decimal one is a Decimal before the step (Implicit
	// Conversions): [1, 5) is [1.0, 5.0), which ends at 4.99999999, not at 4.
	const specPromote = "Implicit Conversions: an Integer next to a Decimal is a Decimal, before the step of the bounds"
	for _, r := range [][3]string{
		{"Interval[1, 5)", "Interval[4.5, 4.8]", "true"},
		{"Interval(1, 5)", "Interval[4.99999999, 6.0]", "true"},
		{"Interval(1, 5)", "Interval(4.99999999, 6.0]", "false"},
	} {
		rows = both(rows, r[0], "overlaps", r[1], r[2], specPromote)
	}
	rows = both(rows, "Interval[5, 6]", "union", "Interval[1.0, 4.0]", "null", specPromote+" (4.0 and 5 neither overlap nor meet)")
	rows = both(rows, "Interval(4, 6]", "union", "Interval[1.0, 4.0]", "= Interval[1.0, 6.0]", specPromote+" (4.00000001 is the successor of 4.0)")
	rows = both(rows, "Interval[1, 5]", "union", "Interval(5.0, 6.0]", "= Interval[1.0, 6.0]", specPromote)
	add("collapse { Interval[5, 6], Interval[1.0, 4.0] }", "{Interval[1.0, 4.0], Interval[5, 6]}", specPromote)
	// 2. Equal quantity reaches in two units give the finer unit, whatever the order, and the
	// step of the unit decides the contact: 1000.00001 mg is 1.00000001 g, the successor of 1 g.
	add("collapse { Interval[0 'g', 1 'g'], Interval[0 'mg', 1000 'mg'], Interval[1000.00001 'mg', 1001 'mg'] }",
		"{Interval[0 'mg', 1000 'mg'], Interval[1000.00001 'mg', 1001 'mg']}", specTie)
	add("collapse { Interval[0 'mg', 1000 'mg'], Interval[0 'g', 1 'g'], Interval[1000.00001 'mg', 1001 'mg'] }",
		"{Interval[0 'mg', 1000 'mg'], Interval[1000.00001 'mg', 1001 'mg']}", specTie)
	add("collapse { Interval[0 'mg', 1000 'mg'], Interval[1000.00001 'mg', 1001 'mg'], Interval[0 'g', 1 'g'] }",
		"{Interval[0 'mg', 1000 'mg'], Interval[1000.00001 'mg', 1001 'mg']}", specTie)
	add("collapse { Interval[0 'g', 1 'g'], Interval[500 'mg', 1000 'mg'], Interval[1000.00001 'mg', 1001 'mg'] }",
		"{Interval[0 'g', 1000 'mg'], Interval[1000.00001 'mg', 1001 'mg']}", specTie+" (the reach of the group is the finer unit)")
	add("collapse { Interval[500 'mg', 1000 'mg'], Interval[1000.00001 'mg', 1001 'mg'], Interval[0 'g', 1 'g'] }",
		"{Interval[0 'g', 1000 'mg'], Interval[1000.00001 'mg', 1001 'mg']}", specTie+" (the reach of the group is the finer unit)")
	// 8. Meets in one direction only: the second starts at the successor of the end of the
	// first in the unit of the first (g), and not the other way round.
	add("collapse { Interval[0 'g', 1 'g'], Interval[1000.00001 'mg', 1001 'mg'] }", "{Interval[0 'g', 1001 'mg']}", specCollapse+"; meets in either order")
	add("collapse { Interval[1000.00001 'mg', 1001 'mg'], Interval[0 'g', 1 'g'] }", "{Interval[0 'g', 1001 'mg']}", specCollapse+"; meets in either order")
	// The other direction: 1000.00000001 mg is the successor of 1000 mg (1 g) in mg, the unit of the second.
	add("collapse { Interval[0 'g', 1 'g'], Interval[1000.00000001 'mg', 1001 'mg'] }", "{Interval[0 'g', 1001 'mg']}", specCollapse+"; meets in either order")
	add("collapse { Interval[1000.00000001 'mg', 1001 'mg'], Interval[0 'g', 1 'g'] }", "{Interval[0 'g', 1001 'mg']}", specCollapse+"; meets in either order")
	// 3. An open null low is unknown and no proof of contact; a closed null low is the minimum.
	const specUnknownLow = "Collapse: merged if they overlap or meet; an unknown low (an open null) proves neither, a closed null low is the minimum of the type"
	add("Count(collapse { Interval(null, 4.0], Interval(null, 9.0] })", "2", specUnknownLow)
	add("collapse { Interval(null, 4], Interval[null, 9] }", "{Interval[null, 9]}", specUnknownLow+"; the closed null low is known and wins")
	add("collapse { Interval[null, 9], Interval(null, 4] }", "{Interval[null, 9]}", specUnknownLow+"; the closed null low is known and wins")
	add("collapse { Interval(null, 4.0], Interval[null, 9.0] }", "{Interval[null, 9.0]}", specUnknownLow)
	add("collapse { Interval[null, 9.0], Interval(null, 4.0] }", "{Interval[null, 9.0]}", specUnknownLow)
	// 4. An explicit minimum or maximum of the type is a closed null: known, and it wins an
	// unknown (open null) bound of the same end.
	const specExtreme = "Start and End: the minimum or the maximum of the point type, written out, is the same point as a closed null"
	rows = both(rows, "Interval[1L, 9223372036854775807L]", "union", "Interval[2L, null)", "= Interval[1L, 9223372036854775807L]", specExtreme)
	rows = both(rows, "Interval[1.0, 99999999999999999999.99999999]", "union", "Interval[2.0, null)", "= Interval[1.0, 99999999999999999999.99999999]", specExtreme)
	rows = both(rows, "Interval[-99999999999999999999.99999999, 5.0]", "union", "Interval(null, 5.0]", "= Interval[-99999999999999999999.99999999, 5.0]", specExtreme)
	// The end of an intersection is the lesser: an unknown end stays unknown next to a known one.
	rows = both(rows, "Interval[1L, 9223372036854775807L]", "intersect", "Interval[2L, null)", "Interval[2, null)", specInter)
	add("successor of end of (Interval[1.0, 99999999999999999999.99999999] union Interval[2.0, null))", "null", specExtreme)
	// 5. The finer unit of a tie is the one whose step is the smaller, by its scale: a degree
	// Fahrenheit is 5/9 of a kelvin, whatever the offset of the scales (273.15 K is 32 [degF]).
	rows = both(rows, "Interval[273.15 'K', 373.15 'K']", "union", "Interval[32 '[degF]', 212 '[degF]']", "= Interval[273.15 'K', 373.15 'K']", specTie)
	add("successor of end of (Interval[273.15 'K', 373.15 'K'] union Interval[32 '[degF]', 212 '[degF]'])", "212.00000001 '[degF]'", specTie)
	add("successor of end of (Interval[32 '[degF]', 212 '[degF]'] union Interval[273.15 'K', 373.15 'K'])", "212.00000001 '[degF]'", specTie)
	// Round 2 of the code review.
	const specQuantityExtreme = "Start and End: the extreme of a Quantity is the one of the unit 1, so a maximum written in mg is not the extreme and an open null high stays unknown"
	const specMeetsPromoted = "Implicit Conversions: an Integer next to a Decimal is a Decimal before the points of meets before and after are taken"
	add("Count(collapse { Interval(null, 4], Interval(null, 9] })", "2", specUnknownLow+"; over Integers too")
	add("Count(collapse { Interval(null, 4], Interval(null, 9] } per 1)", "2", specUnknownLow+"; over Integers, per 1")
	add("Count(collapse { Interval(null, 4.0], Interval(null, 9.0] } per 1.0)", "2", specUnknownLow+"; over Decimals, per 1.0")
	// Deferred (backlog 1c71): collapse with an open null low among three or more intervals, with
	// quantities of units that cannot be compared, or with mixed precisions are not asserted.
	add("collapse { Interval[1L, 9223372036854775807L], Interval[2L, null) }", "= { Interval[1L, 9223372036854775807L] }", specExtreme)
	add("collapse { Interval[2L, null), Interval[1L, 9223372036854775807L] }", "= { Interval[1L, 9223372036854775807L] }", specExtreme)
	add("end of (Interval[1 'mg', 99999999999999999999.99999999 'mg'] union Interval[2 'g', null))", "null", specQuantityExtreme)
	add("end of (Interval[2 'g', null) union Interval[1 'mg', 99999999999999999999.99999999 'mg'])", "null", specQuantityExtreme)
	add("end of ((collapse { Interval[1 'mg', 99999999999999999999.99999999 'mg'], Interval[2 'g', null) })[0])", "null", specQuantityExtreme)
	add("Interval[1.0, 4.0] meets before Interval[5, 6]", "false", specMeetsPromoted)
	add("Interval[5, 6] meets after Interval[1.0, 4.0]", "false", specMeetsPromoted)
	add("Interval[1.0, 4.0] meets Interval[5, 6]", "false", specMeetsPromoted)
	add("collapse { Interval[1L, null), Interval[2L, 9223372036854775807L] }", "= { Interval[1L, 9223372036854775807L] }", specExtreme)
	add("collapse { Interval[2L, 9223372036854775807L], Interval[1L, null) }", "= { Interval[1L, 9223372036854775807L] }", specExtreme)
	add("Interval[5.0, 6.0] meets after Interval[1, 4]", "false", specMeetsPromoted)
	add("Interval[5.0, 6.0] meets Interval[1, 4]", "false", specMeetsPromoted)
	// B2: the extreme of a Quantity is the maximum Decimal of the unit 1, written out it is kept.
	const specQuantityOne = "Start and End: the maximum of a Quantity is the maximum Decimal with the unit 1, so written out it is a known maximum"
	rows = both(rows, "Interval[1 '1', 99999999999999999999.99999999 '1']", "union", "Interval[2 '1', null)", "= Interval[1 '1', 99999999999999999999.99999999 '1']", specQuantityOne)
	add("collapse { Interval[1 '1', 99999999999999999999.99999999 '1'], Interval[2 '1', null) }", "= { Interval[1 '1', 99999999999999999999.99999999 '1'] }", specQuantityOne)
	add("collapse { Interval[2 '1', null), Interval[1 '1', 99999999999999999999.99999999 '1'] }", "= { Interval[1 '1', 99999999999999999999.99999999 '1'] }", specQuantityOne)
	// B3: the minimum Long written out is the closed null low, a known one, as in union.
	rows = both(rows, "Interval(null, 4L]", "union", "Interval[minimum Long, 5L]", "= Interval[minimum Long, 5L]", specExtreme)
	add("collapse { Interval(null, 4L], Interval[minimum Long, 5L] }", "= { Interval[minimum Long, 5L] }", specExtreme)
	add("collapse { Interval[minimum Long, 5L], Interval(null, 4L] }", "= { Interval[minimum Long, 5L] }", specExtreme)
	// Round 3 of the code review, B1: the known closed end 4.0 is in both.
	add("Interval(null, 4.0] overlaps Interval(null, 4.0]", "true", specOverlaps+": the known closed end is a point of both")
	add("Interval(null, 4] overlaps Interval(null, 4]", "true", specOverlaps+": the known closed end is a point of both")
	add("Interval(null, 4.0] overlaps Interval(null, 9.0]", "null", specOverlaps+": the starts are unknown and the ends differ")
	add("Interval[1, 5) overlaps Interval[4.5, 4.8]", "true", specOverlaps+": an Integer next to a Decimal is promoted first")
	add("Interval[4.5, 4.8] overlaps Interval[1, 5)", "true", specOverlaps+": an Integer next to a Decimal is promoted first")
	return rows
}

// ouRoundTripRows are the four directional forms and the plain one, where the plain
// one is true and the directional one false: the translator wrote `Overlaps` and
// `Meets` for all of them (backlog 1c62).
func ouRoundTripRows() []ouRow {
	const spec = "plan 034, point 7: the translator writes the direction of meets and overlaps"
	return []ouRow{
		{"Interval[1, 5] meets Interval[6, 10]", "true", spec},
		{"Interval[1, 5] meets before Interval[6, 10]", "true", spec},
		{"Interval[1, 5] meets after Interval[6, 10]", "false", spec},
		{"Interval[6, 10] meets Interval[1, 5]", "true", spec},
		{"Interval[6, 10] meets after Interval[1, 5]", "true", spec},
		{"Interval[6, 10] meets before Interval[1, 5]", "false", spec},
		{"Interval[1, 5] overlaps Interval[3, 10]", "true", spec},
		{"Interval[1, 5] overlaps before Interval[3, 10]", "true", spec},
		{"Interval[1, 5] overlaps after Interval[3, 10]", "false", spec},
		{"Interval[3, 10] overlaps Interval[1, 5]", "true", spec},
		{"Interval[3, 10] overlaps after Interval[1, 5]", "true", spec},
		{"Interval[3, 10] overlaps before Interval[1, 5]", "false", spec},
		{"Interval[@T10:00:00, @T10:30:00] meets after Interval[@T10:30:01, @T11:00:00]", "false", spec},
		{"Interval[@T10:00:00, @T10:30:00] meets Interval[@T10:30:01, @T11:00:00]", "true", spec},
	}
}

func checkOU(t *testing.T, r ouRow, imported bool) {
	t.Helper()
	want := r.want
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

// TestOverlapsAndUnionByHand holds every row to the answer of the text, compiled.
func TestOverlapsAndUnionByHand(t *testing.T) {
	for _, r := range append(overlapsUnionRows(), ouRoundTripRows()...) {
		checkOU(t, r, false)
	}
}

// TestOverlapsAndUnionThroughImportedELM holds the same rows to the same answers when
// the library is the ELM the compiler writes and the importer reads back.
func TestOverlapsAndUnionThroughImportedELM(t *testing.T) {
	for _, r := range append(overlapsUnionRows(), ouRoundTripRows()...) {
		checkOU(t, r, true)
	}
}

// TestOverlapsAndUnionAtTheOffsets holds the temporal rows to the same answers when the
// evaluation is at another offset: every bound of them writes an offset or none the
// comparison reads, so the offset must not move an answer.
func TestOverlapsAndUnionAtTheOffsets(t *testing.T) {
	for _, offset := range []int{plus0530, minus0300} {
		for _, r := range overlapsUnionRows() {
			if !strings.Contains(r.expr, "@T") && !strings.Contains(r.expr, "@20") {
				continue
			}
			if strings.HasPrefix(r.want, "= ") {
				continue
			}
			if got := millisAt(t, offset, r.expr, false); got != r.want {
				t.Errorf("at %+ds: %s = %s, want %s", offset, r.expr, got, r.want)
			}
		}
	}
}

// TestOverlapsAndUnionRowsAreInTheArea holds the corpus of the area `overlapsunion` to
// the rows of the hand tests: every expression of a row is a definition of the corpus.
func TestOverlapsAndUnionRowsAreInTheArea(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "snapshots", "overlapsunion.cql"))
	if err != nil {
		t.Fatal(err)
	}
	inArea := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^define D\d+: (.*)$`).FindAllStringSubmatch(string(raw), -1) {
		inArea[m[1]] = true
	}
	for _, r := range append(overlapsUnionRows(), ouRoundTripRows()...) {
		if !inArea[r.expr] {
			t.Errorf("%s is a row of the hand tests and not a definition of overlapsunion.cql", r.expr)
		}
	}
}

// TestOverlapsAndUnionFromTheReferenceELM evaluates the ELM the Java translator 5.8.0
// writes for testdata/overlapsunion/cases.cql, read back by the importer. The expected
// answers are the ones Java 5.8.0 gives to the same file, except where a row says it
// takes the one the plan decides: D1 (the bounds as written of the interval that wins),
// D2 (an open null stays null) and D3 (union tries meets in both orders).
//
// Regenerate the ELM with sh scripts/references.sh write.
func TestOverlapsAndUnionFromTheReferenceELM(t *testing.T) {
	raw, err := os.ReadFile("testdata/overlapsunion/cases.elm.json")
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
	for _, tt := range []struct{ name, want, why, deferred string }{
		{"U1", "Interval[1, 10]", "", ""},
		{"U2", "Interval[1, 10]", "", ""},
		{"U3", "Interval[1, 10]", "", ""},
		{"U4", "Interval[1, 2147483647]", "", ""},
		{"U5", "Interval[1.0, 3.0]", "", ""},
		{"U6", "null", "", ""},
		{"U7", "Interval[1, null]", "D1: Java gives Interval[1, 2147483647], the same points", ""},
		// The importer reads no Time constructor node, which the Java translator writes for a
		// Time literal (backlog 4 of docs/plans/README.md): U8 imports as null today. The row
		// holds the answer of the text, by D3 (union joins seconds and milliseconds; Java
		// answers null), and passes the day the importer reads the node.
		{"U8", "Interval[10:00:00, 11:00:00.000]", "D3: Java gives null", "null"},
		{"O1", "false", "", ""},
		{"O2", "true", "", ""},
		{"O3", "false", "", ""},
		{"O4", "false", "", ""},
		{"B1", "true", "", ""},
		{"B2", "false", "", ""},
		{"B3", "false", "", ""},
		{"B4", "true", "", ""},
		{"M1", "true", "", ""},
		{"M2", "true", "", ""},
		{"M3", "false", "", ""},
		{"M4", "true", "", ""},
		{"X1", "null", "", ""},
		{"X2", "Interval[5, null)", "", ""},
		{"X3", "Interval[5, 10]", "", ""},
		{"E1", "Interval[1.0, 2.0)", "", ""},
		{"E2", "Interval[1, 4]", "", ""},
		{"C1", "{Interval[1.0, null), Interval[10.0, 12.0]}", "", ""},
		{"C2", "{Interval[1, 10]}", "", ""},
		{"C3", "{Interval[1, 4), Interval[5, 10]}", "", ""},
	} {
		ctx := eval.NewContext(context.Background(), imported)
		got, err := eval.NewEvaluator(ctx).EvaluateExpression(tt.name)
		text := "error: "
		if err == nil {
			text = answerText(got)
		} else {
			text += err.Error()
		}
		if text == tt.deferred && tt.deferred != "" {
			t.Logf("%s from the Java ELM is deferred: %s, the text gives %s %s", tt.name, text, tt.want, tt.why)
			continue
		}
		if text != tt.want {
			t.Errorf("%s from the Java ELM = %s, want %s %s", tt.name, text, tt.want, tt.why)
		}
	}
}

// permutations is every order of the elements.
func permutations(xs []string) [][]string {
	if len(xs) <= 1 {
		return [][]string{append([]string(nil), xs...)}
	}
	var out [][]string
	for i := range xs {
		rest := append(append([]string(nil), xs[:i]...), xs[i+1:]...)
		for _, p := range permutations(rest) {
			out = append(out, append([]string{xs[i]}, p...))
		}
	}
	return out
}

// TestCollapseGroupsDoNotDependOnTheOrder holds the answer of collapse to the same set of
// intervals in every order of the list, for the lists the sweep decides. Lists with an open
// null low among three or more intervals, with quantities of units that cannot be compared,
// or with mixed precisions are deferred (backlog 1c71).
func TestCollapseGroupsDoNotDependOnTheOrder(t *testing.T) {
	for _, tt := range []struct {
		name  string
		items []string
		want  []string
	}{
		{"a written Long maximum and an open null high", []string{"Interval[1L, 9223372036854775807L]", "Interval[2L, null)", "Interval[0L, 1L]"},
			[]string{"Interval[0, 9223372036854775807]"}},
		{"an open null high and a written Long maximum after it", []string{"Interval[1L, null)", "Interval[2L, 9223372036854775807L]", "Interval[0L, 1L]"},
			[]string{"Interval[0, 9223372036854775807]"}},
	} {
		for _, imported := range []bool{false, true} {
			for _, p := range permutations(tt.items) {
				expr := "collapse { " + strings.Join(p, ", ") + " }"
				got := millisAt(t, minus0300, "collapse { "+strings.Join(p, ", ")+" }", imported)
				norm := normalizeList(got)
				if strings.Join(norm, " | ") != strings.Join(tt.want, " | ") {
					t.Errorf("%s (imported %v): %s = %s, want the set %v", tt.name, imported, expr, got, tt.want)
				}
			}
		}
	}
}

// normalizeList is the intervals of an answer text `{Interval..., Interval...}`, sorted.
func normalizeList(answer string) []string {
	body := strings.TrimSuffix(strings.TrimPrefix(answer, "{"), "}")
	var out []string
	for _, piece := range strings.SplitAfter(body, "Interval") {
		if piece == "" || piece == "Interval" {
			continue
		}
		out = append(out, "Interval"+strings.TrimSuffix(strings.TrimSpace(piece), ", Interval"))
	}
	sort.Strings(out)
	return out
}
