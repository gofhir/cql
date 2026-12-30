package cql

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gofhir/cql/compiler"
	"github.com/gofhir/cql/eval"
)

// Plan 038 (docs/plans/038-properly-includes-a-point.md): `properly includes` a
// point.
//
// CQL 1.5.3, https://cql.hl7.org/N1A/09-b-cqlreference.html:
//   - Properly Includes: "this operator returns true if the interval contains
//     (i.e. includes) the point, and the interval is not a unit interval
//     containing only the point". Properly Included In says the same of the point.
//   - "This operator uses the semantics described in the Start and End operators
//     to determine interval boundaries."
//   - "If precision is specified and the point type is a Date, DateTime, or Time
//     type, comparisons used in the operation are performed at the specified
//     precision."
//   - Logical Operators, And: false and unknown is false.

// properlyPointType is the values of one point type: a point before the
// interval, its start, one inside, its end and one after, and the neighbors of
// the start, which write its unit interval with open bounds.
type properlyPointType struct {
	name                        string
	before, low, mid, high      string
	after, previous, afterStart string
}

var properlyPointTypes = []properlyPointType{
	{"Integer", "0", "1", "3", "5", "6", "0", "2"},
	{"Long", "0L", "1L", "3L", "5L", "6L", "0L", "2L"},
	{"Decimal", "0.0", "1.0", "3.0", "5.0", "6.0", "0.99999999", "1.00000001"},
	{"Quantity", "0 'cm'", "1 'cm'", "3 'cm'", "5 'cm'", "6 'cm'", "0.99999999 'cm'", "1.00000001 'cm'"},
	{"Date", "@2019-12-31", "@2020-01-01", "@2020-01-03", "@2020-01-05", "@2020-01-06", "@2019-12-31", "@2020-01-02"},
	{
		"DateTime", "@2020-01-01T09:00:00.000Z", "@2020-01-01T10:00:00.000Z", "@2020-01-01T12:00:00.000Z",
		"@2020-01-01T14:00:00.000Z", "@2020-01-01T15:00:00.000Z", "@2020-01-01T09:59:59.999Z", "@2020-01-01T10:00:00.001Z",
	},
	{"Time", "@T09:00:00.000", "@T10:00:00.000", "@T12:00:00.000", "@T14:00:00.000", "@T15:00:00.000", "@T09:59:59.999", "@T10:00:00.001"},
}

// properlySpellings are the phrases that ask a point of an interval.
func properlySpellings(iv, p string) []string {
	unit := "Interval[" + p + ", " + p + "]"
	return []string{
		iv + " properly includes " + p,
		p + " properly included in " + iv,
		p + " properly during " + iv,
		unit + " starts properly during " + iv,
		unit + " ends properly during " + iv,
	}
}

// TestProperlyIncludesAPointByType holds every point type to the definition, in
// every spelling: the ends of a closed interval are properly included, the unit
// interval of the point is not, however it is written, a closed null is the end
// of the type and an open one is unknown.
func TestProperlyIncludesAPointByType(t *testing.T) {
	for _, pt := range properlyPointTypes {
		lo, hi := pt.low, pt.high
		closed := "Interval[" + lo + ", " + hi + "]"
		open := "Interval(" + lo + ", " + hi + ")"
		for _, r := range []struct{ iv, p, want string }{
			{closed, pt.low, "true"},
			{closed, pt.mid, "true"},
			{closed, pt.high, "true"},
			{closed, pt.before, "false"},
			{closed, pt.after, "false"},
			{open, pt.low, "false"},
			{open, pt.mid, "true"},
			{open, pt.high, "false"},
			// The unit interval of the start.
			{"Interval[" + lo + ", " + lo + "]", lo, "false"},
			{"Interval[" + lo + ", " + pt.afterStart + ")", lo, "false"},
			{"Interval(" + pt.previous + ", " + lo + "]", lo, "false"},
			{"Interval(" + pt.previous + ", " + pt.afterStart + ")", lo, "false"},
			{"Interval[" + lo + ", " + lo + "]", pt.mid, "false"},
			// An open null is unknown, and so is whether the interval is a unit.
			{"Interval[" + lo + ", null)", lo, "null"},
			{"Interval[" + lo + ", null)", pt.mid, "null"},
			{"Interval[" + lo + ", null)", pt.before, "false"},
			{"Interval(null, " + hi + "]", hi, "null"},
			{"Interval(null, " + hi + "]", pt.mid, "null"},
			{"Interval(null, " + hi + "]", pt.after, "false"},
			// A closed null is the minimum or the maximum of the type.
			{"Interval[" + lo + ", null]", lo, "true"},
			{"Interval[" + lo + ", null]", pt.mid, "true"},
			{"Interval[" + lo + ", null]", pt.before, "false"},
			{"Interval[null, " + hi + "]", hi, "true"},
			{"Interval[null, " + hi + "]", pt.mid, "true"},
			{"Interval[null, " + hi + "]", pt.after, "false"},
		} {
			for _, expr := range properlySpellings(r.iv, r.p) {
				if got := openBoundsAt(t, minus0300, expr); got != r.want {
					t.Errorf("%s: %s = %s, want %s", pt.name, expr, got, r.want)
				}
			}
		}
	}
}

