package cql

import "testing"

// Plan 027 (docs/plans/027-collapse-per-precision.md): collapse … per by CQL
// 1.5.3, Collapse (https://cql.hl7.org/N1A/09-b-cqlreference.html#collapse).
// Expected values come from the specification, and where it leaves a choice,
// from the plan's decisions (D1-D3) and the probes where Java 5.4.0 and
// cql-execution 3.3.2 agree (scratchpad r027, r027b).

// expectCollapse holds the text of the answer at two evaluation offsets.
func expectCollapse(t *testing.T, expr, want string) {
	t.Helper()
	for _, offset := range expandOffsets {
		if got := answerText(evalExpandAt(t, offset, expr)); got != want {
			t.Errorf("at %+ds: %s = %s, want %s", offset, expr, got, want)
		}
	}
}

// «If the per argument is null, a per value will be constructed based on the
// coarsest precision of the boundaries of the intervals in the input set»: for
// an Integer that is 1, so per 1 answers what no per answers (D2); a Date's
// day likewise. What the precision of a Decimal is stays open (backlog 1c53).
func TestCollapsePerOfOneUnitIsItsAbsence(t *testing.T) {
	for _, tt := range []struct{ list, per, want string }{
		{"{ Interval[1, 3], Interval[5, 9] }", "1", "{Interval[1, 3], Interval[5, 9]}"},
		{"{ Interval[1, 3], Interval[4, 9] }", "1", "{Interval[1, 9]}"},
		{"{ Interval[@2020-01-01, @2020-01-03], Interval[@2020-01-05, @2020-01-08] }", "day",
			"{Interval[2020-01-01, 2020-01-03], Interval[2020-01-05, 2020-01-08]}"},
		{"{ Interval[@2020-01-01, @2020-01-03], Interval[@2020-01-04, @2020-01-08] }", "day",
			"{Interval[2020-01-01, 2020-01-08]}"},
	} {
		expectCollapse(t, "collapse "+tt.list, tt.want)
		expectCollapse(t, "collapse "+tt.list+" per "+tt.per, tt.want)
	}
}

// low' <= high' + per with per 0 is low' <= high': only what overlaps merges, for
// a temporal as for an Integer. An explicit 0 is not an omitted per (review 027,
// round 1, finding 4).
func TestCollapsePerOfZero(t *testing.T) {
	expectCollapse(t, "collapse { Interval[1, 3], Interval[4, 5] } per 0", "{Interval[1, 3], Interval[4, 5]}")
	expectCollapse(t, "collapse { Interval[1, 3], Interval[3, 5] } per 0", "{Interval[1, 5]}")
	expectCollapse(t, "collapse { Interval[@2020-01-01, @2020-01-03], Interval[@2020-01-04, @2020-01-05] } per 0 days",
		"{Interval[2020-01-01, 2020-01-03], Interval[2020-01-04, 2020-01-05]}")
	expectCollapse(t, "collapse { Interval[@2020-01-01, @2020-01-03], Interval[@2020-01-03, @2020-01-05] } per 0 days",
		"{Interval[2020-01-01, 2020-01-05]}")
	expectCollapse(t, "collapse { Interval[@T10:00, @T10:05], Interval[@T10:06, @T10:09] } per 0 minutes",
		"{Interval[10:00, 10:05], Interval[10:06, 10:09]}")
}

