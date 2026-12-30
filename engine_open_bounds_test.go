package cql

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Plan 031 (docs/plans/031-open-bounds-by-start-and-end.md): includes, included
// in, during, their properly forms, starts, ends, within and except compare the
// start and the end of each interval, not the bounds as they are written.
//
// CQL 1.5.3, Appendix B (https://cql.hl7.org/N1A/09-b-cqlreference.html):
//   - Includes: "if the starting point of the first interval is less than or
//     equal to the starting point of the second interval, and the ending point of
//     the first interval is greater than or equal to the ending point of the
//     second interval. [...] This operator uses the semantics described in the
//     Start and End operators to determine interval boundaries". Included In and
//     During are the same with the arguments the other way round; Properly adds
//     "and they are not the same interval".
//   - Starts: "if the starting point of the first is equal to the starting point
//     of the second interval and the ending point of the first interval is less
//     than or equal to the ending point of the second interval", with the same
//     remission to Start and End. Ends: the starting point is greater than or
//     equal, and the ending points are equal.
//   - Start: "If the low boundary of the interval is open, this operator returns
//     the successor of the low value of the interval"; End, the predecessor.
//   - Except: "if the second argument is properly contained within the first and
//     does not start or end it, this operator returns null".
//   - And: false with anything is false; null with true is null.
//
// The expected values are the answers of the Java engine 5.8.0 and cql-execution
// 3.3.2 where they agree and follow the text (scratchpad probes r031/in, b2 to
// b6), or the specification where no reference translates the phrase (within).

// openBoundsAt evaluates expr with the evaluation request at the given offset
// and answers the text of the result, "null" for null and "error: ..." for an
// error.
func openBoundsAt(t *testing.T, seconds int, expr string) string {
	t.Helper()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("", seconds))
	v, err := NewEngine(WithEvaluationTimestamp(at)).
		EvaluateExpression(context.Background(), "library P\ndefine X: "+expr+"\n", "X", nil, nil)
	if err != nil {
		return "error: " + err.Error()
	}
	return answerText(v)
}

// expectOpenBounds holds expr to want at both offsets. A want that starts with
// "= " is an interval or a list that `expr = (want)` has to hold true: intervals
// are the same when their start and end are (CQL 1.5.3, Equal), whatever way
// their bounds are written. A want of "null" holds the result to null.
func expectOpenBounds(t *testing.T, expr, want string) {
	t.Helper()
	for _, offset := range []int{minus0300, plus0530} {
		got := openBoundsAt(t, offset, expr)
		if rest, ok := strings.CutPrefix(want, "= "); ok {
			if eq := openBoundsAt(t, offset, "(("+expr+") = ("+rest+"))"); eq != "true" {
				t.Errorf("at %+ds: %s = %s, want the interval %s", offset, expr, got, rest)
			}
			continue
		}
		if got != want {
			t.Errorf("at %+ds: %s = %s, want %s", offset, expr, got, want)
		}
	}
}