// TestProperlyIncludesAPointAtAPrecision: at a precision, contains and the unit
// interval are both read at it.
func TestProperlyIncludesAPointAtAPrecision(t *testing.T) {
	const (
		oneDay   = "Interval[@2020-01-01T10:00:00.000, @2020-01-01T20:00:00.000]"
		twoDays  = "Interval[@2020-01-01T10:00:00.000, @2020-01-02T20:00:00.000]"
		january  = "Interval[@2020-01-01, @2020-01-05]"
		twoHours = "Interval[@2020-01-01T10:00:00.000Z, @2020-01-01T12:00:00.000+01:00]"
		oneHour  = "Interval[@2020-01-01T10:00:00.000Z, @2020-01-01T11:00:00.000+01:00]"
	)
	for _, r := range []struct{ expr, want string }{
		// The same day.
		{oneDay + " properly includes day of @2020-01-01T12:00:00.000", "false"},
		{"@2020-01-01T12:00:00.000 properly included in day of " + oneDay, "false"},
		{"@2020-01-01T10:00:00.000 properly during " + oneDay, "true"},
		{twoDays + " properly includes day of @2020-01-01T09:00:00.000", "true"},
		{twoDays + " properly includes day of @2020-01-02T23:00:00.000", "true"},
		{twoDays + " properly includes day of @2020-01-03T10:00:00.000", "false"},
		{january + " properly includes day of @2020-01-05", "true"},
		// Months.
		{january + " properly includes month of @2020-01-20", "false"},
		{"Interval[@2020-01-01, @2020-02-05] properly includes month of @2020-01-20", "true"},
		{"Interval[@2020-01-01, @2020-02-05] properly includes month of @2020-03-20", "false"},
		// Seconds, one precision with milliseconds (cql-tests issue 214).
		{"Interval[@T12:00:00.001, @T21:59:59.999] properly includes second of @T12:00:00", "true"},
		{"@T12:00:00 properly included in second of Interval[@T12:00:00.001, @T21:59:59.999]", "true"},
		{"Interval[@T12:00:00.000, @T12:00:00.900] properly includes second of @T12:00:00.500", "false"},
		{"Interval[@T12:00:00.001, @T21:59:59.999] properly includes @T12:00:00", "false"},
		// An open bound at a precision excludes the point `contains` excludes
		// (review 1, finding 1).
		{"Interval(@T12:00:00.000, @T12:00:02.000] contains second of @T12:00:00.000", "false"},
		{"Interval(@T12:00:00.000, @T12:00:02.000] properly includes second of @T12:00:00.000", "false"},
		// The hour, over bounds with milliseconds and over bounds that step by an
		// hour, where the interval holds 11 alone (review 2, finding 5).
		{"Interval(@T10:00:00.000, @T12:00:00.000) properly includes hour of @T11:00:00.000", "true"},
		{"Interval[@T10:00:00.001, @T11:59:59.999] properly includes hour of @T11:00:00.000", "true"},
		{"Interval(@T10, @T12) properly includes hour of @T11", "false"},
		{"Interval(@T10, @T12) properly includes @T11", "false"},
		{"Interval(@T10:00:00.000, @T11:00:00.000) properly includes hour of @T10:30:00.000", "false"},
		// An open null where not even the end of the type gives a second point
		// (review 2, finding 4).
		{"Interval[@T23:15:00.000, null) properly includes hour of @T23:15:00.000", "false"},
		{"Interval[@T22:15:00.000, null) properly includes hour of @T22:15:00.000", "null"},
		{"Interval[@9999-12-31, null) properly includes @9999-12-31", "false"},
		{"Interval[@9999-12-30, null) properly includes @9999-12-30", "null"},
		{"Interval(null, @0001-01-01] properly includes @0001-01-01", "false"},
		{"Interval[@9999-12-31, null] properly includes @9999-12-31", "false"},
		// Offsets: the instants are compared.
		{twoHours + " properly includes hour of @2020-01-01T10:30:00.000Z", "true"},
		{oneHour + " properly includes hour of @2020-01-01T10:00:00.000Z", "false"},
		// Two DateTimes to the hour whose offsets are half an hour apart overlap,
		// and `<` does not order them (code review 1, finding 1).
		{"(start of Interval[@2020-01-01T10+05:30, @2020-01-01T05Z)) < (end of Interval[@2020-01-01T10+05:30, @2020-01-01T05Z))", "null"},
		{"Interval[@2020-01-01T10+05:30, @2020-01-01T05Z) properly includes @2020-01-01T10+05:30", "null"},
		{"@2020-01-01T10+05:30 properly included in Interval[@2020-01-01T10+05:30, @2020-01-01T05Z)", "null"},
		{"Interval[@2020-01-01T10+05:30, @2020-01-01T10+05:30] properly includes @2020-01-01T10+05:30", "false"},
		{"Interval[@2020-01-01T10+05:30, @2020-01-01T08Z] properly includes @2020-01-01T10+05:30", "true"},
		// A bound written to the minute steps by the minute.
		{"Interval(@T10:00, @T10:02) properly includes @T10:01", "false"},
		{"Interval(@T10:00, @T10:03) properly includes @T10:01", "true"},
		{"Interval(@T10:00:00, @T10:00:02) properly includes @T10:00:01", "false"},
		// Partial bounds and a point that says more than they do.
		{"Interval[@T10:00, @T10:01] properly includes @T10:00:30", "null"},
		{"Interval[@2020-01, @2020-01] properly includes @2020-01", "false"},
		{"Interval[null, @0001-01-01) properly includes day of @0001-01-01", "null"},
		// A partial point against the unit interval of one of its days (review 1,
		// finding 2).
		{"Interval[@2020-01-03, @2020-01-03] includes day of @2020-01", "null"},
		{"Interval[@2020-01-03, @2020-01-03] properly includes day of @2020-01", "false"},
		{"Interval[@2020-01-03, @2020-01-03] properly includes @2020-01", "false"},
	} {
		if got := openBoundsAt(t, minus0300, r.expr); got != r.want {
			t.Errorf("%s = %s, want %s", r.expr, got, r.want)
		}
	}
}

