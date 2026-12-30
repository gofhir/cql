package cql

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gofhir/cql/eval"
)

// Plan 036 (docs/plans/036-open-null-bound-is-unknown.md): an open null bound is
// not "no bound" for membership and inclusion, it is unknown.
//
// CQL 1.5.3:
//   - Author's Guide, Interval Values
//     (https://cql.hl7.org/N1A/02-authorsguide.html#interval-values): "If a
//     boundary point is null and the boundary is exclusive, the boundary is
//     considered unknown, and represents an uncertainty between the boundary and
//     the minimum or maximum value for the point type of the interval. In this
//     case, operations involving that point may return null". Its example:
//     `Interval[3, null) contains 5` is null.
//   - ELM, Interval (https://cql.hl7.org/N1A/04-logicalspecification.html#interval):
//     an open null high is "an uncertainty from the low boundary (inclusive) to
//     the maximum value for the point type", and an open null low from the
//     minimum to the high boundary (inclusive).
//   - Contains and In (https://cql.hl7.org/N1A/09-b-cqlreference.html#contains):
//     "If the given point is equal to the starting or ending point of the
//     interval, or greater than the starting point and less than the ending
//     point".
//
// So a comparison with an open null is true or false only where it is so for
// every value of that stretch, and the two comparisons of an operator are the
// arguments of And (CQL 1.5.3, And). Where the Java engine 5.8.0 and
// cql-execution 3.3.2 disagree with this, the plan says which reading is taken.

type openNullRow struct{ expr, want string }

// openNullPoints are a point type, a written bound b and points around it. next
// and prev are the successor and predecessor of b, empty where the type has
// none; below and far are well away on each side.
var openNullPoints = []struct{ name, b, prev, next, below, far string }{
	{"Integer", "5", "4", "6", "0", "100"},
	{"Long", "5L", "4L", "6L", "0L", "100L"},
	{"Decimal", "5.0", "4.99999999", "5.00000001", "0.0", "100.0"},
	{"Quantity", "5 'cm'", "4.99999999 'cm'", "5.00000001 'cm'", "0 'cm'", "100 'cm'"},
	{"Date", "@2020-01-10", "@2020-01-09", "@2020-01-11", "@2019-01-01", "@2021-01-01"},
	{"DateTime", "@2020-01-10T10:00:00.000Z", "@2020-01-10T09:59:59.999Z", "@2020-01-10T10:00:00.001Z",
		"@2019-01-01T00:00:00.000Z", "@2021-01-01T00:00:00.000Z"},
	{"Time", "@T10:00:00.000", "@T09:59:59.999", "@T10:00:00.001", "@T01:00:00.000", "@T20:00:00.000"},
	{"String", "'b'", "", "", "'a'", "'c'"},
}

// openNullMembership is one question in the phrases that ask it.
func openNullMembership(interval, point, want string) []openNullRow {
	return []openNullRow{
		{interval + " contains " + point, want},
		{point + " in " + interval, want},
		{interval + " includes " + point, want},
		{point + " during " + interval, want},
		{point + " included in " + interval, want},
	}
}

// openNullPointRows holds every point type to the same shape, on both sides and
// with the null open and closed.
func openNullPointRows() []openNullRow {
	var rows []openNullRow
	add := func(interval, point, want string) {
		if point != "" {
			rows = append(rows, openNullMembership(interval, point, want)...)
		}
	}
	for _, p := range openNullPoints {
		low, lowOpen := "Interval["+p.b+", null)", "Interval("+p.b+", null)"
		high, highOpen := "Interval(null, "+p.b+"]", "Interval(null, "+p.b+")"

		add(low, p.below, "false")
		add(low, p.b, "true") // the end is never before the start
		add(low, p.far, "null")
		add(high, p.far, "false")
		add(high, p.b, "true")
		add(high, p.below, "null")

		if p.next != "" {
			// The starting point of an open low bound is its successor, and a
			// non-empty interval holds it.
			add(lowOpen, p.b, "false")
			add(lowOpen, p.next, "true")
			add(lowOpen, p.far, "null")
			add(highOpen, p.b, "false")
			add(highOpen, p.prev, "true")
			add(highOpen, p.below, "null")
		} else {
			// Without a successor the open bound stands for itself in includes
			// (see Interval.Start), so only contains and in are asked at it.
			for _, i := range []string{lowOpen, highOpen} {
				rows = append(rows, openNullRow{i + " contains " + p.b, "false"}, openNullRow{p.b + " in " + i, "false"})
			}
			add(lowOpen, p.far, "null")
			add(highOpen, p.below, "null")
		}

		// A closed null is the minimum or the maximum of the type.
		closedHigh, closedLow := "Interval["+p.b+", null]", "Interval[null, "+p.b+"]"
		add(closedHigh, p.below, "false")
		add(closedHigh, p.b, "true")
		add(closedHigh, p.far, "true")
		add(closedLow, p.below, "true")
		add(closedLow, p.b, "true")
		add(closedLow, p.far, "false")
	}
	return rows
}

