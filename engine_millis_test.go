package cql

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofhir/cql/compiler"
	"github.com/gofhir/cql/elm"
	"github.com/gofhir/cql/eval"
)

// Plan 032 (docs/plans/032-seconds-against-milliseconds.md): without a stated
// precision, seconds and milliseconds are one precision, a Decimal, and an absent
// millisecond is .0.
//
// CQL 1.5.3, Author's Guide, "Comparing Dates and Times"
// (https://cql.hl7.org/N1A/02-authorsguide.html): "Date and time comparisons are
// performed by comparing the values at each precision, beginning with years, and
// proceeding to the finest precision specified in either input, with seconds and
// milliseconds treated as a single precision using a Decimal." And of the
// operators with a precision: "If no precision is specified, these operators are
// synonyms for the symbolic comparison operators, and the comparisons are
// performed in the same way (...with seconds and milliseconds treated as a single
// precision using a decimal). If a precision is specified, the comparison is
// performed beginning with years and proceeding to the specified level of
// precision."
//
// CQL 1.5.3, Appendix B (https://cql.hl7.org/N1A/09-b-cqlreference.html), Equal,
// Less, Less Or Equal, Greater and Greater Or Equal: "for the purposes of
// comparison, seconds and milliseconds are combined as a single precision using a
// decimal"; the definition of DateTime and Time: "When milliseconds are null,
// they are combined as .0". Equivalent: "With the exception of null behavior and
// the semantics for specific types defined below, equivalence is the same as
// equality."
//
// The expected values come from that text, never from running the engine. A row
// that is a control (control: true) is one the engine already answered as the
// text says and has to keep answering so; the others were wrong before the plan.

// millisRow is an expression and the answer the text gives. want is "true",
// "false", "null", or "= X" for a list or an interval that `expr = (X)` has to
// hold true. want530 is the answer at +05:30 where it differs from -03:00 (a
// DateTime written without an offset is at the offset of the evaluation).
type millisRow struct {
	expr, want, want530 string
	control             bool
	spec                string
	// deferred is a row where this engine does not answer as the text does, for
	// a reason that is not this plan's (see millisDeferredUnion). The row stays in
	// the area `millis`, where its divergence is an own defect with the answer the
	// text gives, and the hand tests do not hold the engine to it.
	deferred string
	// handOnly is a row the area `millis` does not hold: the answer is a list of
	// DateTimes with offsets, which the references print another way (the offset
	// of the evaluation for none, or none at all) and this engine keeps as written.
	handOnly bool
}

const (
	specGuide  = "Author's Guide, Comparing Dates and Times"
	specEqual  = "Appendix B, Equal"
	specLess   = "Appendix B, Less"
	specEquiv  = "Appendix B, Equivalent"
	specSame   = "Author's Guide, same as without precision is a synonym of ="
	specSecond = "Author's Guide, with a precision the comparison stops there"
	specMilli  = "suite control: a value without milliseconds has none at millisecond precision"
	specIncl   = "Appendix B, Includes, over Start and End"
	specMeets  = "Appendix B, Meets"
	specOver   = "Appendix B, Overlaps"
	specStart  = "Appendix B, Starts and Ends"
	specInt    = "Appendix B, Equal for intervals"
	specSucc   = "Appendix B, Successor: one step of the precision written"
)

// millisFamilies are a value written to the second, the same instant written to
// the millisecond, and a later one. The offsets differ in the last two, where the
// same instant is written in two zones.
var millisFamilies = []struct {
	name, sec, same, later string
}{
	{"Time", "@T10:30:00", "@T10:30:00.000", "@T10:30:00.500"},
	{"DateTime", "@2020-01-01T10:30:00", "@2020-01-01T10:30:00.000", "@2020-01-01T10:30:00.500"},
	{"DateTime with offset", "@2020-01-01T10:30:00-03:00", "@2020-01-01T13:30:00.000Z", "@2020-01-01T13:30:00.500Z"},
	{"DateTime with fractional offset", "@2020-01-01T10:30:00+05:30", "@2020-01-01T05:00:00.000Z", "@2020-01-01T05:00:00.500Z"},
	{"DateTime with offsets on both", "@2020-01-01T10:30:00-03:00", "@2020-01-01T15:30:00.000+02:00", "@2020-01-01T15:30:00.500+02:00"},
}

// millisScalarRows are the comparison operators between a value written to the
// second and one to the millisecond, one family at a time.
func millisScalarRows() []millisRow {
	var rows []millisRow
	for _, f := range millisFamilies {
		a, s, l := f.sec, f.same, f.later
		add := func(expr, want, spec string) {
			// `~` and `!~` already answered by the equality of the values (Equivalent
			// is "the same as equality" apart from null), and keep doing so.
			control := strings.Contains(expr, " ~ ") || strings.Contains(expr, " !~ ")
			rows = append(rows, millisRow{expr: expr, want: want, control: control, spec: f.name + ": " + spec})
		}
		for _, o := range []struct{ op, want string }{
			{"=", "false"}, {"!=", "true"}, {"<", "true"}, {"<=", "true"}, {">", "false"}, {">=", "false"},
			{"~", "false"}, {"!~", "true"}, {"same as", "false"}, {"same or before", "true"}, {"same or after", "false"},
			{"before", "true"}, {"after", "false"},
		} {
			spec := specLess
			switch o.op {
			case "=", "!=":
				spec = specEqual
			case "~", "!~":
				spec = specEquiv
			case "same as", "same or before", "same or after", "before", "after":
				spec = specSame
			}
			add(a+" "+o.op+" "+l, o.want, spec+": 10:30:00 is before 10:30:00.500")
		}
		for _, o := range []struct{ op, want string }{
			{"=", "true"}, {"!=", "false"}, {"<", "false"}, {"<=", "true"}, {">", "false"}, {">=", "true"},
			{"~", "true"}, {"!~", "false"}, {"same as", "true"}, {"same or before", "true"}, {"same or after", "true"},
			{"before", "false"}, {"after", "false"},
		} {
			spec := specLess
			switch o.op {
			case "=", "!=":
				spec = specEqual
			case "~", "!~":
				spec = specEquiv
			case "same as", "same or before", "same or after", "before", "after":
				spec = specSame
			}
			add(a+" "+o.op+" "+s, o.want, spec+": a missing millisecond is .0")
			// And the other way round.
			add(s+" "+o.op+" "+a, o.want, spec+": a missing millisecond is .0, reversed")
		}
		add(l+" > "+a, "true", specLess)
		add(l+" >= "+a, "true", specLess)
		add(l+" < "+a, "false", specLess)
		add(l+" <= "+a, "false", specLess)
		add(l+" = "+a, "false", specEqual)
		add(l+" same or before "+a, "false", specSame)
		add(l+" same or after "+a, "true", specSame)
		add(l+" before "+a, "false", specSame)
		add(l+" after "+a, "true", specSame)
		add(a+" between "+s+" and "+l, "true", "Appendix B, Between: >= the low and <= the high")
		add(l+" between "+a+" and "+s, "false", "Appendix B, Between")
		add(a+" between "+l+" and "+l, "false", "Appendix B, Between")
		// Controls: a stated precision stops there, and a millisecond the value
		// does not write is null at millisecond precision (the suite, 1778-1829).
		for _, c := range []struct{ expr, want, spec string }{
			{a + " same second as " + l, "true", specSecond},
			{l + " same second as " + a, "true", specSecond},
			{a + " same second or before " + l, "true", specSecond},
			{a + " same second or after " + l, "true", specSecond},
			{a + " before second of " + l, "false", specSecond},
			{a + " after second of " + l, "false", specSecond},
			{a + " same millisecond as " + l, "null", specMilli},
			{l + " same millisecond as " + a, "null", specMilli},
			{a + " same millisecond as " + s, "null", specMilli},
			{a + " before millisecond of " + l, "null", specMilli},
			{a + " same millisecond or before " + l, "null", specMilli},
			// The same precision on both sides never was a question.
			{s + " < " + l, "true", specLess},
			{l + " > " + s, "true", specLess},
			{s + " = " + s, "true", specEqual},
			{a + " = " + a, "true", specEqual},
			{s + " = " + l, "false", specEqual},
			{s + " ~ " + l, "false", specEquiv},
			{s + " same as " + l, "false", specSame},
		} {
			rows = append(rows, millisRow{expr: c.expr, want: c.want, control: true, spec: f.name + ": " + c.spec})
		}
	}
	return rows
}

// millisCoarserRows are the pairs in which a value is written to a precision
// that is neither the second nor the millisecond: they stay null where the finer
// one holds what the coarser does not (Author's Guide: the finest precision
// specified in either input), and are decided where a coarser component differs.
func millisCoarserRows() []millisRow {
	var rows []millisRow
	for _, p := range []struct{ name, h, m, s, ms, next string }{
		{"Time", "@T10", "@T10:30", "@T10:30:00", "@T10:30:00.000", "@T11:00:00.000"},
		{"DateTime", "@2020-01-01T10", "@2020-01-01T10:30", "@2020-01-01T10:30:00", "@2020-01-01T10:30:00.000", "@2020-01-01T11:00:00.000"},
	} {
		for _, c := range []struct{ expr, want, spec string }{
			{p.m + " = " + p.ms, "null", "the minute against the millisecond: the second is not there to compare"},
			{p.ms + " = " + p.m, "null", "the same, reversed"},
			{p.m + " = " + p.s, "null", "the minute against the second"},
			{p.s + " = " + p.m, "null", "the same, reversed"},
			{p.h + " = " + p.ms, "null", "the hour against the millisecond"},
			{p.h + " < " + p.next, "true", "decided at the hour, 10 before 11"},
			{p.m + " < " + p.next, "true", "decided at the hour"},
			{p.next + " > " + p.m, "true", "decided at the hour, reversed"},
			{p.m + " < @" + strings.TrimPrefix(p.next, "@"), "true", "decided at the hour"},
			{p.m + " same minute as " + p.ms, "true", "a stated precision stops there"},
			// The family of `same as`, which reads the components of the two values
			// and not their order: the minute and the hour have no second.
			{p.m + " same as " + p.ms, "null", "same as to the finest precision in either input, the millisecond, which the minute has not"},
			{p.ms + " same as " + p.m, "null", "the same, reversed"},
			{p.m + " same as " + p.s, "null", "the minute has no second"},
			{p.m + " before " + p.ms, "null", "before to the finest precision in either input"},
			{p.ms + " after " + p.m, "null", "the same, reversed"},
			{p.m + " same or before " + p.s, "null", "the minute has no second"},
			{p.s + " same or after " + p.m, "null", "the same, reversed"},
			{p.h + " before " + p.next, "true", "decided at the hour: 10 is before 11"},
			{p.m + " same second as " + p.ms, "null", "the minute has no second"},
		} {
			rows = append(rows, millisRow{expr: c.expr, want: c.want, control: true, spec: p.name + ": " + c.spec})
		}
	}
	return rows
}

