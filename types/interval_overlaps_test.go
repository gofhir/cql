package types

import (
	"errors"
	"testing"

	fptypes "github.com/gofhir/fhirpath/types"
)

// TestIntervalOverlapsMethod holds the exported method to CQL 1.5.3, Overlaps, over Start and
// End (https://cql.hl7.org/N1A/09-b-cqlreference.html#overlaps): an open bound is stepped
// inwards, a closed null bound is the minimum or the maximum of the type, an open null bound
// is unknown and an answer that stays unknown is an undecidable comparison.
func TestIntervalOverlapsMethod(t *testing.T) {
	n := func(v int) fptypes.Value { return fptypes.NewInteger(int64(v)) }
	iv := func(lo fptypes.Value, lc bool, hi fptypes.Value, hc bool) Interval {
		return NewInterval(lo, hi, lc, hc)
	}
	d := func(s string) fptypes.Value {
		v, err := fptypes.NewDecimal(s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tt := range []struct {
		name    string
		a, b    Interval
		want    bool
		unknown bool
	}{
		{"closed ends meet", iv(n(1), true, n(5), true), iv(n(5), true, n(10), true), true, false},
		{"open end steps in", iv(n(1), true, n(5), false), iv(n(5), true, n(10), true), false, false},
		{"open end steps in, still overlaps", iv(n(1), true, n(5), false), iv(n(4), true, n(10), true), true, false},
		{"open low steps in", iv(n(5), false, n(10), true), iv(n(1), true, n(5), true), false, false},
		{"an open null low and a distant interval", iv(nil, false, n(5), true), iv(n(10), true, n(12), true), false, false},
		{"an open null low and the ending point in the other", iv(nil, false, n(5), true), iv(n(4), true, n(6), true), true, false},
		{"an open null low that proves nothing", iv(nil, false, n(5), true), iv(n(1), true, n(3), true), false, true},
		// The known closed end of an interval is in it whatever its open null low is, and in
		// an identical interval: (null, 4.0] overlaps itself (main said true).
		{"two open null lows with the same known end (Integer)", iv(nil, false, n(4), true), iv(nil, false, n(4), true), true, false},
		{"two open null lows with the same known end (Decimal)", iv(nil, false, d("4.0"), true), iv(nil, false, d("4.0"), true), true, false},
		{"two open null lows with different known ends", iv(nil, false, d("4.0"), true), iv(nil, false, d("9.0"), true), false, true},
		{"a closed null low is the minimum", iv(nil, true, n(5), true), iv(n(1), true, n(3), true), true, false},
		// An Integer next to a Decimal is a Decimal before any bound is stepped: [1, 5) ends at
		// 4.99999999 and so reaches [4.5, 4.8] (CQL 1.5.3, Implicit Conversions).
		{"an Integer next to a Decimal is promoted", iv(n(1), true, n(5), false), iv(d("4.5"), true, d("4.8"), true), true, false},
		{"a Decimal next to an Integer is promoted", iv(d("4.5"), true, d("4.8"), true), iv(n(1), true, n(5), false), true, false},
		{"a closed null high is the maximum", iv(n(1), true, nil, true), iv(n(100), true, n(200), true), true, false},
	} {
		got, err := tt.a.Overlaps(tt.b)
		switch {
		case tt.unknown:
			if !errors.Is(err, ErrOverlapUnknown) || !UndecidableComparison(err) {
				t.Errorf("%s: err = %v, want an undecidable comparison", tt.name, err)
			}
		case err != nil || got != tt.want:
			t.Errorf("%s: = %v, %v, want %v", tt.name, got, err, tt.want)
		}
	}
}
