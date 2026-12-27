package cql

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gofhir/cql/eval"
	cqltypes "github.com/gofhir/cql/types"
	fptypes "github.com/gofhir/fhirpath/types"
)

// Plan 029 (docs/plans/029-collapse-keeps-every-interval.md): collapse does not
// lose an interval when a DateTime writes no offset (ToDateTime, DateTime(...)
// or a FHIR dateTime): such a value carries the evaluation's offset, and the
// order of the list is the order of its instants.
//
// CQL 1.5.3, Collapse (https://cql.hl7.org/N1A/09-b-cqlreference.html#collapse):
// «The collapse operator returns the unique set of intervals that completely
// covers the ranges present in the given list of intervals. In other words,
// adjacent intervals within a sorted list are merged if they either overlap or
// meet.» An interval of the input that the result does not cover contradicts
// «completely covers». CQL 1.5.3, ToDateTime: «If no timezone offset is
// supplied, the timezone offset of the evaluation request timestamp is
// assumed.» The Author's Guide, Date and Time Literals
// (https://cql.hl7.org/N1A/02-authorsguide.html), says the same of the literal.
//
// Expected values come from the specification, from the answers of the Java
// engine 5.8.0 where it follows it (plan 029, probe of 135 expressions), and
// from the model of TestCollapseMatchesAnInstantModel, which knows nothing of
// the engine. At -03:00 a value written at 10:00:00 with no offset is 13:00Z; at
// +05:30 it is 04:30Z.

// collapseInstants writes the answer of a collapse as the instants of its
// bounds in UTC, the way the probes of the plan normalize what the references
// answer: «{[a, b], (c, d]}». A bound coarser than the hour has no instant of
// its own and is written as it is.
func collapseInstants(v fptypes.Value) string {
	if v == nil {
		return "null"
	}
	l, ok := v.(cqltypes.List)
	if !ok {
		return "not a list: " + v.String()
	}
	parts := make([]string, 0, len(l.Values))
	for _, e := range l.Values {
		iv, ok := e.(cqltypes.Interval)
		if !ok {
			return "not an interval: " + e.String()
		}
		open, closeB := "(", ")"
		if iv.LowClosed {
			open = "["
		}
		if iv.HighClosed {
			closeB = "]"
		}
		parts = append(parts, open+instantOf(iv.Low)+", "+instantOf(iv.High)+closeB)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func instantOf(v fptypes.Value) string {
	dt, ok := v.(fptypes.DateTime)
	if !ok || dt.Precision() < fptypes.DTHourPrecision {
		return answerText(v)
	}
	return dt.ToTime().UTC().Format("2006-01-02T15:04:05Z")
}

// expectCollapseInstants holds the instants of collapse at each evaluation offset.
func expectCollapseInstants(t *testing.T, expr string, wants map[int]string) {
	t.Helper()
	for offset, want := range wants {
		if got := collapseInstants(evalExpandAt(t, offset, expr)); got != want {
			t.Errorf("at %+ds: %s\n  = %s\n  want %s", offset, expr, got, want)
		}
	}
}

// utcAt is the instant «2020-10-09T<hhmmss>Z» written in the clock of offset,
// the way ToDateTime and DateTime(...) take it with no offset of their own.
func utcAt(offset int, hms string) string {
	at, err := time.Parse("2006-01-02T15:04:05Z", "2020-10-09T"+hms+"Z")
	if err != nil {
		panic(err)
	}
	return at.In(time.FixedZone("", offset)).Format("2006-01-02T15:04:05")
}

// toDateTimeAt is ToDateTime of the clock that reads hms (UTC) at offset.
func toDateTimeAt(offset int, hms string) string {
	return "ToDateTime('" + utcAt(offset, hms) + "')"
}

func zAt(hms string) string { return "@2020-10-09T" + hms + "Z" }

func ivl(low, high string) string { return "Interval[" + low + ", " + high + "]" }

func permutations3(a, b, c string) [][3]string {
	return [][3]string{{a, b, c}, {a, c, b}, {b, a, c}, {b, c, a}, {c, a, b}, {c, b, a}}
}

// javaRows are the 72 collapses of the probe of plan 029 that put a ToDateTime
// or a DateTime(...) with no offset next to bounds in Z, in both orders and at
// per omitted, hour and minute: the instants the Java engine 5.8.0 answers at
// -03:00 and +05:30 (scratchpad r029, table.tsv). Java answers every one of them
// as the specification reads, except in the rows of dateTimeAtTheHour.
var javaRows = []struct{ id, expr, want03, want0530 string }{
	{"D1", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D2", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D3", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D4", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D5", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D6", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D7", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D8", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D9", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D10", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D11", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D12", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D13", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z] }",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D14", "collapse { Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] }",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D15", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z] } per hour",
		"{[2020-10-09T11:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D16", "collapse { Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] } per hour",
		"{[2020-10-09T11:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D17", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z] } per minute",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D18", "collapse { Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] } per minute",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D19", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z] }",
		"{[2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D20", "collapse { Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] }",
		"{[2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D21", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z] } per hour",
		"{[2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D22", "collapse { Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] } per hour",
		"{[2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D23", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z] } per minute",
		"{[2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D24", "collapse { Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')] } per minute",
		"{[2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D25", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D26", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D27", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D28", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D29", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D30", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	{"D31", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D32", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D33", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D34", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D35", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D36", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	{"D37", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z] }",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D38", "collapse { Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] }",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D39", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z] } per hour",
		"{[2020-10-09T11:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D40", "collapse { Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] } per hour",
		"{[2020-10-09T11:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D41", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z] } per minute",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D42", "collapse { Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] } per minute",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D43", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z] }",
		"{[2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D44", "collapse { Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] }",
		"{[2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D45", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z] } per hour",
		"{[2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D46", "collapse { Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] } per hour",
		"{[2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D47", "collapse { Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)], Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z] } per minute",
		"{[2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D48", "collapse { Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z], Interval[DateTime(2020,10,9,10), DateTime(2020,10,9,10)] } per minute",
		"{[2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D49", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T13:00:00Z]}"},
	{"D50", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T13:00:00Z]}"},
	{"D51", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T13:00:00Z]}"},
	{"D52", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T13:00:00Z]}"},
	{"D53", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T13:00:00Z]}"},
	{"D54", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T13:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T13:00:00Z]}"},
	{"D55", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T09:00:00Z]}"},
	{"D56", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] }",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T09:00:00Z]}"},
	{"D57", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T09:00:00Z]}"},
	{"D58", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per hour",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T09:00:00Z]}"},
	{"D59", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T09:00:00Z]}"},
	{"D60", "collapse { Interval[@2020-10-09T05:00:00Z, @2020-10-09T09:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per minute",
		"{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T09:00:00Z]}"},
	{"D61", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z] }",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D62", "collapse { Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] }",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D63", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z] } per hour",
		"{[2020-10-09T11:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D64", "collapse { Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per hour",
		"{[2020-10-09T11:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D65", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z] } per minute",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D66", "collapse { Interval[@2020-10-09T11:00:00Z, @2020-10-09T12:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per minute",
		"{[2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	{"D67", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z] }",
		"{[2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D68", "collapse { Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] }",
		"{[2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D69", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z] } per hour",
		"{[2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D70", "collapse { Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per hour",
		"{[2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D71", "collapse { Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')], Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z] } per minute",
		"{[2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	{"D72", "collapse { Interval[@2020-10-09T13:00:00Z, @2020-10-09T14:00:00Z], Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T12:00:00')] } per minute",
		"{[2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T06:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
}

