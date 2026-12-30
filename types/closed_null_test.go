package types

import (
	"math"
	"testing"

	fptypes "github.com/gofhir/fhirpath/types"
)

// Plan 039: a closed null bound is the minimum or the maximum of the point type
// (CQL 1.5.3, ELM, Interval,
// https://cql.hl7.org/N1A/04-logicalspecification.html#interval).

func integers(low, high int64, point PointType) Interval {
	return NewInterval(fptypes.NewInteger(low), fptypes.NewInteger(high), true, true).OfPoint(point)
}

func from(low fptypes.Value, point PointType) Interval {
	return NewInterval(low, nil, true, true).OfPoint(point)
}

func nulls(point PointType) Interval {
	return NewInterval(nil, nil, true, true).OfPoint(point)
}

func textOf(v fptypes.Value) string {
	if v == nil {
		return "unknown"
	}
	return v.String()
}

// Appendix B, Maximum and Minimum: the extremes of each type.
func TestExtreme(t *testing.T) {
	one := fptypes.NewInteger(1)
	quantity := fptypes.NewQuantityFromDecimal(fptypes.NewDecimalFromInt(1).Value(), "cm")
	for _, r := range []struct {
		name        string
		interval    Interval
		lowest, top string
	}{
		{"Integer", from(one, PointInteger), "-2147483648", "2147483647"},
		{"Long", from(one, PointLong), "-9223372036854775808", "9223372036854775807"},
		{"Integer or Long, not known", from(one, PointUnknown), "unknown", "unknown"},
		{"past 32 bits", from(fptypes.NewInteger(math.MaxInt32+1), PointUnknown), "-9223372036854775808", "9223372036854775807"},
		{"Decimal", from(fptypes.NewDecimalFromInt(1), PointUnknown), "-99999999999999999999.99999999", "99999999999999999999.99999999"},
		{"Quantity", from(quantity, PointUnknown), "-99999999999999999999.99999999 '1'", "99999999999999999999.99999999 '1'"},
		{"two nulls of Integers", nulls(PointInteger), "-2147483648", "2147483647"},
		{"two nulls of unknown type", nulls(PointUnknown), "unknown", "unknown"},
	} {
		if got := textOf(r.interval.Extreme(false)); got != r.lowest {
			t.Errorf("%s: minimum = %s, want %s", r.name, got, r.lowest)
		}
		if got := textOf(r.interval.Extreme(true)); got != r.top {
			t.Errorf("%s: maximum = %s, want %s", r.name, got, r.top)
		}
	}
}

// A Long next to an Integer is a Long (Implicit Conversions), and one that is
// not known leaves both so.
func TestCommonPoint(t *testing.T) {
	one := fptypes.NewInteger(1)
	integer, long, unknown := from(one, PointInteger), from(one, PointLong), from(one, PointUnknown)
	for _, r := range []struct {
		name string
		a, b Interval
		want PointType
	}{
		{"Integer and Integer", integer, integer, PointInteger},
		{"Integer and Long", integer, long, PointLong},
		{"Long and Integer", long, integer, PointLong},
		{"unknown and Long", unknown, long, PointLong},
		{"unknown and Integer", unknown, integer, PointUnknown},
		{"nothing tells the type", nulls(PointUnknown), long, PointUnknown},
	} {
		if got := CommonPoint(r.a, r.b); got != r.want {
			t.Errorf("%s: %d, want %d", r.name, got, r.want)
		}
	}
}

// Two closed nulls at one end are the same point, and stay null.
func TestClosedPair(t *testing.T) {
	one := fptypes.NewInteger(1)
	a, b := ClosedPair(from(one, PointUnknown), from(one, PointUnknown))
	if a.High != nil || b.High != nil {
		t.Errorf("two nulls: %s and %s, want both null", textOf(a.High), textOf(b.High))
	}
	a, b = ClosedPair(from(one, PointInteger), integers(1, 5, PointLong))
	if textOf(a.High) != "9223372036854775807" || textOf(b.High) != "5" {
		t.Errorf("Long next to Integer: %s and %s", textOf(a.High), textOf(b.High))
	}
	// An open null is unknown, and stays.
	a, b = ClosedPair(NewInterval(one, nil, true, false).OfPoint(PointInteger),
		NewInterval(nil, one, false, true).OfPoint(PointInteger))
	if a.High != nil || b.Low != nil {
		t.Errorf("open nulls: %s and %s, want both null", textOf(a.High), textOf(b.Low))
	}
}

