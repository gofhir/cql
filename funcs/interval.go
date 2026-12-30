package funcs

import (
	"errors"
	"math"

	fptypes "github.com/gofhir/fhirpath/types"

	cqltypes "github.com/gofhir/cql/types"
)

// IntervalContains checks if an interval contains a point.
func IntervalContains(interval cqltypes.Interval, point fptypes.Value) (fptypes.Value, error) {
	result, err := interval.Contains(point)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return fptypes.NewBoolean(result), nil
}

// IntervalIncludes checks if interval a includes interval b.
func IntervalIncludes(a, b cqltypes.Interval) (fptypes.Value, error) {
	result, err := a.Includes(b)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return fptypes.NewBoolean(result), nil
}

// IntervalIncludedIn checks if interval a is included in interval b.
func IntervalIncludedIn(a, b cqltypes.Interval) (fptypes.Value, error) {
	return IntervalIncludes(b, a)
}

// IntervalOverlaps checks if two intervals overlap.
//
// CQL 1.5.3, Appendix B, Overlaps (https://cql.hl7.org/N1A/09-b-cqlreference.html):
// the starting and the ending points decide, not the bounds as written, so
// `Interval[1.0, 2.0) overlaps Interval(1.99999999, 3.0]` is false (plan 034).
func IntervalOverlaps(a, b cqltypes.Interval) (fptypes.Value, error) {
	return intervalOverlapsAt(a, b)
}

// IntervalStartOf returns the first point an interval includes, which for an
// open boundary is the successor of it rather than the boundary itself.
//
// The step fails at the limit of the point type, where there is no successor to
// name, and that error travels rather than answering with a boundary the
// interval excludes.
func IntervalStartOf(interval cqltypes.Interval) (fptypes.Value, error) {
	return interval.Start()
}

// IntervalEndOf returns the last point an interval includes.
func IntervalEndOf(interval cqltypes.Interval) (fptypes.Value, error) {
	return interval.End()
}

// IntervalUnion returns the union of two intervals.
//
// CQL 1.5.3, Appendix B, Union (https://cql.hl7.org/N1A/09-b-cqlreference.html): "the
// interval that starts at the earliest starting point in either argument, and ends at
// the latest [ending] point in either argument. If the arguments do not overlap or meet,
// this operator returns null". They are joined if they overlap or if either order meets,
// with the or of three values, so that `a union b` and `b union a` are the same where
// `meets` is not symmetric (seconds against milliseconds, plan 034 D3). The result has
// the bounds as written of the intervals that win (D1); an open null bound is unknown
// and stays null (D2), and a closed one is the extreme of the type and wins; two points
// that cannot be ordered give null.
func IntervalUnion(a, b cqltypes.Interval) (fptypes.Value, error) {
	pr := promoteIntervals(a, b)
	a, b = pr[0], pr[1]
	overlaps, err := intervalOverlapsAt(a, b)
	if err != nil {
		return nil, err
	}
	meetsAB, err := IntervalMeets(a, b)
	if err != nil {
		return nil, err
	}
	meetsBA, err := IntervalMeets(b, a)
	if err != nil {
		return nil, err
	}
	if !isTrue(threeValuedOr(threeValuedOr(overlaps, meetsAB), meetsBA)) {
		return nil, nil // neither overlapping nor adjacent, or unknown
	}
	low, high, ok, err := pickBounds(a, b, true)
	if err != nil || !ok {
		return nil, err
	}
	return cqltypes.NewInterval(low.value, high.value, low.closed, high.closed).OfPoint(a.Point), nil
}