// inclusionPairs are an inner interval, an outer one and whether the outer
// includes the inner. Each is asked as `inner included in outer`, `outer
// includes inner` and `inner during outer`, the three phrases of one operator.
var inclusionPairs = []struct{ inner, outer, want, source string }{
	// Finding 1: an open bound of the inner interval whose successor or
	// predecessor is the bound of the outer. Java and cql-execution: true.
	{"Interval(4, 9]", "Interval[5, 9]", "true", "in D1-D3"},
	{"Interval[5, 10)", "Interval[5, 9]", "true", "in D5-D7"},
	{"Interval(4, 10)", "Interval[5, 9]", "true", "in D9-D11"},
	{"Interval(3, 9]", "Interval[5, 9]", "false", "in D13-D15"},
	{"Interval(4, 9]", "Interval(4, 9]", "true", "b3 D15"},
	{"Interval(5, 9]", "Interval(4, 9]", "true", "b3 D17"},
	{"Interval[5, 9]", "Interval(4, 9]", "true", "b3 D18"},
	{"Interval(4, 9]", "Interval(3, 9]", "true", "b3 D16"},
	// An outer interval open where the inner is closed.
	{"Interval[5, 9]", "Interval(4, 10)", "true", "the starting point 5 is 5, the ending 9 is 9"},
	{"Interval[4, 9]", "Interval(4, 10)", "false", "4 is before the starting point 5"},
	{"Interval[5, 10]", "Interval(4, 10)", "false", "10 is after the ending point 9"},
	// Decimal: the step is the smallest Decimal, 10^-8 (Successor).
	{"Interval(4.0, 9.0]", "Interval[4.00000001, 9.0]", "true", "in D17-D19"},
	{"Interval(4.0, 9.0]", "Interval[4.1, 9.0]", "false", "in D21-D23, Java; cql-execution steps by more"},
	// Date.
	{"Interval(@2020-01-04, @2020-01-09]", "Interval[@2020-01-05, @2020-01-09]", "true", "in D25-D27"},
	{"Interval(@2020-01-03, @2020-01-09]", "Interval[@2020-01-05, @2020-01-09]", "false", "in D29-D31"},
	{"Interval[@2020-01-05, @2020-01-10)", "Interval[@2020-01-05, @2020-01-09]", "true", "in D33-D35"},
	// DateTime: at the hour, and with the precisions mixed, the 1c57 of plan 029.
	{"Interval(@2020-10-10T04Z, @2020-10-10T09Z]", "Interval[@2020-10-10T05Z, @2020-10-10T09Z]", "true", "in D37-D39"},
	{"Interval(@2020-10-10T04Z, @2020-10-10T09:00:00Z]", "Interval[@2020-10-10T05Z, @2020-10-10T09:00:00Z]", "true", "in D41-D43: the 1c57 exact"},
	{"Interval(@2020-10-10T04Z, @2020-10-10T09:00:00Z]", "Interval[@2020-10-10T05:00:00Z, @2020-10-10T09:00:00Z]", "null", "in D45-D47: 05Z at the hour against 05:00:00Z is not decided"},
	{"Interval(@2020-10-10T04:59:59Z, @2020-10-10T09:00:00Z]", "Interval[@2020-10-10T05:00:00Z, @2020-10-10T09:00:00Z]", "true", "in D49-D51"},
	{"Interval(@2020-10-10T04:59Z, @2020-10-10T09:00Z]", "Interval[@2020-10-10T05:00:00Z, @2020-10-10T09:00:00Z]", "null", "in D53-D55"},
	{"Interval[@2020-10-10T05:00:00Z, @2020-10-10T10Z)", "Interval[@2020-10-10T05:00:00Z, @2020-10-10T09:59:59Z]", "null", "in D57-D59"},
	{"Interval[@2020-10-10T05:00:00Z, @2020-10-10T09:00:01Z)", "Interval[@2020-10-10T05:00:00Z, @2020-10-10T09:00:00Z]", "true", "in D61-D63"},
	{"Interval(@2020-10-10T04Z, @2020-10-10T09:00:00Z]", "Interval[@2020-10-10T05Z, @2020-10-10T09Z]", "null", "in D65-D67"},
	{"Interval(@2020-10-10T07+05:30, @2020-10-10T09Z]", "Interval[@2020-10-10T02:30Z, @2020-10-10T09Z]", "null", "in D69-D71"},
	// Time.
	{"Interval(@T04, @T09]", "Interval[@T05, @T09]", "true", "in D73-D75"},
	{"Interval(@T04:59:59.999, @T09:00]", "Interval[@T05:00:00.000, @T09:00]", "true", "in D77-D79"},
	// Long, with the extreme of its range: only an interval of the plan's
	// reachable cases is asked here, the type limits are below.
	{"Interval(3L, 9L]", "Interval[4L, 9L]", "true", "b4 D8, Java; cql-execution says false"},
	{"Interval(4L, 9L]", "Interval[5L, 9L]", "true", "the Long step is 1"},
	{"Interval(3L, 9223372036854775807L]", "Interval[4L, 9223372036854775807L]", "true", "b6 D34, Java"},
	// Quantity: the steps are the Decimal's (backlog 1c60 below).
	{"Interval(4 'mg', 9 'mg']", "Interval[4.00000001 'mg', 9 'mg']", "true", "b4 D12"},
	{"Interval(4.0 'mg', 9.0 'mg']", "Interval[4.00000001 'mg', 9.0 'mg']", "true", "the same, with the Decimal step"},
}

// TestOpenBoundsIncludesByStartAndEnd is findings 1, 2 and 3 of the plan.
func TestOpenBoundsIncludesByStartAndEnd(t *testing.T) {
	for _, p := range inclusionPairs {
		for _, expr := range []string{
			p.inner + " included in " + p.outer,
			p.outer + " includes " + p.inner,
			p.inner + " during " + p.outer,
		} {
			expectOpenBounds(t, expr, p.want)
		}
	}
}