// The intervals are ordered by the first instant their start may be (an open
// low is its successor), then a closed low before an open one, then the less
// precise first: a total order, so the
// answer does not depend on how the list is written (rule 5; review 027, round 1,
// finding 3). 2021-02 + 1 day is 2021-02 at the month, undecided against
// 2021-02-05, so it stays apart (D3).
func TestCollapseDoesNotDependOnTheOrderOfTheList(t *testing.T) {
	a, b, c := "Interval[@2021-02, @2021-02]", "Interval[@2021-02-05, @2021-02-06]", "Interval[@2021-02-07, @2021-02-08]"
	want := "{Interval[2021-02, 2021-02], Interval[2021-02-05, 2021-02-08]}"
	for _, list := range [][3]string{{a, b, c}, {a, c, b}, {b, a, c}, {b, c, a}, {c, a, b}, {c, b, a}} {
		expectCollapse(t, "collapse { "+list[0]+", "+list[1]+", "+list[2]+" } per day", want)
	}
	// The order is that of the starts: an open low is its successor, so
	// (2021-02 starts at 2021-03, after 2021-02-10, and holds nothing of
	// February (review 027, round 2, finding 1).
	x, y := "Interval(@2021-02, @2021-03]", "Interval[@2021-02-10, @2021-02-12]"
	expectCollapse(t, "collapse { "+x+", "+y+" } per day", "{Interval[2021-02-10, 2021-02-12], Interval(2021-02, 2021-03]}")
	expectCollapse(t, "collapse { "+y+", "+x+" } per day", "{Interval[2021-02-10, 2021-02-12], Interval(2021-02, 2021-03]}")
	expectCollapse(t, "collapse { Interval(@2021-01, @2021-02], Interval[@2021-01-10, @2021-01-12], Interval[@2021-01-20, @2021-01-22] } per day",
		"{Interval[2021-01-10, 2021-01-12], Interval[2021-01-20, 2021-01-22], Interval(2021-01, 2021-02]}")
	expectCollapse(t, "collapse { Interval(@T10, @T11], Interval[@T10:10, @T10:20], Interval[@T10:40, @T10:50] } per minute",
		"{Interval[10:10, 10:20], Interval[10:40, 10:50], Interval(10, 11]}")
	// (2021-01 starts at 2021-02, whose first instant, 2021-02-01, comes before
	// 2021-02-10 although the open one would lose a tie to the closed one; the two
	// stay apart, undecided at the day (D3).
	o, d := "Interval(@2021-01, @2021-02]", "Interval[@2021-02-10, @2021-02-12]"
	for _, list := range []string{o + ", " + d, d + ", " + o} {
		expectCollapse(t, "collapse { "+list+" } per day", "{Interval(2021-01, 2021-02], Interval[2021-02-10, 2021-02-12]}")
	}
	// Equal starts (review 027, round 3; the user's decision of 19-11-2026): an
	// interval that starts where the union starts overlaps it and merges, and
	// on a tie of the start the interval whose end may reach further comes
	// first, so the union keeps the high that covers most.
	e1, e2 := "Interval[@2021-02-10, @2021-03)", "Interval[@2021-02-10, @2021-02-15]"
	for _, list := range []string{e1 + ", " + e2, e2 + ", " + e1} {
		expectCollapse(t, "collapse { "+list+" } per day", "{Interval[2021-02-10, 2021-03)}")
	}
	f1, f2 := "Interval[@2021-01, @2021-02-21)", "Interval[@2021-01, @2021-02]"
	for _, list := range []string{f1 + ", " + f2, f2 + ", " + f1} {
		expectCollapse(t, "collapse { "+list+" } per day", "{Interval[2021-01, 2021-02]}")
	}
	g1, g2 := "Interval[@2021-02-10, @2021-02]", "Interval[@2021-02-10, @2021-02-15]"
	for _, list := range []string{g1 + ", " + g2, g2 + ", " + g1} {
		expectCollapse(t, "collapse { "+list+" } per day", "{Interval[2021-02-10, 2021-02]}")
		expectCollapse(t, "collapse { "+list+" }", "{Interval[2021-02-10, 2021-02]}")
	}
	// Still on a tie of the start: the ends 2021-02 and 2021-02-15 cannot be
	// ordered as written, and the union takes the one that may reach further, the
	// month (plan 029, code review round 1). Where the union reaches is the same
	// whichever end is read first, so a later interval 2021-02-16 to 2021-02-17,
	// undecided against the month at the day (D3), stays apart in both orders.
	h1, h2, h3 := "Interval[@2021-02-10, @2021-02]", "Interval[@2021-02-10, @2021-02-15]", "Interval[@2021-02-16, @2021-02-17]"
	for _, list := range [][3]string{{h1, h2, h3}, {h2, h1, h3}, {h3, h1, h2}, {h3, h2, h1}} {
		expectCollapse(t, "collapse { "+list[0]+", "+list[1]+", "+list[2]+" } per day",
			"{Interval[2021-02-10, 2021-02], Interval[2021-02-16, 2021-02-17]}")
	}
	// Equal first instants: the less precise first.
	expectCollapse(t, "collapse { Interval[@2021-02-01, @2021-02-02], Interval[@2021-02, @2021-02] } per day",
		"{Interval[2021-02, 2021-02], Interval[2021-02-01, 2021-02-02]}")
}