// TestProperlyIncludesAPointReadsTheHourInTheEvaluationOffset: 03:15Z and 03:45Z
// are one hour at UTC and at -03:00, and the hours 8 and 9 at +05:30, so the
// interval holds one hour or two.
func TestProperlyIncludesAPointReadsTheHourInTheEvaluationOffset(t *testing.T) {
	expr := "Interval[@2020-01-01T03:15:00.000Z, @2020-01-01T04:45:00.000+01:00] properly includes hour of @2020-01-01T03:15:00.000Z"
	if got := openBoundsAt(t, minus0300, expr); got != "false" {
		t.Errorf("at -03:00, %s = %s, want false", expr, got)
	}
	if got := openBoundsAt(t, plus0530, expr); got != "true" {
		t.Errorf("at +05:30, %s = %s, want true", expr, got)
	}
}

// properlyByHand are the cases of the three adversarial reviews of the plan,
// with the uncertainties. U is `years between @2012 and @2014`, 1 or 2.
func properlyByHand() []struct{ expr, want string } {
	const u = "(years between @2012 and @2014)"
	return []struct{ expr, want string }{
		// The point is promoted to the type of the bounds (review 1, finding 3).
		{"Interval(0, 2) properly includes 1", "false"},
		{"Interval(0, 2) properly includes 0.5", "true"},
		{"Interval(0.0, 2.0) properly includes 0.5", "true"},
		{"Interval[1, 1] properly includes 1.0", "false"},
		{"Interval[1, 5] properly includes 1.0", "true"},
		{"1 properly included in Interval[0.5, 1.5]", "true"},
		{"Interval[1 'm', 100 'cm'] properly includes 1 'm'", "false"},
		{"Interval[1 'cm', 5 'cm'] properly includes 1 's'", "null"},
		{"Interval[5, 1] properly includes 3", "error"},
		// A null point, a null interval and two null bounds.
		{"Interval[1, 5] properly includes (null as Integer)", "null"},
		{"Interval[1, 1] properly includes (null as Integer)", "null"},
		{"(null as Interval<Integer>) properly includes 5", "false"},
		// Uncertainties: null where its two ends do not agree.
		{u + " properly included in Interval[1, 5]", "true"},
		{u + " properly included in Interval[1, 1]", "false"},
		{u + " properly included in Interval[2, 5]", "null"},
		{u + " included in Interval[1, 2]", "true"},
		{u + " properly included in Interval[1, 2]", "true"},
		{u + " properly included in Interval(0, 3)", "true"},
		{u + " properly included in Interval(0, 2)", "false"},
		{"Interval[" + u + ", 5] properly includes 3", "true"},
		{"Interval[" + u + ", 5] properly includes 5", "true"},
		{"Interval[" + u + ", 2] properly includes 2", "null"},
		{"Interval[0, " + u + ") properly includes 0", "null"},
		{"Interval[" + u + ", null) properly includes 5", "null"},
		{"Interval(" + u + ", 5] properly includes 5", "true"},
		// Review 2, finding 1.
		{"Interval(" + u + ", 3] properly includes 3", "null"},
		// Review 3, finding 1: each value of the bound, one at a time.
		{"Interval(" + u + ", 2.5] properly includes 2.25", "true"},
		{"Interval(" + u + ", 2.0] properly includes 2.0", "null"},
		// The words `starts` and `ends` ask the same of the point.
		{"Interval[5, 9] starts properly during Interval[5, 9]", "true"},
		{"Interval[5, 9] ends properly during Interval[5, 9]", "true"},
		// `properly between` stays > and <.
		{"1 properly between 1 and 5", "false"},
		{"2 properly between 1 and 5", "true"},

		// A null is read as the end of its type (plan 039): both are unit intervals
		// of the point, the open one because its end can only be the maximum.
		{"Interval[2147483647, null] properly includes 2147483647", "false"},
		{"Interval[2147483647, null) properly includes 2147483647", "false"},

		// Limits the plan leaves, pinned so that a change of them is seen.
		{"Interval[2147483646, null) properly includes 2147483646", "null"},
		// 1c65: an interval of two typed nulls loses its type.
		{"Interval[null as Date, null as Date] properly includes @2020-01-01", "false"},
		// 1c98: true, and `contains` answers null as well.
		{"Interval[" + u + ", 5 '1'] properly includes 3.0", "null"},
		// 1c63: an interval of two null literals is read as null.
		{"Interval(null, null) properly includes 1", "false"},
	}
}