// TestOpenBoundsProperlyIncludes: properly is the same question and "they are
// not the same interval" (Properly Includes). The properly forms read the same
// start and end, so `Interval[5, 9] properly includes Interval(4, 9]`, the same
// interval written otherwise, is false.
func TestOpenBoundsProperlyIncludes(t *testing.T) {
	for _, tt := range []struct{ outer, inner, want string }{
		{"Interval[5, 9]", "Interval(4, 8]", "true"},  // b3 D1
		{"Interval[5, 9]", "Interval[6, 10)", "true"}, // b3 D3
		{"Interval[5, 9]", "Interval(5, 9]", "true"},  // b3 D9: [6, 9]
		{"Interval[5, 9]", "Interval(4, 9]", "false"}, // b4 D24: the same interval
		{"Interval[5, 9]", "Interval[5, 10)", "false"},
		{"Interval[5, 9]", "Interval(4, 10)", "false"},
		{"Interval[5, 9]", "Interval(3, 8]", "false"},
		{"Interval[@2020-01-05, @2020-01-09]", "Interval(@2020-01-04, @2020-01-08]", "true"}, // b3 D4
		{"Interval(4.0, 9.0]", "Interval[4.00000001, 8.0]", "true"},
		{"Interval(4.0, 9.0]", "Interval[4.00000001, 9.0]", "false"},
		{"Interval[@2020-10-10T05Z, @2020-10-10T09:00:00Z]", "Interval(@2020-10-10T04Z, @2020-10-10T08:00:00Z]", "true"},
	} {
		expectOpenBounds(t, tt.outer+" properly includes "+tt.inner, tt.want)
		expectOpenBounds(t, tt.inner+" properly included in "+tt.outer, tt.want)
		expectOpenBounds(t, tt.inner+" properly during "+tt.outer, tt.want)
	}
	// Properly over the same operands is the same interval, not an inclusion
	// the other way round.
	expectOpenBounds(t, "Interval(4, 8] properly included in Interval[5, 9]", "true") // b3 D2, D5
	expectOpenBounds(t, "Interval[5, 9] properly included in Interval(4, 8]", "false")
}

// TestOpenBoundsEachComparisonIsAnd: the two comparisons of an inclusion are
// the two arguments of And (CQL 1.5.3, And): one that cannot be decided next to
// one that is false is false, and next to true is null (plan 031, round 1,
// finding 1).
func TestOpenBoundsEachComparisonIsAnd(t *testing.T) {
	for _, tt := range []struct{ expr, want, source string }{
		// The start 2020 against 2020-01 is not decided, and the end 2023 after
		// 2022 is false: false (b6 D10, Java and cql-execution).
		{"Interval[@2020-01, @2022] includes Interval[@2020, @2023]", "false", "b6 D10"},
		{"Interval[@2020, @2023] included in Interval[@2020-01, @2022]", "false", "b6 D10"},
		{"Interval[@2020-01, @2022] includes Interval[@2020, @2021]", "null", "b6 D11"},
		{"Interval[@2020, @2021] included in Interval[@2020-01, @2022]", "null", "b6 D11"},
		{"Interval[@2020-01, @2022] properly includes Interval[@2020, @2023]", "false", "properly of the same"},
		// The end is decided false, the start is not: starts and ends.
		{"Interval[@2020, @2022] starts Interval[@2020-01, @2021]", "false", "b4 D2: Java false, cql-execution null"},
		{"Interval[@2020, @2021] starts Interval[@2020-01, @2022]", "null", "b6 D12"},
		{"Interval[@2020, @2022] ends Interval[@2020-01, @2022]", "null", "b4 D26"},
		{"Interval[@2020-01, @2021] ends Interval[@2020, @2022]", "false", "b6 D14, Java"},
		// The reverse order: the first comparison is the one that is false.
		{"Interval[@2021, @2022] included in Interval[@2020-01, @2021-06]", "false", "the end 2022 is after 2021-06"},
	} {
		expectOpenBounds(t, tt.expr, tt.want)
	}
}

