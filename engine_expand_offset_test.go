package cql

import (
	"context"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"
	"time"

	cqltypes "github.com/gofhir/cql/types"
	fptypes "github.com/gofhir/fhirpath/types"
)

// Plan 030 (docs/plans/030-expand-orders-by-instant.md): expand orders and cuts
// the partitions of a list of DateTime intervals by the instant each truncated
// bound starts at, with the offset it writes or the evaluation's.
//
// CQL 1.5.3, Expand (https://cql.hl7.org/N1A/09-b-cqlreference.html#expand):
// «the result is the set of intervals of size per that start on or after the
// lower boundary and end on or before the upper boundary», counted «from the
// starting boundary of the first input interval, ordered». A DateTime at the
// hour or finer is an instant, so the order, the first partition and the last
// one are those of the instants: 10:00+05:30 is 04:30Z, and a partition that
// starts at 12:30Z starts before a high of 13:00Z cut to the hour.
//
// Expected values come from the answers of the Java engine 5.8.0 and
// cql-execution 3.3.2 where both agree (expandReferenceRows, the probe of the
// plan, scratchpad r030), from the Java engine alone where a bound is a
// ToDateTime that writes no offset (cql-execution reads it as UTC), from the
// rule of the instants where no reference was asked, and from the model of
// TestExpandMatchesAnInstantModel, which knows nothing of the engine.

