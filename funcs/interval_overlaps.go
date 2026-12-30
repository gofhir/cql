package funcs

import (
	"github.com/shopspring/decimal"

	fptypes "github.com/gofhir/fhirpath/types"

	cqltypes "github.com/gofhir/cql/types"
)

// Plan 034 (docs/plans/034-overlaps-and-union-by-start-and-end.md): `overlaps`,
// `union`, `intersect`, `except` and `collapse` read the starting and the ending
// points of the intervals, as `meets` does (plan 032), and not the bounds as written.
//
// CQL 1.5.3, Interval Operators (https://cql.hl7.org/N1A/09-b-cqlreference.html):
//   - Overlaps: "if the starting or ending point of either interval is in the other, or
//     if the ending point of the first interval is greater than or equal to the starting
//     point of the second interval, and the starting point of the first interval is less
//     than or equal to the ending point of the second interval". `overlaps before` adds
//     "and starts before it", `overlaps after` "and ends after it".
//   - Start and End: an open bound is stepped inwards; a closed null bound is the
//     minimum or the maximum of the type; an open null bound is unknown.

var oneDecimal = decimal.NewFromInt(1)

// isTrue reports whether v is the Boolean true.
func isTrue(v fptypes.Value) bool {
	b, ok := v.(fptypes.Boolean)
	return ok && b.Bool()
}

// threeValuedAnd is `and` over answers that are a Boolean or null: false decides false,
// whatever the other half is.
func threeValuedAnd(a, b fptypes.Value) fptypes.Value {
	unknown := false
	for _, v := range []fptypes.Value{a, b} {
		switch t, ok := v.(fptypes.Boolean); {
		case !ok:
			unknown = true
		case !t.Bool():
			return fptypes.NewBoolean(false)
		}
	}
	if unknown {
		return nil
	}
	return fptypes.NewBoolean(true)
}

// pointsOf are the starting and the ending points of two intervals; a point is nil where
// it is unknown.
type pointsOf struct {
	startA, endA, startB, endB fptypes.Value
}

// promoteIntervals writes the bounds of the intervals in the one numeric type they have in
// common before any point is taken: an Integer or a Long next to a Decimal is a Decimal, and
// a bare number next to a Quantity is a Quantity of unit 1 (CQL 1.5.3, Implicit Conversions).
// The step of an open bound depends on the type (1 or 1e-8), so stepping before promoting
// reads `Interval[1, 5)` as ending at 4 next to `Interval[4.5, 4.8]`. Null bounds stay null.
// It may write in ivs, which must not be a list its caller was given.
func promoteIntervals(ivs ...cqltypes.Interval) []cqltypes.Interval {
	var hasDecimal, hasQuantity, needsCommonPoint bool
	for i := range ivs {
		needsCommonPoint = needsCommonPoint || ivs[i].Point != ivs[0].Point
		for _, b := range [2]fptypes.Value{ivs[i].Low, ivs[i].High} {
			switch b.(type) {
			case nil:
				needsCommonPoint = true
			case fptypes.Decimal:
				hasDecimal = true
			case fptypes.Quantity:
				hasQuantity = true
			}
		}
	}
	// Two intervals are compared in one point type, which one of unknown type may leave
	// unknown for both. A list, as collapse has, is one of Longs where any of its
	// intervals is, and each keeps its own otherwise.
	if needsCommonPoint && len(ivs) > 1 {
		t := ivs[0]
		for _, iv := range ivs[1:] {
			t = t.OfPoint(cqltypes.CommonPoint(t, iv))
		}
		if t.Point == cqltypes.PointLong || len(ivs) == 2 {
			for i := range ivs {
				ivs[i].Point = t.Point
			}
		}
	}
	if !hasDecimal && !hasQuantity {
		return ivs
	}
	convert := func(v fptypes.Value) fptypes.Value {
		n, ok := v.(fptypes.Numeric)
		if !ok {
			return v
		}
		switch v.(type) {
		case fptypes.Quantity, fptypes.Decimal:
			return v
		}
		if hasQuantity {
			return fptypes.NewQuantityFromDecimal(n.ToDecimal().Value(), "1")
		}
		return decimalToValue(n.ToDecimal().Value())
	}
	out := make([]cqltypes.Interval, len(ivs))
	for i, iv := range ivs {
		out[i] = iv.WithBounds(convert(iv.Low), convert(iv.High)).OfPoint(cqltypes.PointUnknown)
	}
	return out
}

func intervalPoints(a, b cqltypes.Interval) (pointsOf, error) {
	var p pointsOf
	var err error
	pr := promoteIntervals(a, b)
	a, b = pr[0], pr[1]
	if p.startA, err = meetingPoint(a, false); err != nil {
		return p, err
	}
	if p.endA, err = meetingPoint(a, true); err != nil {
		return p, err
	}
	if p.startB, err = meetingPoint(b, false); err != nil {
		return p, err
	}
	p.endB, err = meetingPoint(b, true)
	return p, err
}