// millisSuiteRows are the three tests of the official suite that the text
// contradicts, and the controls of the suite around them
// (conformance/testdata/CqlIntervalOperatorsTest.xml).
func millisSuiteRows() []millisRow {
	return []millisRow{
		// TimeProperContainsNull (:1778): 12:00:00 is before the starting point
		// 12:00:00.001, so the interval does not include it. The suite says null.
		{expr: "Interval[@T12:00:00.001, @T21:59:59.999] properly includes @T12:00:00", want: "false", spec: "TimeProperContainsNull: " + specGuide},
		// TimeProperInNull (:1811).
		{expr: "@T12:00:00 properly included in Interval[@T12:00:00.001, @T21:59:59.999]", want: "false", spec: "TimeProperInNull: " + specGuide},
		// DateTimeIncludedInNull (:931): the same instant, written two ways.
		{expr: "Interval [@2017-09-01T00:00:00, @2017-09-01T00:00:00] included in Interval [@2017-09-01T00:00:00.000, @2017-12-30T23:59:59.999]", want: "true", spec: "DateTimeIncludedInNull: " + specGuide},
		// The controls of the suite, with a stated precision, hold.
		{expr: "Interval [@2017-09-01T00:00:00, @2017-09-01T00:00:00] included in day of Interval [@2017-09-01T00:00:00.000, @2017-12-30T23:59:59.999]", want: "true", control: true, spec: "DateTimeIncludedInPrecisionTrue"},
		{expr: "Interval [@2017-09-01T00:00:00, @2017-09-01T00:00:00] included in millisecond of Interval [@2017-09-01T00:00:00.000, @2017-12-30T23:59:59.999]", want: "null", control: true, spec: "DateTimeIncludedInPrecisionNull"},
		{expr: "Interval [@2017-09-01T00:00:00, @2017-09-01T00:00:00] included in second of Interval [@2017-09-01T00:00:00.000, @2017-12-30T23:59:59.999]", want: "true", control: true, spec: specSecond},
		{expr: "Interval[@T12:00:00.000, @T21:59:59.999] properly includes second of @T12:00:01", want: "true", control: true, spec: "TimeProperContainsPrecisionTrue"},
		{expr: "Interval[@T12:00:00.001, @T21:59:59.999] properly includes second of @T12:00:00", want: "false", control: true, spec: "TimeProperContainsPrecisionFalse"},
		{expr: "Interval[@T12:00:00.001, @T21:59:59.999] properly includes millisecond of @T12:00:00", want: "null", control: true, spec: "TimeProperContainsPrecisionNull"},
		{expr: "@T12:00:01 properly included in second of Interval[@T12:00:00.000, @T21:59:59.999]", want: "true", control: true, spec: "TimeProperInPrecisionTrue"},
		{expr: "@T12:00:00 properly included in second of Interval[@T12:00:00.001, @T21:59:59.999]", want: "false", control: true, spec: "TimeProperInPrecisionFalse"},
		{expr: "@T12:00:00 properly included in millisecond of Interval[@T12:00:00.001, @T21:59:59.999]", want: "null", control: true, spec: "TimeProperInPrecisionNull"},
		// And the ones around them that were already right.
		{expr: "Interval[@T12:00:00.000, @T21:59:59.999] properly includes @T12:00:00.000", want: "false", control: true, spec: "TimeProperContainsFalse"},
		{expr: "@T12:00:00.001 properly included in Interval[@T12:00:00.000, @T21:59:59.999]", want: "true", control: true, spec: "TimeProperInTrue"},
		// The same pairs with the value the other way round, no longer null.
		{expr: "Interval[@T12:00:00.000, @T21:59:59.999] properly includes @T12:00:00", want: "false", spec: specGuide + ": the point is the starting point, and a properly includes needs more"},
		{expr: "Interval[@T11:59:59.999, @T21:59:59.999] properly includes @T12:00:00", want: "true", control: true, spec: specGuide + ": decided at the second"},
		{expr: "@T12:00:00 properly included in Interval[@T11:59:59.999, @T21:59:59.999]", want: "true", control: true, spec: specGuide + ": decided at the second"},
	}
}

// millisDeferredUnion says why a `union` row is deferred.
const millisDeferredUnion = "union joins two intervals that overlap or meet through intervalEndMeetsStart, the " +
	"reading of the ending and the starting points that `meets` had before the amplification of plan 032, and answers " +
	"null for two intervals that meet at bounds of two precisions; the text gives their union"

// millisIntervalRows are the interval operators over bounds written to the
// second and to the millisecond. prefix is "@T" for a Time or "@2020-01-01T" for
// a DateTime without an offset.
func millisIntervalRows() []millisRow {
	var rows []millisRow
	for _, p := range []struct{ name, h, z string }{{"Time", "@T", ""}, {"DateTime", "@2020-01-01T", "-03:00"}} {
		t := func(s string) string { return p.h + s }
		// tz is a point of the results of expand and collapse, which a DateTime
		// writes with its offset: the references write the evaluation's offset on a
		// result that has none, which is the same instant and another text.
		tz := func(s string) string { return p.h + s + p.z }
		add := func(expr, want string, control bool, spec string) {
			printed := p.z != "" && (strings.HasPrefix(expr, "expand") || strings.HasPrefix(expr, "collapse"))
			rows = append(rows, millisRow{expr: expr, want: want, control: control, spec: p.name + ": " + spec, handOnly: printed})
		}
		sec := "Interval[" + t("10:00:00") + ", " + t("11:00:00") + "]"
		ms := "Interval[" + t("10:00:00.000") + ", " + t("11:00:00.000") + "]"
		later := "Interval[" + t("10:00:00.500") + ", " + t("11:00:00.500") + "]"
		wider := "Interval[" + t("10:00:00") + ", " + t("11:00:00.500") + "]"
		// Includes, included in, during: the starting and the ending points.
		add(sec+" includes "+ms, "true", false, specIncl)
		add(ms+" includes "+sec, "true", false, specIncl)
		add(sec+" included in "+ms, "true", false, specIncl)
		add(sec+" during "+ms, "true", false, specIncl)
		add(wider+" includes "+ms, "true", false, specIncl)
		add(ms+" included in "+wider, "true", false, specIncl)
		add(wider+" includes "+later, "true", false, specIncl+": 10:00:00 <= .500 and 11:00:00.500 >= 11:00:00.500")
		add(sec+" includes "+later, "false", false, specIncl+": 11:00:00 is before 11:00:00.500")
		add(later+" included in "+sec, "false", false, specIncl)
		add(later+" included in "+wider, "true", false, specIncl)
		// Properly: includes and not the same interval.
		add(sec+" properly includes "+ms, "false", false, "Appendix B, Properly Includes: the same interval")
		add(ms+" properly included in "+sec, "false", false, "Appendix B, Properly Included In")
		add(wider+" properly includes "+ms, "true", false, "Appendix B, Properly Includes")
		add(ms+" properly included in "+wider, "true", false, "Appendix B, Properly Included In")
		add(wider+" properly includes "+sec, "true", false, "Appendix B, Properly Includes")
		// Equality of intervals is the equality of their points.
		add(sec+" = "+ms, "true", false, specInt)
		add(ms+" = "+sec, "true", false, specInt)
		add(sec+" != "+ms, "false", false, specInt)
		add(sec+" = "+later, "false", false, specInt)
		add(sec+" != "+later, "true", false, specInt)
		add(sec+" = "+wider, "false", false, specInt)
		// Starts and ends.
		add("Interval["+t("10:00:00")+", "+t("10:30:00")+"] starts "+ms, "true", false, specStart)
		add("Interval["+t("10:00:00.000")+", "+t("10:30:00.000")+"] starts "+sec, "true", false, specStart)
		add("Interval["+t("10:00:00.500")+", "+t("10:30:00")+"] starts "+sec, "false", false, specStart+": .500 is not 0")
		add("Interval["+t("10:30:00")+", "+t("11:00:00")+"] ends "+ms, "true", false, specStart)
		add("Interval["+t("10:00:00.000")+", "+t("11:00:00.000")+"] ends "+sec, "true", false, specStart)
		add("Interval["+t("10:00:00")+", "+t("11:00:00")+"] ends Interval["+t("09:00:00")+", "+t("11:00:00.500")+"]", "false", false, specStart+": 11:00:00 is not 11:00:00.500")
		// Overlaps: the ending point of the first is at or after the starting of the second.
		add("Interval["+t("10:00:00")+", "+t("10:30:00")+"] overlaps Interval["+t("10:30:00.000")+", "+t("11:00:00")+"]", "true", false, specOver)
		add("Interval["+t("10:00:00")+", "+t("10:30:00")+"] overlaps Interval["+t("10:30:00.500")+", "+t("11:00:00")+"]", "false", false, specOver+": 10:30:00 is before 10:30:00.500")
		add("Interval["+t("10:00:00.000")+", "+t("10:30:00.500")+"] overlaps Interval["+t("10:30:00")+", "+t("11:00:00")+"]", "true", false, specOver)
		// Meets: "the ending point of the first interval is equal to the predecessor
		// of the starting point of the second, or the starting point of the first
		// interval is equal to the successor of the ending point of the second",
		// each at the precision written (Successor: "if the DateTime is specified
		// to the second, successor is equivalent to adding one second").
		add("Interval["+t("10:00:00.000")+", "+t("10:30:00.000")+"] meets Interval["+t("10:30:00.001")+", "+t("11:00:00")+"]", "true", true, specMeets+", "+specSucc+": the predecessor of 10:30:00.001 is 10:30:00.000")
		add("Interval["+t("10:30:01.000")+", "+t("11:00:00")+"] meets Interval["+t("10:00:00")+", "+t("10:30:00")+"]", "true", true, specMeets+": the starting point 10:30:01.000 is the successor of 10:30:00 at the second")
		add("Interval["+t("10:30:01.000")+", "+t("11:00:00")+"] meets after Interval["+t("10:00:00")+", "+t("10:30:00")+"]", "true", true, specMeets+", "+specSucc)
		add("Interval["+t("10:00:00")+", "+t("10:30:00")+"] meets Interval["+t("10:30:01")+", "+t("11:00:00")+"]", "true", true, specMeets+": the successor at the second")
		add("Interval["+t("10:00:00")+", "+t("10:30:00")+"] meets Interval["+t("10:30:02")+", "+t("11:00:00")+"]", "false", true, specMeets)
		add("Interval["+t("10:00:00.000")+", "+t("10:30:00.000")+"] meets Interval["+t("10:30:00.002")+", "+t("11:00:00")+"]", "false", true, specMeets)
		// Mixed precisions, where the successor and the predecessor are not inverses:
		// the predecessor of the starting point is at the precision that point writes
		// (10:30:00.001 is a millisecond, 10:30:01 a second).
		add("Interval["+t("10:00:00")+", "+t("10:30:00")+"] meets Interval["+t("10:30:01.000")+", "+t("11:00:00")+"]", "false", false, specMeets+": 10:30:00 is not 10:30:00.999, the predecessor of 10:30:01.000")
		add("Interval["+t("10:00:00")+", "+t("10:30:00")+"] meets before Interval["+t("10:30:01.000")+", "+t("11:00:00")+"]", "false", false, specMeets)
		add("Interval["+t("10:00:00")+", "+t("10:30:00")+"] meets Interval["+t("10:30:00.001")+", "+t("11:00:00")+"]", "true", false, specMeets+": 10:30:00 is 10:30:00.000, the predecessor of 10:30:00.001")
		add("Interval["+t("10:00:00.000")+", "+t("10:30:00.000")+"] meets Interval["+t("10:30:01")+", "+t("11:00:00")+"]", "true", false, specMeets+": 10:30:00.000 is 10:30:00, the predecessor of 10:30:01")
		// An open bound: the starting point is the successor, one step at the
		// precision written; the ending point, the predecessor.
		add("Interval("+t("10:00:00")+", "+t("11:00:00")+"] includes Interval["+t("10:00:01.000")+", "+t("11:00:00.000")+"]", "true", false, specIncl+", "+specSucc)
		add("Interval("+t("10:00:00")+", "+t("11:00:00")+"] includes Interval["+t("10:00:00.001")+", "+t("11:00:00")+"]", "false", true, specIncl+", "+specSucc+": the starting point is 10:00:01")
		add("Interval("+t("10:00:00.000")+", "+t("11:00:00.000")+"] includes Interval["+t("10:00:00.001")+", "+t("11:00:00")+"]", "true", false, specIncl+", "+specSucc+": the starting point is 10:00:00.001")
		add("Interval("+t("10:00:00.000")+", "+t("11:00:00.000")+"] includes Interval["+t("10:00:00.001")+", "+t("11:00:00.000")+"]", "true", true, specIncl+", "+specSucc)
		add("Interval["+t("10:00:00")+", "+t("11:00:00")+") includes Interval["+t("10:00:00")+", "+t("10:59:59.999")+"]", "false", false, specIncl+", "+specSucc+": the ending point is 10:59:59")
		add("Interval["+t("10:00:00")+", "+t("11:00:00")+") includes Interval["+t("10:00:00")+", "+t("10:59:59")+"]", "true", true, specIncl+", "+specSucc)
		add("Interval["+t("10:00:00")+", "+t("11:00:00.000")+") includes Interval["+t("10:00:00")+", "+t("10:59:59.999")+"]", "true", true, specIncl+", "+specSucc+": the ending point is 10:59:59.999")
		add("Interval["+t("10:00:00.000")+", "+t("11:00:00.000")+") includes Interval["+t("10:00:00")+", "+t("10:59:59.999")+"]", "true", false, specIncl+", "+specSucc)
		add("Interval("+t("10:00:00")+", "+t("11:00:00")+") included in Interval["+t("10:00:01.000")+", "+t("10:59:59.000")+"]", "true", false, specIncl+", "+specSucc)
		add("Interval("+t("10:00:00")+", "+t("11:00:00")+") included in Interval["+t("10:00:01.000")+", "+t("10:59:59.999")+"]", "true", false, specIncl+", "+specSucc)
		add("Interval("+t("10:00:00")+", "+t("11:00:00")+") included in Interval["+t("10:00:01.500")+", "+t("10:59:59.999")+"]", "false", false, specIncl+", "+specSucc)
		add("Interval("+t("10:00:00")+", "+t("11:00:00")+") included in Interval["+t("10:00:00.500")+", "+t("10:59:59.999")+"]", "true", false, specIncl+", "+specSucc)
		add("Interval("+t("10:00:00")+", "+t("11:00:00")+") included in second of Interval["+t("10:00:01.000")+", "+t("10:59:59.999")+"]", "true", true, specSecond)
		add("Interval("+t("10:00:00")+", "+t("11:00:00")+") included in millisecond of Interval["+t("10:00:01.000")+", "+t("10:59:59.999")+"]", "null", true, specMilli)
		// A point in an interval.
		add(t("10:30:00")+" in Interval["+t("10:30:00.000")+", "+t("10:31:00")+"]", "true", false, "Appendix B, In")
		add(t("10:30:00.500")+" in Interval["+t("10:30:00")+", "+t("10:31:00")+"]", "true", false, "Appendix B, In")
		add(t("10:31:00.500")+" in Interval["+t("10:30:00")+", "+t("10:31:00")+"]", "false", false, "Appendix B, In")
		add(t("10:31:00")+" in Interval["+t("10:30:00")+", "+t("10:31:00.500")+"]", "true", false, "Appendix B, In")
		add(t("10:29:59.999")+" in Interval["+t("10:30:00")+", "+t("10:31:00")+"]", "false", true, "Appendix B, In: decided at the second")
		add(t("10:30:00")+" in Interval["+t("10:30:00.000")+", "+t("10:31:00")+"] ", "true", false, "Appendix B, In")
		add("Interval["+t("10:30:00")+", "+t("10:31:00")+"] contains "+t("10:30:00.000"), "true", false, "Appendix B, Contains")
		add("Interval["+t("10:30:00.500")+", "+t("10:31:00")+"] contains "+t("10:30:00"), "false", false, "Appendix B, Contains")
		add("Interval["+t("10:30:00.500")+", "+t("10:31:00")+"] contains second of "+t("10:30:00"), "true", true, specSecond)
		add("Interval["+t("10:30:00.500")+", "+t("10:31:00")+"] contains millisecond of "+t("10:30:00"), "null", true, specMilli)
		// The expansion keeps the precision written: a step is a second or a millisecond.
		add("expand { Interval["+tz("10:00:00")+", "+tz("10:00:02")+"] }", "= { Interval["+tz("10:00:00")+", "+tz("10:00:00")+"], Interval["+tz("10:00:01")+", "+tz("10:00:01")+"], Interval["+tz("10:00:02")+", "+tz("10:00:02")+"] }", true, "Appendix B, Expand: one interval per step, the step of the precision written")
		add("expand { Interval["+tz("10:00:00.000")+", "+tz("10:00:00.002")+"] }", "= { Interval["+tz("10:00:00.000")+", "+tz("10:00:00.000")+"], Interval["+tz("10:00:00.001")+", "+tz("10:00:00.001")+"], Interval["+tz("10:00:00.002")+", "+tz("10:00:00.002")+"] }", true, "Appendix B, Expand")
		add("expand { Interval("+tz("10:00:00")+", "+tz("10:00:02")+"] }", "= { Interval["+tz("10:00:01")+", "+tz("10:00:01")+"], Interval["+tz("10:00:02")+", "+tz("10:00:02")+"] }", true, specSucc)
		add("expand { Interval("+tz("10:00:00.000")+", "+tz("10:00:00.002")+"] }", "= { Interval["+tz("10:00:00.001")+", "+tz("10:00:00.001")+"], Interval["+tz("10:00:00.002")+", "+tz("10:00:00.002")+"] }", true, specSucc)
		add("expand { Interval["+tz("10:00:00")+", "+tz("10:00:02")+"] } per 1 second", "= { Interval["+tz("10:00:00")+", "+tz("10:00:00")+"], Interval["+tz("10:00:01")+", "+tz("10:00:01")+"], Interval["+tz("10:00:02")+", "+tz("10:00:02")+"] }", true, "Appendix B, Expand per")
		add("expand Interval["+tz("10:00:00")+", "+tz("10:00:02")+"] per 1 second", "= { "+tz("10:00:00")+", "+tz("10:00:01")+", "+tz("10:00:02")+" }", true, "Appendix B, Expand per, interval overload")
		add("Count(expand { Interval["+tz("10:00:00")+", "+tz("10:00:02")+"] } per 1 second)", "3", true, "Appendix B, Expand per")
		// Collapse merges the intervals that the unified comparison puts in contact.
		add("collapse { Interval["+tz("10:00:00")+", "+tz("10:30:00")+"], Interval["+tz("10:15:00.000")+", "+tz("11:00:00.000")+"] }", "= { Interval["+tz("10:00:00")+", "+tz("11:00:00.000")+"] }", true, "Appendix B, Collapse")
	}
	return rows
}

