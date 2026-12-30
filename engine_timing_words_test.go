package cql

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"strconv"
	"strings"
	"testing"

	fptypes "github.com/gofhir/fhirpath/types"

	"github.com/gofhir/cql/compiler"
	"github.com/gofhir/cql/elm"
	"github.com/gofhir/cql/eval"
	cqltypes "github.com/gofhir/cql/types"
)

// Plan 037 (docs/plans/037-timing-boundary-words.md): the words `starts`,
// `ends`, `start` and `end` of a timing phrase, and `before` and `after` by the
// Start and End operators.
//
// CQL 1.5.3:
//   - Language Semantics, Timing Phrases: "transform it to an equivalent
//     representation in terms of either a direct comparison, or a comparison
//     involving a duration calculation". `A starts before start B` is
//     "equivalent to: start of A before start of B".
//   - Author's Guide, table 2-R: which phrases admit the words, and "if the left
//     comparand is an interval" / "if the right comparand is an interval".
//   - Appendix B, Before and After: the point is compared with "the start of the
//     interval" or "the end of the interval", which "uses the semantics described
//     in the Start and End operators to determine interval boundaries".

type timingWordRow struct{ expr, want string }

func expectTimingWords(t *testing.T, rows []timingWordRow) {
	t.Helper()
	for _, r := range rows {
		if got := openBoundsAt(t, minus0300, r.expr); got != r.want {
			t.Errorf("%s = %s, want %s", r.expr, got, r.want)
		}
	}
}

// TestTimingWordsAreTheirEquivalence holds each phrase and word to the answer
// of the equivalence the specification states for it.
func TestTimingWordsAreTheirEquivalence(t *testing.T) {
	const (
		a = "Interval[@2020-01-01, @2020-01-09]"
		b = "Interval[@2020-01-05, @2020-02-01]"
	)
	expectTimingWords(t, []timingWordRow{
		// includes start / includes end: contains start of / end of the right.
		{"Interval[4, 9] includes start Interval[5, 20]", "true"},
		{"Interval[4, 9] includes end Interval[5, 20]", "false"},
		{"Interval[5, 20] includes end Interval[4, 9]", "true"},
		{"Interval[5, 20] includes start Interval[4, 9]", "false"},
		{a + " includes day of start " + b, "true"},
		{a + " includes day of end " + b, "false"},
		{"Interval[4, 9] properly includes start Interval[5, 20]", "true"},
		{"Interval[5, 9] properly includes start Interval[5, 20]", "true"},

		// The trailing word of before, after and on or before/after.
		{"Interval[1, 3] before end Interval[2, 9]", "true"},
		{"Interval[1, 3] before start Interval[2, 9]", "false"},
		{"Interval[10, 12] after start Interval[1, 20]", "true"},
		{"Interval[10, 12] after end Interval[1, 20]", "false"},
		{"Interval[1, 3] on or before end Interval[2, 9]", "true"},
		{"Interval[10, 12] on or after start Interval[1, 20]", "true"},
		{"@2020-01-20 after start " + a, "true"},
		{"@2020-01-20 before end " + b, "true"},
		{"@2020-01-20 before start " + b, "false"},

		// Both words.
		{a + " starts before start " + b, "true"},
		{a + " ends after end " + b, "false"},
		{a + " ends before end " + b, "true"},
		{a + " starts after start " + b, "false"},
		{a + " occurs before end " + b, "true"},
		{a + " occurs before start " + b, "false"},

		// same as, same or before, same or after.
		{a + " starts same day as start Interval[@2020-01-01, @2020-02-01]", "true"},
		{a + " ends same day as end " + b, "false"},
		{a + " ends same day or before end " + b, "true"},
		{a + " starts same day or after start " + b, "false"},
		{"@2020-02-01 same day as end " + b, "true"},
		{"@2020-02-01 same day as start " + b, "false"},
		{"@2020-02-01 same or after end " + a, "true"},

		// Quantities and within.
		{"@2020-01-20 3 days or less after start Interval[@2020-01-18, @2020-03-01]", "true"},
		{"@2020-01-20 3 days or less before end Interval[@2020-01-01, @2020-01-22]", "true"},
		{b + " starts 4 days or less after start " + a, "true"},
		{a + " ends within 5 days of start " + b, "true"},
		{a + " starts within 5 days of start " + b, "true"},
		{a + " starts within 3 days of start " + b, "false"},

		// during and included in: In.
		{"Interval[1, 20] starts during Interval[1, 9]", "true"},
		{"Interval[1, 20] ends during Interval[1, 9]", "false"},
		{"Interval[1, 20] starts included in Interval[1, 9]", "true"},
		{a + " starts during day of " + b, "false"},
		{a + " ends during day of " + b, "true"},
		{a + " occurs during " + b, "false"},
		{"Interval[4, 9] starts during {4}", "true"},
		{"Interval[4, 9] starts during {5}", "false"},
		{"Interval[4, 20] starts properly during Interval[4, 9]", "true"},
		{"Interval[5, 20] starts properly during Interval[4, 9]", "true"},
		// `starts` and `ends` alone are the operators, not a word on an operand.
		{"Interval[4, 5] starts Interval[4, 9]", "true"},
		{"Interval[8, 9] ends Interval[4, 9]", "true"},
		{"(null as Interval<Integer>) starts during Interval[4, 9]", "null"},
		{"Interval(null, 5] starts during Interval[4, 9]", "null"},
		{"Interval(null, 5] starts properly during Interval[4, 9]", "null"},
	})
}

// timingWordTypes are a point type, values around the written bound b, and a
// point well before and after it.
var timingWordTypes = []struct{ name, low, prev, b, next, far string }{
	{"Integer", "0", "4", "5", "6", "100"},
	{"Long", "0L", "4L", "5L", "6L", "100L"},
	{"Decimal", "0.0", "4.99999999", "5.0", "5.00000001", "100.0"},
	{"Quantity", "0 'cm'", "4.99999999 'cm'", "5 'cm'", "5.00000001 'cm'", "100 'cm'"},
	{"Date", "@2019-01-01", "@2020-01-09", "@2020-01-10", "@2020-01-11", "@2021-01-01"},
	{"DateTime", "@2019-01-01T00:00:00.000Z", "@2020-01-10T09:59:59.999Z", "@2020-01-10T10:00:00.000Z",
		"@2020-01-10T10:00:00.001Z", "@2021-01-01T00:00:00.000Z"},
	{"Time", "@T01:00:00.000", "@T09:59:59.999", "@T10:00:00.000", "@T10:00:00.001", "@T20:00:00.000"},
}

