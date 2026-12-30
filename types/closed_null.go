package types

import (
	"math"

	"github.com/shopspring/decimal"

	fptypes "github.com/gofhir/fhirpath/types"
)

// PointType names the point type of an interval where its bounds do not tell it: an
// Integer and a Long are one value here. The zero value is not known.
type PointType uint8

// The point types an Interval records.
const (
	PointUnknown PointType = iota
	PointInteger
	PointLong
)

// unitOne is the unit of the extreme of a Quantity.
var unitOne = fptypes.NewQuantityFromDecimal(decimal.Zero, "1")

var maxDecimal = decimal.RequireFromString("99999999999999999999.99999999")

// Extreme is the minimum or the maximum of the point type of i, which is what a closed
// null bound stands for (CQL 1.5.3, ELM, Interval,
// https://cql.hl7.org/N1A/04-logicalspecification.html#interval), or nil where the type
// is not known. A Quantity's has the default unit 1 (Appendix B, Minimum, Maximum),
// whatever the unit of the other bound is.
func (i Interval) Extreme(maximum bool) fptypes.Value {
	sample := i.Low
	if sample == nil {
		sample = i.High
	}
	if u, ok := sample.(Uncertainty); ok {
		sample = u.Low
	}
	if sample == nil && i.Point != PointUnknown {
		sample = fptypes.NewInteger(0) // both bounds null, as a union may leave them
	}
	switch sample.(type) {
	case fptypes.Integer:
		switch i.pointType() {
		case PointInteger:
			if maximum {
				return fptypes.NewInteger(math.MaxInt32)
			}
			return fptypes.NewInteger(math.MinInt32)
		case PointLong:
			if maximum {
				return fptypes.NewInteger(math.MaxInt64)
			}
			return fptypes.NewInteger(math.MinInt64)
		}
		return nil
	case fptypes.Decimal:
		return fptypes.NewDecimalFromDecimal(extremeDecimal(maximum))
	case fptypes.Quantity:
		return fptypes.NewQuantityFromDecimal(extremeDecimal(maximum), "1")
	}
	return ExtremeLike(sample, maximum)
}

// extremeDecimal is the minimum or the maximum Decimal.
func extremeDecimal(maximum bool) decimal.Decimal {
	if maximum {
		return maxDecimal
	}
	return maxDecimal.Neg()
}

// pointType is Point, and Long where a bound is past the 32 bits of an Integer. A bound of
// another type says the points are neither.
func (i Interval) pointType() PointType {
	point := i.Point
	for _, v := range [2]fptypes.Value{i.Low, i.High} {
		switch n := v.(type) {
		case fptypes.Integer:
			if n.Value() > math.MaxInt32 || n.Value() < math.MinInt32 {
				point = PointLong
			}
		case fptypes.Decimal, fptypes.Quantity:
			return PointUnknown
		}
	}
	return point
}

// OfIntegers reports points that are known to be Integers and not Longs.
func (i Interval) OfIntegers() bool { return i.pointType() == PointInteger }

// OfPoint is i with its point type.
func (i Interval) OfPoint(t PointType) Interval {
	i.Point = t
	return i
}

// WithBounds is i with other bounds, of the same point type and closures.
func (i Interval) WithBounds(low, high fptypes.Value) Interval {
	i.Low, i.High = low, high
	return i
}

// paired gives two intervals the point type they are compared in.
func paired(a, b Interval) (first, second Interval) {
	t := CommonPoint(a, b)
	a.Point, b.Point = t, t
	return a, b
}

// CommonPoint is the point type two intervals are compared in: a Long next to an
// Integer is a Long (CQL 1.5.3, Implicit Conversions,
// https://cql.hl7.org/N1A/03-developersguide.html#implicit-conversions), and one that
// is not known may leave both so.
func CommonPoint(a, b Interval) PointType {
	x, y := a.pointType(), b.pointType()
	switch {
	case a.untyped() || b.untyped():
		return PointUnknown // not even known to be of one of the two
	case x == PointLong || y == PointLong:
		return PointLong
	case x == y:
		return x
	}
	return PointUnknown
}

// Closed writes the closed null bounds of i as the extremes they stand for, where known.
func (i Interval) Closed() Interval {
	low, high := i.Low, i.High
	if low == nil && i.LowClosed {
		low = i.Extreme(false)
	}
	if high == nil && i.HighClosed {
		high = i.Extreme(true)
	}
	return i.WithBounds(low, high)
}