// openNullLimitRows are units, the limits of a type, where a successor does not
// exist, and an incomparable type, which stays an error.
func openNullLimitRows() []openNullRow {
	var rows []openNullRow
	add := func(expr, want string) { rows = append(rows, openNullRow{expr, want}) }
	add("Interval[1 'm', null) contains 100 'cm'", "true")
	add("Interval[1 'm', null) contains 50 'cm'", "false")
	add("Interval[1 'm', null) contains 101 'cm'", "null")
	add("Interval[1 'm', null) contains 1 's'", "null")
	add("Interval(null, 1 'm'] contains 100 'cm'", "true")
	add("Interval(null, 1 'm'] contains 2 'm'", "false")
	add("Interval[1 'm', null) includes Interval[1 's', 2 's']", "null")
	add("Interval[2147483647, null) contains 2147483647", "true")
	add("Interval(2147483647, null) contains 5", "false")
	add("Interval[9223372036854775807L, null) contains 9223372036854775807L", "true")
	add("Interval(@9999-12-31, null) contains @9999-12-31", "false")
	add("Interval(null, @0001-01-01] contains @0001-01-01", "true")
	add("Interval[@2020-01-10, null) contains @9999-12-31", "null")
	// An open null past a low bound at the maximum of its type can only be that
	// maximum (plan 039); below it, as in the Long rows, it may be further.
	add("Interval[2147483647, 2147483647] includes Interval[2147483647, null)", "true")
	add("Interval[2147483647L, 2147483647L] includes Interval[2147483647L, null)", "null")
	add("Interval[9223372036854775807L, 9223372036854775807L] includes Interval[9223372036854775807L, null)", "true")
	add("Interval[2147483647, null) includes Interval[2147483647, null)", "true")
	add("3 in Interval['a', null)", "error")
	return rows
}

// openNullInclusionRows are an interval in another (D1 of the plan), with the
// properly forms, which add "and they are not the same interval".
func openNullInclusionRows() []openNullRow {
	var rows []openNullRow
	includes := func(outer, inner, want string) {
		rows = append(rows,
			openNullRow{outer + " includes " + inner, want},
			openNullRow{inner + " included in " + outer, want},
			openNullRow{inner + " during " + outer, want})
	}
	properly := func(outer, inner, want string) {
		rows = append(rows,
			openNullRow{outer + " properly includes " + inner, want},
			openNullRow{inner + " properly included in " + outer, want},
			openNullRow{inner + " properly during " + outer, want})
	}
	includes("Interval[1, null)", "Interval[2, 3]", "null")
	includes("Interval(null, 9]", "Interval[2, 3]", "null")
	includes("Interval[1, 5]", "Interval[1, null)", "null")
	includes("Interval[1, 5]", "Interval(null, 5]", "null")
	includes("Interval[1, 5]", "Interval[6, null)", "false")
	includes("Interval[1, 5]", "Interval(null, 0]", "false")
	includes("Interval[1, null)", "Interval[1, null)", "null")
	includes("Interval(null, 5]", "Interval(null, 5]", "null")
	includes("Interval[1, null]", "Interval[1, null)", "true")
	includes("Interval[null, 5]", "Interval(null, 5]", "true")
	includes("Interval[1, null)", "Interval[0, 3]", "false")
	includes("Interval(null, 5]", "Interval[3, 6]", "false")
	includes("Interval[5, null)", "Interval[5, 5]", "true")
	includes("Interval(null, 5]", "Interval[5, 5]", "true")
	includes("Interval[1.0, null)", "Interval[2.0, 3.0]", "null")
	includes("Interval[@2020-01-01, null)", "Interval[@2020-01-02, @2020-01-03]", "null")
	includes("Interval[@2020-01-01, null)", "Interval[@2019-01-02, @2020-01-03]", "false")

	properly("Interval[5, 5]", "Interval[5, null)", "false")
	properly("Interval[5, null)", "Interval[5, 5]", "null")
	properly("Interval(null, 5]", "Interval[5, 5]", "null")
	properly("Interval[1, null]", "Interval[1, null)", "null")
	properly("Interval[3, null]", "Interval[3, null)", "null")
	properly("Interval[null, 3]", "Interval(null, 3]", "null")
	properly("Interval[3, null)", "Interval[3, null]", "false")
	properly("Interval[1, null)", "Interval[5, null)", "null")
	properly("Interval[5, null)", "Interval[1, null)", "false")
	properly("Interval[1, null)", "Interval[1, null)", "null")
	properly("Interval[1, 9]", "Interval[2, 3]", "true") // control
	properly("Interval[1, 9]", "Interval[1, 9]", "false")
	properly("Interval[1, null]", "Interval[1, null]", "false")
	return rows
}