func TestCollapseKeepsEveryIntervalWithNoOffset(t *testing.T) {
	for _, r := range javaRows {
		want03, want0530 := r.want03, r.want0530
		if w, ok := dateTimeAtTheHour[r.id]; ok {
			want03, want0530 = w.want03, w.want0530
		}
		expectCollapseInstants(t, r.expr, map[int]string{minus0300: want03, plus0530: want0530})
	}
}

// Every permutation of three intervals gives the same answer: a ToDateTime next
// to bounds in Z is ordered by its instant, whatever the order it is written in.
// A bound meets the next one when they are one second apart (per omitted: the
// coarsest precision of the bounds, which is the second), and per minute reaches
// as far as the minute.
func TestCollapseDoesNotDependOnTheOrderWithNoOffset(t *testing.T) {
	type row struct {
		offset int
		// The chain: p is the ToDateTime, q ends a second before it, r starts a
		// second after it ends.
		p, q, r  string
		per      string
		wantList string
	}
	pAt := func(offset int, from, to string) string {
		return ivl(toDateTimeAt(offset, from), toDateTimeAt(offset, to))
	}
	rows := []row{
		// -03:00: the ToDateTime 10:00:00 is 13:00:00Z.
		{minus0300, pAt(minus0300, "13:00:00", "14:00:00"), ivl(zAt("05:00:00"), zAt("12:59:59")), ivl(zAt("14:00:01"), zAt("15:00:00")), "",
			"{[2020-10-09T05:00:00Z, 2020-10-09T15:00:00Z]}"},
		{minus0300, pAt(minus0300, "13:00:00", "14:00:00"), ivl(zAt("05:00:00"), zAt("12:59:59")), ivl(zAt("14:00:02"), zAt("15:00:00")), "",
			"{[2020-10-09T05:00:00Z, 2020-10-09T14:00:00Z], [2020-10-09T14:00:02Z, 2020-10-09T15:00:00Z]}"},
		{minus0300, pAt(minus0300, "13:00:00", "14:00:00"), ivl(zAt("05:00:00"), zAt("12:59:59")), ivl(zAt("14:00:02"), zAt("15:00:00")), " per minute",
			"{[2020-10-09T05:00:00Z, 2020-10-09T15:00:00Z]}"},
		// +05:30: the ToDateTime 10:00:00 is 04:30:00Z.
		{plus0530, pAt(plus0530, "04:30:00", "05:30:00"), ivl(zAt("00:00:00"), zAt("04:29:59")), ivl(zAt("05:30:01"), zAt("08:00:00")), "",
			"{[2020-10-09T00:00:00Z, 2020-10-09T08:00:00Z]}"},
		{plus0530, pAt(plus0530, "04:30:00", "05:30:00"), ivl(zAt("00:00:00"), zAt("04:29:59")), ivl(zAt("05:30:02"), zAt("08:00:00")), "",
			"{[2020-10-09T00:00:00Z, 2020-10-09T05:30:00Z], [2020-10-09T05:30:02Z, 2020-10-09T08:00:00Z]}"},
		{plus0530, pAt(plus0530, "04:30:00", "05:30:00"), ivl(zAt("00:00:00"), zAt("04:29:59")), ivl(zAt("05:30:02"), zAt("08:00:00")), " per minute",
			"{[2020-10-09T00:00:00Z, 2020-10-09T08:00:00Z]}"},
	}
	for _, r := range rows {
		for _, p := range permutations3(r.p, r.q, r.r) {
			expectCollapseInstants(t, "collapse { "+p[0]+", "+p[1]+", "+p[2]+" }"+r.per, map[int]string{r.offset: r.wantList})
		}
	}
}