func TestProperlyIncludesAPointByHand(t *testing.T) {
	for _, r := range properlyByHand() {
		got := openBoundsAt(t, minus0300, r.expr)
		if r.want == "error" {
			if !strings.HasPrefix(got, "error:") {
				t.Errorf("%s = %s, want an error", r.expr, got)
			}
			continue
		}
		if got != r.want {
			t.Errorf("%s = %s, want %s", r.expr, got, r.want)
		}
	}
	// An interval `between` two points is `during` by Appendix B, which this
	// engine refuses (backlog 1c97).
	if got := openBoundsAt(t, minus0300, "Interval[0, 2] properly between 1 and 5"); !strings.HasPrefix(got, "error:") {
		t.Errorf("Interval[0, 2] properly between 1 and 5 = %s, want an error", got)
	}
}

// TestProperlyIncludesAPointFromOurELM holds the ELM this compiler writes to the
// same answers, where the node keeps the question: a point that is `start of` or
// `end of`, a `during` over an uncertainty, and `properly between`.
func TestProperlyIncludesAPointFromOurELM(t *testing.T) {
	rows := []struct{ expr, want string }{
		{"Interval[1, 5] properly includes start Interval[1, 9]", "true"},
		{"Interval(0, 2) properly includes start Interval[1, 9]", "false"},
		{"Interval[1, 1] properly includes start Interval[1, 9]", "false"},
		{"Interval[5, 9] starts properly during Interval[5, 9]", "true"},
		{"Interval[5, 9] ends properly during Interval[5, 9]", "true"},
		{"Interval[5, 9] starts properly during Interval[5, null)", "null"},
		{"1 properly between 1 and 5", "false"},
		{"5 properly between 1 and 5", "false"},
		{"2 properly between 1 and 5", "true"},
		// 1c98: null, which the source answers, and the node the Java translator
		// writes too does not.
		{"1 properly between 2 and (null as Integer)", "false"},
		// Review 2, finding 2: a Decimal bound next to a Quantity one.
		{"Interval[1.0, 2 '1'] properly includes start Interval[1.5, 1.5]", "true"},
		// Review 3, finding 3: the end of the type is that of the other bound.
		{"Interval[(maximum DateTime), null) properly includes start Interval[@9999-12-31, @9999-12-31]", "false"},
	}
	exprs := make([]string, len(rows))
	for i, r := range rows {
		exprs[i] = r.expr
	}
	for i, got := range timingWordAnswers(t, exprs, true) {
		if got != rows[i].want {
			t.Errorf("%s from our ELM = %s, want %s", rows[i].expr, got, rows[i].want)
		}
	}
}