// millisClock finds the times of day in a row written without a prefix.
var millisClock = regexp.MustCompile(`\d\d:\d\d(?::\d\d(?:\.\d+)?)?`)

// millisMeetsRow is one `meets` row, written once and read as a Time, a DateTime
// without an offset and a DateTime that writes its offset. a and b are intervals
// written with their bounds as bare times of day, or as null.
type millisMeetsRow struct {
	a, op, b, want string
	spec           string
	// timeWant is the answer for a Time where it differs from the DateTimes: the day of a
	// DateTime goes on after 23:59:59, and the clock of a Time stops.
	timeWant string
}

// millisMeetsFamilies are the three readings of a bare time of day.
var millisMeetsFamilies = []struct{ name, prefix, suffix string }{
	{"Time", "@T", ""},
	{"DateTime", "@2020-01-01T", ""},
	{"DateTime with offset", "@2020-01-01T", "-03:00"},
}

// millisMeetsTimeRows are the rows over times of day, each derived from the text:
//
//	A meets before B  <=>  End(A) = Predecessor(Start(B))
//	A meets after B   <=>  Start(A) = Successor(End(B))
//	A meets B         <=>  one or the other, with the `or` of three values
//
// (CQL 1.5.3, https://cql.hl7.org/N1A/09-b-cqlreference.html#meets). Start and
// End are the first and the last point the interval includes: an open bound is
// stepped inwards, a closed null is the minimum or the maximum of the point type,
// and an open null is unknown (#start and #end). The successor and the predecessor
// move one unit of the lowest precision the value writes, and are null at the
// limit of the type (#successor, #predecessor). The equality is the one of
// Equal: seconds and milliseconds are one precision, a value of a coarser
// precision gives null when everything it writes is equal.
func millisMeetsTimeRows() []millisMeetsRow {
	var rows []millisMeetsRow
	add := func(a, op, b, want, spec string) {
		rows = append(rows, millisMeetsRow{a: a, op: op, b: b, want: want, spec: spec})
	}
	// Both directions of the pairs of two precisions. before: End(A) = Predecessor(Start(B)).
	// after: Start(A) = Successor(End(B)).
	sec, sec2 := "[10:00:00, 10:30:00]", "[10:30:01, 11:00:00]"
	secMs := "[10:30:01.000, 11:00:00]"
	msUp := "[10:30:00.001, 11:00:00]"
	ms := "[10:00:00.000, 10:30:00.000]"
	secLow := "[10:00:00, 10:30:00]"
	for _, op := range []string{"meets", "meets before", "meets after"} {
		want := map[string]string{"meets": "true", "meets before": "true", "meets after": "false"}[op]
		add(sec, op, msUp, want, specMeets+": 10:30:00 is 10:30:00.000, the predecessor of 10:30:00.001; and the start 10:00:00 is not 11:00:01")
		add(ms, op, sec2, want, specMeets+": 10:30:00.000 is 10:30:00, the predecessor of 10:30:01")
		add(ms, op, msUp, want, specMeets+": the predecessor of 10:30:00.001 is 10:30:00.000")
		add(sec, op, sec2, want, specMeets+": the predecessor of 10:30:01 is 10:30:00")
	}
	for _, op := range []string{"meets", "meets before", "meets after"} {
		add(sec, op, secMs, "false", specMeets+": 10:30:00 is not 10:30:00.999, the predecessor of 10:30:01.000, and 10:00:00 is not 11:00:01")
	}
	// The same pairs the other way round, where the successor is the one that is read.
	for _, c := range []struct{ a, b, meets, before, after, why string }{
		{secMs, secLow, "true", "false", "true", "the start 10:30:01.000 is the successor of 10:30:00 at the second"},
		{"[10:30:00.001, 11:00:00]", secLow, "false", "false", "false", "the successor of 10:30:00 at the second is 10:30:01, not 10:30:00.001"},
		{"[10:30:01, 11:00:00]", ms, "false", "false", "false", "the successor of 10:30:00.000 is 10:30:00.001, not 10:30:01"},
		{"[10:30:00.001, 11:00:00]", ms, "true", "false", "true", "the successor of 10:30:00.000 is 10:30:00.001"},
		{"[10:30:01, 11:00:00]", secLow, "true", "false", "true", "the successor of 10:30:00 is 10:30:01"},
	} {
		add(c.a, "meets", c.b, c.meets, specMeets+": "+c.why)
		add(c.a, "meets before", c.b, c.before, specMeets+": the end 11:00:00 is not the predecessor of the start of the second interval")
		add(c.a, "meets after", c.b, c.after, specMeets+": "+c.why)
	}
	// Open bounds. An open low bound starts at its successor and an open high bound ends at its
	// predecessor, each at the precision it writes.
	for _, c := range []struct{ a, op, b, want, why string }{
		{"[10:00:00, 10:30:00)", "meets", "[10:30:00, 11:00:00]", "true", "End(A) = 10:29:59 = Predecessor(10:30:00)"},
		{"[10:00:00, 10:30:00)", "meets", "[10:30:00.000, 11:00:00]", "false", "End(A) = 10:29:59 is not 10:29:59.999, the predecessor of 10:30:00.000"},
		{"[10:00:00, 10:30:00.000)", "meets", "[10:30:00, 11:00:00]", "false", "End(A) = 10:29:59.999 is not 10:29:59, the predecessor of 10:30:00"},
		{"[10:00:00, 10:30:00.000)", "meets", "[10:30:00.000, 11:00:00]", "true", "End(A) = 10:29:59.999 = Predecessor(10:30:00.000)"},
		{"[10:00:00.000, 10:30:00.000]", "meets", "(10:30:00, 11:00:00]", "true", "Start(B) = 10:30:01, whose predecessor is 10:30:00 = 10:30:00.000"},
		{"[10:00:00, 10:30:00]", "meets", "(10:30:00.000, 11:00:00]", "true", "Start(B) = 10:30:00.001, whose predecessor is 10:30:00.000 = 10:30:00"},
		{"[10:00:00, 10:30:00]", "meets", "(10:30:00.500, 11:00:00]", "false", "Start(B) = 10:30:00.501, whose predecessor 10:30:00.500 is not 10:30:00"},
		{"[10:00:00, 10:30:00)", "meets", "(10:30:00.000, 11:00:00]", "false", "End(A) = 10:29:59 is not 10:30:00.000, the predecessor of 10:30:00.001"},
		{"[10:00:00, 10:30:00)", "meets", "(10:29:59, 11:00:00]", "true", "both open: End(A) = 10:29:59 and Start(B) = 10:30:00, whose predecessor is 10:29:59"},
		{"[10:00:00, 10:30:00)", "meets before", "(10:29:59, 11:00:00]", "true", "both open: End(A) = 10:29:59 = Predecessor(10:30:00)"},
		{"[10:00:00.000, 10:30:00.000)", "meets", "(10:29:59.999, 11:00:00]", "true", "both open: End(A) = 10:29:59.999 and Start(B) = 10:30:00.000"},
		{"[10:00:00, 10:30:00)", "meets", "(10:30:00, 11:00:00]", "false", "both open: End(A) = 10:29:59 and Start(B) = 10:30:01, with 10:30:00 between them"},
		{"[10:00:00, 10:30:00)", "meets", "(10:29:59.998, 11:00:00]", "false", "both open: End(A) = 10:29:59 and the predecessor of Start(B) = 10:29:59.999 is 10:29:59.998"},
		{"(10:30:00, 11:00:00]", "meets after", "[10:00:00, 10:30:00]", "true", "Start(A) = 10:30:01 = Successor(10:30:00)"},
		{"(10:30:00.000, 11:00:00]", "meets after", "[10:00:00, 10:30:00]", "false", "Start(A) = 10:30:00.001 is not 10:30:01, the successor of 10:30:00"},
		{"(10:30:00, 11:00:00]", "meets after", "[10:00:00, 10:30:00.000]", "false", "Start(A) = 10:30:01 is not 10:30:00.001, the successor of 10:30:00.000"},
		{"[10:00:00, 10:30:00]", "meets", "(10:30:00, 11:00:00)", "true", "Start(B) = 10:30:01, whose predecessor is 10:30:00"},
	} {
		add(c.a, c.op, c.b, c.want, specMeets+", Start and End: "+c.why)
	}
	// A minute against a millisecond: undecidable where the minutes are equal, decidable where
	// they differ (Equal: "false if the arguments are known unequal, and null otherwise").
	for _, c := range []struct{ a, op, b, want, why string }{
		{"[10:00, 10:30]", "meets", "[10:30:00.001, 11:00:00]", "null", "10:30 against the predecessor 10:30:00.000 is unknown, and the start 10:00 is not 11:00:01"},
		{"[10:00, 10:30]", "meets before", "[10:30:00.001, 11:00:00]", "null", "10:30 against 10:30:00.000 is unknown"},
		{"[10:00, 10:30]", "meets after", "[10:30:00.001, 11:00:00]", "false", "10:00 is not 11:00:01, whatever the precision"},
		{"[10:00, 10:30]", "meets", "[11:00:00.000, 12:00:00.000]", "false", "the minute 30 is not the minute 59 of 10:59:59.999: known unequal"},
		{"[10:00, 10:30]", "meets before", "[11:00:00.000, 12:00:00.000]", "false", "the minute 30 is not the minute 59"},
		{"[11:00:00.000, 12:00:00.000]", "meets", "[10:00, 10:30]", "false", "the hour 11 is not the hour 10 of the successor 10:31, and 12:00:00.000 is not 09:59"},
		{"[10:30:00.001, 11:00:00]", "meets", "[10:00, 10:29]", "null", "10:30:00.001 against the successor 10:30 is unknown, and the end 11:00:00 is not 09:59"},
		{"[10:30:00.001, 11:00:00]", "meets after", "[10:00, 10:29]", "null", "10:30:00.001 against the successor 10:30 is unknown"},
		{"[10:30:00.001, 11:00:00]", "meets", "[10:00, 10:30]", "false", "the minute 30 is not the minute 31 of the successor 10:31"},
		{"[10:00, 10:29]", "meets", "[10:30, 11:00]", "true", "the same precision: 10:29 is the predecessor of 10:30"},
	} {
		add(c.a, c.op, c.b, c.want, specMeets+", "+specEqual+": "+c.why)
	}
	// Null bounds. A closed null is the extreme of the type, an open null is unknown
	// (Start and End), and the `or` has three values: true or null is true.
	for _, c := range []struct{ a, op, b, want, why string }{
		{"[10:00:00, 10:30:00]", "meets", "[10:30:01, null)", "true", "before is true and after is null: true or null is true"},
		{"[10:00:00, 10:30:00]", "meets before", "[10:30:01, null)", "true", "End(A) = 10:30:00 = Predecessor(10:30:01)"},
		{"[10:00:00, 10:30:00]", "meets after", "[10:30:01, null)", "null", "End(B) is unknown, so Successor(End(B)) is null"},
		{"[10:00:00, 10:30:00]", "meets", "[10:30:02, null)", "null", "false or null is null: before is false, after is null"},
		{"[10:00:00, null)", "meets before", "[11:00:00, 12:00:00]", "null", "End(A) is unknown: an open null"},
		{"[10:00:00, null)", "meets", "[11:00:00, 12:00:00]", "null", "before is null and after is false: null"},
		{"[10:00:00, null)", "meets after", "[11:00:00, 12:00:00]", "false", "Start(A) = 10:00:00 is not 12:00:01"},
		{"[10:00:00, null]", "meets before", "[11:00:00, 12:00:00]", "false", "End(A) is the maximum of the type, not the predecessor of 11:00:00"},
		{"[10:00:00, null]", "meets", "[11:00:00, 12:00:00]", "false", "End(A) is the maximum, so before is false, and after is false"},
		{"(null, 11:00:00]", "meets after", "[10:00:00, 10:30:00]", "null", "Start(A) is unknown: an open null"},
		{"(null, 11:00:00]", "meets", "[10:00:00, 10:30:00]", "null", "after is null and before is false: null"},
		{"[null, 11:00:00]", "meets after", "[10:00:00, 10:30:00]", "false", "Start(A) is the minimum of the type, not 10:30:01"},
		{"[null, 11:00:00]", "meets", "[10:00:00, 10:30:00]", "false", "Start(A) is the minimum, and End(A) = 11:00:00 is not 09:59:59"},
		{"[10:00:00, 11:00:00]", "meets before", "[null, 09:00:00]", "null", "Start(B) is the minimum of the type and has no predecessor: the underflow is null"},
		{"[10:00:00, 11:00:00]", "meets", "[null, 09:00:00]", "null", "before is null (underflow) and after is false"},
		{"[10:00:00, 11:00:00]", "meets after", "[null, 09:00:00]", "false", "Start(A) = 10:00:00 is not 09:00:01"},
		{"[10:00:00, 11:00:00]", "meets after", "[12:00:00, null]", "null", "End(B) is the maximum of the type and has no successor: the overflow is null"},
		{"[10:00:00, 11:00:00]", "meets", "[12:00:00, null]", "null", "after is null (overflow) and before is false"},
		{"[10:00:00, 11:00:00]", "meets before", "[12:00:00, null]", "false", "End(A) = 11:00:00 is not 11:59:59"},
		{"[10:00:00, 11:00:00]", "meets after", "[09:00:00, null]", "null", "End(B) is the maximum and has no successor: null, though the intervals overlap"},
		{"[10:00:00, 11:00:00]", "meets", "[09:00:00, null]", "null", "the formula only, with no overlap exception: before is false (11:00:00 is not 08:59:59) and after is null (End(B) is the maximum and has no successor)"},
		{"[10:00:00, 11:00:00]", "meets before", "[null, 10:30:00]", "null", "Start(B) is the minimum and has no predecessor: null, though the intervals overlap"},
		{"[22:00:00, 23:59:59]", "meets", "[23:59:59, 23:59:59]", "false", "the formula only, with no overlap exception: before is false (23:59:59 is not 23:59:58) and after is false for a DateTime (22:00:00 is not 2020-01-02T00:00:00) but null for a Time (the successor of 23:59:59 does not exist)"},
		{"[22:00:00, 23:59:59]", "meets after", "[23:59:59, 23:59:59]", "false", "22:00:00 is not the successor of 23:59:59, which is 2020-01-02T00:00:00 for a DateTime and does not exist for a Time (null for a Time: no successor)"},
		{"[22:00:00, 23:59:59]", "meets before", "[23:59:59, 23:59:59]", "false", "23:59:59 is not 23:59:58, the predecessor of 23:59:59"},
		{"[10:00, 10:30]", "meets", "[10:30:00.000, 11:00:00]", "false", "the minute 30 is not the minute 29 of 10:29:59.999; they share 10:30, so they overlap or are unknown, and never meet"},
		{"[10:30:01, null]", "meets", "[10:00:00, 10:30:00]", "true", "Start(A) = 10:30:01 = Successor(10:30:00)"},
		{"(null, 10:30:00]", "meets", "[10:30:01, 11:00:00]", "true", "End(A) = 10:30:00 = Predecessor(10:30:01), whatever the open start"},
	} {
		add(c.a, c.op, c.b, c.want, specMeets+", "+specStart+": "+c.why)
		if c.a == "[22:00:00, 23:59:59]" && (c.op == "meets after" || c.op == "meets") && c.b == "[23:59:59, 23:59:59]" {
			rows[len(rows)-1].timeWant = "null"
		}
	}
	return rows
}