// pointCompare is the comparison of two points as an answer: null where either is
// unknown or they cannot be ordered, and otherwise whether the order satisfies holds.
func pointCompare(x, y fptypes.Value, holds func(int) bool) (fptypes.Value, error) {
	if x == nil || y == nil {
		return nil, nil
	}
	cmp, err := compareVals(x, y)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return fptypes.NewBoolean(holds(cmp)), nil
}

func atLeast(c int) bool { return c >= 0 }
func atMost(c int) bool  { return c <= 0 }
func below(c int) bool   { return c < 0 }
func above(c int) bool   { return c > 0 }

// pointIn is whether a point is between two others, both included. A null bound is the
// unknown end of its interval, so it satisfies the point only where the point is the
// other bound of that same interval: the known end of an interval is in it whatever its
// unknown end is, and any other point is unknown.
func pointIn(point, first, last fptypes.Value) (fptypes.Value, error) {
	if point == nil {
		return nil, nil
	}
	if first == nil && last != nil {
		first = point
		if same, err := pointCompare(point, last, func(c int) bool { return c == 0 }); err != nil || !isTrue(same) {
			return nil, err
		}
	} else if last == nil && first != nil {
		last = point
		if same, err := pointCompare(point, first, func(c int) bool { return c == 0 }); err != nil || !isTrue(same) {
			return nil, err
		}
	}
	low, err := pointCompare(first, point, atMost)
	if err != nil {
		return nil, err
	}
	high, err := pointCompare(point, last, atMost)
	if err != nil {
		return nil, err
	}
	return threeValuedAnd(low, high), nil
}

// overlapsAt is `overlaps` over the points of the two intervals, with the and of three
// values.
//
// The crossing decides: the ending point of the first at or after the starting point of
// the second, and the starting point of the first at or before the ending point of the
// second, so that a false decides false. Only where the crossing is unknown the witness
// enters: the starting or the ending point of either interval is with certainty in the
// other, which is true, and otherwise the answer stays unknown.
func overlapsAt(p pointsOf) (fptypes.Value, error) {
	reaches, err := pointCompare(p.endA, p.startB, atLeast)
	if err != nil {
		return nil, err
	}
	starts, err := pointCompare(p.startA, p.endB, atMost)
	if err != nil {
		return nil, err
	}
	crossing := threeValuedAnd(reaches, starts)
	if crossing != nil {
		return crossing, nil
	}
	for _, w := range []struct{ point, first, last fptypes.Value }{
		{p.startA, p.startB, p.endB},
		{p.endA, p.startB, p.endB},
		{p.startB, p.startA, p.endA},
		{p.endB, p.startA, p.endA},
	} {
		in, err := pointIn(w.point, w.first, w.last)
		if err != nil {
			return nil, err
		}
		if isTrue(in) {
			return in, nil
		}
	}
	return nil, nil
}

// intervalOverlapsAt is overlapsAt over two intervals.
func intervalOverlapsAt(a, b cqltypes.Interval) (fptypes.Value, error) {
	return overEitherPoint(a, b, overlapsOfPoint)
}

func overlapsOfPoint(a, b cqltypes.Interval) (fptypes.Value, error) {
	p, err := intervalPoints(a, b)
	if err != nil {
		return nil, err
	}
	return overlapsAt(p)
}

// overlapsDirected is `overlaps before` (the first starts before the second) and
// `overlaps after` (the first ends after the second): the overlap, and the direction,
// with the and of three values.
func overlapsDirected(a, b cqltypes.Interval, after bool) (fptypes.Value, error) {
	return overEitherPoint(a, b, func(a, b cqltypes.Interval) (fptypes.Value, error) {
		return overlapsDirectedAt(a, b, after)
	})
}

func overlapsDirectedAt(a, b cqltypes.Interval, after bool) (fptypes.Value, error) {
	p, err := intervalPoints(a, b)
	if err != nil {
		return nil, err
	}
	overlap, err := overlapsAt(p)
	if err != nil {
		return nil, err
	}
	var direction fptypes.Value
	if after {
		direction, err = pointCompare(p.endA, p.endB, above)
	} else {
		direction, err = pointCompare(p.startA, p.startB, below)
	}
	if err != nil {
		return nil, err
	}
	return threeValuedAnd(overlap, direction), nil
}

// edge is one bound of an interval as union and intersect read it: the bound as written,
// and the point it stands for (nil where unknown).
type edge struct {
	value   fptypes.Value
	closed  bool
	point   fptypes.Value
	extreme bool // a closed null bound: the point is the extreme of the type
}

func edgeOf(iv cqltypes.Interval, end bool) (edge, error) {
	e := edge{value: iv.Low, closed: iv.LowClosed}
	if end {
		e = edge{value: iv.High, closed: iv.HighClosed}
	}
	var err error
	e.point, err = meetingPoint(iv, end)
	e.extreme = e.value == nil && e.closed && e.point != nil
	if !e.extreme && e.value != nil && e.closed && e.point != nil && err == nil {
		e.extreme = isTypeExtreme(e.value, end)
	}
	return e, err
}