// IntervalIntersect returns the intersection of two intervals.
//
// CQL 1.5.3, Appendix B, Intersect: "the interval that defines the overlapping portion
// of the two. If the arguments do not overlap, this operator returns null": null where
// `overlaps` is false or unknown, and otherwise the greatest starting point to the least
// ending point, at the bounds as written (plan 034, D1). An open null bound is unknown
// and stays null: `Interval[1, 10] intersect Interval[5, null)` is `Interval[5, null)`
// (cql-tests, TestIntersectNull).
func IntervalIntersect(a, b cqltypes.Interval) (fptypes.Value, error) {
	pr := promoteIntervals(a, b)
	a, b = pr[0], pr[1]
	overlaps, err := intervalOverlapsAt(a, b)
	if err != nil {
		return nil, err
	}
	if !isTrue(overlaps) {
		return nil, nil
	}
	low, high, ok, err := pickBounds(a, b, false)
	if err != nil || !ok {
		return nil, err
	}
	return cqltypes.NewInterval(low.value, high.value, low.closed, high.closed).OfPoint(a.Point), nil
}

// intervalPredecessor and intervalSuccessor are the value one step before and
// after a boundary, and whether there was a step to take.
//
// They were a second implementation of cqltypes.Predecessor and Successor, and a
// poorer one: those know Integer, Decimal, DateTime, Date, Time and Quantity and
// guard the representable range, while the copies here knew everything except
// Date. Through them, two consecutive days did not touch while two consecutive
// integers did:
//
//	Interval[1, 3] meets Interval[4, 7]                                true
//	Interval[@2020-01-01, @2020-01-03] meets Interval[@2020-01-04, …]   false
//	successor of @2020-01-03                                           2020-01-04
//
// The engine knew the successor of that date perfectly well through the other
// implementation, which is what made it a contradiction rather than a limit. The
// three callers here — `meets`, `except`, and the collapse that rests on `meets` —
// now get the answer the operator gives.
//
// The false return means "no step to take", which is what the callers read to
// decide whether a new boundary is closed or open. An error from the range guard
// reads the same way: at the end of the calendar there is no next day to move to.
func intervalPredecessor(v fptypes.Value) (fptypes.Value, bool) {
	stepped, err := cqltypes.Predecessor(v)
	return stepOrStay(stepped, err, v)
}

func intervalSuccessor(v fptypes.Value) (fptypes.Value, bool) {
	stepped, err := cqltypes.Successor(v)
	return stepOrStay(stepped, err, v)
}

func stepOrStay(stepped fptypes.Value, err error, original fptypes.Value) (fptypes.Value, bool) {
	if err != nil || stepped == nil {
		return original, false
	}
	return stepped, true
}

// IntervalExcept returns a minus b for intervals.
//
// CQL 1.5.3, Appendix B, Except (https://cql.hl7.org/N1A/09-b-cqlreference.html):
// "if the second argument is properly contained within the first and does not
// start or end it, this operator returns null". Whether b covers a, or an end of
// it, is decided by the starting and ending points of both, as Includes does
// (plan 031): `Interval(4, 9] except Interval[5, 9]` leaves nothing and is null,
// where the bounds as written made it the empty interval (4, 4].
//
// What is left starts where b ends, or ends where b starts, and keeps b's
// bound: an open end of b is itself part of what is left, so
// `Interval[1, 9] except Interval[1, 8)` is [8, 9], and a closed one is the
// successor of it, so `Interval[1, 9] except Interval[1, 8]` is [9, 9].
func IntervalExcept(a, b cqltypes.Interval) (fptypes.Value, error) {
	pr := promoteIntervals(a, b)
	a, b = pr[0], pr[1]
	overlap, err := intervalOverlapsAt(a, b)
	if err != nil {
		return nil, err
	}
	if overlap == nil {
		return nil, nil
	}
	if !isTrue(overlap) {
		return a, nil
	}
	// If b fully includes a, return null
	included, err := b.Includes(a)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	if included {
		return nil, nil
	}
	// The guards read the points: a closed null bound of b is the extreme of its type,
	// and not "no bound". The first interval of the pair is b.
	pts, err := intervalPoints(b, a)
	if err != nil {
		return nil, err
	}
	// If b overlaps the low end of a, return the upper portion
	if pts.startA != nil && pts.startB != nil {
		cmpLow, err := compareVals(pts.startA, pts.startB)
		if err != nil {
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			return nil, err
		}
		if cmpLow <= 0 && b.High != nil {
			// b covers the low end → result starts where b ends
			newLow, lowClosed := lowAfter(b)
			return cqltypes.NewInterval(newLow, a.High, lowClosed, a.HighClosed).OfPoint(a.Point), nil
		}
	}
	// If b overlaps the high end of a, return the lower portion
	if pts.endA != nil && pts.endB != nil {
		cmpHigh, err := compareVals(pts.endA, pts.endB)
		if err != nil {
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			return nil, err
		}
		if cmpHigh >= 0 && b.Low != nil {
			// b covers the high end → result ends where b starts
			newHigh, highClosed := highBefore(b)
			return cqltypes.NewInterval(a.Low, newHigh, a.LowClosed, highClosed).OfPoint(a.Point), nil
		}
	}
	// b is entirely inside a — would split a into two disjoint intervals, which is null in CQL
	return nil, nil
}