// TestOpenBoundsStartsAndEnds is finding 4: starts and ends compare the start
// and the end of each interval. `Interval(4, 9] starts Interval[5, 12]` is true
// in Java, as the text says; cql-execution compares the bounds as written and
// answers false, a defect of that reference.
func TestOpenBoundsStartsAndEnds(t *testing.T) {
	for _, tt := range []struct{ expr, want, source string }{
		{"Interval(4, 9] starts Interval[5, 12]", "true", "b3 D7"},
		{"Interval[5, 9] starts Interval(4, 12]", "true", "b6 D3"},
		{"Interval(4, 9] starts Interval(4, 12]", "true", "b6 D2"},
		{"Interval(4, 13] starts Interval[5, 12]", "false", "b6 D4: 12 is the ending point 12, 13 is after"},
		{"Interval(3, 9] starts Interval[5, 12]", "false", "b6 D5: 4 is not 5"},
		{"Interval(4, 12] starts Interval[5, 12]", "true", "the ending points are equal"},
		{"Interval(4, 12) starts Interval[5, 12]", "true", "11 is at most 12"},
		{"Interval[5, 13) starts Interval[5, 12]", "true", "the ending point 12 is 12, where the bound as written 13 is after 12"},
		{"Interval(9223372036854775807L, null) starts Interval(9223372036854775807L, null)", "true", "no successor at the limit: the bounds as written"},
		{"Interval(@9999-12-31, null) starts Interval(@9999-12-31, null)", "true", "no successor at the limit: the bounds as written"},
		{"Interval(@T23, @T23:59] starts Interval(@T23, @T23:59]", "true", "the successor of @T23 at the minute does not exist: the bounds as written"},
		{"Interval(@9999-12, @9999-12-31] starts Interval(@9999-12, @9999-12-31]", "true", "the successor of @9999-12 at the day does not exist: the bounds as written"},
		{"Interval(@T23, @T23:59] starts Interval[@T23, @T23:59]", "true", "one has no successor, the bounds as written"},
		{"Interval(@9999-12, @9999-12-31] starts Interval[@9999-12, @9999-12-31]", "true", "one has no successor, the bounds as written"},
		// Where one step fails, both points are the bounds as written: the documented
		// non-conformance (plan 031), where the specification would read both as the largest Long.
		{"Interval(9223372036854775807L, null) starts Interval(9223372036854775806L, null)", "false", "the bounds as written differ"},
		{"Interval(9223372036854775807L, null) starts Interval[9223372036854775807L, null)", "true", "one has no successor, the bounds as written"},
		{"Interval(@9999-12-31, null) starts Interval[@9999-12-31, null)", "true", "one has no successor, the bounds as written"},
		{"Interval[@0001, @0002] starts Interval[@0001, @0001-01)", "false", "no predecessor of @0001-01: the bounds as written, in this order; the end @0002 is after @0001-01"},
		{"Interval[@0001, @0001-01) starts Interval[@0001, @0002]", "true", "the same bounds the other way round"},
		{"Interval[@0001-06, @0002] ends Interval[@0001, @0001-01)", "false", "the same fallback in ends: @0002 is not @0001-01"},
		{"Interval(4.0, 9.0] starts Interval[4.00000001, 12.0]", "true", "b6 D15"},
		{"Interval(@2020-01-04, @2020-01-09] starts Interval[@2020-01-05, @2020-01-12]", "true", "b6 D16"},
		{"Interval(4L, 9L] starts Interval[5L, 12L]", "true", "Long"},
		{"Interval(@T04, @T09] starts Interval[@T05, @T12]", "true", "Time"},
		{"Interval(@2020-10-10T04Z, @2020-10-10T09Z] starts Interval[@2020-10-10T05Z, @2020-10-10T12Z]", "true", "DateTime at the hour"},
		{"Interval[6, 10) ends Interval[1, 9]", "true", "b3 D8"},
		{"Interval(0, 9] ends Interval[1, 9]", "true", "b6 D6, Java; cql-execution false"},
		{"Interval[2, 9] ends Interval(0, 10)", "true", "b6: the end 9 is 9, the start 2 is at least 1"},
		{"Interval[2, 9] ends Interval(0, 11)", "false", "the end 9 is not 10"},
		{"Interval[0, 9] ends Interval[1, 9]", "false", "0 is before 1"},
		{"Interval(@2020-01-05, @2020-01-10) ends Interval[@2020-01-01, @2020-01-09]", "true", "Date"},
		{"Interval[5L, 10L) ends Interval[1L, 9L]", "true", "Long"},
		{"Interval[@T05, @T10) ends Interval[@T01, @T09]", "true", "Time"},
	} {
		expectOpenBounds(t, tt.expr, tt.want)
	}
}