// Equality of intervals is that of their start and end (Appendix B, Equal):
// the point type is not part of it where the bounds are written.
func TestPointIsNotPartOfEquality(t *testing.T) {
	if !integers(1, 5, PointInteger).Equal(integers(1, 5, PointLong)) {
		t.Error("[1, 5] of Integers is not equal to [1, 5] of Longs")
	}
	if !from(fptypes.NewInteger(1), PointInteger).Equivalent(integers(1, math.MaxInt32, PointInteger)) {
		t.Error("[1, null] is not equivalent to [1, 2147483647]")
	}
}

func TestWithBoundsKeepsTheTypeAndTheClosures(t *testing.T) {
	got := NewInterval(nil, nil, true, false).OfPoint(PointLong).WithBounds(fptypes.NewInteger(1), nil)
	if got.Point != PointLong || !got.LowClosed || got.HighClosed || textOf(got.Low) != "1" {
		t.Errorf("got %+v", got)
	}
}

// A Quantity in centimeters does not compare with its extreme, of unit 1.
func TestInOtherUnit(t *testing.T) {
	quantity := func(unit string) Interval {
		return from(fptypes.NewQuantityFromDecimal(fptypes.NewDecimalFromInt(1).Value(), unit), PointUnknown)
	}
	for unit, want := range map[string]bool{"cm": true, "1": false, "%": false} {
		if got := quantity(unit).InOtherUnit(); got != want {
			t.Errorf("%s: %t, want %t", unit, got, want)
		}
	}
}

// EitherPoint is a closed null of an Integer or a Long, which of the two not
// known.
func TestEitherPoint(t *testing.T) {
	one := fptypes.NewInteger(1)
	for _, r := range []struct {
		name string
		a, b Interval
		want bool
	}{
		{"unknown with a null", from(one, PointUnknown), integers(1, 5, PointUnknown), true},
		{"no null", integers(1, 5, PointUnknown), integers(1, 5, PointUnknown), false},
		{"Integer", from(one, PointInteger), integers(1, 5, PointInteger), false},
		{"beside a Long", from(one, PointUnknown), integers(1, 5, PointLong), false},
		{"Decimals", from(fptypes.NewDecimalFromInt(1), PointUnknown), from(fptypes.NewDecimalFromInt(1), PointUnknown), false},
		{"nothing tells the type", nulls(PointUnknown), from(one, PointUnknown), false},
	} {
		if got := EitherPoint(r.a, r.b); got != r.want {
			t.Errorf("%s: %t, want %t", r.name, got, r.want)
		}
	}
}

// EndsWithin is one half of Includes (Appendix B, Includes), at one end.
func TestEndsWithin(t *testing.T) {
	outer := integers(3, 9, PointInteger)
	for _, r := range []struct {
		inner     Interval
		low, want bool
	}{
		{integers(3, 20, PointInteger), true, true},
		{integers(2, 5, PointInteger), true, false},
		{integers(0, 9, PointInteger), false, true},
		{integers(5, 10, PointInteger), false, false},
	} {
		got, err := outer.EndsWithin(r.inner, r.low)
		if err != nil || got != r.want {
			t.Errorf("%s, low %t: %t %v, want %t", r.inner, r.low, got, err, r.want)
		}
	}
}

// The ending point of [5, null) is 5 or more, and that of (null, 5) is 4.
func TestPointsApart(t *testing.T) {
	five, ten := fptypes.NewInteger(5), fptypes.NewInteger(10)
	from5 := NewInterval(five, nil, true, false).OfPoint(PointInteger)
	for _, c := range []struct {
		name  string
		other Interval
		want  bool
	}{
		{"below", NewInterval(nil, five, false, false).OfPoint(PointInteger), true},
		{"up to it", NewInterval(nil, five, false, true).OfPoint(PointInteger), false},
		{"further", NewInterval(nil, ten, false, false).OfPoint(PointInteger), false},
		{"itself", from5, false},
	} {
		if from5.PointsApart(c.other) != c.want || c.other.PointsApart(from5) != c.want {
			t.Errorf("%s: want %t in both orders", c.name, c.want)
		}
	}
}