// TestBeforeAndAfterReadStartAndEnd: an open bound is stepped inwards, for a
// point and for an interval, in the four comparisons (CQL 1.5.3, Appendix B,
// Before, After, Same Or Before, Same Or After).
func TestBeforeAndAfterReadStartAndEnd(t *testing.T) {
	rows := make([]timingWordRow, 0, 19*len(timingWordTypes)+6)
	for _, p := range timingWordTypes {
		above := "Interval(" + p.b + ", " + p.far + "]"
		below := "Interval[" + p.low + ", " + p.b + ")"
		rows = append(rows,
			// The end of an interval is read for `before` and its start for
			// `after`, and not the other one.
			timingWordRow{"Interval[" + p.low + ", " + p.far + "] before " + p.b, "false"},
			timingWordRow{"Interval[" + p.low + ", " + p.far + "] after " + p.b, "false"},
			timingWordRow{"Interval[" + p.low + ", " + p.far + "] after " + below, "false"},
			timingWordRow{"Interval[" + p.low + ", " + p.far + "] on or after " + below, "false"},
			timingWordRow{p.b + " before " + above, "true"},
			timingWordRow{p.b + " on or before " + above, "true"},
			timingWordRow{p.next + " before " + above, "false"},
			timingWordRow{p.next + " on or before " + above, "true"},
			timingWordRow{p.b + " after " + below, "true"},
			timingWordRow{p.b + " on or after " + below, "true"},
			timingWordRow{p.prev + " after " + below, "false"},
			timingWordRow{p.prev + " on or after " + below, "true"},
			timingWordRow{below + " before " + p.b, "true"},
			timingWordRow{above + " after " + p.b, "true"},
			timingWordRow{below + " before Interval[" + p.b + ", " + p.far + "]", "true"},
			timingWordRow{"Interval[" + p.b + ", " + p.far + "] after " + below, "true"},
			timingWordRow{"Interval[" + p.low + ", " + p.b + "] before " + above, "true"},
			timingWordRow{"Interval[" + p.low + ", " + p.next + "] on or before " + above, "true"},
			timingWordRow{"Interval[" + p.prev + ", " + p.far + "] on or after " + below, "true"},
		)
	}
	// A closed null is the minimum or the maximum of the point type (Start,
	// End), a numeric one too (plan 039).
	rows = append(rows,
		timingWordRow{"@2020-01-01 before Interval[null, @2020-02-01]", "false"},
		timingWordRow{"@2020-01-01 after Interval[@2019-01-01, null]", "false"},
		timingWordRow{"Interval[null, @2020-02-01] before Interval[@2020-03-01, @2020-04-01]", "true"},
		timingWordRow{"Interval[@2020-01-01, null] before Interval[@2020-03-01, @2020-04-01]", "false"},
		timingWordRow{"Interval[@2020-03-01, @2020-04-01] after Interval[@2020-01-01, null]", "false"},
		timingWordRow{"Interval[1, null] before Interval[5, 9]", "false"},
	)
	expectTimingWords(t, rows)
}

// TestBeforeAndAfterBetweenTwoNumbers: decision D3 of plan 037. Two numeric
// points are each read as the interval [x, x] (CQL 1.5.3, Appendix B, Same Or
// Before (Intervals): "the point values are implicitly converted to an interval
// starting and ending on the given point value"), which is what start of and end
// of behind a word leave, and what both reference engines answer. The answers
// are those of the comparison of the two values.
func TestBeforeAndAfterBetweenTwoNumbers(t *testing.T) {
	rows := make([]timingWordRow, 0, 203)
	for _, p := range [][2]string{
		{"1", "2"},
		{"1L", "2L"},
		{"1.0", "1.00000001"},
		{"1 'cm'", "2 'cm'"},
		{"50 'cm'", "1 'm'"},
		{"1", "1.5"},
	} {
		low, high := p[0], p[1]
		for _, phrase := range []struct {
			text                       string
			lowHigh, highLow, lowEqual string
		}{
			{" before ", "true", "false", "false"},
			{" after ", "false", "true", "false"},
			{" on or before ", "true", "false", "true"},
			{" on or after ", "false", "true", "true"},
			{" same or before ", "true", "false", "true"},
			{" same or after ", "false", "true", "true"},
		} {
			rows = append(rows,
				timingWordRow{low + phrase.text + high, phrase.lowHigh},
				timingWordRow{high + phrase.text + low, phrase.highLow},
				timingWordRow{low + phrase.text + low, phrase.lowEqual},
				timingWordRow{"(null as Integer)" + phrase.text + high, "null"},
				timingWordRow{low + phrase.text + "(null as Integer)", "null"},
			)
		}
	}
	rows = append(rows,
		// Behind words, the operand is a point.
		timingWordRow{"5 before start Interval[5, 9]", "false"},
		timingWordRow{"4 before start Interval[5, 9]", "true"},
		timingWordRow{"9 after end Interval[5, 9]", "false"},
		timingWordRow{"Interval[1, 5] starts before start Interval[2, 9]", "true"},
		timingWordRow{"Interval[1, 5] ends on or before 4", "false"},
		timingWordRow{"Interval[1, 5] starts same or after start Interval[2, 9]", "false"},
		timingWordRow{"Interval[1L, 5L] ends before end Interval[2L, 9L]", "true"},
		timingWordRow{"Interval[1.0, 5.0] starts on or after start Interval[1.0, 9.0]", "true"},
		timingWordRow{"Interval[1 'cm', 5 'cm'] ends after start Interval[2 'cm', 9 'cm']", "true"},
		// Quantities of different dimensions do not compare.
		timingWordRow{"1 'cm' before 2 's'", "null"},
		timingWordRow{"1 'cm' same or after 2 's'", "null"},
		// Nothing else between two points: no other type, no precision, and no
		// phrase that does not order.
		timingWordRow{"'a' before 'b'", "null"},
		timingWordRow{"true before false", "null"},
		timingWordRow{"1 before 'b'", "null"},
		timingWordRow{"'a' before 2", "null"},
		// A phrase with a quantity is not one of D3.
		timingWordRow{"1 'cm' 3 'cm' or less before 100 'cm'", "null"},
		timingWordRow{"1 before day of 2", "null"},
		timingWordRow{"1 same day or before 2", "null"},
		timingWordRow{"1 same as 1", "null"},
		timingWordRow{"1 during 1", "null"},
		timingWordRow{"1 includes 1", "null"},
		timingWordRow{"1 overlaps 1", "null"},
		timingWordRow{"1 meets 2", "null"},
	)
	expectTimingWords(t, rows)
	for _, r := range []timingWordRow{
		{"1 before 2", "true"}, {"2 on or before 1", "false"}, {"2 'cm' after 1 'cm'", "true"},
		{"4 before start Interval[5, 9]", "true"}, {"'a' before 'b'", "null"},
	} {
		if got := millisAt(t, minus0300, r.expr, true); got != r.want {
			t.Errorf("through ELM, %s = %s, want %s", r.expr, got, r.want)
		}
	}
}

// TestAStepOffTheTypeIsUnknown: the last value of a type has no successor and
// the first no predecessor, so a Start or End there is null (CQL 1.5.3,
// Appendix B, Successor: "If the argument is already the maximum value for the
// type, a null is returned"), with a precision too.
func TestAStepOffTheTypeIsUnknown(t *testing.T) {
	const maxDecimal = "99999999999999999999.99999999"
	rows := []timingWordRow{
		{"2147483646L before Interval(2147483647, 2147483649L]", "true"},
		{"2147483646L before Interval(2147483647L, 2147483649L]", "true"},
		{"2147483647L before Interval(2147483647L, 2147483649L]", "true"},
		{"3000000000L before Interval[3000000001L, 3000000002L]", "true"},
		{"(-2147483648L) after Interval[-2147483650L, -2147483648L)", "true"},
		{"(maximum Decimal) before Interval(maximum Decimal, null]", "null"},
		{"(minimum Decimal) after Interval[null, minimum Decimal)", "null"},
		{maxDecimal + " 'cm' before Interval(" + maxDecimal + " 'cm', null]", "null"},
		{"@0001-01-01 after Interval[null, @0001-01-01)", "null"},
		{"@0001-01-01 after day of Interval[null, @0001-01-01)", "null"},
	}
	for _, last := range []string{"2147483647", "9223372036854775807L", "@9999-12-31",
		"@9999-12-31T23:59:59.999Z", "@T23:59:59.999"} {
		above := "Interval(" + last + ", null]"
		for _, phrase := range []string{" before ", " on or before "} {
			rows = append(rows, timingWordRow{last + phrase + above, "null"},
				timingWordRow{"Interval[" + last + ", " + last + "]" + phrase + above, "null"})
		}
		if strings.HasPrefix(last, "@") {
			precision := "day"
			if strings.HasPrefix(last, "@T") {
				precision = "hour"
			}
			rows = append(rows,
				timingWordRow{last + " before " + precision + " of " + above, "null"},
				timingWordRow{last + " same " + precision + " or before " + above, "null"},
				timingWordRow{"Interval[" + last + ", " + last + "] before " + precision + " of " + above, "null"},
				timingWordRow{above + " starts before " + last, "null"},
				timingWordRow{above + " starts 1 day or less before " + last, "null"},
				timingWordRow{above + " after " + last, "null"},
				timingWordRow{above + " on or after " + last, "null"},
				timingWordRow{above + " 1 " + precision + " or less after " + last, "null"},
			)
		}
	}
	expectTimingWords(t, rows)
}