// openNullProperlyPointRows: `properly includes` a point is `contains` and an
// interval that is not the unit interval of the point (plan 038), and whether an
// interval with an open null bound is one is not known.
func openNullProperlyPointRows() []openNullRow {
	var rows []openNullRow
	add := func(interval, point, want string) {
		rows = append(rows,
			openNullRow{interval + " properly includes " + point, want},
			openNullRow{point + " properly included in " + interval, want},
			openNullRow{point + " properly during " + interval, want})
	}
	add("Interval(1, null)", "2", "null")
	add("Interval[1, null)", "1", "null")
	add("Interval[1, null)", "0", "false")
	add("Interval[1, null)", "5", "null")
	add("Interval(null, 5]", "5", "null")
	add("Interval(null, 5]", "3", "null")
	add("Interval(null, 5]", "7", "false")
	add("Interval(null, 5)", "4", "null")
	add("Interval[@2020-01-10, null)", "@9999-12-31", "null")
	add("Interval[1, 2]", "1", "true")    // control
	add("Interval(1, 5]", "2", "true")    // control: the starting point
	add("Interval[1, null]", "5", "true") // control: the closed null
	return rows
}

// openNullPrecisionRows are the phrases that name a precision: the same rule,
// comparing at the precision (plan 036, scope 4).
func openNullPrecisionRows() []openNullRow {
	const (
		from = "Interval[@2020-01-10T10:00:00.000Z, null)"
		to   = "Interval(null, @2020-01-10T10:00:00.000Z]"
	)
	var rows []openNullRow
	add := func(interval, unit, point, want string) {
		rows = append(rows,
			openNullRow{interval + " contains " + unit + " of " + point, want},
			openNullRow{point + " in " + unit + " of " + interval, want},
			openNullRow{point + " during " + unit + " of " + interval, want},
			openNullRow{interval + " includes " + unit + " of " + point, want})
	}
	add(from, "day", "@2020-01-10T10:00:00.000Z", "true")
	add(from, "day", "@2020-01-10T09:00:00.000Z", "true") // an earlier hour of the same day
	add(from, "day", "@2020-01-11T10:00:00.000Z", "null")
	add(from, "day", "@2020-01-09T10:00:00.000Z", "false")
	// 23:00 at -05:00 is the next day as an instant: at the day it is read as
	// written, the 10th (CQL 1.5.3, Same As: offsets are normalized "only when
	// the comparison precision is hours, minutes, seconds, or milliseconds"), and
	// at the hour it is past 10:00Z. 01:00 at +05:00 is the other way round.
	add(from, "day", "@2020-01-10T23:00:00.000-05:00", "true")
	add(to, "day", "@2020-01-10T23:00:00.000-05:00", "true")
	add(from, "hour", "@2020-01-10T23:00:00.000-05:00", "null")
	add(to, "hour", "@2020-01-10T23:00:00.000-05:00", "false")
	add(from, "day", "@2020-01-11T01:00:00.000+05:00", "null")
	add(to, "day", "@2020-01-11T01:00:00.000+05:00", "false")
	add(from, "hour", "@2020-01-11T01:00:00.000+05:00", "null")
	add(to, "day", "@2020-01-10T09:00:00.000Z", "true")
	add(to, "day", "@2020-01-10T11:00:00.000Z", "true")
	add(to, "day", "@2020-01-09T10:00:00.000Z", "null")
	add(from, "month", "@2020-01-01T10:00:00.000Z", "true")
	add(from, "month", "@2020-02-01T10:00:00.000Z", "null")
	add(to, "millisecond", "@2020-01-10T10:00:00.000Z", "true")
	add(to, "millisecond", "@2020-01-10T10:00:00.001Z", "false")

	inside := "Interval[@2020-01-10T10:00:00.000Z, @2020-01-10T10:00:00.000Z]"
	for _, r := range [][3]string{
		{from, inside, "true"},
		{to, inside, "true"},
		{from, "Interval[@2020-01-11T10:00:00.000Z, @2020-01-11T10:00:00.000Z]", "null"},
		{from, "Interval[@2020-01-09T10:00:00.000Z, @2020-01-11T10:00:00.000Z]", "false"},
		{"Interval[@2020-01-01T00:00:00.000Z, @2020-01-31T00:00:00.000Z]", from, "null"},
		{"Interval[@2020-01-01T00:00:00.000Z, @2020-01-09T00:00:00.000Z]", from, "false"},
	} {
		rows = append(rows,
			openNullRow{r[0] + " includes day of " + r[1], r[2]},
			openNullRow{r[1] + " included in day of " + r[0], r[2]},
			openNullRow{r[1] + " during day of " + r[0], r[2]})
	}
	rows = append(rows,
		openNullRow{from + " properly includes day of " + inside, "null"},
		openNullRow{inside + " properly includes day of " + from, "false"},
		openNullRow{from + " properly includes day of @2020-01-09T10:00:00.000Z", "false"},
		openNullRow{from + " properly includes day of @2020-01-11T10:00:00.000Z", "null"})
	return append(append(rows, openNullExtremeRows()...), openNullLimitIsNotADateRows()...)
}

