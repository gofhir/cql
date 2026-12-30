package funcs

import (
	fptypes "github.com/gofhir/fhirpath/types"

	cqltypes "github.com/gofhir/cql/types"
)

// OverlapsBefore checks if interval a overlaps b and starts before it.
//
// CQL 1.5.3, Appendix B, Overlaps Before (https://cql.hl7.org/N1A/09-b-cqlreference.html):
// the overlap, "and starts before it", over the starting points, with the and of three
// values (plan 034).
func OverlapsBefore(a, b cqltypes.Interval) (fptypes.Value, error) {
	return overlapsDirected(a, b, false)
}

// OverlapsAfter checks if interval a overlaps b and ends after it, over the ending points.
func OverlapsAfter(a, b cqltypes.Interval) (fptypes.Value, error) {
	return overlapsDirected(a, b, true)
}

// SameAs checks if two intervals are the same (equal boundaries).
func SameAs(a, b cqltypes.Interval) fptypes.Value {
	return fptypes.NewBoolean(a.Equal(b))
}

// SameOrBefore checks if interval a ends on or before the start of interval b.
func SameOrBefore(a, b cqltypes.Interval) (fptypes.Value, error) {
	return compareFacing(a, b, false, func(c int) bool { return c <= 0 })
}

// SameOrAfter checks if interval a starts on or after interval b ends.
func SameOrAfter(a, b cqltypes.Interval) (fptypes.Value, error) {
	return compareFacing(a, b, true, func(c int) bool { return c >= 0 })
}

// Starts checks if interval a starts interval b (a starts at same point as b, a ends within b).
//
// CQL 1.5.3, Appendix B, Starts (https://cql.hl7.org/N1A/09-b-cqlreference.html):
// "if the starting point of the first is equal to the starting point of the
// second interval and the ending point of the first interval is less than or
// equal to the ending point of the second interval. This operator uses the
// semantics described in the Start and End operators to determine interval
// boundaries". The starting point of an open low bound is its successor, so
// `Interval(4, 9] starts Interval[5, 12]` is true. The two comparisons are the
// arguments of And, as in Includes (plan 031).
func Starts(a, b cqltypes.Interval) (fptypes.Value, error) {
	return sharesEnd(a, b, false)
}

// Ends checks if interval a ends interval b (a ends at same point as b, a starts within b).
//
// CQL 1.5.3, Appendix B, Ends: "if the starting point of the first interval is
// greater than or equal to the starting point of the second, and the ending
// point of the first interval is equal to the ending point of the second", with
// the same remission to Start and End (plan 031).
func Ends(a, b cqltypes.Interval) (fptypes.Value, error) {
	return sharesEnd(a, b, true)
}

// sharesEnd is `starts`, and `ends` where end is true: the same point at that end, and the
// other end of a within b.
func sharesEnd(a, b cqltypes.Interval, end bool) (fptypes.Value, error) {
	return overEitherPoint(a, b, func(a, b cqltypes.Interval) (fptypes.Value, error) {
		return sharesEndAt(a, b, end)
	})
}

// sharesEndAt is sharesEnd with the point types settled.
func sharesEndAt(a, b cqltypes.Interval, end bool) (fptypes.Value, error) {
	pr := promoteIntervals(a, b)
	a, b = cqltypes.ClosedPair(pr[0], pr[1])
	same, err := compareEnds(a, b, end, func(c int) bool { return c == 0 })
	if err != nil {
		return nil, err
	}
	in, err := otherEndWithin(a, b, end)
	if err != nil {
		return nil, err
	}
	return threeValuedAnd(same, in), nil
}

// otherEndWithin is whether the other end of a is within b. An open null is any point from
// the other bound of its interval on, which may be enough to tell.
func otherEndWithin(a, b cqltypes.Interval, end bool) (fptypes.Value, error) {
	open := func(iv cqltypes.Interval) bool {
		if end {
			return iv.Low == nil && !iv.LowClosed
		}
		return iv.High == nil && !iv.HighClosed
	}
	if open(a) || open(b) {
		within, err := b.EndsWithin(a, end)
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return fptypes.NewBoolean(within), nil
	}
	if end {
		return compareEnds(a, b, false, atLeast)
	}
	return compareEnds(a, b, true, atMost)
}

// compareEnds compares the starting or the ending points of two intervals. Two closed nulls
// left as null are the same extreme.
func compareEnds(a, b cqltypes.Interval, end bool, holds func(int) bool) (fptypes.Value, error) {
	x, y := cqltypes.StartPoints(a, b)
	closed := a.LowClosed && b.LowClosed
	if end {
		x, y = cqltypes.EndPoints(a, b)
		closed = a.HighClosed && b.HighClosed
	}
	if x == nil && y == nil && closed {
		return fptypes.NewBoolean(holds(0)), nil
	}
	return pointCompare(x, y, holds)
}

// During checks if interval a is during interval b (same as IncludedIn).
func During(a, b cqltypes.Interval) (fptypes.Value, error) {
	return IntervalIncludedIn(a, b)
}

// ConcurrentWith checks if two intervals have the same boundaries (alias for SameAs).
func ConcurrentWith(a, b cqltypes.Interval) fptypes.Value {
	return SameAs(a, b)
}