// TestThe32BitStepIsDecidedByTheStaticType: a step past the Integer range is
// null unless the static point type of the interval is Long, and null where
// there is no static type, as for imported ELM (plan 037, resolution a).
func TestThe32BitStepIsDecidedByTheStaticType(t *testing.T) {
	src := `library T version '1.0'
parameter P Interval<Integer> default Interval(2147483647, null]
parameter L Interval<Long> default Interval(2147483647L, null]
define Integer: 2147483647 before P
define Long: 2147483647L before L
`
	got, err := NewEngine().EvaluateLibrary(context.Background(), src, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := answerText(got["Integer"]); v != "null" {
		t.Errorf("2147483647 before Interval<Integer>(2147483647, null] = %s, want null", v)
	}
	if v := answerText(got["Long"]); v != "true" {
		t.Errorf("2147483647L before Interval<Long>(2147483647, null] = %s, want true", v)
	}
	if v := millisAt(t, minus0300, "2147483646L before Interval(2147483647, 2147483649L]", true); v != "null" {
		t.Errorf("through ELM, with no static type = %s, want null", v)
	}
}

// TestANumericClosedNullBehindAWordIsTheEndOfItsType: `end of Interval[2, null]`
// is the maximum of the type behind a word of a phrase as anywhere else (CQL
// 1.5.3, Appendix B, End; plan 039, which closes decision D2 of plan 037).
func TestANumericClosedNullBehindAWordIsTheEndOfItsType(t *testing.T) {
	expectTimingWords(t, []timingWordRow{
		{"Interval[2, null] ends during Interval[1, 9]", "false"},
		{"Interval[1, null] includes end Interval[2, null]", "true"},
		{"Interval[2, null] ends during Interval[1, null]", "true"},
		{"Interval[2, null] ends during {null as Integer}", "false"},
	})
}

// TestStartOfStaysWithinAnIntegerInterval: `start of` and `end of` of an
// interval whose static type is Interval<Integer> are null where the step leaves
// the 32 bits of an Integer (CQL 1.5.3, Appendix B, Successor and
// Predecessor), so `P starts before X` does not compare a value that is none.
func TestStartOfStaysWithinAnIntegerInterval(t *testing.T) {
	src := `library T version '1.0'
parameter P Interval<Integer> default Interval(2147483647, null]
parameter Q Interval<Integer> default Interval[null, -2147483648)
parameter L Interval<Long> default Interval(2147483647L, null]
define Start: start of P
define End: end of Q
define Before: P starts before 3000000000L
define Long: start of L
`
	got, err := NewEngine().EvaluateLibrary(context.Background(), src, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"Start": "null", "End": "null", "Before": "null", "Long": "2147483648"} {
		if v := answerText(got[name]); v != want {
			t.Errorf("%s = %s, want %s", name, v, want)
		}
	}
	// Imported ELM has no static type, where a Long would be right.
	if v := millisAt(t, minus0300, "start of Interval(2147483647, null]", true); v != "2147483648" {
		t.Errorf("through ELM = %s, want 2147483648", v)
	}
}

// TestAWordPointAtAnOpenBoundIsProperlyIncluded: the point a word leaves, when
// it is the Start or the End of an open bound, is properly included, since the
// interval holds it and is not the unit interval of that point (CQL 1.5.3,
// Appendix B, Properly Includes; cql-tests issue 152).
func TestAWordPointAtAnOpenBoundIsProperlyIncluded(t *testing.T) {
	rows := make([]timingWordRow, 0, 24)
	for _, p := range []struct{ low, next, prev, high string }{
		{"1", "2", "4", "5"},
		{"1L", "2L", "4L", "5L"},
		{"1.0", "1.00000001", "4.99999999", "5.0"},
		{"1 'cm'", "1.00000001 'cm'", "4.99999999 'cm'", "5 'cm'"},
		{"@2020-01-01", "@2020-01-02", "@2020-01-04", "@2020-01-05"},
		{"@T10:00:00.000", "@T10:00:00.001", "@T11:59:59.999", "@T12:00:00.000"},
	} {
		openLow := "Interval(" + p.low + ", " + p.high + "]"
		openHigh := "Interval[" + p.low + ", " + p.high + ")"
		rows = append(rows,
			timingWordRow{openLow + " properly includes start Interval[" + p.next + ", " + p.high + "]", "true"},
			timingWordRow{openHigh + " properly includes end Interval[" + p.low + ", " + p.prev + "]", "true"},
			timingWordRow{"Interval[" + p.next + ", " + p.high + "] starts properly during " + openLow, "true"},
			timingWordRow{"Interval[" + p.low + ", " + p.prev + "] ends properly during " + openHigh, "true"},
		)
	}
	expectTimingWords(t, rows)
}

// TestAnEndpointPastTheTypeIsAnUnknownPoint: at a precision too, only the
// endpoint with no successor is unknown, and the other parts decide as they can.
func TestAnEndpointPastTheTypeIsAnUnknownPoint(t *testing.T) {
	const last, above = "Interval[@9999-12-31, @9999-12-31]", "Interval(@9999-12-31, null]"
	expectTimingWords(t, []timingWordRow{
		{last + " same day or after " + above, "true"},
		{last + " same day or before " + above, "null"},
		{last + " after day of " + above, "false"},
		{last + " before day of " + above, "null"},
		{last + " on or after day of " + above, "true"},
		{above + " same day or before " + last, "true"},
		// The unknown start is an uncertainty up to the end, the last day,
		// which the other interval holds (Language Semantics, Interval
		// Operators). The Java engine answers null.
		{last + " overlaps day of " + above, "true"},
	})
}

// TestAWordOnAPointIsRefused: decision D1. Table 2-R takes the words only where
// the comparand is an interval, and `start of` on a point is an error.
func TestAWordOnAPointIsRefused(t *testing.T) {
	const iv = "Interval[@2020-01-01, @2020-01-09]"
	for _, expr := range []string{
		"@2020-01-05 starts before @2020-01-06",
		"@2020-01-05 ends same as " + iv,
		iv + " before start @2020-01-06",
		iv + " includes start @2020-01-06",
		"3 ends during Interval[1, 5]",
		"@2020-01-05 starts within 3 days of " + iv,
		iv + " within 3 days of end @2020-01-05",
		"@2020-01-05 starts 1 day or less before " + iv,
	} {
		got := openBoundsAt(t, minus0300, expr)
		if !strings.HasPrefix(got, "error: ") || !strings.Contains(got, "expected an interval") {
			t.Errorf("%s = %s, want the error of start of on a point", expr, got)
		}
	}
}

// TestAWordOnAFHIRChoice: `Observation.effective` is a choice with interval and
// point branches. A word reads the interval one, and another branch is null.
func TestAWordOnAFHIRChoice(t *testing.T) {
	for _, tt := range []struct{ value, expr, want string }{
		{"effectiveDateTime", "O.effective starts before @2021-01-01T00:00:00Z", "{null}"},
		{"effectivePeriod", "O.effective starts before @2021-01-01T00:00:00Z", "{true}"},
		{"effectivePeriod", "O.effective ends during Interval[@2020-03-01T00:00:00Z, @2020-03-31T00:00:00Z]", "{true}"},
		{"effectivePeriod", "Interval[@2019-01-01T00:00:00Z, @2021-01-01T00:00:00Z] includes start O.effective", "{true}"},
		{"effectiveDateTime", "O.effective before @2021-01-01T00:00:00Z", "{true}"},
	} {
		payload := `"2020-03-01T10:00:00Z"`
		if tt.value == "effectivePeriod" {
			payload = `{"start":"2020-03-01T10:00:00Z","end":"2020-03-02T10:00:00Z"}`
		}
		if got := evalOnBranch(t, tt.value, payload, "[Observation] O return "+tt.expr); got != tt.want {
			t.Errorf("%s with %s = %s, want %s", tt.expr, tt.value, got, tt.want)
		}
	}
}

// TestStartOfAChoiceOfOneInterval: both branches of the choice are one interval
// once the Period is converted, and `width of` a temporal interval reached by a
// choice is still refused, as `width` is not defined for one.
func TestStartOfAChoiceOfOneInterval(t *testing.T) {
	const head = `library T version '1.0'
using FHIR version '4.0.1'
include FHIRHelpers version '4.0.1' called FHIRHelpers
parameter P Choice<FHIR.Period, Interval<DateTime>> default Interval[@2020-01-01T00:00:00Z, @2020-02-01T00:00:00Z]
`
	got, err := NewEngine().EvaluateExpression(context.Background(), head+"define A: start of P\n", "A", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := answerText(got); v != "2020-01-01T00:00:00+00:00" && v != "2020-01-01T00:00:00Z" {
		t.Errorf("start of P = %s, want 2020-01-01T00:00:00Z", v)
	}
	for _, expr := range []string{"width of P", "[Observation] O return width of O.effective"} {
		_, err := NewEngine().EvaluateExpression(context.Background(), head+"context Patient\ndefine A: "+expr+"\n",
			"A", []byte(`{"resourceType":"Patient","id":"p1"}`), nil)
		if err == nil || !strings.Contains(err.Error(), "expected an interval") {
			t.Errorf("%s: %v, want expected an interval", expr, err)
		}
	}
}

// TestMembershipInAChoiceWithAnIntervalBranch: `in` and `contains`, and the
// phrases built as them, take a choice element by its interval branch, and a
// value of another branch is null.
func TestMembershipInAChoiceWithAnIntervalBranch(t *testing.T) {
	const march = "Interval[@2020-03-01T00:00:00Z, @2020-03-31T00:00:00Z]"
	const inside = "@2020-03-01T12:00:00Z"
	for _, expr := range []string{
		march + " starts during O.effective",
		"Interval[@2020-02-01T00:00:00Z, " + inside + "] ends during O.effective",
		inside + " in O.effective",
		"O.effective contains " + inside,
		"O.effective includes start Interval[" + inside + ", " + inside + "]",
		"O.effective includes end Interval[" + inside + ", " + inside + "]",
		inside + " in day of O.effective",
	} {
		for _, tt := range []struct{ field, value, want string }{
			{"effectivePeriod", `{"start":"2020-03-01T00:00:00Z","end":"2020-03-02T00:00:00Z"}`, "{true}"},
			{"effectiveDateTime", `"2020-03-01T00:00:00Z"`, "{null}"},
		} {
			if got := evalOnBranch(t, tt.field, tt.value, "[Observation] O return "+expr); got != tt.want {
				t.Errorf("%s with %s = %s, want %s", expr, tt.field, got, tt.want)
			}
		}
	}
	_, err := NewEngine().EvaluateExpression(context.Background(), `library T version '1.0'
parameter P Choice<String, Integer> default 1
define A: 1 in P
`, "A", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "not something a value can be in") {
		t.Errorf("in a choice with no interval branch: %v, want the error", err)
	}
}

// TestMembershipInAChoiceOfAnIntervalAndAPoint: a value of the branch that is
// not the interval is null, and one of either interval branch is read.
func TestMembershipInAChoiceOfAnIntervalAndAPoint(t *testing.T) {
	const day, later = "@2020-01-05T00:00:00Z", "@2020-03-01T00:00:00Z"
	const month = "Interval[@2020-01-01T00:00:00Z, @2020-02-01T00:00:00Z]"
	for _, tt := range []struct{ choice, value, expr, want string }{
		{"Choice<Interval<DateTime>, DateTime>", day, day + " in P", "null"},
		{"Choice<Interval<DateTime>, DateTime>", month, day + " in P", "true"},
		{"Choice<FHIR.Period, Interval<DateTime>>", month, day + " in P", "true"},
		{"Choice<FHIR.Period, Interval<DateTime>>", month, "P contains " + later, "false"},
	} {
		src := `library T version '1.0'
using FHIR version '4.0.1'
include FHIRHelpers version '4.0.1' called FHIRHelpers
parameter P ` + tt.choice + ` default ` + tt.value + `
define A: ` + tt.expr + `
`
		got, err := NewEngine().EvaluateExpression(context.Background(), src, "A", nil, nil)
		if err != nil {
			t.Errorf("%s with %s: %v", tt.expr, tt.choice, err)
			continue
		}
		if v := answerText(got); v != tt.want {
			t.Errorf("%s with P %s = %s = %s, want %s", tt.expr, tt.choice, tt.value, v, tt.want)
		}
	}
}

// TestAChoiceContainerIsReadByItsValue: with more than one container among the
// branches of a choice none is chosen when the library is compiled, in whatever
// order they are written: the value is asked, and one that is no container, or
// whose points do not compare with the element, is null.
func TestAChoiceContainerIsReadByItsValue(t *testing.T) {
	const dates = "Interval[@2020-01-01, @2020-01-05]"
	const d, other = "@2020-01-02", "Interval[@2020-01-02, @2020-01-03]"
	phrases := func(x, iv string) []string {
		return []string{
			x + " in P", "P contains " + x,
			iv + " starts during P", iv + " ends during P",
			"P includes start " + iv, "P includes end " + iv,
		}
	}
	run := func(params, expr string) string {
		got, err := NewEngine().EvaluateExpression(context.Background(),
			"library T version '1.0'\n"+params+"\ndefine R: "+expr+"\n", "R", nil, nil)
		if err != nil {
			return "error: " + err.Error()
		}
		return answerText(got)
	}
	check := func(params, want string, exprs ...string) {
		t.Helper()
		for _, expr := range exprs {
			if got := run(params, expr); got != want {
				t.Errorf("%s with %s = %s, want %s", expr, params, got, want)
			}
		}
	}
	dateText := phrases(d, other)
	intText := phrases("1", "Interval[1, 2]")
	for _, choice := range []string{"Interval<Integer>, Interval<Date>", "Interval<Date>, Interval<Integer>"} {
		param := "parameter P Choice<" + choice + "> default "
		check(param+dates, "true", dateText...)
		check(param+dates, "null", intText...)
		check(param+"Interval[1, 5]", "true", intText...)
		check(param+"Interval[1, 5]", "null", dateText...)
		check(param+dates+"\nparameter X Choice<Integer, Date> default "+d, "true", "X in P", "P contains X")
		check(param+dates+"\nparameter X Choice<Integer, Date> default 1", "null", "X in P", "P contains X")
		check(param+dates, "null", "P contains 1")
		check(param+dates, "true", d+" in day of P", "P contains day of "+d)
		check(param+dates, "null", "1 in day of P")
		// A null container is read as it was: a list that holds nothing.
		check(param+"null", "false", "1 in P")
	}
	for _, choice := range []string{"Interval<Integer>, List<Date>", "List<Date>, Interval<Integer>"} {
		param := "parameter P Choice<" + choice + "> default "
		check(param+"{"+d+", @2020-01-03}", "true", dateText...)
		check(param+"{"+d+"}", "false", "1 in P", "P contains 1")
		check(param+"{"+d+"}", "null", d+" in day of P", "P contains day of "+d)
		check(param+"Interval[1, 5]", "true", intText...)
		check(param+"Interval[1, 5]", "null", dateText...)
		check(param+"Interval[1, 5]", "true", "1 in day of P")
	}
	// A branch that is no container, and one that is, alone.
	const text = "parameter P Choice<Interval<Integer>, String> default "
	check(text+"'a'", "null", "1 in P", "P contains 1", "Interval[1, 2] starts during P")
	check(text+"Interval[1, 5]", "true", "1 in P", "P contains 1")
	const list = "parameter P Choice<List<Integer>, String> default {1, 2}"
	check(list, "true", "1 in P", "P contains 1")
	for _, expr := range []string{"1 in day of P", "P contains day of 1"} {
		if got := run(list, expr); !strings.Contains(got, "not something a value can be in") {
			t.Errorf("%s with %s = %s, want the error", expr, list, got)
		}
	}
}

// TestAnyElementCompilesAgainstAChoiceContainer: the element does not have to
// be of the branch's point type, as two open nulls have none.
func TestAnyElementCompilesAgainstAChoiceContainer(t *testing.T) {
	for _, tt := range []struct{ field, value string }{
		{"effectivePeriod", `{"start":"2020-03-01T00:00:00Z","end":"2020-03-02T00:00:00Z"}`},
		{"effectiveDateTime", `"2020-03-01T00:00:00Z"`},
	} {
		const expr = "Interval(null, null) starts during O.effective"
		if got := evalOnBranch(t, tt.field, tt.value, "[Observation] O return "+expr); got != "{null}" {
			t.Errorf("%s with %s = %s, want {null}", expr, tt.field, got)
		}
	}
}

// TestImportedMembershipReadsAFHIRPeriod: `in` and `contains` of the ELM convert
// a Period as the phrase of the CQL does. Over an effectiveDateTime the ELM has
// no static type to tell the branch by (backlog 1c92).
func TestImportedMembershipReadsAFHIRPeriod(t *testing.T) {
	const d = "@2020-03-01T12:00:00Z"
	for _, expr := range []string{
		"Interval[" + d + ", " + d + "] starts during O.effective",
		d + " in O.effective",
		"O.effective contains " + d,
		d + " in (O.effective as FHIR.Period)",
		"(O.effective as FHIR.Period) contains " + d,
		d + " in day of (O.effective as FHIR.Period)",
		// The element is a Period too, and is converted with the container.
		"(O.effective as FHIR.Period) in (O.effective as FHIR.Period)",
		"(O.effective as FHIR.Period) contains (O.effective as FHIR.Period)",
		// Past the end of the Period, on its last day.
		"@2020-03-02T12:00:00Z in day of (O.effective as FHIR.Period)",
	} {
		src := "library T version '1.0'\nusing FHIR version '4.0.1'\n" +
			"include FHIRHelpers version '4.0.1' called FHIRHelpers\ncontext Patient\n" +
			"define A: [Observation] O return " + expr + "\n"
		if got := importedOnBranch(t, src, "effectivePeriod",
			`{"start":"2020-03-01T00:00:00Z","end":"2020-03-02T00:00:00Z"}`); got != "{true}" {
			t.Errorf("%s through ELM = %s, want {true}", expr, got)
		}
	}
}

// importedOnBranch is evalOnBranch over the library our own ELM of src imports.
func importedOnBranch(t *testing.T, src, field, value string) string {
	t.Helper()
	parsed, err := compiler.Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := elm.MarshalLibrary(elm.Translate(parsed))
	if err != nil {
		t.Fatal(err)
	}
	read, err := elm.UnmarshalLibrary(raw)
	if err != nil {
		t.Fatal(err)
	}
	lib, err := elm.Import(read)
	if err != nil {
		t.Fatal(err)
	}
	// The engine's context and includes, with no plan, as a caller that imports
	// ELM has none.
	engine := NewEngine(WithDataProvider(oneBranchProvider{field, value}))
	ctx, err := engine.newEvalContext(context.Background(), 0, lib, nil, []byte(`{"resourceType":"Patient","id":"p1"}`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = engine.resolveIncludes(context.Background(), lib, ctx); err != nil {
		t.Fatal(err)
	}
	got, err := eval.NewEvaluator(ctx).EvaluateExpression("A")
	if err != nil {
		return "error: " + err.Error()
	}
	return answerText(got)
}

// TestTheDeclaredTypeHoldsAStartToTheIntegers: a function operand, an alias and
// a let declared over Integers are held to the 32 bits as a parameter is, a Long
// keeps its value, and a Long interval is not an argument for an Integer one.
func TestTheDeclaredTypeHoldsAStartToTheIntegers(t *testing.T) {
	const head = `library T version '1.0'
define function F(I Interval<Integer>): start of I
define function B(I Interval<Integer>): I starts before 3000000000L
define function E(I Interval<Integer>): I ends after -3000000000L
define function L(I Interval<Long>): start of I
`
	for _, tt := range []struct{ expr, want string }{
		{"F(Interval(2147483647, null])", "null"},
		{"B(Interval(2147483647, null])", "null"},
		{"E(Interval[null, -2147483648))", "null"},
		{"({Interval(2147483647, null]}) X return start of X", "{null}"},
		{"({1}) N let X: Interval(2147483647, null] return start of X", "{null}"},
		{"L(Interval(2147483647L, null])", "2147483648"},
		{"({Interval(2147483647L, null]}) X return start of X", "{2147483648}"},
		{"({1}) N let X: Interval(2147483647L, null] return start of X", "{2147483648}"},
	} {
		got, err := NewEngine().EvaluateExpression(context.Background(), head+"define R: "+tt.expr+"\n", "R", nil, nil)
		if err != nil {
			t.Errorf("%s: %v", tt.expr, err)
		} else if v := answerText(got); v != tt.want {
			t.Errorf("%s = %s, want %s", tt.expr, v, tt.want)
		}
	}
	_, err := NewEngine().EvaluateExpression(context.Background(),
		head+"define R: F(Interval(2147483647L, null])\n", "R", nil, nil)
	if err == nil {
		t.Error("a Long interval is an argument for an Interval<Integer> operand")
	}
}

// TestAChoiceValueThatIsNoContainerIsNotConverted: a Quantity of a choice holds
// nothing and has no start, so it is not converted to one, which fails where it
// carries a comparator. A Range is converted, and `during` and `=` convert the
// Quantity as before.
func TestAChoiceValueThatIsNoContainerIsNotConverted(t *testing.T) {
	const quantity = `{"value":1,"comparator":"<","unit":"mg","system":"http://unitsofmeasure.org","code":"mg"}`
	ask := func(field, value, expr string) string {
		return evalOnBranch(t, field, value, "[Observation] O return "+expr)
	}
	for _, expr := range []string{
		"1 'mg' in O.value",
		"O.value contains 1 'mg'",
		"1 'mg' in day of O.value",
		"O.value starts before 5 'mg'",
		"start of O.value",
		"end of O.value",
	} {
		if got := ask("valueQuantity", quantity, expr); got != "{null}" {
			t.Errorf("%s = %s, want {null}", expr, got)
		}
	}
	for _, expr := range []string{"1 'mg' during O.value", "O.value = 1 'mg'"} {
		if got := ask("valueQuantity", quantity, expr); !strings.Contains(got, "cannot be converted") {
			t.Errorf("%s = %s, want the error of the conversion", expr, got)
		}
	}
	const rng = `{"low":{"value":0,"code":"mg","system":"http://unitsofmeasure.org"},` +
		`"high":{"value":3,"code":"mg","system":"http://unitsofmeasure.org"}}`
	for _, expr := range []string{"1 'mg' in O.value", "O.value contains 1 'mg'"} {
		if got := ask("valueRange", rng, expr); got != "{true}" {
			t.Errorf("%s over a Range = %s, want {true}", expr, got)
		}
	}
	const head = "library T version '1.0'\nusing FHIR version '4.0.1'\n" +
		"include FHIRHelpers version '4.0.1' called FHIRHelpers\ncontext Patient\ndefine A: [Observation] O return "
	for _, expr := range []string{
		"1 'mg' in O.value",
		"O.value contains 1 'mg'",
		"1 'mg' in day of O.value",
		"start of O.value",
		"end of O.value",
	} {
		if got := importedOnBranch(t, head+expr+"\n", "valueQuantity", quantity); got != "{null}" {
			t.Errorf("%s through ELM = %s, want {null}", expr, got)
		}
	}
}

// TestAnUncertainPointOrBoundIsAskedByItsType: an uncertainty is a value of the
// type it is uncertain of, so a choice container is asked with it as with any
// other, and every bound of the container has to order against the element.
func TestAnUncertainPointOrBoundIsAskedByItsType(t *testing.T) {
	const years = "(years between @2012 and @2014)"
	for _, choice := range []string{"Interval<Integer>, Interval<Date>", "Interval<Date>, Interval<Integer>"} {
		for _, tt := range []struct{ def, expr, want string }{
			{"Interval[" + years + ", 5]", "3 in P", "true"},
			{"Interval[" + years + ", 5]", "P contains 8", "false"},
			{"Interval[" + years + ", 5]", "@2020-01-01 in P", "null"},
			{"Interval[1, 5]", years + " in P", "true"},
			{"Interval[null, 5]", "@2020-01-01 in P", "null"},
			{"Interval[null, 5]", "3 in P", "true"},
		} {
			src := "library T version '1.0'\nparameter P Choice<" + choice + "> default " + tt.def +
				"\ndefine R: " + tt.expr + "\n"
			got, err := NewEngine().EvaluateExpression(context.Background(), src, "R", nil, nil)
			if err != nil {
				t.Errorf("%s with %s of %s: %v", tt.expr, tt.def, choice, err)
			} else if v := answerText(got); v != tt.want {
				t.Errorf("%s with %s of %s = %s, want %s", tt.expr, tt.def, choice, v, tt.want)
			}
		}
	}
}

// TestAContainerOfOneTypeIsNotAskedForItsValue: what a choice is asked about
// its value, an operand of one type is not: it keeps its answers and its errors.
func TestAContainerOfOneTypeIsNotAskedForItsValue(t *testing.T) {
	run := func(expr string) string {
		got, err := NewEngine().EvaluateExpression(context.Background(),
			"library T version '1.0'\ndefine R: "+expr+"\n", "R", nil, nil)
		if err != nil {
			return "error: " + err.Error()
		}
		return answerText(got)
	}
	for _, expr := range []string{"1 in day of {1, 2}", "{1, 2} contains day of 1"} {
		if got := run(expr); got != "true" {
			t.Errorf("%s = %s, want true", expr, got)
		}
	}
	if got := run("1 in Interval[null as Date, @2020-01-02]"); !strings.Contains(got, "type error") {
		t.Errorf("an Integer in an interval of Dates = %s, want the error", got)
	}
}

// TestAnOverloadedStartKeepsALong: the overload of a function is chosen at
// evaluation, where a Long interval may reach the body declared over Integers.
// Only the step from an open bound inside the 32 bits leaves the type.
func TestAnOverloadedStartKeepsALong(t *testing.T) {
	const head = `library T version '1.0'
define function F(I Interval<Integer>): start of I
define function F(I Interval<Long>): start of I
define function G(I Interval<Integer>): end of I
define function G(I Interval<Long>): end of I
`
	for _, tt := range []struct{ expr, want string }{
		{"F(Interval[3000000000L, 3000000001L])", "3000000000"},
		{"G(Interval[3000000000L, 3000000001L])", "3000000001"},
		{"F(Interval(3000000000L, 3000000005L])", "3000000001"},
		{"G(Interval[3000000000L, 3000000005L))", "3000000004"},
		{"F(Interval(2147483647, null])", "null"},
		{"G(Interval[null, -2147483648))", "null"},
		// The accepted limit: 2147483648 is right, and the step is the same as
		// the one above, over a Long this body does not know of.
		{"F(Interval(2147483647L, 3000000001L])", "null"},
	} {
		got, err := NewEngine().EvaluateExpression(context.Background(), head+"define R: "+tt.expr+"\n", "R", nil, nil)
		if err != nil {
			t.Errorf("%s: %v", tt.expr, err)
		} else if v := answerText(got); v != tt.want {
			t.Errorf("%s = %s, want %s", tt.expr, v, tt.want)
		}
	}
}

// timingWordOperands are the operands of the metamorphic property, by kind.
var timingWordOperands = [][]string{
	{"Interval[1, 9]", "Interval(4, 9)", "Interval[5, 20]", "Interval(null, 5]", "Interval[5, null)",
		"Interval[2, null]", "(null as Interval<Integer>)", "Interval(2147483647, null]"},
	{"Interval[@2020-01-01, @2020-01-09]", "Interval(@2020-01-05, @2020-02-01)", "Interval[@2020-01, @2020-03]",
		"Interval(null, @2020-01-05]", "Interval[@2020-01-05, null]", "Interval(@9999-12-31, null]"},
	{"Interval[@2020-01-01T10:00:00.000Z, @2020-01-09T10:00:00.000Z]",
		"Interval(@2020-01-01T10, @2020-01-05T12:30:00.000Z)", "Interval[@2020-01-05T00:00:00.000-03:00, null)"},
}

// TestTimingWordsAgreeWithStartOfAndEndOf: each phrase with words answers as its
// written form with `start of` and `end of` (CQL 1.5.3, Timing Phrases), from
// CQL and from the ELM of it. The phrases with a quantity only from CQL, whose
// ELM does not keep it (backlog 1c85).
func TestTimingWordsAgreeWithStartOfAndEndOf(t *testing.T) {
	parallelUnlessRewriting(t)
	type form struct {
		phrase, written string // with %A and %B for the operands
		quantity        bool
	}
	words := []struct{ lead, trail, a, b string }{
		{"starts ", "", "(start of %A)", "%B"},
		{"ends ", "", "(end of %A)", "%B"},
		{"", " start", "%A", "(start of %B)"},
		{"", " end", "%A", "(end of %B)"},
		{"starts ", " end", "(start of %A)", "(end of %B)"},
		{"ends ", " start", "(end of %A)", "(start of %B)"},
		{"occurs ", "", "%A", "%B"},
	}
	forms := make([]form, 0, 10*len(words)+20)
	for _, w := range words {
		for _, p := range []string{"before", "after", "on or before", "on or after", "before day of", "same day as", "same or before"} {
			forms = append(forms, form{phrase: "%A " + w.lead + p + w.trail + " %B", written: w.a + " " + p + " " + w.b})
		}
		for _, p := range []string{"3 days or less before", "1 day or more after", "within 3 days of"} {
			forms = append(forms, form{phrase: "%A " + w.lead + p + w.trail + " %B",
				written: w.a + " " + p + " " + w.b, quantity: true})
		}
	}
	for _, lead := range []struct{ word, a string }{{"starts ", "(start of %A)"}, {"ends ", "(end of %A)"}} {
		for _, p := range []string{"", "day of "} {
			forms = append(forms,
				form{phrase: "%A " + lead.word + "during " + p + "%B", written: lead.a + " in " + p + "%B"},
				form{phrase: "%A " + lead.word + "included in " + p + "%B", written: lead.a + " in " + p + "%B"},
				form{phrase: "%A " + lead.word + "properly during " + p + "%B", written: lead.a + " properly during " + p + "%B"},
			)
		}
	}
	for _, trail := range []struct{ word, b string }{{" start", "(start of %B)"}, {" end", "(end of %B)"}} {
		for _, p := range []string{"", " day of"} {
			forms = append(forms,
				form{phrase: "%A includes" + p + trail.word + " %B", written: "%A contains" + p + " " + trail.b},
				form{phrase: "%A properly includes" + p + trail.word + " %B", written: "%A properly includes" + p + " " + trail.b},
			)
		}
	}

	// The point `end of` gives has no type in our ELM, which keeps no static type,
	// and next to an interval of Integers these are null there (plan 039, limits).
	elmUnknown := map[string]bool{
		"Interval[2, null] ends on or after Interval[2, null]":   true,
		"Interval[2, null] on or before end Interval[2, null]":   true,
		"Interval[2, null] same or before end Interval[2, null]": true,
	}
	seenUnknown := 0

	fill := func(s, a, b string) string { return strings.NewReplacer("%A", a, "%B", b).Replace(s) }
	asked, wrong := 0, 0
	for _, operands := range timingWordOperands {
		var exprs []string
		var quantity []bool
		for _, f := range forms {
			for i, a := range operands {
				for j, b := range operands {
					if (i+2*j)%3 != 0 {
						continue
					}
					// Two phrases raise an error at the end of the calendar
					// instead of answering null, words or no words: `same day
					// as` and the properly forms at a precision, which plan 037
					// does not touch.
					if strings.Contains(a+b, "@9999") && (strings.Contains(f.phrase, "same day as") ||
						strings.Contains(f.phrase, "properly") && strings.Contains(f.phrase, "day of")) {
						continue
					}
					exprs = append(exprs, fill(f.phrase, a, b), fill(f.written, a, b))
					quantity = append(quantity, f.quantity, f.quantity)
				}
			}
		}
		if strings.HasPrefix(operands[0], "Interval[1,") {
			for _, a := range operands {
				exprs = append(exprs, a+" starts during {1, 5}", "(start of "+a+") in {1, 5}",
					"{1, 5} includes start "+a, "{1, 5} contains (start of "+a+")")
				quantity = append(quantity, false, false, false, false)
			}
		}
		cqlAnswers := timingWordAnswers(t, exprs, false)
		elmAnswers := timingWordAnswers(t, exprs, true)
		for i := 0; i < len(exprs); i += 2 {
			asked++
			got, want := cqlAnswers[i], cqlAnswers[i+1]
			bad := got != want
			// `start of` an Integer interval open at the maximum is a Long's
			// step in ELM, which has no static type, and null by the phrase's
			// own comparisons: the two paths are compared from CQL only.
			switch {
			case quantity[i] || strings.Contains(exprs[i], "Interval(2147483647, null]"):
			case elmUnknown[exprs[i]] && elmAnswers[i] == "null" && elmAnswers[i+1] == "null":
				seenUnknown++
			default:
				bad = bad || elmAnswers[i] != want || elmAnswers[i+1] != want
			}
			if bad {
				wrong++
				if wrong <= 20 {
					t.Errorf("%s = %s (ELM %s), and %s = %s (ELM %s)",
						exprs[i], got, elmAnswers[i], exprs[i+1], want, elmAnswers[i+1])
				}
			}
		}
	}
	if wrong > 0 {
		t.Errorf("%d of %d phrases differ from their written form", wrong, asked)
	}
	if seenUnknown != len(elmUnknown) {
		t.Errorf("%d of the %d phrases that our ELM leaves unknown were seen", seenUnknown, len(elmUnknown))
	}
	if asked < 1000 {
		t.Fatalf("only %d phrases asked", asked)
	}
}

// timingWordAnswers evaluates each expression as a definition of a library,
// from CQL or from the ELM the compiler writes and the importer reads.
func timingWordAnswers(t *testing.T, exprs []string, imported bool) []string {
	t.Helper()
	// A library has a maximum length.
	const chunk = 500
	if len(exprs) > chunk {
		return append(timingWordAnswers(t, exprs[:chunk], imported), timingWordAnswers(t, exprs[chunk:], imported)...)
	}
	var src strings.Builder
	src.WriteString("library P version '1.0'\n")
	for i, expr := range exprs {
		src.WriteString("define D" + strconv.Itoa(i) + ": " + expr + "\n")
	}
	lib, err := compiler.Compile(src.String())
	if err != nil {
		t.Fatal(err)
	}
	if imported {
		raw, err := elm.MarshalLibrary(elm.Translate(lib))
		if err != nil {
			t.Fatal(err)
		}
		read, err := elm.UnmarshalLibrary(raw)
		if err != nil {
			t.Fatal(err)
		}
		if lib, err = elm.Import(read); err != nil {
			t.Fatal(err)
		}
	}
	answers := make([]string, len(exprs))
	if !imported {
		got, err := NewEngine().EvaluateLibrary(context.Background(), src.String(), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := range exprs {
			answers[i] = answerText(got["D"+strconv.Itoa(i)])
		}
		return answers
	}
	evaluator := eval.NewEvaluator(eval.NewContext(context.Background(), lib))
	for i := range exprs {
		v, err := evaluator.EvaluateExpression("D" + strconv.Itoa(i))
		if err != nil {
			answers[i] = "error: " + err.Error()
			continue
		}
		answers[i] = answerText(v)
	}
	return answers
}

// TestTimingWordsWriteTheirELMNames: a word is written as Start or End, `starts
// during` as In and `includes start` as Contains, with properly ProperIn and
// ProperContains (ELM, https://cql.hl7.org/N1A/04-logicalspecification.html).
func TestTimingWordsWriteTheirELMNames(t *testing.T) {
	const a, b = "Interval[1, 9]", "Interval[5, 20]"
	for _, tt := range []struct{ expr, name, left, right string }{
		{a + " starts during " + b, "In", "Start", "Interval"},
		{a + " ends included in " + b, "In", "End", "Interval"},
		{a + " includes start " + b, "Contains", "Interval", "Start"},
		{a + " starts properly during " + b, "ProperIn", "Start", "Interval"},
		{a + " properly includes end " + b, "ProperContains", "Interval", "End"},
		{a + " properly includes " + b, "ProperIncludes", "Interval", "Interval"},
		{a + " properly included in " + b, "ProperIncludedIn", "Interval", "Interval"},
		{a + " includes " + b, "Includes", "Interval", "Interval"},
		{"(start of " + a + ") included in " + b, "IncludedIn", "Start", "Interval"},
		{a + " ends before start " + b, "Before", "End", "Start"},
		{a + " starts on or after end " + b, "SameOrAfter", "Start", "End"},
		{a + " starts same as start " + b, "SameAs", "Start", "Start"},
		{"1 properly between 1 and 5", "And", "Greater", "Less"},
	} {
		lib, err := compiler.Compile("library T version '1.0'\ndefine R: " + tt.expr + "\n")
		if err != nil {
			t.Fatal(err)
		}
		node := elm.TranslateExpression(lib.Statements[0].Expression)
		operands, ok := node.Operand.([]*elm.ExpressionNode)
		if !ok || len(operands) != 2 {
			t.Fatalf("%s: operands %T", tt.expr, node.Operand)
		}
		if got := [3]string{node.Type, operands[0].Type, operands[1].Type}; got != [3]string{tt.name, tt.left, tt.right} {
			t.Errorf("%s is written %v, want [%s %s %s]", tt.expr, got, tt.name, tt.left, tt.right)
		}
	}
}

// timingWordELMCases are the definitions of testdata/timingwords/cases.cql, with
// Integer intervals, whose nodes the importer reads.
var timingWordELMCases = []timingWordRow{
	{"Interval[4, 9] includes start Interval[5, 20]", "true"},
	{"Interval[4, 9] includes end Interval[5, 20]", "false"},
	{"Interval[4, 9] properly includes start Interval[5, 20]", "true"},
	{"Interval[5, 9] properly includes start Interval[5, 20]", "true"},
	{"Interval[1, 20] starts during Interval[1, 9]", "true"},
	{"Interval[1, 20] ends during Interval[1, 9]", "false"},
	{"Interval[4, 20] starts properly during Interval[4, 9]", "true"},
	{"Interval[5, 20] starts properly during Interval[4, 9]", "true"},
	{"Interval[4, 9] starts during {5}", "false"},
	{"Interval[1, 3] before end Interval[2, 9]", "true"},
	{"Interval[10, 12] after start Interval[1, 20]", "true"},
	{"Interval[1, 3] on or before end Interval[2, 9]", "true"},
	{"Interval[1, 3] ends before Interval[2, 9]", "false"},
	{"Interval[10, 12] starts after end Interval[1, 9]", "true"},
	{"Interval[1, 5) before Interval[5, 9]", "true"},
	{"Interval[4, 9] properly includes start Interval[4, 20]", "true"},
	{"Interval[4, 4] properly includes start Interval[4, 9]", "false"},
	{"Interval(0, 2) properly includes start Interval[1, 9]", "false"},
	{"Interval[4, 9] starts properly during Interval[4, 9]", "true"},
	{"1 properly between 1 and 5", "false"},
	{"2 properly between 1 and 5", "true"},
}

// TestTimingWordsFromTheReferenceELM imports the ELM the Java translator 5.8.0
// writes, not our own. Regenerate it with sh scripts/references.sh write.
func TestTimingWordsFromTheReferenceELM(t *testing.T) {
	src, err := os.ReadFile("testdata/timingwords/cases.cql")
	if err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	want.WriteString("library TimingWords version '1.0'\n\n")
	for i, tt := range timingWordELMCases {
		want.WriteString("define D" + strconv.Itoa(i) + ": " + tt.expr + "\n")
	}
	if string(src) != want.String() {
		t.Fatalf("testdata/timingwords/cases.cql is not timingWordELMCases; rewrite it and its ELM:\n%s", want.String())
	}
	raw, err := os.ReadFile("testdata/timingwords/cases.elm.json")
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Library map[string]json.RawMessage `json:"library"`
	}
	if err = json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	library, err := json.Marshal(maps.Clone(envelope.Library))
	if err != nil {
		t.Fatal(err)
	}
	read, err := elm.UnmarshalLibrary(library)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := elm.Import(read)
	if err != nil {
		t.Fatal(err)
	}
	evaluator := eval.NewEvaluator(eval.NewContext(context.Background(), imported))
	for i, tt := range timingWordELMCases {
		v, err := evaluator.EvaluateExpression("D" + strconv.Itoa(i))
		if err != nil {
			t.Errorf("%s: %v", tt.expr, err)
			continue
		}
		if got := answerText(v); got != tt.want {
			t.Errorf("%s from Java's ELM = %s, want %s", tt.expr, got, tt.want)
		}
	}
}

// timingWordProvider answers a retrieve with the encounters that overlap the
// pushed-down range, as a FHIR date search does, or with all of them.
type timingWordProvider struct {
	honor bool
	last  eval.RetrieveRequest
}

var timingWordEncounters = []struct{ id, start, end string }{
	{"before", "2019-06-01", "2019-06-02"},
	{"spansStart", "2019-12-20", "2020-01-05"},
	{"inside", "2020-03-01", "2020-03-05"},
	{"spansEnd", "2020-12-20", "2021-01-05"},
	{"after", "2021-02-01", "2021-02-03"},
}

func (p *timingWordProvider) Retrieve(_ context.Context, req eval.RetrieveRequest) ([]json.RawMessage, error) {
	p.last = req
	day := func(v fptypes.Value) string { return v.String()[:10] }
	var rows []json.RawMessage
	for _, e := range timingWordEncounters {
		if iv, ok := req.DateRange.(cqltypes.Interval); ok && p.honor &&
			(e.end < day(iv.Low) || e.start > day(iv.High)) {
			continue
		}
		rows = append(rows, json.RawMessage(`{"resourceType":"Encounter","id":"`+e.id+
			`","period":{"start":"`+e.start+`","end":"`+e.end+`"}}`))
	}
	return rows, nil
}

// TestTimingWordsKeepTheDateFilter: `start of E.period during X` narrows the
// retrieve as `E.period during X` does, since an interval that starts or ends in
// X overlaps it, and the rows are the same with the filter and without. A list
// on the right does not travel as a range, and `starts before` pushes nothing.
func TestTimingWordsKeepTheDateFilter(t *testing.T) {
	for _, tt := range []struct {
		where, want string
		filtered    bool
	}{
		// A range that names a `let` of the query is read per row, and the
		// parameter X of the same name, which holds another year, is not it.
		{"let X: MP where E.period during X", "{inside}", false},
		{"let Y: 1, X: MP where E.period during X", "{inside}", false},
		{"let X: MP where E.period overlaps X", "{spansStart, inside, spansEnd}", false},
		{"let X: MP where E.period starts during X", "{inside, spansEnd}", false},
		{"let X: MP where (start of E.period) in X", "{inside, spansEnd}", false},
		{"let X: MP where E.period during Interval[start of X, end of X]", "{inside}", false},
		{"E.period starts during MP", "{inside, spansEnd}", true},
		{"E.period ends during MP", "{spansStart, inside}", true},
		{"E.period starts during day of MP", "{inside, spansEnd}", true},
		{"E.period starts properly during MP", "{inside, spansEnd}", true},
		{"E.period starts included in MP", "{inside, spansEnd}", true},
		{"(start of E.period) in MP", "{inside, spansEnd}", true},
		{"(end of E.period) included in MP", "{spansStart, inside}", true},
		{"E.period starts during Interval[@2020-01-01T00:00:00Z, @2020-12-31T00:00:00Z]", "{inside, spansEnd}", true},
		{"E.period starts before start MP", "{before, spansStart}", false},
		{"E.period starts before MP", "{before, spansStart}", false},
		{"E.period starts during L", "{inside}", false},
		{"E.period during L", "{}", false},
	} {
		clauses := tt.where
		if !strings.HasPrefix(clauses, "let ") {
			clauses = "where " + clauses
		}
		src := `library T version '1.0'
using FHIR version '4.0.1'
include FHIRHelpers version '4.0.1' called FH
parameter MP Interval<DateTime> default Interval[@2020-01-01T00:00:00Z, @2020-12-31T00:00:00Z]
parameter X Interval<DateTime> default Interval[@2021-01-01T00:00:00Z, @2021-12-31T00:00:00Z]

context Patient

define L: { start of Interval[@2020-03-01, @2020-03-02] }
define R: [Encounter] E ` + clauses + ` return E.id
`
		for _, honor := range []bool{true, false} {
			provider := &timingWordProvider{honor: honor}
			got, err := NewEngine(WithDataProvider(provider)).EvaluateExpression(
				context.Background(), src, "R", []byte(`{"resourceType":"Patient","id":"p1"}`), nil)
			if err != nil {
				t.Errorf("%s: %v", tt.where, err)
				continue
			}
			if valueString(got) != tt.want {
				t.Errorf("%s (filter honored: %t) = %s, want %s", tt.where, honor, valueString(got), tt.want)
			}
			if filtered := provider.last.DateRange != nil; filtered != tt.filtered {
				t.Errorf("%s: date range %v, want filtered: %t", tt.where, provider.last.DateRange, tt.filtered)
			}
		}
	}
}