// millisMeetsWrongOnMain are the rows of `meets` that the code of main answers other than
// the text does, by their bounds (a|operator|b) for the times of day and by their text for the
// rest: measured by running the rows against that code. The others are controls.
var millisMeetsWrongOnMain = map[string]bool{
	"[10:00, 10:30]|meets|[10:30:00.000, 11:00:00]":                                true,
	"(10:30:00, 11:00:00]|meets after|[10:00:00, 10:30:00.000]":                    true,
	"(10:30:00.000, 11:00:00]|meets after|[10:00:00, 10:30:00]":                    true,
	"(null, 11:00:00]|meets|[10:00:00, 10:30:00]":                                  true,
	"Interval(null, 5] meets after Interval[11, null)":                             true,
	"Interval[1, 5) meets Interval(4, 10]":                                         true,
	"Interval[1, 5] meets Interval[7, null)":                                       true,
	"Interval[@2019, @2020] meets Interval[@2021-01, @2021-12]":                    true,
	"Interval[@2020-01, @2020-06] meets Interval[@2020-07-01, @2020-12-31]":        true,
	"Interval[@2020-01, @2020-06] meets before Interval[@2020-07-01, @2020-12-31]": true,
	"Interval[@2020-01-01, @2020-06-30] meets Interval[@2020-07, @2020-12]":        true,
	"Interval[@2020-07-01, @2020-12-31] meets Interval[@2020-01, @2020-06]":        true,
	"Interval[@2020-07-01, @2020-12-31] meets after Interval[@2020-01, @2020-06]":  true,
	"[10:00, 10:30]|meets before|[10:30:00.001, 11:00:00]":                         true,
	"[10:00:00, 10:30:00)|meets before|(10:29:59, 11:00:00]":                       true,
	"[10:00:00, 10:30:00)|meets|(10:29:59, 11:00:00]":                              true,
	"[10:00:00, 10:30:00)|meets|(10:30:00.000, 11:00:00]":                          true,
	"[10:00:00, 10:30:00)|meets|[10:30:00.000, 11:00:00]":                          true,
	"[10:00:00, 10:30:00.000)|meets|[10:30:00, 11:00:00]":                          true,
	"[10:00:00, 10:30:00]|meets after|[10:30:01, null)":                            true,
	"[10:00:00, 10:30:00]|meets before|[10:30:00.001, 11:00:00]":                   true,
	"[10:00:00, 10:30:00]|meets before|[10:30:01.000, 11:00:00]":                   true,
	"[10:00:00, 10:30:00]|meets|(10:30:00.000, 11:00:00]":                          true,
	"[10:00:00, 10:30:00]|meets|(10:30:00.500, 11:00:00]":                          true,
	"[10:00:00, 10:30:00]|meets|[10:30:00.001, 11:00:00]":                          true,
	"[10:00:00, 10:30:00]|meets|[10:30:01.000, 11:00:00]":                          true,
	"[10:00:00, 10:30:00]|meets|[10:30:02, null)":                                  true,
	"[10:00:00, 11:00:00]|meets after|[12:00:00, null]":                            true,
	"[10:00:00, 11:00:00]|meets|[12:00:00, null]":                                  true,
	"[10:00:00, 11:00:00]|meets|[null, 09:00:00]":                                  true,
	"[10:00:00, null)|meets|[11:00:00, 12:00:00]":                                  true,
	"[10:00:00, null]|meets before|[11:00:00, 12:00:00]":                           true,
	"[10:00:00.000, 10:30:00.000)|meets|(10:29:59.999, 11:00:00]":                  true,
	"[10:00:00.000, 10:30:00.000]|meets before|[10:30:01, 11:00:00]":               true,
	"[10:00:00.000, 10:30:00.000]|meets|(10:30:00, 11:00:00]":                      true,
	"[10:00:00.000, 10:30:00.000]|meets|[10:30:01, 11:00:00]":                      true,
	"[10:30:00.001, 11:00:00]|meets after|[10:00, 10:29]":                          true,
	"[10:30:00.001, 11:00:00]|meets|[10:00, 10:29]":                                true,
	"[10:30:00.001, 11:00:00]|meets|[10:00, 10:30]":                                true,
	"[10:30:00.001, 11:00:00]|meets|[10:00:00, 10:30:00]":                          true,
	"[null, 11:00:00]|meets after|[10:00:00, 10:30:00]":                            true,
}