// openNullLimitIsNotADateRows: the minimum and the maximum of the type are the
// limit of an unknown point, not a date written at an offset: no concrete point
// is the same or before it for sure (CQL 1.5.3, ELM, Interval, "the minimum
// value for the point type"; Appendix B, Same Or Before). At +05:30 and hour
// precision the two known bounds share their hour, and a date at UTC would be
// read as half an hour off.
func openNullLimitIsNotADateRows() []openNullRow {
	const (
		a = "@0001-01-01T00:40:00.000Z"
		b = "@0001-01-01T02:00:00.000+01:00"
		c = "@9999-12-31T22:00:00.000-01:00"
		d = "@9999-12-31T23:20:00.000Z"
	)
	return []openNullRow{
		{"Interval[" + a + ", " + b + "] includes hour of Interval(null, " + b + "]", "null"},
		{"Interval(null, " + b + "] properly includes hour of Interval[" + a + ", " + b + "]", "null"},
		{"Interval[" + c + ", " + d + "] includes hour of Interval[" + c + ", null)", "null"},
		{"Interval[" + c + ", null) properly includes hour of Interval[" + c + ", " + d + "]", "null"},
	}
}

// openNullExtremeRows: a closed null is the extreme of the type, and an unknown
// point lies between the extreme and the known bound (CQL 1.5.3, ELM, Interval:
// "an uncertainty from the minimum value for the point type to the high
// boundary (inclusive)"), so nothing goes past it, at a precision as without.
func openNullExtremeRows() []openNullRow {
	var rows []openNullRow
	for _, of := range []struct {
		b     string
		units []string
	}{
		{"@2020-01-10", []string{"year", "month", "day"}},
		{"@2020-01-10T10:00:00.000Z", []string{"year", "month", "day", "hour", "minute", "second", "millisecond"}},
		{"@T10:00:00.000", []string{"hour", "minute", "second", "millisecond"}},
		// A DateTime without an offset.
		{"@2020-01-10T10:00:00.000", []string{"day", "millisecond"}},
	} {
		for _, side := range []struct{ closed, open string }{
			{"Interval[null, " + of.b + "]", "Interval(null, " + of.b + "]"},
			{"Interval[" + of.b + ", null]", "Interval[" + of.b + ", null)"},
		} {
			for _, u := range of.units {
				rows = append(rows,
					openNullRow{side.closed + " includes " + u + " of " + side.open, "true"},
					openNullRow{side.open + " included in " + u + " of " + side.closed, "true"},
					openNullRow{side.open + " during " + u + " of " + side.closed, "true"},
					// Two unknown points, and one that may be the extreme.
					openNullRow{side.open + " includes " + u + " of " + side.open, "null"},
					openNullRow{side.closed + " properly includes " + u + " of " + side.open, "null"},
					openNullRow{side.open + " properly includes " + u + " of " + side.closed, "false"})
			}
		}
	}
	return rows
}