// expandInstants writes the answer of an expand as the instants of its bounds
// in UTC, the way the probe of the plan normalizes what the references answer:
// «{[a, b], [c, d]}» for intervals and «{a, b}» for points.
func expandInstants(v fptypes.Value) string {
	if v == nil {
		return "null"
	}
	l, ok := v.(cqltypes.List)
	if !ok {
		return "not a list: " + v.String()
	}
	parts := make([]string, 0, len(l.Values))
	for _, e := range l.Values {
		if iv, ok := e.(cqltypes.Interval); ok {
			if !iv.LowClosed || !iv.HighClosed {
				return "an open partition: " + e.String()
			}
			parts = append(parts, "["+instantOf(iv.Low)+", "+instantOf(iv.High)+"]")
			continue
		}
		parts = append(parts, instantOf(e))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// expandPrecisionOf is the unit every DateTime of an answer is written to, or
// "mixed" when they differ.
func expandPrecisionOf(v fptypes.Value) string {
	l, ok := v.(cqltypes.List)
	if !ok {
		return "not a list"
	}
	seen := ""
	note := func(b fptypes.Value) {
		dt, ok := b.(fptypes.DateTime)
		name := "not a DateTime"
		if ok {
			name = map[fptypes.DateTimePrecision]string{
				fptypes.DTHourPrecision: "hour", fptypes.DTMinutePrecision: "minute", fptypes.DTSecondPrecision: "second",
			}[dt.Precision()]
		}
		switch {
		case seen == "":
			seen = name
		case seen != name:
			seen = "mixed"
		}
	}
	for _, e := range l.Values {
		if iv, ok := e.(cqltypes.Interval); ok {
			note(iv.Low)
			note(iv.High)
			continue
		}
		note(e)
	}
	return seen
}

// expectExpandInstants holds expand to the instants it has to answer at each
// evaluation offset, written to the precision of unit.
func expectExpandInstants(t *testing.T, name, expr, unit string, wants map[int]string) {
	t.Helper()
	for offset, want := range wants {
		got := evalExpandAt(t, offset, expr)
		if text := expandInstants(got); text != want {
			t.Errorf("%s at %+ds: %s\n  = %s\n  want %s", name, offset, expr, text, want)
		} else if p := expandPrecisionOf(got); want != "{}" && p != unit {
			t.Errorf("%s at %+ds: %s\n  is written to %s, want %s", name, offset, expr, p, unit)
		}
	}
}

// expandReferenceRows are the expands of the probe of plan 030 that put bounds
// with different offsets next to each other, with the instants the references
// answer at -03:00 and +05:30 (scratchpad r030). Source "both": the Java
// engine and cql-execution give the same answer. Source "java": a ToDateTime
// writes no offset, cql-execution reads it as UTC and the Java engine reads it
// at the evaluation's, as the specification asks (CQL 1.5.3, ToDateTime: «If no
// timezone offset is supplied, the timezone offset of the evaluation request
// timestamp is assumed»). Each row is asked in both orders of the list by the
// probe itself (D37 and D38, D49 and D50, …). The rows the plan leaves out are
// not here: the day or coarser per, a ToDateTime cut inside the hour (D25 to
// D30, a decision of plan 026), and the pair -09:30 against Z in Java (D61 and
// D63), where Java depends on the order.
var expandReferenceRows = []struct{ id, source, unit, expr, want03, want0530 string }{
	{"D37", "both", "hour", "{ Interval[@2020-10-09T10:00:00+05:30, @2020-10-09T12:00:00+05:30], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] } per hour",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z], [2020-10-09T09:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T10:30:00Z], [2020-10-09T11:30:00Z, 2020-10-09T11:30:00Z], [2020-10-09T12:30:00Z, 2020-10-09T12:30:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z], [2020-10-09T09:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T10:30:00Z], [2020-10-09T11:30:00Z, 2020-10-09T11:30:00Z], [2020-10-09T12:30:00Z, 2020-10-09T12:30:00Z]}"},
	{"D38", "both", "hour", "{ Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[@2020-10-09T10:00:00+05:30, @2020-10-09T12:00:00+05:30] } per hour",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z], [2020-10-09T09:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T10:30:00Z], [2020-10-09T11:30:00Z, 2020-10-09T11:30:00Z], [2020-10-09T12:30:00Z, 2020-10-09T12:30:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z], [2020-10-09T09:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T10:30:00Z], [2020-10-09T11:30:00Z, 2020-10-09T11:30:00Z], [2020-10-09T12:30:00Z, 2020-10-09T12:30:00Z]}"},
	{"D40", "both", "hour", "{ Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[@2020-10-09T10:00:00+05:30, @2020-10-09T12:00:00+05:30] } per 2 hours",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T11:30:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T11:30:00Z]}"},
	{"D49", "both", "hour", "{ Interval[@2020-10-09T10:00:00+05:45, @2020-10-09T12:00:00+05:45], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] } per hour",
		"{[2020-10-09T04:15:00Z, 2020-10-09T04:15:00Z], [2020-10-09T05:15:00Z, 2020-10-09T05:15:00Z], [2020-10-09T06:15:00Z, 2020-10-09T06:15:00Z], [2020-10-09T07:15:00Z, 2020-10-09T07:15:00Z], [2020-10-09T08:15:00Z, 2020-10-09T08:15:00Z]}",
		"{[2020-10-09T04:15:00Z, 2020-10-09T04:15:00Z], [2020-10-09T05:15:00Z, 2020-10-09T05:15:00Z], [2020-10-09T06:15:00Z, 2020-10-09T06:15:00Z], [2020-10-09T07:15:00Z, 2020-10-09T07:15:00Z], [2020-10-09T08:15:00Z, 2020-10-09T08:15:00Z]}"},
	{"D50", "both", "hour", "{ Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[@2020-10-09T10:00:00+05:45, @2020-10-09T12:00:00+05:45] } per hour",
		"{[2020-10-09T04:15:00Z, 2020-10-09T04:15:00Z], [2020-10-09T05:15:00Z, 2020-10-09T05:15:00Z], [2020-10-09T06:15:00Z, 2020-10-09T06:15:00Z], [2020-10-09T07:15:00Z, 2020-10-09T07:15:00Z], [2020-10-09T08:15:00Z, 2020-10-09T08:15:00Z]}",
		"{[2020-10-09T04:15:00Z, 2020-10-09T04:15:00Z], [2020-10-09T05:15:00Z, 2020-10-09T05:15:00Z], [2020-10-09T06:15:00Z, 2020-10-09T06:15:00Z], [2020-10-09T07:15:00Z, 2020-10-09T07:15:00Z], [2020-10-09T08:15:00Z, 2020-10-09T08:15:00Z]}"},
	{"D52", "both", "hour", "{ Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[@2020-10-09T10:00:00+05:45, @2020-10-09T12:00:00+05:45] } per 2 hours",
		"{[2020-10-09T04:15:00Z, 2020-10-09T05:15:00Z], [2020-10-09T06:15:00Z, 2020-10-09T07:15:00Z]}",
		"{[2020-10-09T04:15:00Z, 2020-10-09T05:15:00Z], [2020-10-09T06:15:00Z, 2020-10-09T07:15:00Z]}"},
	{"D62", "both", "hour", "{ Interval[@2020-10-09T19:00:00Z, @2020-10-09T23:00:00Z], Interval[@2020-10-09T10:00:00-09:30, @2020-10-09T12:00:00-09:30] } per hour",
		"{[2020-10-09T19:00:00Z, 2020-10-09T19:00:00Z], [2020-10-09T20:00:00Z, 2020-10-09T20:00:00Z], [2020-10-09T21:00:00Z, 2020-10-09T21:00:00Z], [2020-10-09T22:00:00Z, 2020-10-09T22:00:00Z], [2020-10-09T23:00:00Z, 2020-10-09T23:00:00Z]}",
		"{[2020-10-09T19:00:00Z, 2020-10-09T19:00:00Z], [2020-10-09T20:00:00Z, 2020-10-09T20:00:00Z], [2020-10-09T21:00:00Z, 2020-10-09T21:00:00Z], [2020-10-09T22:00:00Z, 2020-10-09T22:00:00Z], [2020-10-09T23:00:00Z, 2020-10-09T23:00:00Z]}"},
	{"D64", "both", "hour", "{ Interval[@2020-10-09T19:00:00Z, @2020-10-09T23:00:00Z], Interval[@2020-10-09T10:00:00-09:30, @2020-10-09T12:00:00-09:30] } per 2 hours",
		"{[2020-10-09T19:00:00Z, 2020-10-09T20:00:00Z], [2020-10-09T21:00:00Z, 2020-10-09T22:00:00Z]}",
		"{[2020-10-09T19:00:00Z, 2020-10-09T20:00:00Z], [2020-10-09T21:00:00Z, 2020-10-09T22:00:00Z]}"},
	{"D97", "both", "hour", "{ Interval[@2020-10-09T10+05:30, @2020-10-09T12+05:30], Interval[@2020-10-09T05Z, @2020-10-09T09Z] } per hour",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D98", "both", "hour", "{ Interval[@2020-10-09T05Z, @2020-10-09T09Z], Interval[@2020-10-09T10+05:30, @2020-10-09T12+05:30] } per hour",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D100", "both", "hour", "{ Interval[@2020-10-09T05Z, @2020-10-09T09Z], Interval[@2020-10-09T10+05:30, @2020-10-09T12+05:30] } per 2 hours",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}"},
	{"D107", "both", "hour", "{ Interval[@2020-10-09T10+05:30, @2020-10-09T12+05:30], Interval[@2020-10-09T05Z, @2020-10-09T09Z] }",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D108", "both", "hour", "{ Interval[@2020-10-09T05Z, @2020-10-09T09Z], Interval[@2020-10-09T10+05:30, @2020-10-09T12+05:30] }",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D39", "both", "hour", "{ Interval[@2020-10-09T10:00:00+05:30, @2020-10-09T12:00:00+05:30], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] } per 2 hours",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T11:30:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T11:30:00Z]}"},
	{"D51", "both", "hour", "{ Interval[@2020-10-09T10:00:00+05:45, @2020-10-09T12:00:00+05:45], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] } per 2 hours",
		"{[2020-10-09T04:15:00Z, 2020-10-09T05:15:00Z], [2020-10-09T06:15:00Z, 2020-10-09T07:15:00Z]}",
		"{[2020-10-09T04:15:00Z, 2020-10-09T05:15:00Z], [2020-10-09T06:15:00Z, 2020-10-09T07:15:00Z]}"},
	{"D99", "both", "hour", "{ Interval[@2020-10-09T10+05:30, @2020-10-09T12+05:30], Interval[@2020-10-09T05Z, @2020-10-09T09Z] } per 2 hours",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}"},
	{"D1", "java", "hour", "{ Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T05:00:00Z], [2020-10-09T06:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T07:00:00Z], [2020-10-09T08:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T10:00:00Z, 2020-10-09T10:00:00Z], [2020-10-09T11:00:00Z, 2020-10-09T11:00:00Z], [2020-10-09T12:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T14:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T15:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z], [2020-10-09T09:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T10:30:00Z], [2020-10-09T11:30:00Z, 2020-10-09T11:30:00Z], [2020-10-09T12:30:00Z, 2020-10-09T12:30:00Z]}"},
	{"D2", "java", "hour", "{ Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T05:00:00Z], [2020-10-09T06:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T07:00:00Z], [2020-10-09T08:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T10:00:00Z, 2020-10-09T10:00:00Z], [2020-10-09T11:00:00Z, 2020-10-09T11:00:00Z], [2020-10-09T12:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T14:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T15:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z], [2020-10-09T09:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T10:30:00Z], [2020-10-09T11:30:00Z, 2020-10-09T11:30:00Z], [2020-10-09T12:30:00Z, 2020-10-09T12:30:00Z]}"},
	{"D3", "java", "hour", "{ Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] } per 2 hours",
		"{[2020-10-09T05:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T10:00:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T11:30:00Z]}"},
	{"D4", "java", "hour", "{ Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per 2 hours",
		"{[2020-10-09T05:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T10:00:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T09:30:00Z], [2020-10-09T10:30:00Z, 2020-10-09T11:30:00Z]}"},
	{"D13", "java", "hour", "{ Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T05:00:00Z], [2020-10-09T06:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T07:00:00Z], [2020-10-09T08:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T14:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T15:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D14", "java", "hour", "{ Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T05:00:00Z], [2020-10-09T06:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T07:00:00Z], [2020-10-09T08:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T14:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T15:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D15", "java", "hour", "{ Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] } per 2 hours",
		"{[2020-10-09T05:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}"},
	{"D16", "java", "hour", "{ Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per 2 hours",
		"{[2020-10-09T05:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}"},
	{"D73", "java", "hour", "{ Interval[ToDateTime('2020-10-09T10:00'), ToDateTime('2020-10-09T12:00')], Interval[@2020-10-09T05:00Z, @2020-10-09T09:00Z] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T05:00:00Z], [2020-10-09T06:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T07:00:00Z], [2020-10-09T08:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T14:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T15:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D74", "java", "hour", "{ Interval[@2020-10-09T05:00Z, @2020-10-09T09:00Z], Interval[ToDateTime('2020-10-09T10:00'), ToDateTime('2020-10-09T12:00')] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T05:00:00Z], [2020-10-09T06:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T07:00:00Z], [2020-10-09T08:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T14:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T15:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D75", "java", "hour", "{ Interval[ToDateTime('2020-10-09T10:00'), ToDateTime('2020-10-09T12:00')], Interval[@2020-10-09T05:00Z, @2020-10-09T09:00Z] } per 2 hours",
		"{[2020-10-09T05:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}"},
	{"D76", "java", "hour", "{ Interval[@2020-10-09T05:00Z, @2020-10-09T09:00Z], Interval[ToDateTime('2020-10-09T10:00'), ToDateTime('2020-10-09T12:00')] } per 2 hours",
		"{[2020-10-09T05:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}"},
	{"D85", "java", "hour", "{ Interval[ToDateTime('2020-10-09T10'), ToDateTime('2020-10-09T12')], Interval[@2020-10-09T05Z, @2020-10-09T09Z] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T05:00:00Z], [2020-10-09T06:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T07:00:00Z], [2020-10-09T08:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T14:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T15:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D86", "java", "hour", "{ Interval[@2020-10-09T05Z, @2020-10-09T09Z], Interval[ToDateTime('2020-10-09T10'), ToDateTime('2020-10-09T12')] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T05:00:00Z], [2020-10-09T06:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T07:00:00Z], [2020-10-09T08:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T14:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T15:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D87", "java", "hour", "{ Interval[ToDateTime('2020-10-09T10'), ToDateTime('2020-10-09T12')], Interval[@2020-10-09T05Z, @2020-10-09T09Z] } per 2 hours",
		"{[2020-10-09T05:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}"},
	{"D88", "java", "hour", "{ Interval[@2020-10-09T05Z, @2020-10-09T09Z], Interval[ToDateTime('2020-10-09T10'), ToDateTime('2020-10-09T12')] } per 2 hours",
		"{[2020-10-09T05:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}"},
	{"D95", "java", "hour", "{ Interval[ToDateTime('2020-10-09T10'), ToDateTime('2020-10-09T12')], Interval[@2020-10-09T05Z, @2020-10-09T09Z] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T05:00:00Z], [2020-10-09T06:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T07:00:00Z], [2020-10-09T08:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T14:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T15:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
	{"D96", "java", "hour", "{ Interval[@2020-10-09T05Z, @2020-10-09T09Z], Interval[ToDateTime('2020-10-09T10'), ToDateTime('2020-10-09T12')] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T05:00:00Z], [2020-10-09T06:00:00Z, 2020-10-09T06:00:00Z], [2020-10-09T07:00:00Z, 2020-10-09T07:00:00Z], [2020-10-09T08:00:00Z, 2020-10-09T08:00:00Z], [2020-10-09T09:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T14:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T15:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T07:30:00Z, 2020-10-09T07:30:00Z], [2020-10-09T08:30:00Z, 2020-10-09T08:30:00Z]}"},
}