// lowAfter is the low bound of what is left of an interval whose low end b
// covers: the high bound of b where that is open, which b does not cover, and
// otherwise the successor of it. Where there is none, a type with no successor
// or the limit of its type, the bound stays and is open.
func lowAfter(b cqltypes.Interval) (fptypes.Value, bool) {
	if !b.HighClosed {
		return b.High, true
	}
	if next, ok := intervalSuccessor(b.High); ok {
		return next, true
	}
	return b.High, false
}

// highBefore is lowAfter for the high end of what is left.
func highBefore(b cqltypes.Interval) (fptypes.Value, bool) {
	if !b.LowClosed {
		return b.Low, true
	}
	if prev, ok := intervalPredecessor(b.Low); ok {
		return prev, true
	}
	return b.Low, false
}

// IntervalBefore reports whether a ends before b starts.
//
// CQL 1.5.3, Appendix B, Before (https://cql.hl7.org/N1A/09-b-cqlreference.html):
// the ending point of the first interval is less than the starting point of the
// second, by the semantics of the Start and End operators.
func IntervalBefore(a, b cqltypes.Interval) (fptypes.Value, error) {
	return compareFacing(a, b, false, func(c int) bool { return c < 0 })
}

// IntervalAfter reports whether a starts after b ends.
func IntervalAfter(a, b cqltypes.Interval) (fptypes.Value, error) {
	return compareFacing(a, b, true, func(c int) bool { return c > 0 })
}

// compareFacing compares the point of a that faces b with the point of b that
// faces a: the end of a and the start of b, or, for after, the start of a and
// the end of b. Where either is unknown, so is the answer.
func compareFacing(a, b cqltypes.Interval, after bool, holds func(int) bool) (fptypes.Value, error) {
	// With no null there is one reading, and no closure to build for two.
	if a.Low != nil && a.High != nil && b.Low != nil && b.High != nil || !cqltypes.EitherPoint(a, b) {
		return compareFacingAt(a, b, after, holds)
	}
	return overEitherPoint(a, b, func(a, b cqltypes.Interval) (fptypes.Value, error) {
		return compareFacingAt(a, b, after, holds)
	})
}