// openNullExceptRows: except asks includes, so where it is not known whether
// anything is left the answer is null (D2 of the plan; CQL 1.5.3, Except).
func openNullExceptRows() []openNullRow {
	return []openNullRow{
		// Disjoint: the first argument is kept.
		{"Interval(5, null) except Interval[5, 5]", "= Interval(5, null)"},
		{"Interval[5, null) except Interval[1, 4]", "= Interval[5, null)"},
		// Covered whatever the unknown end is.
		{"Interval[1, 1] except Interval[1, null)", "null"},
		// Possibly empty.
		{"Interval(null, 8] except Interval[8, 8]", "null"},
		{"Interval[1, 5] except Interval[1, null)", "null"},
		{"Interval[5, null) except Interval[1, 5]", "null"},
		{"Interval(null, 8] except Interval[4, 9]", "null"},
		// Split in two.
		{"Interval(null, 8] except Interval[2, 5]", "null"},
	}
}

// openNullTransitiveRows are the other ways into the same comparisons (plan 036,
// scope 6, 7, 8 and 10), and controls that do not go through them.
func openNullTransitiveRows() []openNullRow {
	const u = "(months between @2020-01 and @2020-04-10)" // the uncertainty [2, 3]
	rows := []openNullRow{
		// An uncertainty is a point.
		{u + " in Interval[1, null)", "null"},
		{u + " in Interval[2, null)", "null"},
		{u + " during Interval[1, null)", "null"},
		{"Interval[1, null) contains " + u, "null"},
		{"Interval[1, null) includes " + u, "null"},
		{u + " properly included in Interval[1, null)", "null"},
		{u + " in Interval[1, 9]", "true"},
		{u + " in Interval[1, null]", "true"},
		{u + " in Interval(null, 9]", "null"},
		{u + " in Interval(null, 3]", "null"},
		{u + " in Interval(null, 1]", "false"},
		{u + " in Interval[4, null)", "false"},

		// starts during and ends during with an unknown point.
		{"Interval(null, 5] starts during Interval[1, 9]", "null"},
		{"Interval[1, null) ends during Interval[1, 9]", "null"},
		{"Interval[1, null) starts during Interval[1, 9]", "true"},
		{"Interval(null, 5] ends during Interval(null, 9]", "null"},
		{"Interval(null, 5] starts during Interval(null, 9]", "null"},
		{"Interval(null, @2020-01-05] starts during day of Interval[@2020-01-01, @2020-01-09]", "null"},
		{"Interval[@2020-01-05, null) ends during day of Interval[@2020-01-01, @2020-01-09]", "null"},

		// properly reaches the point of starts and ends during.
		{"Interval[5, 6] starts properly during Interval[5, 9]", "true"},
		{"Interval[5, 6] starts properly during Interval[4, 9]", "true"},
		{"Interval[5, 9] ends properly during Interval[4, 9]", "true"},
		{"Interval[5, 8] ends properly during Interval[4, 9]", "true"},
		{"Interval[5, 6] starts during Interval[5, 9]", "true"},
		{"Interval[5, 6] starts properly during Interval[5, null)", "null"},
		{"Interval[5, 6] starts properly during Interval[1, null)", "null"},
		{"Interval[@2020-01-10, @2020-01-10] starts properly during day of Interval[@2020-01-10, null)", "null"},
		{"Interval[@2020-01-10, @2020-01-10] ends properly during day of Interval(null, @2020-01-10]", "null"},
		{"Interval[@2020-01-10, @2020-01-10] starts properly during day of Interval[@2020-01-10, @2020-01-20]", "true"},
		{"Interval[@2020-01-11, @2020-01-11] starts properly during day of Interval[@2020-01-10, null)", "null"},

		// within and between (plan 036, scope 8).
		{"Interval[@2020-01-02, null) within 1 day of @2020-01-02", "null"},
		{"Interval(null, @2020-01-02] within 1 day of @2020-01-02", "null"},
		{"Interval[@2020-01-02, @2020-01-03] within 1 day of @2020-01-02", "true"},
		{"@2020-01 between @2020-01-10 and @2019", "false"},
		{"@2020-01 between @2020-01-10 and @2019-12-31", "false"},
		{"@2020-01-05 between @2020-01 and @2020-01-04", "false"},
		{"5 between 1 and 9", "true"},
		{"0 between 1 and 9", "false"},
		{"@2020-01-05 between @2020-01 and @2020-02", "null"},

		// Lists, distinct, sort and the set operators of intervals do not change.
		{"Count(distinct {Interval[1, null), Interval[1, null)})", "1"},
		{"Interval[1, null) in {Interval[1, null)}", "true"},
		{"{Interval[1, null)} contains Interval[1, null)", "true"},
		{"({Interval[2, 3], Interval[1, null)}) I return all start of I sort asc", "= {1, 2}"},
		{"Interval[1, 5] intersect Interval[1, null)", "= Interval[1, null)"},
		{"Interval[1, 5] union Interval[3, null)", "= Interval[1, null)"},
		{"collapse {Interval[1, 5], Interval[3, null)}", "= {Interval[1, null)}"},
	}
	return rows
}

