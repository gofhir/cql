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
func IntervalOverlaps(a, b cqltypes.Interval) (fptypes.Value, error) {
	result, err := a.Overlaps(b)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return fptypes.NewBoolean(result), nil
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
// Returns null if the intervals do not overlap or meet.
func IntervalUnion(a, b cqltypes.Interval) (fptypes.Value, error) {
	// Check if intervals overlap or are adjacent (meet)
	overlaps, err := a.Overlaps(b)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	meets := false
	if !overlaps {
		meets = intervalEndMeetsStart(a.High, a.HighClosed, b.Low, b.LowClosed) ||
			intervalEndMeetsStart(b.High, b.HighClosed, a.Low, a.LowClosed)
	}
	if !overlaps && !meets {
		return nil, nil // Non-overlapping, non-adjacent intervals → null
	}

	// Take min low, max high
	low := a.Low
	lowClosed := a.LowClosed
	if a.Low != nil && b.Low != nil {
		cmp, err := compareVals(a.Low, b.Low)
		if err != nil {
			return nil, err
		}
		if cmp > 0 {
			low = b.Low
			lowClosed = b.LowClosed
		}
	} else if a.Low == nil {
		low = b.Low
		lowClosed = b.LowClosed
	}
	high := a.High
	highClosed := a.HighClosed
	if a.High != nil && b.High != nil {
		cmp, err := compareVals(a.High, b.High)
		if err != nil {
			return nil, err
		}
		if cmp < 0 {
			high = b.High
			highClosed = b.HighClosed
		}
	} else if a.High == nil {
		high = b.High
		highClosed = b.HighClosed
	}
	return cqltypes.NewInterval(low, high, lowClosed, highClosed), nil
}

// IntervalIntersect returns the intersection of two intervals.
func IntervalIntersect(a, b cqltypes.Interval) (fptypes.Value, error) {
	// Take max low — if either is null (unknown), result low is null (unknown)
	low := a.Low
	lowClosed := a.LowClosed
	switch {
	case a.Low != nil && b.Low != nil:
		cmp, err := compareVals(a.Low, b.Low)
		if err != nil {
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			return nil, err
		}
		if cmp < 0 {
			low = b.Low
			lowClosed = b.LowClosed
		}
	case a.Low == nil:
		low = nil
		lowClosed = a.LowClosed
	default:
		// b.Low is nil
		low = nil
		lowClosed = b.LowClosed
	}

	// Take min high — if either is null (unknown), result high is null (unknown)
	high := a.High
	highClosed := a.HighClosed
	switch {
	case a.High != nil && b.High != nil:
		cmp, err := compareVals(a.High, b.High)
		if err != nil {
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			return nil, err
		}
		if cmp > 0 {
			high = b.High
			highClosed = b.HighClosed
		}
	case a.High == nil:
		high = nil
		highClosed = a.HighClosed
	default:
		// b.High is nil
		high = nil
		highClosed = b.HighClosed
	}

	// Check if result is valid (low <= high)
	if low != nil && high != nil {
		cmp, err := compareVals(low, high)
		if err != nil {
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			return nil, err
		}
		if cmp > 0 {
			return nil, nil // empty intersection
		}
	}
	// If both bounds are null, return null
	if low == nil && high == nil {
		return nil, nil
	}
	return cqltypes.NewInterval(low, high, lowClosed, highClosed), nil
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
	overlap, err := a.Overlaps(b)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	if !overlap {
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
	// If b overlaps the low end of a, return the upper portion
	if a.Low != nil && b.Low != nil {
		pb, pa := cqltypes.StartPoints(b, a)
		cmpLow, err := compareVals(pb, pa)
		if err != nil {
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			return nil, err
		}
		if cmpLow <= 0 && b.High != nil {
			// b covers the low end → result starts where b ends
			newLow, lowClosed := lowAfter(b)
			return cqltypes.NewInterval(newLow, a.High, lowClosed, a.HighClosed), nil
		}
	}
	// If b overlaps the high end of a, return the lower portion
	if a.High != nil && b.High != nil {
		pb, pa := cqltypes.EndPoints(b, a)
		cmpHigh, err := compareVals(pb, pa)
		if err != nil {
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			return nil, err
		}
		if cmpHigh >= 0 && b.Low != nil {
			// b covers the high end → result ends where b starts
			newHigh, highClosed := highBefore(b)
			return cqltypes.NewInterval(a.Low, newHigh, a.LowClosed, highClosed), nil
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

// IntervalBefore checks if interval a ends before interval b starts.
func IntervalBefore(a, b cqltypes.Interval) (fptypes.Value, error) {
	if a.High == nil || b.Low == nil {
		return nil, nil
	}
	cmp, err := compareVals(a.High, b.Low)
	if err != nil {
		// These two had no guard at all, where every operator around them has
		// one: `Interval[1 'cm', 2 'cm'] before Interval[1 's', 2 's']` raised an
		// error while `starts before` and `overlaps before` on the same pair
		// answered null, and so did the scalar `1 'cm' before 1 's'`.
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return fptypes.NewBoolean(cmp < 0), nil
}

// IntervalAfter checks if interval a starts after interval b ends.
func IntervalAfter(a, b cqltypes.Interval) (fptypes.Value, error) {
	if a.Low == nil || b.High == nil {
		return nil, nil
	}
	cmp, err := compareVals(a.Low, b.High)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return fptypes.NewBoolean(cmp > 0), nil
}

// intervalEndMeetsStart checks if the end of interval a meets the start of interval b.
// For closed boundaries, the successor of a.High must equal b.Low (e.g., [1,10] meets [11,20] for integers).
// For open/closed boundaries, equality is checked directly.
func intervalEndMeetsStart(aHigh fptypes.Value, aHighClosed bool, bLow fptypes.Value, bLowClosed bool) bool {
	if aHigh == nil || bLow == nil {
		return false
	}
	if aHighClosed && bLowClosed {
		// Both closed: successor of a.High should equal b.Low
		succ, ok := intervalSuccessor(aHigh)
		if ok {
			return succ.Equal(bLow)
		}
		// At the last value of its type there is no point after a.High for b
		// to start on, so nothing meets it; equal boundaries there overlap.
		// Only a type without a successor at all is read by equality.
		if cqltypes.HasSuccessor(aHigh) {
			return false
		}
		return aHigh.Equal(bLow)
	}
	if aHighClosed && !bLowClosed {
		// a.High closed, b.Low open: they meet if a.High == b.Low
		return aHigh.Equal(bLow)
	}
	if !aHighClosed && bLowClosed {
		// a.High open, b.Low closed: they meet if a.High == b.Low
		return aHigh.Equal(bLow)
	}
	return false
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
// the minimum or the maximum of the point type, of the type of the other bound
// (closedNullPoint); and an open null bound is unknown, as is a bound at the
// limit of its type that cannot be stepped inwards. An unknown point is nil.
func meetingPoint(iv cqltypes.Interval, end bool) (fptypes.Value, error) {
	bound, closed := iv.Low, iv.LowClosed
	if end {
		bound, closed = iv.High, iv.HighClosed
	}
	if bound == nil {
		other := iv.High
		if end {
			other = iv.Low
		}
		if closed {
			return closedNullPoint(other, end), nil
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

// closedNullPoint is the minimum or the maximum of the point type that a closed null
// bound stands for in Start and End (CQL 1.5.3,
// https://cql.hl7.org/N1A/09-b-cqlreference.html#start), the type being the one of the
// other bound. An integer-valued bound always takes the extreme of Long: an Integer and a
// Long are one value type here, so the other bound cannot tell which one the interval is,
// and the extreme of Long is the one that cannot be mistaken. For an Integer interval the
// answer does not change, because no Integer point, and no step of one from one, equals
// the minimum or the maximum of a Long. A Quantity's extreme is the extreme decimal with
// the default unit `1` (Minimum, Maximum, 1.5.3), whatever the unit of the other bound is;
// it is compared through the equality of `=`, so it is null only where the units are not
// comparable. The extreme of a type with none is unknown.
func closedNullPoint(other fptypes.Value, maximum bool) fptypes.Value {
	switch other.(type) {
	case fptypes.Integer:
		if maximum {
			return fptypes.NewInteger(math.MaxInt64)
		}
		return fptypes.NewInteger(math.MinInt64)
	case fptypes.Decimal:
		return extremeDecimal(maximum)
	case fptypes.Quantity:
		return fptypes.NewQuantityFromDecimal(extremeDecimal(maximum).Value(), "1")
	}
	return cqltypes.ExtremeLike(other, maximum)
}

// extremeDecimal is the minimum or the maximum Decimal.
func extremeDecimal(maximum bool) fptypes.Decimal {
	if maximum {
		return fptypes.NewDecimalFromDecimal(maxDecimal)
	}
	return fptypes.NewDecimalFromDecimal(maxDecimal.Neg())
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