// compareFacingAt is compareFacing with the point types settled.
func compareFacingAt(a, b cqltypes.Interval, after bool, holds func(int) bool) (fptypes.Value, error) {
	pr := promoteIntervals(a, b)
	a, b = pr[0], pr[1]
	x, err := facingPoint(a, !after)
	if err != nil {
		return nil, err
	}
	y, err := facingPoint(b, after)
	if err != nil || x == nil || y == nil {
		return nil, err
	}
	cmp, err := compareVals(x, y)
	if err != nil {
		// Points that cannot be ordered, such as `1 'cm'` and `1 's'`.
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return fptypes.NewBoolean(holds(cmp)), nil
}

// facingPoint is the starting or the ending point of an interval as the
// comparisons read it, by Start and End: an open bound stepped inwards, and a
// closed null bound the extreme of its type. It is nil where the point is
// unknown: an open null, a closed null of a type not told, and a step past the
// range of the type, the Decimal's too.
func facingPoint(iv cqltypes.Interval, end bool) (fptypes.Value, error) {
	bound, closed, step := iv.Low, iv.LowClosed, iv.Start
	if end {
		bound, closed, step = iv.High, iv.HighClosed, iv.End
	}
	if bound == nil {
		if closed {
			return iv.Extreme(end), nil
		}
		return nil, nil
	}
	point, err := pointOrUnknown(step())
	if err != nil || closed {
		return point, err
	}
	switch x := point.(type) {
	case fptypes.Decimal:
		if !WithinDecimal(x.Value()) {
			return nil, nil
		}
	case fptypes.Quantity:
		if !WithinDecimal(x.Value()) {
			return nil, nil
		}
	}
	return point, nil
}

// IntervalMeets checks if interval a meets interval b: a meets before b, or a
// meets after b, with the `or` of three values.
//
// CQL 1.5.3, Appendix B, Meets (https://cql.hl7.org/N1A/09-b-cqlreference.html#meets):
// "the ending point of the first interval is equal to the predecessor of the
// starting point of the second, or if the starting point of the first interval is
// equal to the successor of the ending point of the second". A true half settles
// the answer even where the other is unknown: true or null is true.
func IntervalMeets(a, b cqltypes.Interval) (fptypes.Value, error) {
	return overEitherPoint(a, b, intervalMeetsAt)
}

func intervalMeetsAt(a, b cqltypes.Interval) (fptypes.Value, error) {
	pr := promoteIntervals(a, b)
	a, b = pr[0], pr[1]
	before, err := intervalMeetsPoints(a, b, false)
	if err != nil {
		return nil, err
	}
	after, err := intervalMeetsPoints(b, a, true)
	if err != nil {
		return nil, err
	}
	return threeValuedOr(before, after), nil
}

// threeValuedOr is `or` over answers that are a Boolean or null.
func threeValuedOr(a, b fptypes.Value) fptypes.Value {
	var unknown bool
	for _, v := range []fptypes.Value{a, b} {
		if v == nil {
			unknown = true
		} else if t, ok := v.(fptypes.Boolean); ok && t.Bool() {
			return v
		}
	}
	if unknown {
		return nil
	}
	return fptypes.NewBoolean(false)
}

// meetingPoint is the starting or the ending point of an interval as the meets
// operators read it: the first or the last point it includes (Start and End,
// CQL 1.5.3, https://cql.hl7.org/N1A/09-b-cqlreference.html#start), so an open
// bound is stepped inwards at the precision it writes; a closed null bound is
// the minimum or the maximum of the point type (closedNullPoint); and an open null bound is unknown, as is a bound at the
// limit of its type that cannot be stepped inwards. An unknown point is nil.
func meetingPoint(iv cqltypes.Interval, end bool) (fptypes.Value, error) {
	bound, closed := iv.Low, iv.LowClosed
	if end {
		bound, closed = iv.High, iv.HighClosed
	}
	if bound == nil {
		if closed {
			return closedNullPoint(iv, end), nil
		}
		return nil, nil
	}
	var point fptypes.Value
	var err error
	if end {
		point, err = iv.End()
	} else {
		point, err = iv.Start()
	}
	return pointOrUnknown(point, err)
}

// closedNullPoint is what a closed null bound of iv stands for in Start and End:
// the extreme of its point type (types.Interval.Extreme). Where it is not known
// whether the points are Integers or Longs it is that of the written bound
// (extremeOfValue): the phrases answer for both types before they get here
// (overEitherPoint), and the set operators take the extreme that cannot be
// mistaken.
func closedNullPoint(iv cqltypes.Interval, maximum bool) fptypes.Value {
	if v := iv.Extreme(maximum); v != nil {
		return v
	}
	sample := iv.Low
	if sample == nil {
		sample = iv.High
	}
	return extremeOfValue(sample, maximum)
}

// extremeOfValue is the minimum or the maximum of the type of a value, with Long
// for an integer one: an Integer and a Long are one value here, and no Integer
// point, nor a step of one, equals an extreme of Long. A Quantity's has the
// default unit 1 (CQL 1.5.3, Appendix B, Maximum,
// https://cql.hl7.org/N1A/09-b-cqlreference.html#maximum), and is compared
// through the equality of `=`, so it is unknown only where the units are not
// comparable. The extreme of a type with none is unknown.
func extremeOfValue(v fptypes.Value, maximum bool) fptypes.Value {
	if _, ok := v.(fptypes.Integer); ok {
		if maximum {
			return fptypes.NewInteger(math.MaxInt64)
		}
		return fptypes.NewInteger(math.MinInt64)
	}
	return cqltypes.NewInterval(v, v, true, true).Extreme(maximum)
}

// pointOrUnknown reads a step past the limit of its type as no point: the
// successor and the predecessor are null there (Successor, Predecessor).
func pointOrUnknown(point fptypes.Value, err error) (fptypes.Value, error) {
	if err != nil {
		if errors.Is(err, cqltypes.ErrPastRange) {
			return nil, nil
		}
		return nil, err
	}
	return point, nil
}

// meetsAt is the answer of `x = Predecessor(y)` for meetsBefore, and of
// `x = Successor(y)` for meetsAfter: the point is moved one step of the
// precision it writes, and the equality is the one of `=`, so a pair that
// differs in precision and agrees on all it shares is null.
func meetsAt(x, y fptypes.Value, successor bool) (fptypes.Value, error) {
	if x == nil || y == nil {
		return nil, nil
	}
	if cqltypes.HasSuccessor(y) {
		var err error
		step := cqltypes.Predecessor
		if successor {
			step = cqltypes.Successor
		}
		if y, err = pointOrUnknown(step(y)); err != nil || y == nil {
			return nil, err
		}
	}
	equal, known, err := pointsEqual(x, y)
	if err != nil || !known {
		return nil, err
	}
	return fptypes.NewBoolean(equal), nil
}

// pointsEqual is the equality of `=` for two points: known is false where `=` is null,
// which is two temporals that cannot be settled because one writes a precision the
// other does not and they agree on all they share, or an offset, and two quantities of
// other dimensions.
func pointsEqual(a, b fptypes.Value) (equal, known bool, err error) {
	cmp, err := compareVals(a, b)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return false, false, nil
		}
		return false, false, err
	}
	return cmp == 0, true, nil
}