func openNullRows() []openNullRow {
	var rows []openNullRow
	for _, part := range [][]openNullRow{
		openNullPointRows(), openNullLimitRows(), openNullInclusionRows(), openNullProperlyPointRows(),
		openNullPrecisionRows(), openNullExceptRows(), openNullTransitiveRows(),
	} {
		rows = append(rows, part...)
	}
	return rows
}

// TestOpenNullByHand holds every row at both offsets.
func TestOpenNullByHand(t *testing.T) {
	for _, r := range openNullRows() {
		if r.want == "error" {
			if got := openBoundsAt(t, minus0300, r.expr); !strings.HasPrefix(got, "error: ") {
				t.Errorf("%s = %s, want an error", r.expr, got)
			}
			continue
		}
		expectOpenBounds(t, r.expr, r.want)
	}
}

// openNullELMPhrase reports whether a row is one of the phrases the ELM round
// trip keeps: in, contains, includes and included in, without properly and
// without a boundary word (ProperIn and ProperContains are backlog 1c75).
func openNullELMPhrase(expr string) bool {
	for _, other := range []string{" properly ", " starts ", " ends ", " within ", " between ", " except ", "collapse"} {
		if strings.Contains(expr, other) {
			return false
		}
	}
	for _, phrase := range []string{" in ", " contains ", " includes "} {
		if strings.Contains(expr, phrase) {
			return true
		}
	}
	return false
}

// TestOpenNullThroughImportedELM holds the same rows when the library is the ELM
// the compiler writes and the importer reads back, which has to keep the
// precision of In and Contains.
func TestOpenNullThroughImportedELM(t *testing.T) {
	asked := 0
	for _, r := range openNullRows() {
		if r.want == "error" || strings.HasPrefix(r.want, "= ") || !openNullELMPhrase(r.expr) {
			continue
		}
		asked++
		for _, offset := range []int{minus0300, plus0530} {
			if got := millisAt(t, offset, r.expr, true); got != r.want {
				t.Errorf("at %+ds through ELM: %s = %s, want %s", offset, r.expr, got, r.want)
			}
		}
	}
	if asked < 500 {
		t.Fatalf("only %d rows went through ELM", asked)
	}
}

// TestOpenNullPhrasesAgree: the spellings of one operator give one answer (CQL
// 1.5.3, Contains, In, Includes, Included In), whatever it is.
func TestOpenNullPhrasesAgree(t *testing.T) {
	intervals := []string{
		"Interval[3, null)", "Interval(3, null)", "Interval(null, 6]", "Interval(null, 6)",
		"Interval[3, null]", "Interval[null, 6]", "Interval[3, 6]", "Interval(3, 6)",
		"Interval(null, 6.0)", "Interval(3.0, null)",
	}
	same := func(a, b string) {
		t.Helper()
		x, y := openBoundsAt(t, minus0300, a), openBoundsAt(t, minus0300, b)
		if x != y || strings.HasPrefix(x, "error: ") {
			t.Errorf("%s = %s, %s = %s", a, x, b, y)
		}
	}
	for _, i := range intervals {
		for p := 1; p <= 8; p++ {
			point := fmt.Sprint(p)
			same(i+" contains "+point, point+" in "+i)
			same(i+" includes "+point, i+" includes Interval["+point+", "+point+"]")
		}
		for _, j := range intervals {
			same(i+" includes "+j, j+" included in "+i)
		}
	}
}

// The oracle: Integer points from 0 to 9 and written bounds from 3 to 6. Each
// open null is replaced by every included effective endpoint of the domain,
// empty intervals are dropped (Author's Guide, Interval Values, calls them
// invalid), each complete interval is a set of points, and the question is
// answered with set operations: true if every completion is true, false if every
// one is false, null otherwise. No Start, End or bound comparison. The domain
// can be cut off because the written bounds leave three points on each side; the
// real extremes of the type are in the hand table. That `(null, 1)` holds 0 is
// the reading the plan takes, an assumption of the oracle and not something it
// shows. A closed null is the minimum or the maximum, here 0 and 9.
type openNullOracle struct {
	expr string
	// sets are the completions, each a bit mask of the points it holds.
	sets []uint16
}