// Bounds in Z, -03:00 and +05:30 next to a ToDateTime, in the six orders of the
// list: at -03:00 the ToDateTime is 13:00:00Z and all of it is one interval to
// 15:00:00Z; at +05:30 it is 04:30:00Z, and the interval it starts stays apart
// from the two that follow.
func TestCollapseOrdersWrittenOffsetsNextToNoOffset(t *testing.T) {
	a := ivl("ToDateTime('2020-10-09T10:00:00')", "ToDateTime('2020-10-09T10:30:00')")
	b := ivl("@2020-10-09T19:00:01+05:30", "@2020-10-09T19:30:00+05:30") // 13:30:01Z to 14:00:00Z
	c := ivl("@2020-10-09T11:00:01-03:00", "@2020-10-09T12:00:00-03:00") // 14:00:01Z to 15:00:00Z
	wants := map[int]string{
		minus0300: "{[2020-10-09T13:00:00Z, 2020-10-09T15:00:00Z]}",
		plus0530:  "{[2020-10-09T04:30:00Z, 2020-10-09T05:00:00Z], [2020-10-09T13:30:01Z, 2020-10-09T15:00:00Z]}",
	}
	for _, p := range permutations3(a, b, c) {
		expectCollapseInstants(t, "collapse { "+p[0]+", "+p[1]+", "+p[2]+" }", wants)
	}
}

// Review of plan 029, round 3, finding 1: with per minute, the start of an open
// low is cut to the minute after its successor. After 10:02:00Z comes 10:02:01Z, which
// is 10:02 at the minute, and 10:01 + 1 minute reaches it (D1 of plan 027): one
// interval. With no per the step is one second, and 10:01:00 + 1 second does not
// reach 10:02:01: two.
func TestCollapseCutsTheSuccessorOfAnOpenLowToPer(t *testing.T) {
	for _, offset := range expandOffsets {
		for _, writing := range []struct{ name, low1, high1, low2, high2 string }{
			{"Z", zAt("10:00:00"), zAt("10:01:00"), zAt("10:02:00"), zAt("10:03:00")},
			{"no offset", toDateTimeAt(offset, "10:00:00"), toDateTimeAt(offset, "10:01:00"), toDateTimeAt(offset, "10:02:00"), toDateTimeAt(offset, "10:03:00")},
			{"+05:30", "@2020-10-09T15:30:00+05:30", "@2020-10-09T15:31:00+05:30", "@2020-10-09T15:32:00+05:30", "@2020-10-09T15:33:00+05:30"},
		} {
			first := ivl(writing.low1, writing.high1)
			second := "Interval(" + writing.low2 + ", " + writing.high2 + "]"
			for _, list := range []string{first + ", " + second, second + ", " + first} {
				expr := "collapse { " + list + " }"
				if got := collapseInstants(evalExpandAt(t, offset, expr+" per minute")); got != "{[2020-10-09T10:00:00Z, 2020-10-09T10:03:00Z]}" {
					t.Errorf("at %+ds, %s: %s per minute = %s, want one interval", offset, writing.name, expr, got)
				}
				want := "{[2020-10-09T10:00:00Z, 2020-10-09T10:01:00Z], (2020-10-09T10:02:00Z, 2020-10-09T10:03:00Z]}"
				if got := collapseInstants(evalExpandAt(t, offset, expr)); got != want {
					t.Errorf("at %+ds, %s: %s = %s, want %s", offset, writing.name, expr, got, want)
				}
			}
		}
	}
}

// observationProvider serves an Observation whose effectiveDateTime writes no
// offset: a FHIR dateTime, which the engine places at the evaluation's offset.
type observationProvider struct{}

func (observationProvider) Retrieve(_ context.Context, req eval.RetrieveRequest) ([]json.RawMessage, error) {
	if req.ResourceType == "Observation" {
		return []json.RawMessage{json.RawMessage(
			`{"resourceType":"Observation","id":"o1","status":"final","effectiveDateTime":"2020-10-09T10:00:00"}`)}, nil
	}
	return nil, nil
}

func TestCollapseKeepsAFHIRDateTimeWithNoOffset(t *testing.T) {
	const effective = "First([Observation] O return O.effective)"
	// -03:00: the dateTime is 13:00:00Z, +05:30: 04:30:00Z. The interval in Z that
	// ends at 09:00:00Z is before the first and after the second; neither contains it.
	for _, tt := range []struct {
		offset int
		want   string
	}{
		{minus0300, "{[2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z], [2020-10-09T13:00:00Z, 2020-10-09T13:00:00Z]}"},
		{plus0530, "{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T09:00:00Z]}"},
	} {
		for _, list := range []string{
			"Interval[" + effective + ", " + effective + "], " + ivl(zAt("05:00:00"), zAt("09:00:00")),
			ivl(zAt("05:00:00"), zAt("09:00:00")) + ", Interval[" + effective + ", " + effective + "]",
		} {
			src := primitivePreamble + "define A: collapse { " + list + " }\n"
			got, err := NewEngine(WithDataProvider(observationProvider{}),
				WithEvaluationTimestamp(time.Date(2020, 6, 1, 12, 0, 0, 0, time.FixedZone("", tt.offset)))).EvaluateExpression(
				context.Background(), src, "A", []byte(`{"resourceType":"Patient","id":"p1"}`), nil)
			if err != nil {
				t.Fatalf("at %+ds: %s: %v", tt.offset, list, err)
			}
			if text := collapseInstants(got); text != tt.want {
				t.Errorf("at %+ds: collapse { %s }\n  = %s\n  want %s", tt.offset, list, text, tt.want)
			}
		}
	}
}