// TestOpenBoundsStartsAndEndsWithPrecision: with a precision they already read
// the start and the end of each interval (plan 025); they stay as Java answers.
func TestOpenBoundsStartsAndEndsWithPrecision(t *testing.T) {
	for _, tt := range []struct{ expr, want, source string }{
		{"Interval(@2020-01-04, @2020-01-09] starts day of Interval[@2020-01-05, @2020-01-12]", "true", "b4 D16"},
		{"Interval[@2020-01-05T10:00, @2020-01-09] starts day of Interval[@2020-01-05T11:00, @2020-01-12]", "true", "b4 D17"},
		{"Interval(@2020-01-04, @2020-01-09] starts day of Interval[@2020-01-06, @2020-01-12]", "false", "5 is not 6"},
		{"Interval[@2020-01-06, @2020-01-10) ends day of Interval[@2020-01-01, @2020-01-09]", "true", "the end 9 is 9"},
	} {
		expectOpenBounds(t, tt.expr, tt.want)
	}
}

// TestOpenBoundsExcept is findings 5 and 4 of round 1 and 1 of round 2: except
// decides with the start and the end of each interval, and what is left starts
// where the other ends (or ends where it starts), by the bound of the
// subtrahend and whether it is open or closed.
// CQL 1.5.3, Except: "if the second argument is properly contained within the
// first and does not start or end it, this operator returns null".
func TestOpenBoundsExcept(t *testing.T) {
	for _, tt := range []struct{ expr, want, source string }{
		// Finding 5: nothing is left, null and not the empty (4, 4].
		{"Interval(4, 9] except Interval[5, 9]", "null", "the two references"},
		{"Interval[5, 9] except Interval(4, 9]", "null", "the two references"},
		{"Interval(4, 9] except Interval[5, 8]", "= Interval[9, 9]", "b4 D6, Java"},
		{"Interval[5, 9] except Interval(4, 8]", "= Interval[9, 9]", "b4 D7, Java"},
		// Round 2, finding 1: an open bound of the subtrahend is not stepped.
		{"Interval[1, 9] except Interval[1, 8)", "= Interval[8, 9]", "b5 D1"},
		{"Interval[1, 9] except Interval(2, 9]", "= Interval[1, 2]", "b5 D2"},
		{"Interval[1, 9] except Interval[1, 5]", "= Interval[6, 9]", "b6 D18"},
		{"Interval[1, 9] except Interval[5, 9]", "= Interval[1, 4]", "b6 D19"},
		{"Interval[1, 9] except Interval(5, 9]", "= Interval[1, 5]", "b6 D20"},
		{"Interval[1, 9] except Interval[1, 5)", "= Interval[5, 9]", "b6 D21"},
		{"Interval[1, 9] except Interval(0, 5]", "= Interval[6, 9]", "b6 D26"},
		{"Interval[1, 9] except Interval[5, 12)", "= Interval[1, 4]", "b6 D27"},
		{"Interval[1, 9] except Interval(5, 12]", "= Interval[1, 5]", "b6 D28"},
		{"Interval(1, 9) except Interval[2, 5]", "= Interval[6, 8]", "b6 D29"},
		{"Interval(1, 9) except Interval[2, 5)", "= Interval[5, 8]", "b6 D30"},
		{"Interval(1, 9] except Interval(1, 5)", "= Interval[5, 9]", "b6 D31"},
		{"Interval[1, 9) except Interval(5, 9)", "= Interval[1, 5]", "b6 D32"},
		{"Interval[1, 9] except Interval[5, 9)", "null", "9 stays: the ending point 8 of the subtrahend, where the bound as written 9 would cover it, and 1 to 4 stay as well"},
		{"Interval[5, 9] except Interval[5, 9)", "= Interval[9, 9]", "the ending point 8 of the subtrahend, where the bound as written 9 would cover it"},
		{"Interval[1, 9] except Interval[3, 5]", "null", "b6 D22: it splits a"},
		{"Interval[1, 9] except Interval(2, 6)", "null", "it splits a"},
		{"Interval[1, 3] except Interval[5, 7]", "= Interval[1, 3]", "b6 D23: they do not overlap"},
		{"Interval[1, 9] except Interval[0, 10]", "null", "b6 D24"},
		{"Interval(0, 10) except Interval[1, 9]", "null", "b6 D25"},
		{"Interval[1L, 9L] except Interval[1L, 8L)", "= Interval[8L, 9L]", "b6 D33"},
		// Decimal: the bound of the subtrahend, and the step where it was closed.
		{"Interval[1.0, 9.0] except Interval[1.0, 8.0)", "= Interval[8.0, 9.0]", "b5 D3: Java [8.0, 9.0], not [8.00000001, 9.0]"},
		{"Interval(4.0, 9.0] except Interval[4.00000001, 8.0]", "= Interval[8.00000001, 9.0]", "b4 D23"},
		{"Interval[1.0, 9.0] except Interval(4.0, 9.0]", "= Interval[1.0, 4.0]", "b6 D35"},
		{"Interval[1.0, 9.0] except Interval[4.00000001, 9.0]", "= Interval[1.0, 4.0]", "b6 D36"},
		// Date, DateTime and Time.
		{"Interval[@2020-01-01, @2020-01-09] except Interval(@2020-01-02, @2020-01-09]", "= Interval[@2020-01-01, @2020-01-02]", "b5 D4"},
		{"Interval[@2020-01-01, @2020-01-09] except Interval[@2020-01-01, @2020-01-08)", "= Interval[@2020-01-08, @2020-01-09]", "b6 D37"},
		{"Interval[@2020-01-01T00:00:00Z, @2020-01-01T09:00:00Z] except Interval[@2020-01-01T00:00:00Z, @2020-01-01T08:00:00Z)",
			"= Interval[@2020-01-01T08:00:00Z, @2020-01-01T09:00:00Z]", "b6 D38"},
		{"Interval[@2020-01-01T00Z, @2020-01-01T09Z] except Interval[@2020-01-01T00Z, @2020-01-01T08Z)",
			"= Interval[@2020-01-01T08Z, @2020-01-01T09Z]", "b6 D39"},
		{"Interval[@2020-01-01T00Z, @2020-01-01T09:00:00Z] except Interval[@2020-01-01T00Z, @2020-01-01T08Z)",
			"= Interval[@2020-01-01T08Z, @2020-01-01T09:00:00Z]", "b6 D50: the precisions are mixed"},
		{"Interval[@2020-01-01T00:00:00Z, @2020-01-01T09:00:00Z] except Interval(@2020-01-01T00:00:00Z, @2020-01-01T08:00:00Z)", "null", "b6 D49"},
		{"Interval[@T01, @T09] except Interval[@T01, @T08)", "= Interval[@T08, @T09]", "b6 D40"},
		{"Interval[@T01, @T09] except Interval(@T02, @T09]", "= Interval[@T01, @T02]", "b6 D41"},
		// Quantity.
		{"Interval[1.0 'mg', 9.0 'mg'] except Interval[1.0 'mg', 8.0 'mg')", "= Interval[8.0 'mg', 9.0 'mg']", "b6 D44"},
	} {
		expectOpenBounds(t, tt.expr, tt.want)
	}
}