func openNullOracleIntervals() []openNullOracle {
	span := func(first, last int) uint16 {
		var set uint16
		for p := first; p <= last; p++ {
			set |= 1 << p
		}
		return set
	}
	var out []openNullOracle
	add := func(expr string, sets ...uint16) {
		var held []uint16
		for _, s := range sets {
			if s != 0 {
				held = append(held, s)
			}
		}
		if len(held) > 0 {
			out = append(out, openNullOracle{expr, held})
		}
	}
	for a := 3; a <= 6; a++ {
		for b := a; b <= 6; b++ {
			add(fmt.Sprintf("Interval[%d, %d]", a, b), span(a, b))
			add(fmt.Sprintf("Interval[%d, %d)", a, b), span(a, b-1))
			add(fmt.Sprintf("Interval(%d, %d]", a, b), span(a+1, b))
			add(fmt.Sprintf("Interval(%d, %d)", a, b), span(a+1, b-1))
		}
	}
	for v := 3; v <= 6; v++ {
		var up, upOpen, down, downOpen []uint16
		for e := 0; e <= 9; e++ {
			up = append(up, span(v, e))
			upOpen = append(upOpen, span(v+1, e))
			down = append(down, span(e, v))
			downOpen = append(downOpen, span(e, v-1))
		}
		add(fmt.Sprintf("Interval[%d, null)", v), up...)
		add(fmt.Sprintf("Interval(%d, null)", v), upOpen...)
		add(fmt.Sprintf("Interval(null, %d]", v), down...)
		add(fmt.Sprintf("Interval(null, %d)", v), downOpen...)
		add(fmt.Sprintf("Interval[%d, null]", v), span(v, 9))
		add(fmt.Sprintf("Interval(%d, null]", v), span(v+1, 9))
		add(fmt.Sprintf("Interval[null, %d]", v), span(0, v))
		add(fmt.Sprintf("Interval[null, %d)", v), span(0, v-1))
	}
	return out
}

func openNullVerdict(holds, fails bool) string {
	switch {
	case holds && !fails:
		return "true"
	case fails && !holds:
		return "false"
	}
	return "null"
}