// intervalMeetsPoints reads the ending point of one interval against the starting
// point of the other. Without successor, the ending point of ending is equal to
// the predecessor of the starting point of starting (meets before); with it, the
// starting point of starting is equal to the successor of the ending point of
// ending (meets after).
func intervalMeetsPoints(ending, starting cqltypes.Interval, successor bool) (fptypes.Value, error) {
	end, err := meetingPoint(ending, true)
	if err != nil {
		return nil, err
	}
	start, err := meetingPoint(starting, false)
	if err != nil {
		return nil, err
	}
	if successor {
		// after: Start(starting) = Successor(End(ending)); the arguments are the other way.
		return meetsAt(start, end, true)
	}
	return meetsAt(end, start, false)
}

// compareVals is the one place this package orders two values, so routing it
// through CompareTemporal is what gives the interval and timing operators CQL's
// precision rule rather than the one fptypes applies.
func compareVals(a, b fptypes.Value) (int, error) {
	if a == nil || b == nil {
		return 0, nil // treat nil comparisons as equal (callers handle nil separately)
	}
	if _, ok := a.(fptypes.Comparable); ok {
		return cqltypes.CompareTemporal(a, b)
	}
	// Fall back to string comparison
	if a.String() < b.String() {
		return -1, nil
	}
	if a.String() > b.String() {
		return 1, nil
	}
	return 0, nil
}