// isTypeExtreme reports whether a bound written out is the minimum (low) or the maximum (high)
// of its type, the point a closed null bound stands for (closedNullPoint), so that it counts
// like one: a known extreme and not an unknown bound. A Long, a Decimal and the temporals have
// one; an Integer is read as the engine's closed null does. The extreme of a Quantity is the
// one of the unit 1: a maximum Decimal written in another unit is another point, so it counts
// as an ordinary bound (review of plan 034, rounds 2 and 3).
func isTypeExtreme(v fptypes.Value, maximum bool) bool {
	if q, isQuantity := v.(fptypes.Quantity); isQuantity && q.Unit() != "1" {
		return false
	}
	ext := extremeOfValue(v, maximum)
	if ext == nil {
		return false
	}
	cmp, err := compareVals(v, ext)
	return err == nil && cmp == 0
}

// isClosedHighExtreme reports whether the high bound of the interval is closed and stands for
// the maximum of the type: a closed null, or the maximum written out.
func isClosedHighExtreme(iv cqltypes.Interval) bool {
	return iv.HighClosed && (iv.High == nil || isTypeExtreme(iv.High, true))
}

// finer reports whether x is the finer of two equal bounds: the more precise temporal,
// and of two quantities the one in the more granular unit (plan 008).
func finer(x, y edge) bool {
	if rx, ry := temporalRank(x.value), temporalRank(y.value); rx != ry {
		return rx > ry
	}
	return finerUnit(x.value, y.value)
}

// finerUnit reports whether x and y are quantities of different units and the step of the unit
// of x is the smaller: its scale, the difference of one unit and zero converted to the unit of
// y, so a temperature offset (degrees Fahrenheit against kelvin) does not count.
func finerUnit(x, y fptypes.Value) bool {
	qx, okx := x.(fptypes.Quantity)
	qy, oky := y.(fptypes.Quantity)
	if !okx || !oky || qx.Unit() == qy.Unit() {
		return false
	}
	one, ok1 := fptypes.NewQuantityFromDecimal(oneDecimal, qx.Unit()).ConvertTo(qy.Unit())
	zero, ok0 := fptypes.NewQuantityFromDecimal(decimal.Zero, qx.Unit()).ConvertTo(qy.Unit())
	return ok1 && ok0 && one.Value().Sub(zero.Value()).Abs().LessThan(oneDecimal)
}

// pickEdge is the bound a union or an intersection takes of two: the one with the greater
// point where greater is true, and otherwise the one with the lesser. high says which end
// of the intervals the bounds are.
//
//   - Two unknown points: the first bound, as written.
//   - One unknown point: the unknown bound is kept as written (an open null stays null),
//     unless the known one is the extreme of the type and the extreme wins that end (both
//     ends of a union: the minimum is the lesser low, the maximum the greater high).
//   - Two known points: the greater or the lesser; on equal points the closed bound, then
//     the finer one, and then the first (plan 034, D1).
//   - Two points that cannot be ordered: ok is false, there is no winner.
func pickEdge(x, y edge, greater, high bool) (winner edge, ok bool, err error) {
	switch {
	case x.point == nil && y.point == nil:
		return x, true, nil
	case x.point == nil || y.point == nil:
		known, unknown := x, y
		if x.point == nil {
			known, unknown = y, x
		}
		if known.extreme && greater == high {
			return known, true, nil
		}
		return unknown, true, nil
	}
	cmp, err := compareVals(x.point, y.point)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return edge{}, false, nil
		}
		return edge{}, false, err
	}
	switch {
	case cmp == 0:
		switch {
		case x.closed != y.closed:
			if y.closed {
				return y, true, nil
			}
		case finer(y, x):
			return y, true, nil
		case x.value == nil:
			return y, true, nil // the extreme as written, which a wider type keeps
		}
		return x, true, nil
	case (cmp > 0) == greater:
		return x, true, nil
	}
	return y, true, nil
}

// pickBounds are the low and the high bound of a union (greater false for the low and
// true for the high) or of an intersection (the reverse).
func pickBounds(a, b cqltypes.Interval, union bool) (low, high edge, ok bool, err error) {
	for _, side := range []struct {
		high    bool
		greater bool
		out     *edge
	}{{false, !union, &low}, {true, union, &high}} {
		x, err := edgeOf(a, side.high)
		if err != nil {
			return low, high, false, err
		}
		y, err := edgeOf(b, side.high)
		if err != nil {
			return low, high, false, err
		}
		winner, ok, err := pickEdge(x, y, side.greater, side.high)
		if err != nil || !ok {
			return low, high, false, err
		}
		*side.out = winner
	}
	return low, high, true, nil
}

// PromotedWithPoint is iv with its Integer and Long bounds promoted next to v, as
// promoteIntervals does. A Decimal next to a Quantity stays a Decimal.
func PromotedWithPoint(iv cqltypes.Interval, v fptypes.Value) cqltypes.Interval {
	return promoteIntervals(iv, cqltypes.NewInterval(v, v, true, true).OfPoint(iv.Point))[0]
}