// millisMeetsRows expands the rows over times of day into the three families,
// and adds the rows of the other types.
func millisMeetsRows() []millisRow {
	var rows []millisRow
	for _, f := range millisMeetsFamilies {
		conv := func(s string) string {
			return millisClock.ReplaceAllStringFunc(s, func(c string) string { return f.prefix + c + f.suffix })
		}
		for _, r := range millisMeetsTimeRows() {
			want := r.want
			if f.name == "Time" && r.timeWant != "" {
				want = r.timeWant
			}
			rows = append(rows, millisRow{
				expr: "Interval" + conv(r.a) + " " + r.op + " Interval" + conv(r.b), want: want,
				control: !millisMeetsWrongOnMain[r.a+"|"+r.op+"|"+r.b] && want == r.want, spec: f.name + ": " + r.spec,
			})
		}
	}
	// The interval written with `Interval` and brackets: the helper above writes
	// Interval[...] and Interval(...), the bracket being the first character.
	for _, f := range millisMeetsFamilies {
		conv := func(s string) string {
			return millisClock.ReplaceAllStringFunc(s, func(c string) string { return f.prefix + c + f.suffix })
		}
		// `union` of two intervals that meet at bounds of two precisions: the text
		// joins them (Union: "If the arguments do not overlap or meet, the result
		// is null"), the engine does not yet.
		both := "Interval" + conv("[10:00:00, 11:00:00]")
		for _, c := range []struct{ a, b string }{
			{"[10:00:00, 10:30:00]", "[10:30:00.001, 11:00:00]"},
			{"[10:30:00.001, 11:00:00]", "[10:00:00, 10:30:00]"},
		} {
			rows = append(rows, millisRow{
				expr: "Interval" + conv(c.a) + " union Interval" + conv(c.b), want: "= " + both,
				deferred: millisDeferredUnion, spec: f.name + ": Appendix B, Union: the intervals meet (Meets: 10:30:00 is the predecessor of 10:30:00.001), so the result is " + both,
			})
		}
	}
	p := func(expr, want, spec string) {
		rows = append(rows, millisRow{expr: expr, want: want, control: !millisMeetsWrongOnMain[expr], spec: spec})
	}
	// Date, a year or a month against a day: the precision of the point is the one it
	// writes (Successor, Predecessor), and equal years or months leave the day unknown.
	for _, c := range []struct{ a, op, b, want, why string }{
		{"[@2020-01, @2020-06]", "meets", "[@2020-07-01, @2020-12-31]", "null", "2020-06 against the predecessor 2020-06-30 is unknown, and 2020-01 is not 2021-01-01"},
		{"[@2020-01, @2020-06]", "meets before", "[@2020-07-01, @2020-12-31]", "null", "2020-06 against 2020-06-30 is unknown"},
		{"[@2020-01, @2020-06]", "meets after", "[@2020-07-01, @2020-12-31]", "false", "2020-01 is not 2021-01-01"},
		{"[@2020-01-01, @2020-06-30]", "meets", "[@2020-07, @2020-12]", "null", "2020-06-30 against the predecessor 2020-06 is unknown, and 2020-01-01 is not 2021-01"},
		{"[@2020-01, @2020-06]", "meets", "[@2020-08-01, @2020-12-31]", "false", "2020-06 is not 2020-07-31: the months differ"},
		{"[@2019, @2020]", "meets", "[@2021-01, @2021-12]", "null", "2020 against the predecessor 2020-12 is unknown, and 2019 is not 2022-01"},
		{"[@2019, @2020]", "meets", "[@2022-01, @2022-12]", "false", "2020 is not 2021-12: the years differ"},
		{"[@2020-07-01, @2020-12-31]", "meets after", "[@2020-01, @2020-06]", "null", "2020-07-01 against the successor 2020-07 is unknown"},
		{"[@2020-07-01, @2020-12-31]", "meets", "[@2020-01, @2020-06]", "null", "after is null, and before is false: 2020-12-31 is not 2019-12"},
		{"[@2020-01, @2020-06]", "meets", "[@2020-07, @2020-12]", "true", "the same precision: 2020-06 is the predecessor of 2020-07"},
		{"[@2020-01-01, @2020-06-30]", "meets", "[@2020-07-01, @2020-12-31]", "true", "the same precision: 2020-06-30 is the predecessor of 2020-07-01"},
		{"[@2020-07-01, @2020-12-31]", "meets", "[@2020-01-01, @2020-06-30]", "true", "the same precision: 2020-07-01 is the successor of 2020-06-30"},
		{"[@2020-01-01, @2020-06-30]", "meets", "[@2020-07-02, @2020-12-31]", "false", "2020-06-30 is not 2020-07-01"},
	} {
		p("Interval"+c.a+" "+c.op+" Interval"+c.b, c.want, "Date: "+specMeets+", "+specSucc+": "+c.why)
	}
	// The types where the successor and the predecessor are inverses keep their answers.
	for _, c := range []struct{ expr, want, why string }{
		{"Interval[1, 5] meets Interval[6, 10]", "true", "Predecessor(6) = 5"},
		{"Interval[1, 5] meets Interval[7, 10]", "false", "Predecessor(7) = 6"},
		{"Interval[6, 10] meets Interval[1, 5]", "true", "Successor(5) = 6"},
		{"Interval[1, 5] meets before Interval[6, 10]", "true", "Predecessor(6) = 5"},
		{"Interval[6, 10] meets after Interval[1, 5]", "true", "Successor(5) = 6"},
		{"Interval[1, 5] meets after Interval[6, 10]", "false", "Successor(10) = 11"},
		{"Interval[1, 5) meets Interval(4, 10]", "true", "End(A) = 4 and Start(B) = 5, whose predecessor is 4"},
		{"Interval[1, 5) meets Interval(5, 10]", "false", "End(A) = 4 and Start(B) = 6, whose predecessor is 5"},
		{"Interval[1, 5) meets Interval[5, 10]", "true", "End(A) = 4 = Predecessor(5)"},
		{"Interval[1, 5] meets Interval(5, 10]", "true", "Start(B) = 6, whose predecessor is 5"},
		{"Interval[1.0, 5.0] meets Interval[5.00000001, 10.0]", "true", "Predecessor(5.00000001) = 5.00000000 (Decimal: 10^-08)"},
		{"Interval[1.0, 5.0] meets Interval[5.1, 10.0]", "false", "Predecessor(5.1) = 5.09999999"},
		{"Interval[5.00000001, 10.0] meets Interval[1.0, 5.0]", "true", "Successor(5.0) = 5.00000001"},
		{"Interval[1, 5] meets Interval[6, null)", "true", "End(A) = Predecessor(6), and null for the other: true or null is true"},
		{"Interval[1, 5] meets Interval[7, null)", "null", "false or null is null"},
		{"Interval[1, 5] meets Interval[2, 3]", "false", "End(A) = 5 is not 1, and Start(A) = 1 is not 4"},
		{"Interval(null, 5] meets after Interval[11, null)", "null", "Start(A) is unknown: an open null (the suite's TestMeetsAfterNull)"},
		{"Interval(null, 5] meets Interval[6, 10]", "true", "End(A) = 5 = Predecessor(6), whatever the open start"},
		{"Interval[1, 5] meets before Interval[6, null)", "true", "End(A) = 5 = Predecessor(6), whatever the open end of the other"},
		{"Interval[1 'cm', 2 'cm'] meets Interval[1 's', 2 's']", "null", "the equality of two quantities of other dimensions is null (Equal)"},
		{"Interval[1 'cm', 2 'cm'] meets Interval[3 'cm', 4 'cm']", "false", "the successor of 2 'cm' is 2.00000001 'cm', not 3 'cm'"},
		{"Interval[1 'cm', 2 'cm'] meets Interval[2.00000001 'cm', 4 'cm']", "true", "Predecessor(2.00000001 'cm') = 2 'cm' (Quantity: 10^-08)"},
	} {
		p(c.expr, c.want, "Integer and Decimal controls: "+specMeets+": "+c.why)
	}
	// With a precision stated the comparison stops there, and the path is not the one of the rows above.
	for _, c := range []struct{ expr, want, why string }{
		{"Interval[@T10:00:00.000, @T10:30:00.000] meets millisecond of Interval[@T10:30:00.001, @T11:00:00.000]", "true", "the predecessor of 10:30:00.001 at the millisecond"},
		{"Interval[@T10:00:00.000, @T10:30:00.000] meets second of Interval[@T10:30:00.001, @T11:00:00.000]", "false", "at the second the two meet at the same second 10:30:00, and its predecessor is 10:29:59"},
		{"Interval[@T10:00:00.000, @T10:30:00.000] meets second of Interval[@T10:30:01.000, @T11:00:00.000]", "true", "at the second the predecessor of 10:30:01 is 10:30:00"},
		{"Interval[@T10:00:00, @T10:30:00] meets second of Interval[@T10:30:01, @T11:00:00]", "true", "the predecessor of 10:30:01 is 10:30:00"},
		{"Interval[@T10:00:00, @T10:30:00] meets millisecond of Interval[@T10:30:01, @T11:00:00]", "null", "at the millisecond the second is not written: unknown"},
		{"Interval[@2020-01-01, @2020-06-30] meets day of Interval[@2020-07-01, @2020-12-31]", "true", "the predecessor of 2020-07-01 at the day"},
		{"Interval[@2020-01-01, @2020-06-30] meets month of Interval[@2020-07-01, @2020-12-31]", "true", "the predecessor of 2020-07 at the month"},
	} {
		p(c.expr, c.want, "Precision stated: "+specMeets+": "+c.why)
	}
	return rows
}