// «a per value will be constructed based on the coarsest precision of the
// boundaries»: hours and minutes collapse at the hour (r027 D16, D17).
func TestCollapsePerIsInferredFromTheList(t *testing.T) {
	expectCollapse(t, "collapse { Interval[@2020-01-01T10Z, @2020-01-01T11Z], Interval[@2020-01-01T12:30Z, @2020-01-01T13:00Z] }",
		"{Interval[2020-01-01T10Z, 2020-01-01T13:00Z]}")
	expectCollapse(t, "collapse { Interval[@2020-01-01T10Z, @2020-01-01T11Z], Interval[@2020-01-01T13:30Z, @2020-01-01T14:00Z] }",
		"{Interval[2020-01-01T10Z, 2020-01-01T11Z], Interval[2020-01-01T13:30Z, 2020-01-01T14:00Z]}")
}

// «will calculate meets and overlaps at that precision … unless the collapse
// precision is overridden with the per argument»: a bound more precise than per
// is read at per's precision. Java and cql-execution agree on each row.
func TestCollapseReadsBoundsAtThePrecisionOfPer(t *testing.T) {
	for _, tt := range []struct{ expr, want string }{
		// r027b D30: 10:30 and 11:59 meet at the hour.
		{"collapse { Interval[@2020-01-01T10:00Z, @2020-01-01T10:30Z], Interval[@2020-01-01T11:59Z, @2020-01-01T15:00Z] } per hour",
			"{Interval[2020-01-01T10:00Z, 2020-01-01T15:00Z]}"},
		// r027b D35: hour 13 does not meet hour 10.
		{"collapse { Interval[@2020-01-01T10:00Z, @2020-01-01T10:30Z], Interval[@2020-01-01T13:00Z, @2020-01-01T15:00Z] } per hour",
			"{Interval[2020-01-01T10:00Z, 2020-01-01T10:30Z], Interval[2020-01-01T13:00Z, 2020-01-01T15:00Z]}"},
		// r027 D27: a Time.
		{"collapse { Interval[@T10:00, @T10:30], Interval[@T11:45, @T12:00] } per hour",
			"{Interval[10:00, 12:00]}"},
		// r027 D43: a DateTime without offset.
		{"collapse { Interval[@2020-01-01T10:00, @2020-01-01T10:30], Interval[@2020-01-01T11:45, @2020-01-01T12:00] } per hour",
			"{Interval[2020-01-01T10:00, 2020-01-01T12:00]}"},
		// r027b D56: January and February meet at the month.
		{"collapse { Interval[@2020-01-01T00:00Z, @2020-01-20T00:00Z], Interval[@2020-02-21T00:00Z, @2020-06-01T00:00Z] } per month",
			"{Interval[2020-01-01T00:00Z, 2020-06-01T00:00Z]}"},
		// r027b D59: the 3rd and the 5th do not meet at the day.
		{"collapse { Interval[@2020-01-01, @2020-01-03], Interval[@2020-01-05, @2020-02-01] } per day",
			"{Interval[2020-01-01, 2020-01-03], Interval[2020-01-05, 2020-02-01]}"},
	} {
		expectCollapse(t, tt.expr, tt.want)
	}
}