// TestOpenBoundsExceptMixedPrecision: the starting point of `Interval(@2020, ...]`
// is the year @2021, and compared with `@2021-01-01` it is not decided: "the
// comparison stops and the result is null" (CQL 1.5.3, Less Or Equal, which
// Includes, Overlaps and Except are made of). A comparison that is not decided
// is a null result, never an error (main answered null).
func TestOpenBoundsExceptMixedPrecision(t *testing.T) {
	for _, tt := range []struct{ expr, want, source string }{
		{"Interval[@2021-01-01, @2025] except Interval(@2020, @2026]", "null", "the starting point @2021 against @2021-01-01"},
		{"Interval(@2020, @2025] except Interval[@2021-01-01, @2026]", "null", "the mirror: @2021 against @2021-01-01"},
		{"Interval[@2020, @2025] except Interval[@2021-01-01, @2025]", "= Interval[@2020, @2020-12-31]", "decided at the year: the end 2025 is 2025"},
		{"Interval[@2021-01-01, @2025] except Interval(@2020, @2024]", "null", "the inclusion is false (2025 is after 2024); the starting point @2021 against @2021-01-01 is not decided"},
		{"Interval[@2020, @2025-06-01] except Interval[@2021-01-01, @2025]", "null", "the inclusion is false (2021-01-01 is after 2020) and so is the low end; the ending point @2025 against @2025-06-01 is not decided"},
		{"Interval[@2021-01-01, @2025] except Interval[@2020, @2026)", "null", "the ending point @2025 against @2026 is decided, the starting @2020 against @2021-01-01 too: b includes a"},
		{"Interval[@2020-06-01, @2025-06] except Interval(@2020, @2025-05-31]", "null", "@2021 against @2020-06-01 is decided; the end @2025-05-31 against @2025-06 is not"},
		{"Interval[@2020-10-10T04:00, @2020-10-10T09Z] except Interval(@2020-10-10T03, @2020-10-10T10Z]", "null", "DateTime: the hour against the minute"},
	} {
		expectOpenBounds(t, tt.expr, tt.want)
	}
}