// millisListRows are the equality and the membership of lists, nested equality
// and the ordering operators.
func millisListRows() []millisRow {
	var rows []millisRow
	for _, p := range []struct{ name, h string }{{"Time", "@T"}, {"DateTime", "@2020-01-01T"}} {
		t := func(s string) string { return p.h + s }
		add := func(expr, want string, control bool, spec string) {
			rows = append(rows, millisRow{expr: expr, want: want, control: control, spec: p.name + ": " + spec})
		}
		add("{ "+t("10:00:00")+" } = { "+t("10:00:00.000")+" }", "true", false, "Appendix B, Equal for lists: element by element")
		add("{ "+t("10:00:00")+" } = { "+t("10:00:00.500")+" }", "false", false, "Appendix B, Equal for lists")
		add("{ "+t("10:00:00")+", "+t("10:00:01.500")+" } = { "+t("10:00:00.000")+", "+t("10:00:01.500")+" }", "true", false, "Appendix B, Equal for lists")
		add("{ "+t("10:00:00")+", "+t("10:00:01")+" } != { "+t("10:00:00.000")+", "+t("10:00:01.500")+" }", "true", false, "Appendix B, Equal for lists")
		add(t("10:00:00")+" in { "+t("10:00:00.000")+", "+t("10:00:05")+" }", "true", false, "Appendix B, In for lists: equal to an element")
		add(t("10:00:00.000")+" in { "+t("10:00:00")+" }", "true", false, "Appendix B, In for lists")
		add(t("10:00:00.500")+" in { "+t("10:00:00")+" }", "false", true, "Appendix B, In for lists")
		add("{ "+t("10:00:00")+" } contains "+t("10:00:00.000"), "true", false, "Appendix B, Contains for lists")
		add("{ "+t("10:00:00")+", "+t("10:00:05")+" } includes { "+t("10:00:05.000")+" }", "true", false, "Appendix B, Includes for lists")
		add("{ "+t("10:00:00.000")+" } included in { "+t("10:00:00")+", "+t("10:00:05")+" }", "true", false, "Appendix B, Included In for lists")
		add("Count(distinct { "+t("10:00:00")+", "+t("10:00:00.000")+", "+t("10:00:00.500")+", "+t("10:00:00.500")+" })", "2", false, "Appendix B, Distinct: values that are equal count once")
		add("Count(distinct { "+t("10:00:00")+", "+t("10:00:00.500")+" })", "2", true, "Appendix B, Distinct")
		add("Count(distinct { "+t("10:00:00")+", "+t("10:00:00")+" })", "1", true, "Appendix B, Distinct")
		add("Count({ "+t("10:00:00")+" } union { "+t("10:00:00.000")+" })", "1", false, "Appendix B, Union: a duplicate is dropped")
		add("Count({ "+t("10:00:00")+" } intersect { "+t("10:00:00.000")+" })", "1", false, "Appendix B, Intersect")
		add("Count({ "+t("10:00:00")+" } except { "+t("10:00:00.000")+" })", "0", false, "Appendix B, Except")
		add("Count({ "+t("10:00:00")+", "+t("10:00:00.500")+" } except { "+t("10:00:00.000")+" })", "1", false, "Appendix B, Except")
		add("{ "+t("10:00:00")+", "+t("10:00:00.500")+" } except { "+t("10:00:00.000")+" } = { "+t("10:00:00.500")+" }", "true", false, "Appendix B, Except: what is left")
		add("Count({ "+t("10:00:00")+" } union { "+t("10:00:00.500")+" })", "2", true, "Appendix B, Union")
		// Min, Max and sort order by the points; all of them already read a
		// second and a millisecond as one Decimal (sort, Min and Max use the
		// ordering of the type), and have to keep doing so.
		add("Max({ "+t("10:00:00")+", "+t("10:00:00.500")+" }) = "+t("10:00:00.500"), "true", true, "Appendix B, Max")
		add("Max({ "+t("10:00:00.500")+", "+t("10:00:00")+" }) = "+t("10:00:00.500"), "true", true, "Appendix B, Max, the other permutation")
		add("Min({ "+t("10:00:00")+", "+t("10:00:00.500")+" }) = "+t("10:00:00"), "true", true, "Appendix B, Min")
		add("Min({ "+t("10:00:00.500")+", "+t("10:00:00")+" }) = "+t("10:00:00"), "true", true, "Appendix B, Min, the other permutation")
		add("Max({ "+t("10:00:01")+", "+t("10:00:00.500")+" }) = "+t("10:00:01"), "true", true, "Appendix B, Max")
		add("Min({ "+t("10:00:00.500")+", "+t("10:00:01")+" }) = "+t("10:00:00.500"), "true", true, "Appendix B, Min")
		add("(({ "+t("10:00:00.500")+", "+t("10:00:01")+", "+t("10:00:00")+" }) X sort asc) = { "+t("10:00:00")+", "+t("10:00:00.500")+", "+t("10:00:01")+" }", "true", true, "Appendix B, Sort")
		add("(({ "+t("10:00:01")+", "+t("10:00:00")+", "+t("10:00:00.500")+" }) X sort asc) = { "+t("10:00:00")+", "+t("10:00:00.500")+", "+t("10:00:01")+" }", "true", true, "Appendix B, Sort, the other permutation")
		add("(({ "+t("10:00:00")+", "+t("10:00:01")+", "+t("10:00:00.500")+" }) X sort desc) = { "+t("10:00:01")+", "+t("10:00:00.500")+", "+t("10:00:00")+" }", "true", true, "Appendix B, Sort")
		add("(({ "+t("10:00:00.500")+", "+t("10:00:00")+" }) X sort asc) = { "+t("10:00:00")+", "+t("10:00:00.500")+" }", "true", true, "Appendix B, Sort")
		add("(({ "+t("10:00:00")+", "+t("10:00:00.500")+" }) X sort desc) = { "+t("10:00:00.500")+", "+t("10:00:00")+" }", "true", true, "Appendix B, Sort")
		// Nested: a tuple with a point inside, and a list of lists.
		add("Tuple { t: "+t("10:00:00")+", n: 1 } = Tuple { t: "+t("10:00:00.000")+", n: 1 }", "true", false, "Appendix B, Equal for tuples: element by element")
		add("Tuple { t: "+t("10:00:00")+", n: 1 } = Tuple { t: "+t("10:00:00.500")+", n: 1 }", "false", false, "Appendix B, Equal for tuples")
		add("{ Tuple { t: "+t("10:00:00")+" } } = { Tuple { t: "+t("10:00:00.000")+" } }", "true", false, "Appendix B, Equal for lists of tuples")
		add("Count(distinct { Tuple { t: "+t("10:00:00")+" }, Tuple { t: "+t("10:00:00.000")+" } })", "1", false, "Appendix B, Distinct for tuples")
		add("Count(distinct { Tuple { t: "+t("10:00:00")+" }, Tuple { t: "+t("10:00:00.500")+" } })", "2", true, "Appendix B, Distinct for tuples")
		add("{ { "+t("10:00:00")+" } } = { { "+t("10:00:00.000")+" } }", "true", false, "Appendix B, Equal for lists of lists")
		add("Interval["+t("10:00:00")+", "+t("11:00:00")+"] in { Interval["+t("10:00:00.000")+", "+t("11:00:00.000")+"] }", "true", false, "Appendix B, In for a list of intervals")
	}
	return rows
}

// millisConstructorRows are the Time() and DateTime() constructors, which give a
// value to the second or to the millisecond.
func millisConstructorRows() []millisRow {
	return []millisRow{
		{expr: "Time(10, 30, 0) = Time(10, 30, 0, 0)", want: "true", spec: "constructors: " + specGuide},
		{expr: "Time(10, 30, 0) = Time(10, 30, 0, 500)", want: "false", spec: "constructors: " + specGuide},
		{expr: "Time(10, 30, 0) < Time(10, 30, 0, 500)", want: "true", spec: "constructors: " + specGuide},
		{expr: "Time(10, 30, 1) > Time(10, 30, 0, 500)", want: "true", control: true, spec: "constructors: decided at the second"},
		{expr: "Time(10, 30) = Time(10, 30, 0, 0)", want: "null", control: true, spec: "constructors: the minute against the millisecond"},
		{expr: "Time(10, 30, 0) same second as Time(10, 30, 0, 500)", want: "true", control: true, spec: "constructors: " + specSecond},
		{expr: "DateTime(2020, 1, 1, 10, 30, 0) = DateTime(2020, 1, 1, 10, 30, 0, 0)", want: "true", spec: "constructors: " + specGuide},
		{expr: "DateTime(2020, 1, 1, 10, 30, 0) = DateTime(2020, 1, 1, 10, 30, 0, 500)", want: "false", spec: "constructors: " + specGuide},
		{expr: "DateTime(2020, 1, 1, 10, 30, 0) <= DateTime(2020, 1, 1, 10, 30, 0, 0)", want: "true", spec: "constructors: " + specGuide},
		{expr: "DateTime(2020, 1, 1, 10, 30, 0, 0, -3) = DateTime(2020, 1, 1, 13, 30, 0, 0, 0)", want: "true", control: true, spec: "constructors: the same millisecond count and the same instant"},
		{expr: "DateTime(2020, 1, 1, 10, 30, 0, 0, -3) = DateTime(2020, 1, 1, 10, 30, 0, 0)", want: "true", want530: "false", control: true, spec: "constructors: the second has no offset, so it is at the evaluation's, -03:00 or +05:30"},
		{expr: "DateTime(2020, 1, 1, 10, 30, 0, null, -3) = DateTime(2020, 1, 1, 13, 30, 0, 0, 0)", want: "true", spec: "constructors: a null millisecond is .0, and the same instant in two zones"},
		{expr: "DateTime(2020, 1, 1, 10, 30, 0, null, -3) = DateTime(2020, 1, 1, 13, 30, 0, 500, 0)", want: "false", spec: "constructors: a null millisecond is .0"},
		{expr: "Time(10, 30, 0, null) = Time(10, 30, 0, 0)", want: "true", spec: "constructors: a null millisecond is .0"},
		{expr: "DateTime(2020, 1, 1, 10, 30) = DateTime(2020, 1, 1, 10, 30, 0, 0)", want: "null", control: true, spec: "constructors: the minute against the millisecond"},
	}
}