// D1 (a) and D2 (a): two intervals merge when low' <= high' + per, the bounds
// truncated to per's precision; numbers are not truncated. Decimal rows agree in
// Java, cql-execution and the engine (r027b D16-D25); Integer and multi-unit
// rows follow cql-execution where Java differs.
func TestCollapseMergesWithinPer(t *testing.T) {
	for _, tt := range []struct{ expr, want string }{
		{"collapse { Interval[1.0, 3.0], Interval[5.0, 9.0] } per 2", "{Interval[1.0, 9.0]}"},
		{"collapse { Interval[1.0, 3.0], Interval[5.5, 9.0] } per 2", "{Interval[1.0, 3.0], Interval[5.5, 9.0]}"},
		{"collapse { Interval[1, 3], Interval[5, 9] } per 2", "{Interval[1, 9]}"},
		{"collapse { Interval[1, 3], Interval[6, 9] } per 2", "{Interval[1, 3], Interval[6, 9]}"},
		{"collapse { Interval[1, 3], Interval[6, 9] } per 3", "{Interval[1, 9]}"},
		{"collapse { Interval[1, 3], Interval[7, 9] } per 3", "{Interval[1, 3], Interval[7, 9]}"},
		// #109: the gap of 2 fits in a step of 3.
		{"collapse { Interval[1, 3], Interval[5, 7] } per 3", "{Interval[1, 7]}"},
		{"collapse { Interval[@2020-01-01, @2020-01-03], Interval[@2020-01-05, @2020-02-01] } per 2 days",
			"{Interval[2020-01-01, 2020-02-01]}"},
		{"collapse { Interval[@2020-01-01, @2020-01-03], Interval[@2020-01-06, @2020-02-01] } per 2 days",
			"{Interval[2020-01-01, 2020-01-03], Interval[2020-01-06, 2020-02-01]}"},
		// A week is seven days.
		{"collapse { Interval[@2020-01-01, @2020-01-03], Interval[@2020-01-10, @2020-02-01] } per week",
			"{Interval[2020-01-01, 2020-02-01]}"},
		{"collapse { Interval[@2020-01-01, @2020-01-03], Interval[@2020-01-11, @2020-02-01] } per week",
			"{Interval[2020-01-01, 2020-01-03], Interval[2020-01-11, 2020-02-01]}"},
		// Truncated to the hour: 10 + 2 reaches 12, not 13.
		{"collapse { Interval[@2020-01-01T10:00Z, @2020-01-01T10:30Z], Interval[@2020-01-01T12:59Z, @2020-01-01T15:00Z] } per 2 hours",
			"{Interval[2020-01-01T10:00Z, 2020-01-01T15:00Z]}"},
		{"collapse { Interval[@2020-01-01T10:00Z, @2020-01-01T10:30Z], Interval[@2020-01-01T13:00Z, @2020-01-01T15:00Z] } per 2 hours",
			"{Interval[2020-01-01T10:00Z, 2020-01-01T10:30Z], Interval[2020-01-01T13:00Z, 2020-01-01T15:00Z]}"},
		// Truncated to the month: February is within a month of January, March is not.
		{"collapse { Interval[@2020-01-01, @2020-01-20], Interval[@2020-02-29, @2020-06-01] } per month",
			"{Interval[2020-01-01, 2020-06-01]}"},
		{"collapse { Interval[@2020-01-01, @2020-01-20], Interval[@2020-03-01, @2020-06-01] } per month",
			"{Interval[2020-01-01, 2020-01-20], Interval[2020-03-01, 2020-06-01]}"},
	} {
		expectCollapse(t, tt.expr, tt.want)
	}
}

// «returns the unique set of intervals that completely covers the ranges»: the
// union keeps the original bounds; on a tie the closed bound wins, and a null
// high is the greatest (code review of plan 027, round 1, finding 6).
func TestCollapseIsTheUnionOfWhatItMerges(t *testing.T) {
	for _, tt := range []struct{ expr, want string }{
		{"collapse { Interval[1, 5), Interval[2, 5] }", "{Interval[1, 5]}"},
		{"collapse { Interval[2, 5], Interval[1, 5) }", "{Interval[1, 5]}"},
		{"collapse { Interval(1, 5], Interval[1, 3] }", "{Interval[1, 5]}"},
		{"collapse { Interval[1, 10], Interval[2, 3] }", "{Interval[1, 10]}"},
		{"collapse { Interval[2, 3], Interval[1, 10] }", "{Interval[1, 10]}"},
		{"collapse { Interval[7, 9], Interval[1, 3], Interval[4, 6] }", "{Interval[1, 9]}"},
		{"collapse { Interval[4, 6], Interval[7, 9], Interval[1, 3] }", "{Interval[1, 9]}"},
		{"collapse { Interval[1, 5], Interval[2, null] }", "{Interval[1, null]}"},
		{"collapse { Interval[1, 5], Interval[2, null) }", "{Interval[1, null)}"},
		{"collapse { Interval[1, 3], null, Interval[5, 7] } per 2", "{Interval[1, 7]}"},
	} {
		expectCollapse(t, tt.expr, tt.want)
	}
}