// TestProperlyIncludesAPointNodesOfTheReferenceELM holds the nodes the Java
// translator writes for the definitions of testdata/timingwords/cases.cql that
// ask a point, which TestTimingWordsFromTheReferenceELM evaluates.
func TestProperlyIncludesAPointNodesOfTheReferenceELM(t *testing.T) {
	raw, err := os.ReadFile("testdata/timingwords/cases.elm.json")
	if err != nil {
		t.Fatal(err)
	}
	var elmFile struct {
		Library struct {
			Statements struct {
				Def []struct {
					Name       string `json:"name"`
					Expression struct {
						Type string `json:"type"`
					} `json:"expression"`
				} `json:"def"`
			} `json:"statements"`
		} `json:"library"`
	}
	if err = json.Unmarshal(raw, &elmFile); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range elmFile.Library.Statements.Def {
		got[d.Name] = d.Expression.Type
	}
	want := map[string]string{
		"Interval[4, 9] properly includes start Interval[4, 20]": "ProperContains",
		"Interval[4, 9] starts properly during Interval[4, 9]":   "ProperIn",
		"1 properly between 1 and 5":                             "And",
	}
	found := 0
	for i, tt := range timingWordELMCases {
		if name, ok := want[tt.expr]; ok {
			found++
			if node := got["D"+strconv.Itoa(i)]; node != name {
				t.Errorf("%s is written %q by the Java translator, want %s", tt.expr, node, name)
			}
		}
	}
	if found != len(want) {
		t.Errorf("%d of %d definitions found", found, len(want))
	}
}

// TestProperlyIncludesAPointNeverContradictsContains: over every pair of bounds
// and closures of an Integer and a Date, the phrase is true only where
// `contains` is, and false over every unit interval for a point that is not null.
func TestProperlyIncludesAPointNeverContradictsContains(t *testing.T) {
	for _, values := range [][]string{
		{"1", "2", "3", "4", "null"},
		{"@2020-01-01", "@2020-01-02", "@2020-01-03", "@2020-01-04", "null"},
	} {
		var properly, contains []string
		unit := map[int]bool{}
		for i, lo := range values {
			for j, hi := range values {
				for _, closure := range []string{"[]", "[)", "(]", "()"} {
					// An interval of no point, or of a null literal twice.
					if lo == "null" && hi == "null" || lo != "null" && hi != "null" &&
						(i > j || i == j && closure != "[]" || j == i+1 && closure == "()") {
						continue
					}
					iv := "Interval" + closure[:1] + lo + ", " + hi + closure[1:]
					isUnit := lo != "null" && hi != "null" &&
						(i == j || j == i+1 && closure != "[]" || j == i+2 && closure == "()")
					for _, p := range values[:4] {
						unit[len(properly)] = isUnit
						properly = append(properly, iv+" properly includes "+p)
						contains = append(contains, iv+" contains "+p)
					}
				}
			}
		}
		got, held := timingWordAnswers(t, properly, false), timingWordAnswers(t, contains, false)
		for i := range got {
			if got[i] == "true" && held[i] != "true" {
				t.Errorf("%s = true, where contains = %s", properly[i], held[i])
			}
			if unit[i] && got[i] != "false" {
				t.Errorf("%s = %s over a unit interval", properly[i], got[i])
			}
		}
		if len(got) < 100 {
			t.Fatal("only " + strconv.Itoa(len(got)) + " intervals and points")
		}
	}
}