// dateTimeAtTheHour are the rows of javaRows where a DateTime(2020,10,9,10) at
// the hour is next to bounds written to the second. The Java engine compares them
// at the second and keeps the hour apart from a second inside it; the engine reads
// them by the rule of plan 027 (per omitted): «a per value will be constructed
// based on the coarsest precision of the boundaries», the hour, so an hour and a
// second within it meet and merge. The wants at -03:00, where the hour 10 is
// 13:00Z, are that rule applied by hand to the instants; at +05:30 the hour is
// 04:30Z, which no second of the other bounds falls in, and Java agrees.
var dateTimeAtTheHour = map[string]struct{ want03, want0530 string }{
	"D25": {
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	"D26": {
		"{[2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T05:00:00Z, 2020-10-09T13:00:00Z]}"},
	"D37": {
		"{[2020-10-09T11:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	"D38": {
		"{[2020-10-09T11:00:00Z, 2020-10-09T13:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T11:00:00Z, 2020-10-09T12:00:00Z]}"},
	"D43": {
		"{[2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
	"D44": {
		"{[2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}",
		"{[2020-10-09T04:30:00Z, 2020-10-09T04:30:00Z], [2020-10-09T13:00:00Z, 2020-10-09T14:00:00Z]}"},
}

// The model of the property below. It knows nothing of the engine, of funcs or of
// types: only instants in seconds and the rule of the plan.
//
// A list of intervals whose bounds are all at the second. Each bound is an
// instant, written in Z, -03:00, +05:30 or with no offset (the evaluation's), and
// an interval is open or closed at each end. The effective start of the interval
// is its low, or one second after it when it is open (the successor); its
// effective end is its high, or one second before it when it is open (the
// predecessor).
//
// With step seconds as per, both effective bounds are cut to per in the clock of
// the offset they are written in (the minute of a whole-minute offset is the
// same minute in UTC); the intervals are in the order of their effective starts
// (a closed low before an open one on a tie); and an interval joins the one before
// it when its cut start is no later than the greatest cut end so far plus per
// (D1 of plan 027: low' <= high' + per). The union keeps the original bounds: the
// low of the first of what it joins and the greatest high (the closed one on a tie
// of the value).
type modelBound struct {
	at     int64 // instant, seconds since the epoch
	offset int   // seconds east of UTC of the clock it is written in
	closed bool
}

type modelInterval struct{ low, high modelBound }

func (iv modelInterval) start() int64 {
	if iv.low.closed {
		return iv.low.at
	}
	return iv.low.at + 1
}

func (iv modelInterval) end() int64 {
	if iv.high.closed {
		return iv.high.at
	}
	return iv.high.at - 1
}

// cutTo is x cut down to a multiple of step in the clock of offset.
func cutTo(x int64, offset int, step int64) int64 {
	local := x + int64(offset)
	cut := local - ((local%step)+step)%step
	return cut - int64(offset)
}

func (iv modelInterval) text() string {
	open, closeB := "(", ")"
	if iv.low.closed {
		open = "["
	}
	if iv.high.closed {
		closeB = "]"
	}
	const layout = "2006-01-02T15:04:05Z"
	return open + time.Unix(iv.low.at, 0).UTC().Format(layout) + ", " + time.Unix(iv.high.at, 0).UTC().Format(layout) + closeB
}

// modelCollapse is the answer in the form collapseInstants writes it, and whether
// anything in it was joined.
func modelCollapse(list []modelInterval, step int64) (string, bool) {
	sorted := append([]modelInterval(nil), list...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if a, b := sorted[i].start(), sorted[j].start(); a != b {
			return a < b
		}
		return sorted[i].low.closed && !sorted[j].low.closed
	})
	var out []modelInterval
	var reach int64
	merged := false
	for _, iv := range sorted {
		lowCut := cutTo(iv.start(), iv.low.offset, step)
		highCut := cutTo(iv.end(), iv.high.offset, step)
		joins := len(out) > 0 && lowCut <= reach+step
		if !joins {
			out = append(out, iv)
			reach = highCut
			continue
		}
		merged = true
		last := &out[len(out)-1]
		// By the ending points: an open high ties with a closed one a second before it,
		// and the tie goes to the closed one (plan 034).
		if iv.end() > last.end() || iv.end() == last.end() && iv.high.closed && !last.high.closed {
			last.high = iv.high
		}
		if highCut > reach {
			reach = highCut
		}
	}
	parts := make([]string, len(out))
	for i, iv := range out {
		parts[i] = iv.text()
	}
	return "{" + strings.Join(parts, ", ") + "}", merged
}

// text writes a bound as CQL: with an offset it writes, or with none, which
// ToDateTime reads in the evaluation's.
func (b modelBound) text(writesNone bool) string {
	clock := time.Unix(b.at, 0).UTC().Add(time.Duration(b.offset) * time.Second).Format("2006-01-02T15:04:05")
	switch {
	case writesNone:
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

func (iv modelInterval) cql(noneLow, noneHigh bool) string {
	open, closeB := "(", ")"
	if iv.low.closed {
		open = "["
	}
	if iv.high.closed {
		closeB = "]"
	}
	return "Interval" + open + iv.low.text(noneLow) + ", " + iv.high.text(noneHigh) + closeB
}

// TestCollapseMatchesAnInstantModel holds collapse to the model over lists drawn
// with a fixed seed: every list is valid by construction (each interval has its
// effective start no later than its effective end), every bound is at the
// second, and the offset it is written in is Z, -03:00, +05:30 or none. Neither a
// rejected interval nor an error, a null or a difference passes: the count of
// what was drawn and what was rejected is reported.
func TestCollapseMatchesAnInstantModel(t *testing.T) {
	parallelUnlessRewriting(t)
	const (
		seed       = 20261130
		perOffset  = 1500
		chunk      = 100
		minPerKind = 150
		minutes    = 24 // the window the lows fall in
		span       = 5  // the most minutes an interval lasts, give or take a minute
	)
	base := time.Date(2020, 10, 9, 12, 0, 0, 0, time.UTC).Unix()
	seconds := []int64{0, 1, 29, 30, 59}
	const noWriting = 3 // ToDateTime with no offset: the evaluation's
	writings := []int{0, -3 * 3600, 5*3600 + 30*60, 0}
	pers := []struct {
		text string
		step int64
	}{{"", 1}, {" per 1 second", 1}, {" per minute", 60}}

	for _, evaluation := range expandOffsets {
		rng := rand.New(rand.NewSource(seed))
		type drawn struct{ expr, want string }
		var lists []drawn
		rejected, merged, split := 0, 0, 0
		for len(lists) < perOffset {
			n := 2 + rng.Intn(3)
			var ivs []modelInterval
			var exprs []string
			for len(ivs) < n {
				a := base + int64(rng.Intn(minutes))*60 + seconds[rng.Intn(len(seconds))]
				b := a + int64(rng.Intn(span))*60 + seconds[rng.Intn(len(seconds))]
				w1, w2 := rng.Intn(len(writings)), rng.Intn(len(writings))
				off1, off2 := writings[w1], writings[w2]
				if w1 == noWriting {
					off1 = evaluation
				}
				if w2 == noWriting {
					off2 = evaluation
				}
				iv := modelInterval{
					low:  modelBound{at: a, offset: off1, closed: rng.Intn(2) == 0},
					high: modelBound{at: b, offset: off2, closed: rng.Intn(2) == 0},
				}
				if iv.start() > iv.end() {
					rejected++ // empty once the open bounds are applied
					continue
				}
				ivs = append(ivs, iv)
				exprs = append(exprs, iv.cql(w1 == noWriting, w2 == noWriting))
			}
			per := pers[len(lists)%len(pers)]
			want, joined := modelCollapse(ivs, per.step)
			if joined {
				merged++
			} else {
				split++
			}
			lists = append(lists, drawn{"collapse { " + strings.Join(exprs, ", ") + " }" + per.text, want})
		}
		t.Logf("at %+ds: %d lists drawn, %d intervals rejected as empty (an open bound next to its other end), %d lists join something and %d do not",
			evaluation, len(lists), rejected, merged, split)
		if merged < minPerKind || split < minPerKind {
			t.Errorf("at %+ds: the population joins %d lists and keeps %d apart: too few of one kind to hold the engine to the model", evaluation, merged, split)
		}

		engine := NewEngine(WithEvaluationTimestamp(time.Date(2020, 6, 1, 12, 0, 0, 0, time.FixedZone("", evaluation))))
		failures := 0
		report := func(expr, got, want string) {
			failures++
			if failures <= 10 {
				t.Errorf("at %+ds: %s\n  = %s\n  want %s", evaluation, expr, got, want)
			}
		}
		for from := 0; from < len(lists); from += chunk {
			to := min(from+chunk, len(lists))
			var src strings.Builder
			src.WriteString("library P\n")
			for i := from; i < to; i++ {
				fmt.Fprintf(&src, "define L%d: %s\n", i, lists[i].expr)
			}
			results, err := engine.EvaluateLibrary(context.Background(), src.String(), nil, nil)
			if err != nil {
				// One of the chunk fails: name it.
				for i := from; i < to; i++ {
					got, err := engine.EvaluateExpression(context.Background(), "library P\ndefine L: "+lists[i].expr+"\n", "L", nil, nil)
					if err != nil {
						report(lists[i].expr, "error: "+err.Error(), lists[i].want)
					} else if text := collapseInstants(got); text != lists[i].want {
						report(lists[i].expr, text, lists[i].want)
					}
				}
				continue
			}
			for i := from; i < to; i++ {
				if text := collapseInstants(results[fmt.Sprintf("L%d", i)]); text != lists[i].want {
					report(lists[i].expr, text, lists[i].want)
				}
			}
		}
		if failures > 0 {
			t.Errorf("at %+ds: %d of %d lists differ from the model", evaluation, failures, len(lists))
		}
	}
}

// The backlog 1c56 (plan 029, Fuera de alcance): what collapse does today with a
// DateTime coarser than the hour that writes no offset next to values that write
// theirs, which has no order that holds by comparing as written (#180), and with
// two bounds at one instant written in different offsets. These tests do not say
// that the answers are right: they record them, so that the fix of 1c56 changes
// them knowingly. Each line says what main (before plan 029) answered where it
// differs; where it does not say so, it is the same.
func TestCollapseWhatBacklog1c56Leaves(t *testing.T) {
	const minus1200 = -12 * 3600
	at := func(offsets []int, wants string, lists ...string) {
		t.Helper()
		for _, offset := range offsets {
			for _, list := range lists {
				if got := answerText(evalExpandAt(t, offset, "collapse { "+list+" } per minute")); got != wants {
					t.Errorf("at %+ds: collapse { %s } per minute\n  = %s\n  want %s", offset, list, got, wants)
				}
			}
		}
	}
	// The cycle of round 1: day 10 against +05:30 against Z, each before the next
	// as written. Every order of the list gives the same two intervals today.
	a, b, c := "Interval[@2020-10-10T, @2020-10-10T]", "Interval[@2020-10-10T02:00+05:30, @2020-10-10T03:00+05:30]",
		"Interval[@2020-10-09T21:00Z, @2020-10-09T23:00Z]"
	for _, p := range permutations3(a, b, c) {
		at(expandOffsets, "{Interval[2020-10-10, 2020-10-10], Interval[2020-10-10T02:00+05:30, 2020-10-09T23:00Z]}", p[0]+", "+p[1]+", "+p[2])
	}
	// Round 2, finding 1: a frame at +14:00 and one at -12:00 put the day at the
	// far end of the offsets. At +14:00 the day 2020-10-10 starts at 2020-10-09T10:00Z
	// and holds the hours; at -12:00 the day 2020-10-09 ends at 2020-10-10T12:00Z and
	// the hours at +14:00 are at 11:00Z the day before, and they stay apart.
	dayA, hours := "Interval[@2020-10-10T, @2020-10-10T]", "Interval[@2020-10-09T12:00Z, @2020-10-09T13:00Z]"
	at([]int{plus1400}, "{Interval[2020-10-10, 2020-10-10]}", dayA+", "+hours, hours+", "+dayA)
	hoursB, dayB := "Interval[@2020-10-10T01:00+14:00, @2020-10-10T02:00+14:00]", "Interval[@2020-10-09T, @2020-10-09T]"
	at([]int{minus1200}, "{Interval[2020-10-09, 2020-10-09], Interval[2020-10-10T01:00+14:00, 2020-10-10T02:00+14:00]}",
		hoursB+", "+dayB, dayB+", "+hoursB)
	// Round 2, finding 3: 2020-10-10T00:00+14:00 and 2020-10-09T10:00Z are one
	// instant written two ways, and which of the two intervals that start there
	// goes first depends on the list: ABCD joins all of it up to the day, BACD
	// keeps the two apart.
	tA, tB := "Interval[@2020-10-09T10:00Z, @2020-10-09T12:00Z]", "Interval[@2020-10-10T00:00+14:00, @2020-10-10T02:00+14:00]"
	tC, tD := "Interval[@2020-10-09T11:00Z, @2020-10-10T]", "Interval[@2020-10-09T13:00Z, @2020-10-09T20:00Z]"
	at([]int{utcOffset, minus0300}, "{Interval[2020-10-09T10:00Z, 2020-10-10]}", tA+", "+tB+", "+tC+", "+tD)
	// The high of the first (02:00+14:00, 2020-10-09T12:00Z) cannot be ordered
	// against the day 2020-10-10 of the third. The list holds a day with no offset,
	// so it is a legacy list (decision of 01-12-2026, plan 029, review round 2) and
	// the union keeps the first's high, as main does.
	at([]int{utcOffset, minus0300},
		"{Interval[2020-10-10T00:00+14:00, 2020-10-10T02:00+14:00], Interval[2020-10-09T13:00Z, 2020-10-09T20:00Z]}",
		tB+", "+tA+", "+tC+", "+tD)
	// Round 2, finding 2: the chain of highs. The union keeps the high that is
	// undecided by its precision (2020-10-09T) while the one that follows takes
	// over, and ends at the +14:00 high of the last.
	cA, cB, cC := "Interval[@2020-10-07T00:00Z, @2020-10-09T]", "Interval[@2020-10-08T00:00Z, @2020-10-09T20:00Z]",
		"Interval[@2020-10-08T01:00Z, @2020-10-10T01:00+14:00]"
	at([]int{utcOffset, minus0300}, "{Interval[2020-10-07T00:00Z, 2020-10-10T01:00+14:00]}", cA+", "+cB+", "+cC, cC+", "+cB+", "+cA)
	// probe029m D11: the day 2020-10-10 with no hour next to a ToDateTime and a
	// bound in Z and +05:30. The day writes no offset and is coarser than the hour:
	// a legacy list, which answers as main does, the same at both offsets (the
	// start of the second interval at -03:00 is not covered: the 1c56 leaves it
	// there, plan 029, decision of 01-12-2026).
	d11 := "Interval[ToDateTime('2020-10-09T10:00:00'), ToDateTime('2020-10-09T10:00:00')], " +
		"Interval[@2020-10-09T09:00:00Z, @2020-10-09T18:00:00+05:30], Interval[@2020-10-10T, ToDateTime('2020-10-10T01:00:00')]"
	for _, offset := range expandOffsets {
		got := answerText(evalExpandAt(t, offset, "collapse { "+d11+" }"))
		if want := "{Interval[2020-10-09T10:00:00, 2020-10-10T01:00:00]}"; got != want {
			t.Errorf("at %+ds: probe029m D11 = %s, want %s", offset, got, want)
		}
	}
}

// dayEnd is the last second of a bound written as a day, in the clock of offset,
// as UTC: what an interval that ends on that day may reach.
func dayEnd(t *testing.T, v fptypes.Value, offset int) time.Time {
	t.Helper()
	dt, ok := v.(fptypes.DateTime)
	if !ok {
		t.Fatalf("not a DateTime: %v", v)
	}
	if dt.Precision() >= fptypes.DTHourPrecision {
		return dt.ToTime().UTC()
	}
	y, m, d := dt.ToTime().Date()
	return time.Date(y, m, d+1, 0, 0, -1, 0, time.FixedZone("", offset)).UTC()
}

// Review of plan 029, round 1, finding 1: when two highs cannot be ordered as
// written, the union takes the one that may reach further, so that it covers
// every interval it merges (CQL 1.5.3, Collapse: «completely covers»). The list
// holds the day 2020-10-12 with no offset, so it is a legacy list (decision of
// 01-12-2026, plan 029, review round 2) and the answer is main's, which was right
// here: at -03:00 the day ends at 2020-10-13T02:59:59Z, after the
// 2020-10-11T13:00:00Z at which the second interval ends, and the third interval
// starts at 2020-10-11T20:00:00Z. The coverage is checked on the instants.
func TestCollapseTakesTheHighThatReachesFurther(t *testing.T) {
	for _, p := range permutations3("Interval[@2020-10-09T06:00:00Z, @2020-10-10T09:00:00+14:00]",
		"Interval[@2020-10-11T08+14:00, @2020-10-12T03:00:00+14:00]", "Interval[DateTime(2020,10,11,17), @2020-10-12T]") {
		l := "{ " + p[0] + ", " + p[1] + ", " + p[2] + " }"
		got := evalExpandAt(t, minus0300, "collapse "+l+" per 2 days")
		if text := collapseInstants(got); text != "{[2020-10-09T06:00:00Z, 2020-10-12]}" {
			t.Errorf("collapse %s per 2 days = %s, want {[2020-10-09T06:00:00Z, 2020-10-12]} (main's answer)", l, text)
		}
		// Coverage: no input interval lies (even in part) outside the result.
		out := got.(cqltypes.List)
		if len(out.Values) != 1 {
			t.Fatalf("collapse %s: %d intervals, want 1", l, len(out.Values))
		}
		iv := out.Values[0].(cqltypes.Interval)
		low, high := dayEnd(t, iv.Low, minus0300), dayEnd(t, iv.High, minus0300)
		inputLow := time.Date(2020, 10, 9, 6, 0, 0, 0, time.UTC)    // the earliest start
		inputHigh := time.Date(2020, 10, 11, 20, 0, 0, 0, time.UTC) // the start of the third
		inputEnd := time.Date(2020, 10, 11, 13, 0, 0, 0, time.UTC)  // the end of the second
		if low.After(inputLow) || high.Before(inputHigh) || high.Before(inputEnd) {
			t.Errorf("collapse %s: the result [%s, %s] does not cover the intervals", l, low, high)
		}
	}
}

// The first high is undecided against a later one that reaches further: the day
// 2020-10-09 ends at 2020-10-10T02:59:59Z at -03:00 and at 23:59:59Z at UTC, and
// the later high, 2020-10-10T12:00:00Z, is after both. A legacy list, and main
// answers it as the rule would.
func TestCollapseTakesALaterHighThatReachesFurther(t *testing.T) {
	a, b := "Interval[@2020-10-09T00:00:00Z, @2020-10-09T]", "Interval[@2020-10-09T12:00:00Z, @2020-10-10T12:00:00Z]"
	for _, l := range []string{a + ", " + b, b + ", " + a} {
		expectCollapseInstants(t, "collapse { "+l+" }", map[int]string{
			minus0300: "{[2020-10-09T00:00:00Z, 2020-10-10T12:00:00Z]}",
			plus0530:  "{[2020-10-09T00:00:00Z, 2020-10-10T12:00:00Z]}",
		})
	}
}

// Review of plan 029, round 2, finding 1 (Codex, chains.log): a chain of unions
// whose highs are a DateTime with no offset at the hour, a day and an hour in
// -12:00. The list holds the day 2020-10-12 with no offset, so by the decision
// of 01-12-2026 it is a legacy list and collapse answers as main does, in the six
// orders and at both offsets. «MAIN» is main's output (git worktree of main,
// 6dc57e0), recorded as the contract for these lists. The coverage is checked
// independently: the end 2020-10-12T18:00-12:00 is 2020-10-13T06:00Z, the latest
// instant of the three highs (the day ends at 2020-10-13T02:59:59Z at -03:00).
func TestCollapseKeepsMainsAnswerForTheChainOfRound2(t *testing.T) {
	const mainAnswer = "{Interval[2020-10-01T00:00:00Z, 2020-10-12T18:00:00-12:00]}"
	for _, p := range permutations3("Interval[@2020-10-01T00:00:00Z, DateTime(2020,10,12,9,0,0)]",
		"Interval[@2020-10-01T01:00:00Z, @2020-10-12T]", "Interval[@2020-10-01T02:00:00Z, @2020-10-12T18:00:00-12:00]") {
		l := "collapse { " + p[0] + ", " + p[1] + ", " + p[2] + " } per 2 days"
		for _, offset := range expandOffsets {
			got := evalExpandAt(t, offset, l)
			if text := answerText(got); text != mainAnswer {
				t.Errorf("at %+ds: %s\n  = %s\n  want %s (main's answer)", offset, l, text, mainAnswer)
			}
			out, ok := got.(cqltypes.List)
			if !ok || len(out.Values) != 1 {
				t.Fatalf("at %+ds: %s: not one interval: %s", offset, l, answerText(got))
			}
			end := out.Values[0].(cqltypes.Interval).High.(fptypes.DateTime).ToTime().UTC()
			// The latest end among the inputs, by instants: 2020-10-13T06:00Z.
			if want := time.Date(2020, 10, 13, 6, 0, 0, 0, time.UTC); !end.Equal(want) {
				t.Errorf("at %+ds: %s ends at %s, the latest end of the inputs is %s", offset, l, end, want)
			}
		}
	}
}

// Review of plan 029, round 1, finding 3: the evaluation offset orders the intervals that
// start at the same instant by where their ends may reach, and a DateTime that
// writes no offset has to reach as far as its instant says. A list with no value
// coarser than the hour is not a legacy list. At -03:00 the ToDateTime pair is
// 2020-10-09T05:00:00Z to 23:00:00Z, which starts where the Z interval starts and
// ends later: it goes first, its reach (23:00Z) holds the third interval, which
// starts at 20:00Z, and the union is one interval that starts at the ToDateTime.
func TestCollapseOrdersTheEndsOfIntervalsThatStartTogether(t *testing.T) {
	zInterval := "Interval[@2020-10-09T05:00:00Z, @2020-10-09T17:00:00Z]"
	noOffset := "Interval[ToDateTime('2020-10-09T02:00:00'), ToDateTime('2020-10-09T20:00:00')]"
	inside := "Interval[@2020-10-09T20:00:00Z, @2020-10-09T21:00:00Z]"
	for _, p := range permutations3(inside, zInterval, noOffset) {
		expr := "collapse { " + p[0] + ", " + p[1] + ", " + p[2] + " } per minute"
		if got, want := answerText(evalExpandAt(t, minus0300, expr)), "{Interval[2020-10-09T02:00:00, 2020-10-09T20:00:00]}"; got != want {
			t.Errorf("at -03:00: %s\n  = %s\n  want %s", expr, got, want)
		}
	}
}

// Review of plan 029, round 1, finding 1, on a list with no DateTime that is coarser
// than the hour with no offset (so the rule applies): two hours cut by an offset
// cannot be ordered as written, and the union takes the high that may reach
// further, whichever interval goes first. 2020-10-10T10+05:30 ends at
// 05:29:59.999Z and 2020-10-10T05Z at 05:59:59.999Z.
func TestCollapseTakesTheHighThatReachesFurtherWithNoUnplacedValue(t *testing.T) {
	a, b := "Interval[@2020-10-09T00:00:00Z, @2020-10-10T10+05:30]", "Interval[@2020-10-09T01:00:00Z, @2020-10-10T05Z]"
	for _, l := range []string{a + ", " + b, b + ", " + a} {
		for _, offset := range expandOffsets {
			if got, want := answerText(evalExpandAt(t, offset, "collapse { "+l+" }")), "{Interval[2020-10-09T00:00:00Z, 2020-10-10T05Z]}"; got != want {
				t.Errorf("at %+ds: collapse { %s }\n  = %s\n  want %s", offset, l, got, want)
			}
		}
	}
}

// The same list with the day 2020-10-10 in place of its hours holds a DateTime
// with no instant, a legacy list: main's answers, recorded from main's output
// (git worktree of main, 6dc57e0), including the ones that lose an interval,
// which the backlog 1c56 leaves as they are. The day is the first of the list in
// two orders and the second and third in the others.
func TestCollapseKeepsMainsAnswerForTheDayAmongHours(t *testing.T) {
	days := "Interval[@2020-10-10T, @2020-10-11T]"
	z := "Interval[@2020-10-09T05:00:00Z, @2020-10-09T17:00:00Z]"
	n := "Interval[ToDateTime('2020-10-09T02:00:00'), ToDateTime('2020-10-09T20:00:00')]"
	for _, tt := range []struct{ list, want03, want0530 string }{
		{days + ", " + z + ", " + n, "{Interval[2020-10-10, 2020-10-11]}", "{Interval[2020-10-10, 2020-10-11]}"},
		{days + ", " + n + ", " + z, "{Interval[2020-10-09T02:00:00, 2020-10-09T20:00:00], Interval[2020-10-10, 2020-10-11]}", "{Interval[2020-10-09T02:00:00, 2020-10-09T20:00:00], Interval[2020-10-10, 2020-10-11]}"},
		{z + ", " + days + ", " + n, "{Interval[2020-10-10, 2020-10-11]}", "{Interval[2020-10-10, 2020-10-11]}"},
		{z + ", " + n + ", " + days, "{Interval[2020-10-09T05:00:00Z, 2020-10-09T20:00:00], Interval[2020-10-10, 2020-10-11]}", "{Interval[2020-10-09T05:00:00Z, 2020-10-09T17:00:00Z], Interval[2020-10-10, 2020-10-11]}"},
		{n + ", " + days + ", " + z, "{Interval[2020-10-09T02:00:00, 2020-10-09T20:00:00], Interval[2020-10-10, 2020-10-11]}", "{Interval[2020-10-09T02:00:00, 2020-10-09T20:00:00], Interval[2020-10-10, 2020-10-11]}"},
		{n + ", " + z + ", " + days, "{Interval[2020-10-09T02:00:00, 2020-10-09T20:00:00], Interval[2020-10-10, 2020-10-11]}", "{Interval[2020-10-09T02:00:00, 2020-10-09T20:00:00], Interval[2020-10-10, 2020-10-11]}"},
	} {
		for offset, want := range map[int]string{minus0300: tt.want03, plus0530: tt.want0530} {
			if got := answerText(evalExpandAt(t, offset, "collapse { "+tt.list+" } per minute")); got != want {
				t.Errorf("at %+ds: collapse { %s } per minute\n  = %s\n  want %s (main's answer)", offset, tt.list, got, want)
			}
		}
	}
}