// ClosedPair is two intervals to be compared bound to bound, in one numeric type and with
// their closed nulls written as Closed does. Where both are null and closed at an end they
// are the same point, and stay null whatever the type is.
func ClosedPair(a, b Interval) (first, second Interval) {
	if written(&a, &b) {
		return a, b // nothing to promote or to close
	}
	a, b = promoteNumbers(a, b)
	a, b = paired(a, b)
	if a.InOtherUnit() || b.InOtherUnit() {
		return a, b // the extreme, of unit 1, does not compare with these bounds
	}
	x, y := a.Closed(), b.Closed()
	if a.Low == nil && b.Low == nil && a.LowClosed && b.LowClosed {
		x.Low, y.Low = nil, nil
	}
	if a.High == nil && b.High == nil && a.HighClosed && b.HighClosed {
		x.High, y.High = nil, nil
	}
	return x, y
}

// written reports two intervals with no null bound and all their bounds of one type,
// which ClosedPair leaves as they are. It takes pointers, and the comparisons ask it
// before ClosedPair, so that the common case copies no interval.
func written(a, b *Interval) bool {
	// A nil bound is of no type, and type assertions cost less than asking each
	// bound for its name.
	switch a.Low.(type) {
	case fptypes.Integer:
		_, high := a.High.(fptypes.Integer)
		_, low := b.Low.(fptypes.Integer)
		_, end := b.High.(fptypes.Integer)
		return high && low && end
	case nil:
		return false
	}
	if a.High == nil || b.Low == nil || b.High == nil {
		return false
	}
	t := a.Low.Type()
	return a.High.Type() == t && b.Low.Type() == t && b.High.Type() == t
}

// InOtherUnit reports a Quantity bound that does not compare with unit 1, the unit of
// the extreme of a Quantity.
func (i Interval) InOtherUnit() bool {
	for _, v := range [2]fptypes.Value{i.Low, i.High} {
		if q, ok := v.(fptypes.Quantity); ok && q.Unit() != "1" && !q.Comparable(unitOne) {
			return true
		}
	}
	return false
}

// extremeRange is what is known of the minimum or the maximum of the point type: its value
// where the type is known, one of the Integer's and the Long's where it is one of the two,
// and past every value otherwise.
func (i Interval) extremeRange(maximum bool) pointRange {
	if i.InOtherUnit() {
		return pastEvery(maximum)
	}
	if v := i.Extreme(maximum); v != nil {
		return exactly(endpoint{value: v})
	}
	if !i.holdsInteger() {
		return pastEvery(maximum)
	}
	i.Point = PointInteger
	short := endpoint{value: i.Extreme(maximum)}
	i.Point = PointLong
	long := endpoint{value: i.Extreme(maximum)}
	if maximum {
		return pointRange{short, long}
	}
	return pointRange{long, short}
}

func pastEvery(maximum bool) pointRange {
	if maximum {
		return exactly(endpoint{inf: 1})
	}
	return exactly(endpoint{inf: -1})
}

// holdsInteger reports a bound that is an Integer or a Long, or an uncertainty of one.
func (i Interval) holdsInteger() bool {
	for _, v := range [2]fptypes.Value{i.Low, i.High} {
		if u, ok := v.(Uncertainty); ok {
			v = u.Low
		}
		if _, ok := v.(fptypes.Integer); ok {
			return true
		}
	}
	return false
}

// EitherPoint reports two intervals of Integers or Longs, which of the two is not known, with
// a closed null bound: its extreme is one of two.
func EitherPoint(a, b Interval) bool {
	if a.Low != nil && a.High != nil && b.Low != nil && b.High != nil {
		return false
	}
	if CommonPoint(a, b) != PointUnknown || a.untyped() || b.untyped() {
		return false
	}
	return a.holdsInteger() && a.closedNull() || b.holdsInteger() && b.closedNull()
}

// closedNull reports a bound that is null and closed.
func (i Interval) closedNull() bool {
	return i.Low == nil && i.LowClosed || i.High == nil && i.HighClosed
}

// untyped reports an interval with nothing that tells its point type.
func (i Interval) untyped() bool {
	return i.Low == nil && i.High == nil && i.Point == PointUnknown
}