// TestOpenBoundsMixedPrecisionIsNeverAnError: the other operators with the precisions mixed
// answer null where the comparison is not decided, and never fail. (union
// with open bounds of mixed precision fails on main as well: not this plan.)
func TestOpenBoundsMixedPrecisionIsNeverAnError(t *testing.T) {
	for _, op := range []string{
		"includes", "included in", "properly includes", "properly included in", "during",
		"starts", "ends", "overlaps", "meets", "except", "intersect",
	} {
		for _, pair := range [][2]string{
			{"Interval[@2021-01-01, @2025]", "Interval(@2020, @2026]"},
			{"Interval(@2020, @2025]", "Interval[@2021-01-01, @2026]"},
			{"Interval[@2020, @2025]", "Interval[@2021-01-01, @2025]"},
			{"Interval(@2020, @2025)", "Interval(@2021-01-01, @2025-01-01)"},
		} {
			for _, offset := range []int{minus0300, plus0530} {
				expr := pair[0] + " " + op + " " + pair[1]
				if got := openBoundsAt(t, offset, expr); strings.HasPrefix(got, "error") {
					t.Errorf("at %+ds: %s = %s, want a value or null", offset, expr, got)
				}
			}
		}
	}
}

// TestOpenBoundsWithin: `A within N unit of B` is membership in the range
// around B, closed at both ends (CQL 1.5.3, Author's Guide, Timing Phrases:
// "returns true if the start of X is in the interval beginning three days
// before the start of Y and ending 3 days after the start of Y"); an interval A
// is asked as a whole, by the start and the end it has. No reference translates
// it, so the answers are the specification's: the range of 5 days around
// Interval[@2019-06-12, @2019-06-18] is [@2019-06-07, @2019-06-23].
func TestOpenBoundsWithin(t *testing.T) {
	const of = " within 5 days of Interval[@2019-06-12, @2019-06-18]"
	const occurs = " occurs within 5 days of Interval[@2019-06-12, @2019-06-18]"
	for _, tt := range []struct{ left, want string }{
		{"Interval[@2019-06-07, @2019-06-23]", "true"},
		{"Interval(@2019-06-06, @2019-06-22]", "true"},  // the start is 06-07
		{"Interval[@2019-06-08, @2019-06-24)", "true"},  // the end is 06-23
		{"Interval(@2019-06-06, @2019-06-24)", "true"},  // 06-07 to 06-23
		{"Interval(@2019-06-05, @2019-06-22]", "false"}, // the start is 06-06
		{"Interval[@2019-06-08, @2019-06-25)", "false"}, // the end is 06-24
		{"Interval[@2019-06-08, @2019-06-24]", "false"},
	} {
		expectOpenBounds(t, tt.left+of, tt.want)
		expectOpenBounds(t, tt.left+occurs, tt.want)
	}
	// Properly: the range excludes its own ends, (06-07, 06-23), which is
	// [06-08, 06-22].
	const properly = " properly within 5 days of Interval[@2019-06-12, @2019-06-18]"
	for _, tt := range []struct{ left, want string }{
		{"Interval(@2019-06-07, @2019-06-22]", "true"},
		{"Interval[@2019-06-08, @2019-06-23)", "true"},
		{"Interval[@2019-06-07, @2019-06-22]", "false"},
		{"Interval[@2019-06-08, @2019-06-23]", "false"},
	} {
		expectOpenBounds(t, tt.left+properly, tt.want)
	}
}