// millisPhraseRows are the timing phrases with a quantity: within, and the exact
// and "or less" forms, with a point written to the second against one to the
// millisecond. A phrase reads the points with the same ordering as the comparison.
func millisPhraseRows() []millisRow {
	return []millisRow{
		{expr: "@T10:00:00 within 500 milliseconds of @T10:00:00.500", want: "true", spec: "Appendix B, In (Interval[B - 500 ms, B + 500 ms])"},
		{expr: "@T10:00:00 within 499 milliseconds of @T10:00:00.500", want: "false", spec: "Appendix B, In"},
		{expr: "@T10:00:01 within 1 second of @T10:00:00.500", want: "true", spec: "Appendix B, In"},
		{expr: "@T10:00:01 within 1 second of @T10:00:00", want: "true", control: true, spec: "Appendix B, In"},
		{expr: "@T10:00:02 within 1 second of @T10:00:00.500", want: "false", control: true, spec: "Appendix B, In"},
		{expr: "@T10:00:00.000 within 1 second of @T10:00:01", want: "true", spec: "Appendix B, In"},
		{expr: "@2020-01-01T10:00:00 within 500 milliseconds of @2020-01-01T10:00:00.500", want: "true", spec: "Appendix B, In"},
		{expr: "@2020-01-01T07:00:00 within 500 milliseconds of @2020-01-01T10:00:00.500Z", want: "true", want530: "false", spec: "Appendix B, In: a bare DateTime is at the offset of the evaluation, -03:00 or +05:30"},
		{expr: "@2020-01-01T10:00:00-03:00 within 500 milliseconds of @2020-01-01T13:00:00.500Z", want: "true", spec: "Appendix B, In: the same instant in two zones"},
		{expr: "@2020-01-01T10:00:00+05:30 within 1 second of @2020-01-01T04:30:00.500Z", want: "true", control: true, spec: "Appendix B, In: a fractional offset"},
		{expr: "@2020-01-01T10:00:00 within 1 day of @2020-01-02T10:00:00.500", want: "false", spec: "Appendix B, In: the low bound is 2020-01-01T10:00:00.500"},
		{expr: "@2020-01-01 within 1 day of @2020-01-02T00:00:00.000", want: "null", control: true, spec: "plan 019: a Date is a DateTime to the day, and the day is not the millisecond"},
		{expr: "@T10:00:00 1 second or less before @T10:00:01.000", want: "true", spec: "Appendix B, Before with a quantity: or less is within the quantity"},
		{expr: "@T10:00:00 1 second or less before @T10:00:00.500", want: "true", spec: "Appendix B, Before with a quantity"},
		{expr: "@T10:00:00 1 second or less after @T09:59:59.500", want: "true", spec: "Appendix B, After with a quantity"},
		{expr: "@T10:00:00 500 milliseconds or less before @T10:00:00.500", want: "true", spec: "Appendix B, Before with a quantity"},
		{expr: "@T10:00:00 499 milliseconds or less before @T10:00:00.500", want: "false", spec: "Appendix B, Before with a quantity"},
		{expr: "@T10:00:00 1 second or less before @T10:00:00", want: "false", control: true, spec: "Appendix B, Before with a quantity: it is not before itself"},
		{expr: "@T10:00:00 500 milliseconds before @T10:00:00.500", want: "true", spec: "Appendix B, Before with a quantity: the exact form"},
		{expr: "@T10:00:00 500 milliseconds before @T10:00:00.501", want: "false", spec: "Appendix B, Before with a quantity: the exact form"},
		{expr: "@T10:00:00 more than 400 milliseconds before @T10:00:00.500", want: "true", spec: "Appendix B, Before with a quantity: more than"},
		{expr: "@T10:00:00 more than 500 milliseconds before @T10:00:00.500", want: "false", spec: "Appendix B, Before with a quantity: more than"},
	}
}