// answersAt evaluates every expression at an offset, one definition each, so that
// one that fails does not stop the others.
func answersAt(t *testing.T, seconds int, exprs []string) []string {
	t.Helper()
	answers := make([]string, 0, len(exprs))
	for part := range slices.Chunk(exprs, 500) { // a library has a maximum length
		var src strings.Builder
		src.WriteString("library P version '1.0'\n")
		for i, expr := range part {
			src.WriteString("define D" + strconv.Itoa(i) + ": " + expr + "\n")
		}
		lib, err := compiler.Compile(src.String())
		if err != nil {
			t.Fatal(err)
		}
		ctx := eval.NewContext(context.Background(), lib)
		ctx.EvaluationTimestamp = time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("", seconds))
		evaluator := eval.NewEvaluator(ctx)
		for i := range part {
			v, err := evaluator.EvaluateExpression("D" + strconv.Itoa(i))
			if err != nil {
				answers = append(answers, "error")
				continue
			}
			answers = append(answers, answerText(v))
		}
	}
	return answers
}

// TestProperlyIncludesAPointIsItsDefinition: over DateTimes, Times and Dates of
// every precision and several offsets, the phrase is `contains` and the starting
// point before the ending one, each asked by its own phrase, with a precision and
// without one. Bounds that are not an interval fail in all three.
func TestProperlyIncludesAPointIsItsDefinition(t *testing.T) {
	parallelUnlessRewriting(t)
	for _, group := range []struct {
		values, precisions []string
	}{
		{[]string{
			"@2020-01-01T10+05:30", "@2020-01-01T04Z", "@2020-01-01T05Z", "@2020-01-01T08Z", "@2020-01-01T04:45Z",
			"@2020-01-01T05:29:59.999Z", "@2020-01-01T", "@2020-01-02T00:00:00.000Z",
		}, []string{"", "day", "hour"}},
		{[]string{"@T10", "@T11", "@T12", "@T10:00", "@T10:02", "@T10:00:00.001", "@T11:59:59.999"}, []string{"", "hour", "minute"}},
		{[]string{"@2020", "@2020-01", "@2020-02", "@2020-01-01", "@2020-01-02", "@2020-01-31"}, []string{"", "month", "day"}},
	} {
		var properly, contains, larger []string
		for _, precision := range group.precisions {
			of, before := "", " < "
			if precision != "" {
				of, before = precision+" of ", " before "+precision+" of "
			}
			for _, lo := range group.values {
				for _, hi := range group.values {
					for _, closure := range []string{"[]", "[)", "(]", "()"} {
						iv := "Interval" + closure[:1] + lo + ", " + hi + closure[1:]
						larger = append(larger, "(start of "+iv+")"+before+"(end of "+iv+")")
						for _, p := range group.values {
							properly = append(properly, iv+" properly includes "+of+p)
							contains = append(contains, iv+" contains "+of+p)
						}
					}
				}
			}
		}
		for _, offset := range []int{minus0300, plus0530} {
			got, held, more := answersAt(t, offset, properly), answersAt(t, offset, contains), answersAt(t, offset, larger)
			for i := range got {
				unit := more[i/len(group.values)]
				want := "null"
				switch {
				case held[i] == "error" || unit == "error":
					want = "error"
				case held[i] == "false" || unit == "false":
					want = "false"
				case held[i] == "true" && unit == "true":
					want = "true"
				}
				if got[i] != want {
					t.Errorf("at %+ds: %s = %s, want %s: contains is %s, and start before end %s", offset, properly[i], got[i], want, held[i], unit)
				}
			}
		}
	}
}