// TestOpenNullIsItsEnumeration asks contains, includes and properly includes of
// every interval and pair of the oracle. properly includes of a point is left
// out: as sets `(3, null)` and `[4, null)` are the same, and the reading taken
// tells them apart, so it is in the hand table.
func TestOpenNullIsItsEnumeration(t *testing.T) {
	parallelUnlessRewriting(t)
	intervals := openNullOracleIntervals()
	var exprs, want []string
	ask := func(expr string, holds, fails bool) {
		exprs = append(exprs, expr)
		want = append(want, openNullVerdict(holds, fails))
	}
	for _, a := range intervals {
		for p := 1; p <= 8; p++ {
			var holds, fails bool
			for _, s := range a.sets {
				if s&(1<<p) != 0 {
					holds = true
				} else {
					fails = true
				}
			}
			ask(fmt.Sprintf("%s contains %d", a.expr, p), holds, fails)
		}
		for _, b := range intervals {
			var holds, fails, proper, improper bool
			for _, x := range a.sets {
				for _, y := range b.sets {
					included := y&^x == 0
					holds, fails = holds || included, fails || !included
					strict := included && x != y
					proper, improper = proper || strict, improper || !strict
				}
			}
			ask(a.expr+" includes "+b.expr, holds, fails)
			ask(a.expr+" properly includes "+b.expr, proper, improper)
		}
	}

	const chunk = 500
	wrong := 0
	for from := 0; from < len(exprs); from += chunk {
		to := min(from+chunk, len(exprs))
		var src strings.Builder
		src.WriteString("library P\n")
		for i := from; i < to; i++ {
			fmt.Fprintf(&src, "define D%d: %s\n", i, exprs[i])
		}
		got, err := NewEngine().EvaluateLibrary(context.Background(), src.String(), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := from; i < to; i++ {
			if answer := answerText(got[fmt.Sprintf("D%d", i)]); answer != want[i] {
				wrong++
				if wrong <= 20 {
					t.Errorf("%s = %s, the enumeration gives %s", exprs[i], answer, want[i])
				}
			}
		}
	}
	if wrong > 0 {
		t.Errorf("%d of %d cases differ from the enumeration", wrong, len(exprs))
	}
	t.Logf("%d intervals, %d cases", len(intervals), len(exprs))
}

// openNullProvider returns one resource of the type it holds.
type openNullProvider struct{ body string }

func (p openNullProvider) Retrieve(context.Context, eval.RetrieveRequest) ([]json.RawMessage, error) {
	return []json.RawMessage{json.RawMessage(p.body)}, nil
}

// TestOpenNullFromFHIR: what FHIRHelpers makes of real data. ToInterval of a
// Period with no start is `Interval(null, end]`, and of one with no end
// `[start, null]`; a Range is closed on both sides.
func TestOpenNullFromFHIR(t *testing.T) {
	const encounter = `library P version '1.0'
using FHIR version '4.0.1'
include FHIRHelpers version '4.0.1' called FH
define X: `
	const condition = encounter
	period := func(body string) string {
		return `{"resourceType":"Encounter","id":"e"` + body + `}`
	}
	noStart := period(`,"period":{"end":"2020-03-05"}`)
	noEnd := period(`,"period":{"start":"2020-03-01"}`)
	empty := period(`,"period":{}`)
	onset := func(body string) string { return `{"resourceType":"Condition","id":"c",` + body + `}` }
	rng := onset(`"onsetRange":{"low":{"value":2,"unit":"mg","system":"http://unitsofmeasure.org","code":"mg"}}`)
	age := func(n int) string {
		return onset(fmt.Sprintf(`"onsetAge":{"value":%d,"unit":"mg","system":"http://unitsofmeasure.org","code":"mg"}`, n))
	}
	both := onset(`"onsetRange":{"low":{"value":2,"unit":"mg","system":"http://unitsofmeasure.org","code":"mg"},` +
		`"high":{"value":4,"unit":"mg","system":"http://unitsofmeasure.org","code":"mg"}}`)

	const (
		p        = "First([Encounter]).period"
		quantity = "(First([Condition]).onset as FHIR.Quantity)"
		ranged   = "(First([Condition]).onset as FHIR.Range)"
	)
	for _, tt := range []struct{ body, src, expr, want string }{
		{noStart, encounter, "@2019-01-01 during " + p, "null"},
		{noStart, encounter, "@2020-03-05 during " + p, "true"},
		{noStart, encounter, "@2020-04-01 during " + p, "false"},
		{noStart, encounter, p + " contains @2019-01-01", "null"},
		{noStart, encounter, "Interval[@2019-01-01, @2020-12-31] includes " + p, "null"},
		// The known end is already past the end of 2019.
		{noStart, encounter, p + " included in Interval[@2019-01-01, @2019-12-31]", "false"},
		{noStart, encounter, p + " included in Interval[@2019-01-01, @2020-12-31]", "null"},
		{noStart, encounter, p + " starts during Interval[@2019-01-01, @2020-12-31]", "null"},
		{noEnd, encounter, "@2030-01-01 during " + p, "true"},
		{noEnd, encounter, "@2019-01-01 during " + p, "false"},
		{empty, encounter, "@2019-01-01 during " + p, "null"},
		// A Range with no high is closed with a null: the maximum, unchanged.
		{rng, condition, "(First([Condition]).onset as FHIR.Range) contains 100 'mg'", "true"},
		{rng, condition, "(First([Condition]).onset as FHIR.Range) contains 1 'mg'", "false"},
		// A choice element, by the branch it holds, which the author casts.
		{age(5), condition, quantity + " in Interval[1 'mg', null)", "null"},
		{age(1), condition, quantity + " in Interval[1 'mg', null)", "true"},
		{age(0), condition, quantity + " in Interval[1 'mg', null)", "false"},
		{both, condition, ranged + " during Interval[1 'mg', null)", "null"},
		{both, condition, ranged + " during Interval[3 'mg', null)", "false"},
	} {
		engine := NewEngine(WithDataProvider(openNullProvider{tt.body}))
		v, err := engine.EvaluateExpression(context.Background(), tt.src+tt.expr+"\n", "X", nil, nil)
		if err != nil {
			t.Errorf("%s over %s: %v", tt.expr, tt.body, err)
			continue
		}
		if got := answerText(v); got != tt.want {
			t.Errorf("%s over %s = %s, want %s", tt.expr, tt.body, got, tt.want)
		}
	}
}