// millisLongRows are the lists of more than 32 elements, which the engine reads
// through an index and not pair by pair (distinct, union, intersect and except),
// and the short ones, in the several forms a value can be written: a Time, a
// DateTime without an offset, and a DateTime at two zones; and tuples around
// them.
func millisLongRows() []millisRow {
	var rows []millisRow
	list := func(n, from int, format func(i int) string) string {
		parts := make([]string, 0, n)
		for i := from; i < from+n; i++ {
			parts = append(parts, format(i))
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	for _, f := range []struct {
		name         string
		sec, ms, mid func(i int) string
	}{
		{"Time", func(i int) string { return fmt.Sprintf("@T10:00:%02d", i) },
			func(i int) string { return fmt.Sprintf("@T10:00:%02d.000", i) },
			func(i int) string { return fmt.Sprintf("@T10:00:%02d.500", i) }},
		{"DateTime", func(i int) string { return fmt.Sprintf("@2020-01-01T10:00:%02d", i) },
			func(i int) string { return fmt.Sprintf("@2020-01-01T10:00:%02d.000", i) },
			func(i int) string { return fmt.Sprintf("@2020-01-01T10:00:%02d.500", i) }},
		{"DateTime across offsets", func(i int) string { return fmt.Sprintf("@2020-01-01T10:00:%02d-03:00", i) },
			func(i int) string { return fmt.Sprintf("@2020-01-01T13:00:%02d.000Z", i) },
			func(i int) string { return fmt.Sprintf("@2020-01-01T13:00:%02d.500Z", i) }},
	} {
		for _, n := range []int{10, 40} {
			size := fmt.Sprintf("%d elements", n)
			a := list(n, 0, f.sec)
			b := list(n, 0, f.ms)
			c := list(n, 0, f.mid)
			// Half of the elements are in common, the other half is new, so the
			// answers hold a value that is dropped and one that is kept.
			half := n / 2
			d := list(n, half, f.ms)
			add := func(expr, want string, control bool, spec string) {
				rows = append(rows, millisRow{expr: expr, want: want, control: control, spec: f.name + ", " + size + ": " + spec})
			}
			// distinct over the second form followed by the millisecond form.
			both := "{ " + listBody(a) + ", " + listBody(b) + " }"
			add("Count(distinct "+both+")", fmt.Sprint(n), false, "Appendix B, Distinct: every value written twice counts once")
			add("Count(distinct "+a+")", fmt.Sprint(n), true, "Appendix B, Distinct")
			mixed := "{ " + listBody(a) + ", " + listBody(c) + " }"
			add("Count(distinct "+mixed+")", fmt.Sprint(2*n), true, "Appendix B, Distinct: .500 is another value")
			add("Count("+a+" union "+b+")", fmt.Sprint(n), false, "Appendix B, Union: the duplicates are dropped")
			add("Count("+a+" union "+c+")", fmt.Sprint(2*n), true, "Appendix B, Union")
			add("Count("+a+" union "+d+")", fmt.Sprint(n+half), false, "Appendix B, Union: half in common")
			add("Count("+a+" intersect "+b+")", fmt.Sprint(n), false, "Appendix B, Intersect")
			add("Count("+a+" intersect "+c+")", "0", true, "Appendix B, Intersect: none is equal")
			add("Count("+a+" intersect "+d+")", fmt.Sprint(n-half), false, "Appendix B, Intersect: half in common")
			add("Count("+a+" except "+b+")", "0", false, "Appendix B, Except")
			add("Count("+a+" except "+c+")", fmt.Sprint(n), true, "Appendix B, Except: none is equal")
			add("Count("+a+" except "+d+")", fmt.Sprint(half), false, "Appendix B, Except: half is taken")
			add("Count("+b+" except "+a+")", "0", false, "Appendix B, Except")
			// The values kept: the last one in common is an element of the
			// intersection, the first not in the other is one of the difference.
			add(f.sec(n-1)+" in ("+a+" intersect "+d+")", "true", false, "Appendix B, Intersect: the last of the common ones is kept")
			add(f.sec(0)+" in ("+a+" except "+d+")", "true", true, "Appendix B, Except: the first one not in the other is kept")
			add(f.sec(n-1)+" in ("+a+" except "+d+")", "false", false, "Appendix B, Except: a common one is dropped")
			add("Max("+a+" union "+d+") = "+f.ms(n-1+half), "true", true, "Appendix B, Union: the largest of the new ones")
			add("Min("+a+" union "+d+") = "+f.ms(0), "true", false, "Appendix B, Union: the smallest")
			// Tuples around them.
			ta := tupleList(n, 0, f.sec)
			tb := tupleList(n, 0, f.ms)
			td := tupleList(n, half, f.ms)
			add("Count(distinct { "+listBody(ta)+", "+listBody(tb)+" })", fmt.Sprint(n), false, "Appendix B, Distinct for tuples")
			add("Count("+ta+" union "+tb+")", fmt.Sprint(n), false, "Appendix B, Union for tuples")
			add("Count("+ta+" intersect "+td+")", fmt.Sprint(n-half), false, "Appendix B, Intersect for tuples")
			add("Count("+ta+" except "+td+")", fmt.Sprint(half), false, "Appendix B, Except for tuples")
			add(ta+" = "+tb, "true", false, "Appendix B, Equal for lists of tuples")
		}
	}
	return rows
}

// listBody is the elements of a list literal, without its braces.
func listBody(list string) string { return list[2 : len(list)-2] }

func tupleList(n, from int, format func(i int) string) string {
	parts := make([]string, 0, n)
	for i := from; i < from+n; i++ {
		parts = append(parts, "Tuple { t: "+format(i)+", n: "+fmt.Sprint(i)+" }")
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

// millisRows is every hand row of the plan.
func millisRows() []millisRow {
	var rows []millisRow
	for _, g := range [][]millisRow{
		millisScalarRows(), millisCoarserRows(), millisSuiteRows(), millisIntervalRows(),
		millisListRows(), millisConstructorRows(), millisPhraseRows(), millisLongRows(),
		millisMeetsRows(),
	} {
		rows = append(rows, g...)
	}
	return rows
}

// millisAt evaluates expr at the offset (in seconds), compiled, or through the
// ELM the compiler writes and the importer reads back, and answers the text of
// the result.
func millisAt(t *testing.T, offset int, expr string, imported bool) string {
	t.Helper()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("", offset))
	src := "library M version '1.0'\ndefine R: " + expr + "\n"
	if !imported {
		v, err := NewEngine(WithEvaluationTimestamp(at)).EvaluateExpression(context.Background(), src, "R", nil, nil)
		if err != nil {
			return "error: " + err.Error()
		}
		return answerText(v)
	}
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
	ctx := eval.NewContext(context.Background(), lib)
	ctx.EvaluationTimestamp = at
	got, err := eval.NewEvaluator(ctx).EvaluateExpression("R")
	if err != nil {
		return "error: " + err.Error()
	}
	return answerText(got)
}

// checkMillis holds a row to its answer at both offsets.
func checkMillis(t *testing.T, r millisRow, imported bool) {
	t.Helper()
	if r.deferred != "" {
		return
	}
	for _, offset := range []int{minus0300, plus0530} {
		want := r.want
		if offset == plus0530 && r.want530 != "" {
			want = r.want530
		}
		if rest, ok := strings.CutPrefix(want, "= "); ok {
			if got := millisAt(t, offset, "(("+r.expr+") = ("+rest+"))", imported); got != "true" {
				t.Errorf("at %+ds, imported %v: %s is not %s (%s)\n  %s", offset, imported, r.expr, rest, got, r.spec)
			}
			continue
		}
		if got := millisAt(t, offset, r.expr, imported); got != want {
			t.Errorf("at %+ds, imported %v: %s = %s, want %s\n  %s", offset, imported, r.expr, got, want, r.spec)
		}
	}
}

// TestMillisByHand holds every hand row to the answer of the text. The corrected
// rows and the controls are separate subtests, so a run says how many of each
// the engine got right.
func TestMillisByHand(t *testing.T) {
	for _, kind := range []struct {
		name    string
		control bool
	}{{"corrected", false}, {"control", true}} {
		t.Run(kind.name, func(t *testing.T) {
			for _, r := range millisRows() {
				if r.control == kind.control {
					checkMillis(t, r, false)
				}
			}
		})
	}
}

// TestMillisThroughImportedELM holds representative rows to the same answers when
// the library is the ELM the compiler writes and the importer reads back: the
// importer builds its own nodes for the comparisons and the timing operators.
func TestMillisThroughImportedELM(t *testing.T) {
	for _, r := range []millisRow{
		{expr: "@T10:30:00 = @T10:30:00.000", want: "true"},
		{expr: "@T10:30:00 < @T10:30:00.500", want: "true"},
		{expr: "@T10:30:00 >= @T10:30:00.500", want: "false"},
		{expr: "@2020-01-01T10:30:00 = @2020-01-01T10:30:00.000", want: "true"},
		{expr: "@2020-01-01T10:30:00-03:00 = @2020-01-01T13:30:00.000Z", want: "true"},
		{expr: "@T10:30:00 ~ @T10:30:00.000", want: "true"},
		{expr: "@T10:30:00 same as @T10:30:00.000", want: "true"},
		{expr: "@T10:30:00 before @T10:30:00.500", want: "true"},
		{expr: "@T10:30:00 same second as @T10:30:00.500", want: "true"},
		{expr: "@T10:30:00 same millisecond as @T10:30:00.500", want: "null"},
		{expr: "@T10:30:00.250 between @T10:30:00 and @T10:30:01", want: "true"},
		{expr: "Interval[@T12:00:00.001, @T21:59:59.999] properly includes @T12:00:00", want: "false"},
		{expr: "@T12:00:00 properly included in Interval[@T12:00:00.001, @T21:59:59.999]", want: "false"},
		{expr: "Interval [@2017-09-01T00:00:00, @2017-09-01T00:00:00] included in Interval [@2017-09-01T00:00:00.000, @2017-12-30T23:59:59.999]", want: "true"},
		{expr: "Interval [@2017-09-01T00:00:00, @2017-09-01T00:00:00] included in millisecond of Interval [@2017-09-01T00:00:00.000, @2017-12-30T23:59:59.999]", want: "null"},
		{expr: "Interval[@T10:00:00, @T11:00:00] = Interval[@T10:00:00.000, @T11:00:00.000]", want: "true"},
		// Meets: the ending point against the predecessor of the starting point (CQL 1.5.3,
		// https://cql.hl7.org/N1A/09-b-cqlreference.html#meets): 10:30:00 is not 10:30:00.999,
		// the predecessor of 10:30:01.000, and it is 10:30:00.000, the predecessor of 10:30:00.001.
		{expr: "Interval[@T10:00:00, @T10:30:00] meets Interval[@T10:30:01.000, @T11:00:00]", want: "false"},
		{expr: "Interval[@T10:00:00, @T10:30:00] meets Interval[@T10:30:00.001, @T11:00:00]", want: "true"},
		{expr: "Interval[@T10:30:01.000, @T11:00:00] meets Interval[@T10:00:00, @T10:30:00]", want: "true"},
		{expr: "Interval[@T10:00:00, @T10:30:00] meets before Interval[@T10:30:01.000, @T11:00:00]", want: "false"},
		{expr: "Interval[@T10:30:01.000, @T11:00:00] meets after Interval[@T10:00:00, @T10:30:00]", want: "true"},
		{expr: "Interval[@T10:00:00, @T10:30:00] meets Interval[@T10:30:01, null)", want: "true"},
		{expr: "Interval[@T10:00:00, null) meets before Interval[@T11:00:00, @T12:00:00]", want: "null"},
		{expr: "Interval[@T10:00:00, null] meets before Interval[@T11:00:00, @T12:00:00]", want: "false"},
		{expr: "Interval[@T10:00, @T10:30] meets Interval[@T10:30:00.001, @T11:00:00]", want: "null"},
		{expr: "Interval[@T10:00:00, @T10:30:00] overlaps Interval[@T10:30:00.500, @T11:00:00]", want: "false"},
		{expr: "Interval(@T10:00:00, @T11:00:00] includes Interval[@T10:00:01.000, @T11:00:00.000]", want: "true"},
		{expr: "{ @T10:00:00 } = { @T10:00:00.000 }", want: "true"},
		{expr: "@T10:00:00 in { @T10:00:00.000 }", want: "true"},
		{expr: "Count(distinct { @T10:00:00, @T10:00:00.000, @T10:00:00.500 })", want: "2"},
		{expr: "Count({ @T10:00:00 } union { @T10:00:00.000 })", want: "1"},
		{expr: "Count({ @T10:00:00 } except { @T10:00:00.000 })", want: "0"},
		{expr: "Max({ @T10:00:00, @T10:00:00.500 }) = @T10:00:00.500", want: "true"},
		{expr: "Tuple { t: @T10:00:00 } = Tuple { t: @T10:00:00.000 }", want: "true"},
		{expr: "Time(10, 30, 0) = Time(10, 30, 0, 0)", want: "true"},
		{expr: "@T10:30 = @T10:30:00.000", want: "null"},
		// Deferred, a defect of the translator and not of this plan: elm/translator.go writes
		// `meets after` as a plain Meets, without its direction, so the imported library
		// answers true (the or of the two directions) where the text gives false:
		// Start(A) = 10:00:00 is not Successor(11:00:00).
		{expr: "Interval[@T10:00:00, @T10:30:00] meets after Interval[@T10:30:01, @T11:00:00]", want: "false", deferred: "the translator drops the direction of meets before and meets after"},
	} {
		r.spec = "imported ELM: " + specGuide
		checkMillis(t, r, true)
	}
}

// millisRewriteMeets walks the ELM the translator writes and gives every Meets node
// the type and the precision asked for: the way an ELM written by another translator
// names the direction and the precision of the operator.
func millisRewriteMeets(node any, typ, precision string) {
	switch n := node.(type) {
	case map[string]any:
		if n["type"] == "Meets" {
			n["type"] = typ
			if precision != "" {
				n["precision"] = precision
			}
		}
		for _, v := range n {
			millisRewriteMeets(v, typ, precision)
		}
	case []any:
		for _, v := range n {
			millisRewriteMeets(v, typ, precision)
		}
	}
}

// millisImportRewritten evaluates the library of `define R: expr`, translated to ELM
// with its Meets nodes rewritten, through the importer.
func millisImportRewritten(t *testing.T, expr, typ, precision string) string {
	t.Helper()
	src := "library M version '1.0'\ndefine R: " + expr + "\n"
	parsed, err := compiler.Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := elm.MarshalLibrary(elm.Translate(parsed))
	if err != nil {
		t.Fatal(err)
	}
	var tree any
	if err = json.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	millisRewriteMeets(tree, typ, precision)
	if raw, err = json.Marshal(tree); err != nil {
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
	ctx := eval.NewContext(context.Background(), lib)
	got, err := eval.NewEvaluator(ctx).EvaluateExpression("R")
	if err != nil {
		return "error: " + err.Error()
	}
	return answerText(got)
}

// TestMillisMeetsNodesThroughImportedELM builds the Meets, MeetsBefore and MeetsAfter
// nodes of ELM, with and without a precision, and holds the importer to the text
// (Meets, https://cql.hl7.org/N1A/09-b-cqlreference.html#meets): before is
// End(A) = Predecessor(Start(B)), after is Start(A) = Successor(End(B)), and Meets
// is the or of the two. The Meets of the translator is rewritten to each node.
func TestMillisMeetsNodesThroughImportedELM(t *testing.T) {
	const (
		secAgainstMs = "Interval[@T10:00:00, @T10:30:00] meets Interval[@T10:30:00.001, @T11:00:00]"
		msAgainstSec = "Interval[@T10:00:00.000, @T10:30:00.000] meets Interval[@T10:30:01, @T11:00:00]"
		secAgainstS  = "Interval[@T10:00:00, @T10:30:00] meets Interval[@T10:30:01.000, @T11:00:00]"
		reverse      = "Interval[@T10:30:01.000, @T11:00:00] meets Interval[@T10:00:00, @T10:30:00]"
		withNull     = "Interval[@T10:00:00, @T10:30:00] meets Interval[@T10:30:01, null)"
		openNull     = "Interval[@T10:00:00, null) meets Interval[@T11:00:00, @T12:00:00]"
		closedNull   = "Interval[@T10:00:00, null] meets Interval[@T11:00:00, @T12:00:00]"
	)
	for _, c := range []struct {
		expr, typ, precision, want, why string
	}{
		{secAgainstMs, "Meets", "", "true", "10:30:00 = 10:30:00.000, the predecessor of 10:30:00.001"},
		{secAgainstMs, "MeetsBefore", "", "true", "End(A) = Predecessor(Start(B))"},
		{secAgainstMs, "MeetsAfter", "", "false", "Start(A) = 10:00:00 is not 11:00:01"},
		{msAgainstSec, "Meets", "", "true", "10:30:00.000 = 10:30:00, the predecessor of 10:30:01"},
		{msAgainstSec, "MeetsBefore", "", "true", "End(A) = Predecessor(Start(B))"},
		{msAgainstSec, "MeetsAfter", "", "false", "Start(A) = 10:00:00.000 is not 11:00:01"},
		{secAgainstS, "Meets", "", "false", "10:30:00 is not 10:30:00.999"},
		{secAgainstS, "MeetsBefore", "", "false", "10:30:00 is not 10:30:00.999"},
		{secAgainstS, "MeetsAfter", "", "false", "10:00:00 is not 11:00:01"},
		{reverse, "Meets", "", "true", "Start(A) = 10:30:01.000 = Successor(10:30:00)"},
		{reverse, "MeetsBefore", "", "false", "End(A) = 11:00:00 is not 09:59:59"},
		{reverse, "MeetsAfter", "", "true", "Start(A) = 10:30:01.000 = Successor(10:30:00)"},
		{withNull, "Meets", "", "true", "true or null is true"},
		{withNull, "MeetsBefore", "", "true", "End(A) = Predecessor(10:30:01)"},
		{withNull, "MeetsAfter", "", "null", "End(B) is an open null: unknown"},
		{openNull, "MeetsBefore", "", "null", "End(A) is an open null: unknown"},
		{closedNull, "MeetsBefore", "", "false", "End(A) is the maximum of the type"},
		// With a precision, the comparison is at that precision.
		{msAgainstSec, "Meets", "Second", "true", "10:30:00 = Predecessor(10:30:01) at the second"},
		{msAgainstSec, "MeetsBefore", "Second", "true", "10:30:00 = Predecessor(10:30:01) at the second"},
		{msAgainstSec, "MeetsAfter", "Second", "false", "10:00:00 is not 11:00:01"},
		{secAgainstMs, "Meets", "Second", "false", "at the second both are 10:30:00, and the predecessor of 10:30:00 is 10:29:59"},
		{"Interval[@T10:00:00.000, @T10:30:00.000] meets Interval[@T10:30:00.001, @T11:00:00.000]", "MeetsBefore", "Millisecond", "true", "10:30:00.000 = Predecessor(10:30:00.001) at the millisecond"},
		{secAgainstMs, "MeetsBefore", "Millisecond", "null", "the second written by A is no millisecond: unknown at that precision"},
	} {
		if got := millisImportRewritten(t, c.expr, c.typ, c.precision); got != c.want {
			t.Errorf("%s as %s %s = %s, want %s (%s)", c.expr, c.typ, c.precision, got, c.want, c.why)
		}
	}
}

// TestMillisRowsAreInTheArea holds the corpus of the area `millis` to the rows of
// the hand tests: every expression of a row is a definition of the corpus, and the
// corpus holds nothing else, so the area and the tests cannot drift apart.
func TestMillisRowsAreInTheArea(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "snapshots", "millis.cql"))
	if err != nil {
		t.Fatal(err)
	}
	inArea := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^define D\d+: (.*)$`).FindAllStringSubmatch(string(raw), -1) {
		inArea[m[1]] = true
	}
	rows := map[string]bool{}
	for _, r := range millisRows() {
		if r.handOnly {
			if inArea[r.expr] {
				t.Errorf("%s is a row of the hand tests only, and a definition of millis.cql", r.expr)
			}
			continue
		}
		rows[r.expr] = true
		if !inArea[r.expr] {
			t.Errorf("%s is a row of the hand tests and not a definition of millis.cql", r.expr)
		}
	}
	for expr := range inArea {
		if !rows[expr] {
			t.Errorf("%s is a definition of millis.cql and not a row of the hand tests", expr)
		}
	}
}