// TestOpenBoundsTypeLimits: where the successor of an open bound does not exist
// at the limit of its type, Start and End fail by an earlier decision, and the
// bounds are compared as written. CQL 1.5.3, Successor: "If the argument is
// already the maximum value for the type, a null is returned" — a known
// non-conformance, kept (plan 031, scope 1). Each case is reachable: an open low
// bound at the end of its type next to a null high, or a high one next to
// another precision. The Integer is not here: an open low bound at the maximum
// of Integer leaves the interval empty, and an empty interval is refused when it
// is built.
//
// An open null is unknown (CQL 1.5.3, Author's Guide, Interval Values; plan
// 036), but it is a value of the point type, so past a low bound written at the
// maximum it can only be the maximum (plan 039). The low bound stands as written,
// open as it is: the same non-conformance, over an interval that holds no point.
func TestOpenBoundsTypeLimits(t *testing.T) {
	for _, tt := range []struct{ expr, want string }{
		{"Interval(9223372036854775807L, null) included in Interval(9223372036854775807L, null)", "true"},
		{"Interval(9223372036854775807L, null) included in Interval[9223372036854775806L, null)", "null"},
		{"Interval(9223372036854775807L, null) included in Interval[9223372036854775807L, null)", "true"},
		{"Interval(@T23, @T23:59] included in Interval[@T23, @T23:59]", "true"},
		{"Interval(@T23:59:59.999, null) included in Interval(@T23:59:59.999, null)", "true"},
		{"Interval(@9999-12-31, null) included in Interval(@9999-12-31, null)", "true"},
		{"Interval(@9999-12, @9999-12-31] included in Interval[@9999-12, @9999-12-31]", "true"},
		{"Interval(@9999-12-31T23:59:59.999Z, null) included in Interval(@9999-12-31T23:59:59.999Z, null)", "true"},
		{"Interval(@9999-12-31T23Z, @9999-12-31T23:59:59.999Z] included in Interval[@9999-12-31T23Z, @9999-12-31T23:59:59.999Z]", "true"},
		{"Interval(null, @0001-01-01T00:00:00.000Z) included in Interval(null, @0001-01-01T00:00:00.000Z)", "true"},
		// The other side of the limit has its neighbor, and the points compare.
		{"Interval(4, 2147483647) included in Interval[5, 2147483647)", "true"},
		{"Interval[5, 2147483647] includes Interval(4, 2147483647]", "true"},
		{"Interval[5, 2147483647) includes Interval(4, 2147483647)", "true"},
		{"Interval[5, 2147483646] includes Interval(4, 2147483647)", "true"},
		{"Interval[5, 9] includes Interval(4, 2147483647)", "false"},                           // b3 D13
		{"Interval[2147483646, 2147483647] includes Interval(2147483646, 2147483647]", "true"}, // b4 D27
		{"Interval[minimum Long, 9L] includes Interval(minimum Long, 9L]", "true"},
		{"Interval[minimum Integer, 9] includes Interval(minimum Integer, 9]", "true"}, // b3 D14
	} {
		expectOpenBounds(t, tt.expr, tt.want)
	}
}

// TestOpenBoundsQuantityStep characterizes the step of a Quantity (backlog
// 1c60, plan 031 "Fuera"). CQL 1.5.3, Successor: "adding 1 if the quantity is
// an integer, and the minimum precision value for the Decimal type if the
// quantity is a decimal". This engine adds 10^-8 to every Quantity, as Java
// does; cql-execution adds 1 to `4 'mg'`. So `Interval(4 'mg', 9 'mg'] included
// in Interval[5 'mg', 9 'mg']` is false here and in Java (b4 D11) and true in
// cql-execution: a known loss, not the expected value of the specification.
func TestOpenBoundsQuantityStep(t *testing.T) {
	expectOpenBounds(t, "Interval(4 'mg', 9 'mg'] included in Interval[5 'mg', 9 'mg']", "false")
	expectOpenBounds(t, "Interval(4 'mg', 9 'mg'] included in Interval[4.00000001 'mg', 9 'mg']", "true")
	expectOpenBounds(t, "Interval(4 'mg', 9 'mg'] included in Interval[4.00000002 'mg', 9 'mg']", "false")
}

// TestOpenBoundsCallers: the phrases that go through Interval.Includes without
// the includes keyword. `in` and `contains` between two intervals are the
// inclusion question (CQL 1.5.3, In: "X in Y" with an interval X is IncludedIn);
// the translator of Java refuses them, cql-execution answers null, and this
// engine reads them as the inclusion. The rest of the callers are in the
// tests above: within, properly, during, included in and includes.
func TestOpenBoundsCallers(t *testing.T) {
	expectOpenBounds(t, "Interval(4, 9] in Interval[5, 9]", "true")
	expectOpenBounds(t, "Interval[5, 9] contains Interval(4, 9]", "true")
	expectOpenBounds(t, "Interval(3, 9] in Interval[5, 9]", "false")
}

// TestOpenBoundsNullBounds: a closed null bound of the inner interval keeps its
// rule (G3i of the backlog), and an open one is unknown, so the inclusion is
// true or false only where it is so whatever that point is (CQL 1.5.3, Author's
// Guide, Interval Values; plan 036).
func TestOpenBoundsNullBounds(t *testing.T) {
	for _, tt := range []struct{ expr, want string }{
		{"Interval[5, 9] includes Interval(null, 9]", "null"},
		{"Interval[5, 9] includes Interval[null, 9]", "false"},
		{"Interval(null, 9] includes Interval[5, 9]", "null"},
		{"Interval[5, null) includes Interval(4, 9]", "null"},
		{"Interval[5, null) includes Interval(3, 9]", "false"},
		{"Interval[5, 9] includes Interval(4, null)", "null"},
	} {
		expectOpenBounds(t, tt.expr, tt.want)
	}
}