// D3 (a): a bound less precise than per stays as written, and a comparison it
// leaves undecided does not merge (r027 D31, the three implementations agree).
func TestCollapseLeavesALessPreciseBoundAsWritten(t *testing.T) {
	expectCollapse(t, "collapse { Interval[@2020-01, @2020-03], Interval[@2020-04-15, @2020-05-01] } per day",
		"{Interval[2020-01, 2020-03], Interval[2020-04-15, 2020-05-01]}")
	expectCollapse(t, "collapse { Interval[@2020-01, @2020-02], Interval[@2020-03-15, @2020-05-01] } per day",
		"{Interval[2020-01, 2020-02], Interval[2020-03-15, 2020-05-01]}")
	// 2020-03-31 + 1 day against 2020-04 is undecided at the day: had the month
	// been cut to its first day, they would merge.
	expectCollapse(t, "collapse { Interval[@2020-03-01, @2020-03-31], Interval[@2020-04, @2020-05] } per day",
		"{Interval[2020-03-01, 2020-03-31], Interval[2020-04, 2020-05]}")
	// A Time and a DateTime at the hour with per minute: 10 + 1 minute is 10 at
	// the hour, undecided against 10:01 (review 027, round 1, finding 1).
	expectCollapse(t, "collapse { Interval[@T09, @T10], Interval[@T10:01, @T10:30] } per minute",
		"{Interval[09, 10], Interval[10:01, 10:30]}")
	expectCollapse(t, "collapse { Interval[@2020-01-01T08Z, @2020-01-01T10Z], Interval[@2020-01-01T10:01Z, @2020-01-01T10:30Z] } per minute",
		"{Interval[2020-01-01T08Z, 2020-01-01T10Z], Interval[2020-01-01T10:01Z, 2020-01-01T10:30Z]}")
	// «converting the time-based quantity to the most precise value specified in
	// first argument (truncating any resulting decimal portion)» (CQL 1.5.3, Add):
	// 2020 + 12 months is 2021, undecided against 2021-01; per year cuts 2021-01-15
	// to 2021, and 2021 <= 2020 + 1 year.
	expectCollapse(t, "collapse { Interval[@2019, @2020], Interval[@2021-01-15, @2021-03-01] } per 12 months",
		"{Interval[2019, 2020], Interval[2021-01-15, 2021-03-01]}")
	expectCollapse(t, "collapse { Interval[@2019, @2020], Interval[@2021-01-15, @2021-03-01] } per 1 year",
		"{Interval[2019, 2021-03-01]}")
	// 09 + 120 minutes is 11 at the hour, undecided against 11:30; per 2 hours
	// cuts 11:30 to 11, and 11 <= 09 + 2 hours.
	expectCollapse(t, "collapse { Interval[@T08, @T09], Interval[@T11:30, @T12:00] } per 120 minutes",
		"{Interval[08, 09], Interval[11:30, 12:00]}")
	expectCollapse(t, "collapse { Interval[@T08, @T09], Interval[@T11:30, @T12:00] } per 2 hours",
		"{Interval[08, 12:00]}")
	// Whether 2020-03 comes before 2020-03-01 is undecided, and the total order
	// puts the less precise first; 2020-03-01 <= 2020-04 is then decided at the
	// month, and the two merge.
	expectCollapse(t, "collapse { Interval[@2020-03-01, @2020-03-15], Interval[@2020-03, @2020-04] } per day",
		"{Interval[2020-03, 2020-04]}")
}

// The ends of the calendar, the clock and the Integer: a step that leaves the
// range it is taken in still reaches what lies before the end.
func TestCollapsePerAtTheEnds(t *testing.T) {
	for _, tt := range []struct{ expr, want string }{
		// 22 + 2 hours wraps past midnight: it reaches the end of the day.
		{"collapse { Interval[@T20:00, @T22:00], Interval[@T23:30, @T23:59] } per 2 hours", "{Interval[20:00, 23:59]}"},
		{"collapse { Interval[@9999-12-28, @9999-12-30], Interval[@9999-12-31, @9999-12-31] } per 2 days",
			"{Interval[9999-12-28, 9999-12-31]}"},
		{"collapse { Interval[9223372036854775800L, 9223372036854775805L], Interval[9223372036854775807L, 9223372036854775807L] } per 2",
			"{Interval[9223372036854775800, 9223372036854775807]}"},
		{"collapse { Interval[1, 3], Interval[100, 200] } per 1000000", "{Interval[1, 200]}"},
		// A step in another scale of the same dimension converts first.
		{"collapse { Interval[1 'mg', 3 'mg'], Interval[5 'mg', 7 'mg'] } per 0.002 'g'", "{Interval[1 'mg', 7 'mg']}"},
		{"collapse { Interval[1 'mg', 3 'mg'], Interval[6 'mg', 7 'mg'] } per 0.002 'g'", "{Interval[1 'mg', 3 'mg'], Interval[6 'mg', 7 'mg']}"},
	} {
		expectCollapse(t, tt.expr, tt.want)
	}
}