func TestExpandOrdersAndCutsByInstant(t *testing.T) {
	for _, r := range expandReferenceRows {
		t.Run(r.id, func(t *testing.T) {
			expectExpandInstants(t, r.id, "expand "+r.expr, r.unit, map[int]string{minus0300: r.want03, plus0530: r.want0530})
		})
	}
}

// pieces is the answer of an expand whose partitions are one unit wide: «{[a, a], [b, b]}».
func pieces(starts ...string) string {
	parts := make([]string, len(starts))
	for i, s := range starts {
		parts[i] = "[" + s + ", " + s + "]"
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// points is the answer of the interval overload: «{a, b}».
func points(starts ...string) string { return "{" + strings.Join(starts, ", ") + "}" }

// TestExpandHandCasesByInstant are the cases of the plan by the rule of the
// instants, each worked out by hand from the start of the truncated bounds
// (the comment of each says how). Every list is asked in both orders.
func TestExpandHandCasesByInstant(t *testing.T) {
	both := func(want string) map[int]string { return map[int]string{minus0300: want, plus0530: want} }
	for _, c := range []struct {
		name, a, b, per, unit string
		wants                 map[int]string
	}{
		// 10+05:45 is 04:15Z and 12+05:45 is 06:15Z; 10+05:30 is 04:30Z and
		// 11+05:30 is 05:30Z. One run from the anchor 04:15Z, and its last
		// partition, 06:15Z, starts on the high 06:15Z.
		{"+05:45 against +05:30", "Interval[@2020-10-09T10+05:45, @2020-10-09T12+05:45]", "Interval[@2020-10-09T10+05:30, @2020-10-09T11+05:30]", " per hour", "hour",
			both(pieces("2020-10-09T04:15:00Z", "2020-10-09T05:15:00Z", "2020-10-09T06:15:00Z"))},
		// 23+05:30 of Dec 31 is 17:30Z; 02+05:30 of Jan 1 is 20:30Z of Dec 31, and
		// the second interval, 18Z to 01Z of Jan 1, joins it: a run from the anchor
		// 17:30Z whose partitions of two hours start at 17:30Z, 19:30Z, 21:30Z and
		// 23:30Z, the last one ending at 00:30Z of Jan 1, before the high 01Z.
		{"per 2 hours across the year", "Interval[@2020-12-31T23+05:30, @2021-01-01T02+05:30]", "Interval[@2020-12-31T18Z, @2021-01-01T01Z]", " per 2 hours", "hour",
			both("{[2020-12-31T17:30:00Z, 2020-12-31T18:30:00Z], [2020-12-31T19:30:00Z, 2020-12-31T20:30:00Z], [2020-12-31T21:30:00Z, 2020-12-31T22:30:00Z], [2020-12-31T23:30:00Z, 2021-01-01T00:30:00Z]}")},
		// An open low is the hour after it and an open high the hour before: the
		// first interval is the single hour 11+05:30 = 05:30Z, the second is 06Z to
		// 08Z, and it joins the first (06Z is within an hour of 05:30Z). The
		// partitions start at 05:30Z, 06:30Z and 07:30Z; 08:30Z is past the high 08Z.
		{"open bounds", "Interval(@2020-10-09T10+05:30, @2020-10-09T12+05:30)", "Interval(@2020-10-09T05Z, @2020-10-09T09Z)", " per hour", "hour",
			both(pieces("2020-10-09T05:30:00Z", "2020-10-09T06:30:00Z", "2020-10-09T07:30:00Z"))},
		// 10-09:30 is 19:30Z and 12-09:30 is 21:30Z; 18Z to 20Z comes first and the
		// run is 18Z to 21:30Z, from the anchor 18Z: 18Z, 19Z, 20Z and 21Z.
		{"-09:30 against Z", "Interval[@2020-10-09T10-09:30, @2020-10-09T12-09:30]", "Interval[@2020-10-09T18Z, @2020-10-09T20Z]", " per hour", "hour",
			both(pieces("2020-10-09T18:00:00Z", "2020-10-09T19:00:00Z", "2020-10-09T20:00:00Z", "2020-10-09T21:00:00Z"))},
		// 10+14:00 is 20Z of the day before and 11+14:00 is 21Z; the second starts
		// at 21Z (cut from 21:30Z) and ends at 23Z, which joins the first.
		{"+14:00 against Z", "Interval[@2020-10-09T10+14:00, @2020-10-09T11+14:00]", "Interval[@2020-10-08T21:30:00Z, @2020-10-08T23:00:00Z]", " per hour", "hour",
			both(pieces("2020-10-08T20:00:00Z", "2020-10-08T21:00:00Z", "2020-10-08T22:00:00Z", "2020-10-08T23:00:00Z"))},
		// An inverted range (round 1 of the code review): 10+05:30 is 04:30Z, and
		// 04:40Z cut to the hour is 04Z, before it. It starts first, so it anchors
		// the grid at 04:30Z, and 05Z to 07Z joins it (05Z is within an hour of
		// 04Z). From 04:30Z the partitions 04:30Z, 05:30Z and 06:30Z end by 07Z.
		{"an inverted range", "Interval[@2020-01-01T05Z, @2020-01-01T07Z]", "Interval[@2020-01-01T10+05:30, @2020-01-01T04:40Z]", " per hour", "hour",
			both(pieces("2020-01-01T04:30:00Z", "2020-01-01T05:30:00Z", "2020-01-01T06:30:00Z"))},
		// A partition across the join of two intervals: 10+05:30 to 12+05:30 is 04:30Z to
		// 06:30Z and 07Z to 09Z follows, within the hour after 06:30Z (07:30Z). They make
		// one run, 04:30Z to 10Z, and of two hours from 04:30Z the pieces 04:30Z and
		// 06:30Z lie in it; the second one lies in neither interval alone.
		{"a partition across the join", "Interval[@2020-10-09T10+05:30, @2020-10-09T12+05:30]", "Interval[@2020-10-09T07Z, @2020-10-09T09Z]", " per 2 hours", "hour",
			both("{[2020-10-09T04:30:00Z, 2020-10-09T05:30:00Z], [2020-10-09T06:30:00Z, 2020-10-09T07:30:00Z]}")},
		// The high of the run is the later by instant: the first interval ends at
		// 12+05:30 = 06:30Z, the second at 13+05:45 = 07:15Z, and as written the two hours
		// overlap. From the anchor 10+05:45 = 04:15Z the pieces of two hours are 04:15Z
		// and 06:15Z, which ends at 07:15Z, the high of the second.
		{"the later high by instant", "Interval[@2020-10-09T10+05:45, @2020-10-09T12+05:30]", "Interval[@2020-10-09T11+05:45, @2020-10-09T13+05:45]", " per 2 hours", "hour",
			both("{[2020-10-09T04:15:00Z, 2020-10-09T05:15:00Z], [2020-10-09T06:15:00Z, 2020-10-09T07:15:00Z]}")},
		// Two intervals apart: 10+05:30 to 12+05:30 is 04:30Z to 06:30Z, and 09Z to
		// 11Z follows. The grid is the anchor 04:30Z plus whole hours, so the second
		// interval is covered from 09:30Z, the first partition on or after 09Z, and
		// 10:30Z is the last that ends by 11Z.
		{"apart, +05:30 against Z", "Interval[@2020-10-09T10+05:30, @2020-10-09T12+05:30]", "Interval[@2020-10-09T09Z, @2020-10-09T11Z]", " per hour", "hour",
			both(pieces("2020-10-09T04:30:00Z", "2020-10-09T05:30:00Z", "2020-10-09T06:30:00Z", "2020-10-09T09:30:00Z", "2020-10-09T10:30:00Z"))},
		// The same cut at the minute: 10:00+05:30 is 04:30Z, 10:30+05:45 is 04:45Z;
		// ends 04:50Z and 11:00+05:45 = 05:15Z, per 30 minutes from 04:30Z.
		{"minutes, +05:30 against +05:45", "Interval[@2020-10-09T10:00+05:30, @2020-10-09T10:20+05:30]", "Interval[@2020-10-09T10:30+05:45, @2020-10-09T11:00+05:45]", " per 15 minutes", "minute",
			both("{[2020-10-09T04:30:00Z, 2020-10-09T04:44:00Z], [2020-10-09T04:45:00Z, 2020-10-09T04:59:00Z], [2020-10-09T05:00:00Z, 2020-10-09T05:14:00Z]}")},
	} {
		first, second := c.a+", "+c.b, c.b+", "+c.a
		for _, list := range []string{first, second} {
			expectExpandInstants(t, c.name, "expand { "+list+" }"+c.per, c.unit, c.wants)
		}
	}
}

// TestExpandASingleIntervalByInstant: the last partition and the first one of
// an interval alone are those of the instants too (plan 030, round 1, finding 1).
func TestExpandASingleIntervalByInstant(t *testing.T) {
	// 12+05:30 is 06:30Z: the partitions of 05Z and 06Z start by it.
	expectExpandInstants(t, "list of one", "expand { Interval[@2020-10-09T05Z, @2020-10-09T12+05:30] } per hour", "hour",
		map[int]string{minus0300: pieces("2020-10-09T05:00:00Z", "2020-10-09T06:00:00Z"), plus0530: pieces("2020-10-09T05:00:00Z", "2020-10-09T06:00:00Z")})
	// The interval overload: from 10+05:30 = 04:30Z to the last partition that
	// starts by 13Z, the one of 12:30Z (18+05:30).
	want := points("2020-10-09T04:30:00Z", "2020-10-09T05:30:00Z", "2020-10-09T06:30:00Z", "2020-10-09T07:30:00Z", "2020-10-09T08:30:00Z",
		"2020-10-09T09:30:00Z", "2020-10-09T10:30:00Z", "2020-10-09T11:30:00Z", "2020-10-09T12:30:00Z")
	expectExpandInstants(t, "points", "expand Interval[@2020-10-09T10+05:30, @2020-10-09T13Z] per hour", "hour",
		map[int]string{minus0300: want, plus0530: want})
	// A DateTime with no offset is at the evaluation's: 10:00:00 is 04:30Z at
	// +05:30, and 13:00Z at -03:00, where the interval is a single hour.
	expectExpandInstants(t, "ToDateTime low", "expand { Interval[ToDateTime('2020-10-09T10:00:00'), @2020-10-09T13:00:00Z] } per hour", "hour",
		map[int]string{minus0300: pieces("2020-10-09T13:00:00Z"), plus0530: pieces(
			"2020-10-09T04:30:00Z", "2020-10-09T05:30:00Z", "2020-10-09T06:30:00Z", "2020-10-09T07:30:00Z", "2020-10-09T08:30:00Z",
			"2020-10-09T09:30:00Z", "2020-10-09T10:30:00Z", "2020-10-09T11:30:00Z", "2020-10-09T12:30:00Z")})
}

// The model of the property below. It knows nothing of the engine, of funcs or
// of types: only instants in seconds and the rule of the plan.
//
// Each interval has two bounds written to the same precision (an hour, a minute
// or a second), each at an instant, in the offset Z, +05:30, +05:45, -09:30,
// +14:00 or none (the evaluation's), and open or closed. The first instant of
// the interval is its low, or one precision after it when it is open (the
// successor); its last is its high, or one precision before it when it is open
// (the predecessor). Both are cut down to per's unit in the clock of the offset
// they are written in. An interval whose cut low is after its cut high is left
// out of the draw, and one written coarser than per's unit contributes nothing.
//
// What the answer has to be is stated apart from how to make it. Let the spans
// be [low, high + unit) of the cut bounds, and the run of spans the union of
// those that overlap or touch. The anchor is the earliest cut low of the list.
// A partition is [p, p + per), and:
//
//	containment: every partition of the answer lies in one run;
//	maximality:  every p = anchor + k * per whose partition lies in a run is in the answer;
//	order:       the answer is the same for every order of the list.
type xBound struct {
	at     int64 // instant, seconds since the epoch
	offset int   // seconds east of UTC of the clock it is written in
	none   bool  // written with no offset: the evaluation's
	closed bool
}

type xInterval struct {
	low, high xBound
	unit      int64 // seconds of the precision the bounds are written to
}

func (iv xInterval) first() int64 {
	if iv.low.closed {
		return iv.low.at
	}
	return iv.low.at + iv.unit
}

func (iv xInterval) last() int64 {
	if iv.high.closed {
		return iv.high.at
	}
	return iv.high.at - iv.unit
}

func (b xBound) text(unit int64) string {
	layout := map[int64]string{3600: "2006-01-02T15", 60: "2006-01-02T15:04", 1: "2006-01-02T15:04:05"}[unit]
	clock := time.Unix(b.at, 0).UTC().Add(time.Duration(b.offset) * time.Second).Format(layout)
	switch {
	case b.none:
		return "ToDateTime('" + clock + "')"
	case b.offset == 0:
		return "@" + clock + "Z"
	}
	sign, minutes := "+", b.offset/60
	if minutes < 0 {
		sign, minutes = "-", -minutes
	}
	return fmt.Sprintf("@%s%s%02d:%02d", clock, sign, minutes/60, minutes%60)
}

func (iv xInterval) cql() string {
	open, closeB := "(", ")"
	if iv.low.closed {
		open = "["
	}
	if iv.high.closed {
		closeB = "]"
	}
	return "Interval" + open + iv.low.text(iv.unit) + ", " + iv.high.text(iv.unit) + closeB
}

// xModel is the answer in the form expandInstants writes it, for a list or for
// the points of an interval alone.
func xModel(list []xInterval, unit, step int64, points bool) string {
	type span struct{ lo, hi int64 }
	var spans []span
	anchor, anchored := int64(0), false
	for _, iv := range list {
		if iv.unit > unit {
			continue
		}
		lo, hi := cutTo(iv.first(), iv.low.offset, unit), cutTo(iv.last(), iv.high.offset, unit)
		spans = append(spans, span{lo, hi + unit})
		if !anchored || lo < anchor {
			anchor, anchored = lo, true
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].lo < spans[j].lo })
	var runs []span
	for _, s := range spans {
		if n := len(runs); n > 0 && s.lo <= runs[n-1].hi {
			runs[n-1].hi = max(runs[n-1].hi, s.hi)
			continue
		}
		runs = append(runs, s)
	}
	const layout = "2006-01-02T15:04:05Z"
	var parts []string
	for _, r := range runs {
		first := anchor + (r.lo-anchor+step-1)/step*step
		for p := first; p+step <= r.hi; p += step {
			at := time.Unix(p, 0).UTC().Format(layout)
			if points {
				parts = append(parts, at)
			} else {
				parts = append(parts, "["+at+", "+time.Unix(p+step-unit, 0).UTC().Format(layout)+"]")
			}
		}
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// TestExpandMatchesAnInstantModel holds expand to the model over lists drawn
// with a fixed seed, in every order for a list of up to three intervals and in
// six for four, including a list of one and the interval overload of one. Every
// list is valid by construction; what is drawn and what is left out is reported.
func TestExpandMatchesAnInstantModel(t *testing.T) {
	parallelUnlessRewriting(t)
	const (
		seed      = 20261202
		perOffset = 800
		chunk     = 150
		minLists  = 80 // of each: lists that join something, lists that stay apart, lists of one
	)
	zones := []int{0, 5*3600 + 30*60, 5*3600 + 45*60, -(9*3600 + 30*60), 14 * 3600, 0}
	const none = 5 // the index of the zone written with no offset
	pers := []struct {
		text         string
		unit, amount int64
	}{
		{" per hour", 3600, 1}, {" per 2 hours", 3600, 2}, {" per 3 hours", 3600, 3},
		{" per minute", 60, 1}, {" per 15 minutes", 60, 15}, {" per 90 minutes", 60, 90},
		{" per second", 1, 1}, {" per 30 seconds", 1, 30},
	}
	base := time.Date(2020, 10, 9, 12, 0, 0, 0, time.UTC).Unix()
	started := time.Now()

	for _, evaluation := range expandOffsets {
		rng := rand.New(rand.NewSource(seed))
		type drawn struct {
			list  []xInterval
			per   int
			point bool
		}
		var lists []drawn
		rejected, joins, apart, singles := 0, 0, 0, 0
		for len(lists) < perOffset {
			per := rng.Intn(len(pers))
			unit, step := pers[per].unit, pers[per].unit*pers[per].amount
			n := 1 + rng.Intn(4)
			var list []xInterval
			for len(list) < n {
				prec := []int64{3600, 60, 1}[rng.Intn(3)]
				if rng.Intn(5) != 0 && prec > unit {
					prec = unit // mostly at per's precision or finer
				}
				a := base + int64(rng.Intn(10))*step + int64(rng.Intn(int(max(unit/prec, 1))))*prec
				b := a + int64(rng.Intn(6))*step + int64(rng.Intn(int(max(unit/prec, 1))))*prec
				zl, zh := rng.Intn(len(zones)), rng.Intn(len(zones))
				bound := func(t int64, z int) xBound {
					off := zones[z]
					if z == none {
						off = evaluation
					}
					return xBound{at: cutTo(t, off, prec), offset: off, none: z == none, closed: rng.Intn(4) != 0}
				}
				iv := xInterval{low: bound(a, zl), high: bound(b, zh), unit: prec}
				if iv.first() > iv.last() || cutTo(iv.first(), iv.low.offset, unit) > cutTo(iv.last(), iv.high.offset, unit) {
					rejected++
					continue
				}
				list = append(list, iv)
			}
			contributes := false
			for _, iv := range list {
				contributes = contributes || iv.unit <= unit
			}
			if !contributes {
				rejected++
				continue
			}
			d := drawn{list: list, per: per, point: n == 1 && rng.Intn(3) == 0}
			lists = append(lists, d)
			whole := xModel(list, unit, step, false)
			switch {
			case n == 1:
				singles++
			case strings.Count(whole, "[") > 0 && xRuns(list, unit) < len(list):
				joins++
			default:
				apart++
			}
		}
		t.Logf("at %+ds: %d lists drawn, %d draws left out (empty or cut inside out), %d of one interval, %d that join, %d that do not",
			evaluation, len(lists), rejected, singles, joins, apart)
		if singles < minLists || joins < minLists || apart < minLists {
			t.Errorf("at %+ds: the population holds %d lists of one, %d that join and %d that stay apart: too few of one kind", evaluation, singles, joins, apart)
		}

		engine := NewEngine(WithEvaluationTimestamp(time.Date(2020, 6, 1, 12, 0, 0, 0, time.FixedZone("", evaluation))))
		type asked struct{ expr, want, unit string }
		var queue []asked
		for _, d := range lists {
			p := pers[d.per]
			unit, step := p.unit, p.unit*p.amount
			want := xModel(d.list, unit, step, d.point)
			name := map[int64]string{3600: "hour", 60: "minute", 1: "second"}[unit]
			for _, order := range xOrders(d.list, rng) {
				exprs := make([]string, len(order))
				for i, iv := range order {
					exprs[i] = iv.cql()
				}
				if d.point {
					queue = append(queue, asked{"expand " + exprs[0] + p.text, want, name})
				} else {
					queue = append(queue, asked{"expand { " + strings.Join(exprs, ", ") + " }" + p.text, want, name})
				}
			}
		}
		failures := 0
		report := func(a asked, got string) {
			failures++
			if failures <= 10 {
				t.Errorf("at %+ds: %s\n  = %s\n  want %s", evaluation, a.expr, got, a.want)
			}
		}
		for from := 0; from < len(queue); from += chunk {
			to := min(from+chunk, len(queue))
			var src strings.Builder
			src.WriteString("library P\n")
			for i := from; i < to; i++ {
				fmt.Fprintf(&src, "define L%d: %s\n", i, queue[i].expr)
			}
			results, err := engine.EvaluateLibrary(context.Background(), src.String(), nil, nil)
			if err != nil {
				for i := from; i < to; i++ {
					got, err := engine.EvaluateExpression(context.Background(), "library P\ndefine L: "+queue[i].expr+"\n", "L", nil, nil)
					if err != nil {
						report(queue[i], "error: "+err.Error())
					} else if text := expandInstants(got); text != queue[i].want || (text != "{}" && expandPrecisionOf(got) != queue[i].unit) {
						report(queue[i], text+" at "+expandPrecisionOf(got))
					}
				}
				continue
			}
			for i := from; i < to; i++ {
				got := results[fmt.Sprintf("L%d", i)]
				if text := expandInstants(got); text != queue[i].want || (text != "{}" && expandPrecisionOf(got) != queue[i].unit) {
					report(queue[i], text+" at "+expandPrecisionOf(got))
				}
			}
		}
		if failures > 0 {
			t.Errorf("at %+ds: %d of %d expansions differ from the model", evaluation, failures, len(queue))
		}
		t.Logf("at %+ds: %d expansions evaluated", evaluation, len(queue))
	}
	t.Logf("took %s", time.Since(started).Round(time.Millisecond))
}

// xRuns is how many runs the spans of the list make (the model's own count),
// to tell the lists that join something from the ones that stay apart.
func xRuns(list []xInterval, unit int64) int {
	type span struct{ lo, hi int64 }
	var spans []span
	for _, iv := range list {
		if iv.unit > unit {
			continue
		}
		spans = append(spans, span{cutTo(iv.first(), iv.low.offset, unit), cutTo(iv.last(), iv.high.offset, unit) + unit})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].lo < spans[j].lo })
	runs := 0
	for i, s := range spans {
		if i == 0 || s.lo > spans[runs-1].hi {
			spans[runs] = s
			runs++
		} else {
			spans[runs-1].hi = max(spans[runs-1].hi, s.hi)
		}
	}
	return runs
}

// xOrders is every order of the list when it has up to three intervals, and
// six of them (the draw, its reverse and four shuffles) when it has four.
func xOrders(list []xInterval, rng *rand.Rand) [][]xInterval {
	var out [][]xInterval
	var permute func(k int, cur []xInterval)
	permute = func(k int, cur []xInterval) {
		if k == len(cur) {
			out = append(out, append([]xInterval(nil), cur...))
			return
		}
		for i := k; i < len(cur); i++ {
			cur[k], cur[i] = cur[i], cur[k]
			permute(k+1, cur)
			cur[k], cur[i] = cur[i], cur[k]
		}
	}
	if len(list) <= 3 {
		permute(0, append([]xInterval(nil), list...))
		return out
	}
	rev := make([]xInterval, len(list))
	for i, iv := range list {
		rev[len(list)-1-i] = iv
	}
	out = append(out, list, rev)
	for range 4 {
		shuffled := append([]xInterval(nil), list...)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		out = append(out, shuffled)
	}
	return out
}
