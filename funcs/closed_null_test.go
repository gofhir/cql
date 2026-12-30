package funcs

import (
	"slices"
	"sync"
	"testing"

	"github.com/shopspring/decimal"

	fptypes "github.com/gofhir/fhirpath/types"

	cqltypes "github.com/gofhir/cql/types"
)

// Plan 039: a closed null bound is the minimum or the maximum of the point type
// (CQL 1.5.3, ELM, Interval,
// https://cql.hl7.org/N1A/04-logicalspecification.html#interval), and where it
// is not known whether the points are Integers or Longs a phrase answers only
// what both give.

func closedFrom(low int64, point cqltypes.PointType) cqltypes.Interval {
	return cqltypes.NewInterval(fptypes.NewInteger(low), nil, true, true).OfPoint(point)
}

func closedBetween(low, high int64) cqltypes.Interval {
	return cqltypes.NewInterval(fptypes.NewInteger(low), fptypes.NewInteger(high), true, true)
}

func answerOf(v fptypes.Value, err error) string {
	switch {
	case err != nil:
		return "error: " + err.Error()
	case v == nil:
		return "null"
	}
	return v.String()
}

func TestAPhraseOfAnUnknownIntegerOrLong(t *testing.T) {
	const int32Max = 2147483647
	unknown := closedFrom(1, cqltypes.PointUnknown)
	whole := closedBetween(1, int32Max)
	wholeOfIntegers := whole.OfPoint(cqltypes.PointInteger)
	for _, r := range []struct{ name, got, want string }{
		{"starts, both true", answerOf(Starts(closedBetween(1, 5), unknown)), "true"},
		{"starts, they differ", answerOf(Starts(unknown, whole)), "null"},
		{"ends, they differ", answerOf(Ends(unknown, whole)), "null"},
		{"before, both false", answerOf(IntervalBefore(unknown, closedBetween(5, 9))), "false"},
		{"meets before, both false", answerOf(IntervalMeetsBefore(unknown, closedBetween(5, 9))), "false"},
		{"meets after, both false", answerOf(IntervalMeetsAfter(unknown, closedBetween(5, 9))), "false"},
		{"meets, both false", answerOf(IntervalMeets(unknown, closedBetween(5, 9))), "false"},
		{"overlaps, both true", answerOf(IntervalOverlaps(unknown, whole)), "true"},
		{"starts of an Integer", answerOf(Starts(closedFrom(1, cqltypes.PointInteger), wholeOfIntegers)), "true"},
		{"starts of a Long", answerOf(Starts(closedFrom(1, cqltypes.PointLong), whole)), "false"},
	} {
		if r.got != r.want {
			t.Errorf("%s = %s, want %s", r.name, r.got, r.want)
		}
	}
}

// Width, Size and Point From read Start and End (Appendix B); a result the type
// cannot hold is null, which for an Integer is the evaluator's to say.
func TestWidthSizeAndPointFromReadAClosedNull(t *testing.T) {
	long := closedFrom(1, cqltypes.PointLong)
	point := closedFrom(2147483647, cqltypes.PointInteger)
	for _, r := range []struct{ name, got, want string }{
		{"width", answerOf(IntervalWidth(long)), "9223372036854775806"},
		{"size", answerOf(IntervalSize(long)), "9223372036854775807"},
		{"point from", answerOf(IntervalPointFrom(point)), "2147483647"},
		{"width of an unknown type", answerOf(IntervalWidth(closedFrom(1, cqltypes.PointUnknown))), "null"},
	} {
		if r.got != r.want {
			t.Errorf("%s = %s, want %s", r.name, r.got, r.want)
		}
	}
}

// A union and an intersect keep the point type; collapse keeps in a tie the
// extreme that is written, which a later conversion to Long does not move.
func TestTheSetOperatorsAndTheExtremeWritten(t *testing.T) {
	const int32Max = 2147483647
	open := closedFrom(1, cqltypes.PointInteger)
	written := closedBetween(0, int32Max).OfPoint(cqltypes.PointInteger)

	for name, pair := range map[string][2]cqltypes.Interval{"first": {open, written}, "second": {written, open}} {
		v, err := IntervalIntersect(pair[0], pair[1])
		iv, ok := v.(cqltypes.Interval)
		if err != nil || !ok || iv.High == nil || iv.Point != cqltypes.PointInteger {
			t.Errorf("intersect, the null %s: %v %v", name, v, err)
		}
		collapsed, err := IntervalCollapse(pair[:], nil)
		if err != nil || len(collapsed) != 1 || collapsed[0].High == nil {
			t.Errorf("collapse, the null %s: %v %v", name, collapsed, err)
		}
	}
	v, err := IntervalUnion(open, closedBetween(0, 3).OfPoint(cqltypes.PointInteger))
	iv, ok := v.(cqltypes.Interval)
	if err != nil || !ok || iv.High != nil || iv.Point != cqltypes.PointInteger {
		t.Errorf("union keeps the null and its type: %v %v", v, err)
	}
}

// A list is of Longs where any of its intervals is, the last one too: a closed
// null next to it is the maximum of Long.
func TestCollapseReadsTheTypeOfTheWholeList(t *testing.T) {
	out, err := IntervalCollapse([]cqltypes.Interval{
		closedFrom(1, cqltypes.PointInteger),
		closedBetween(2, 5).OfPoint(cqltypes.PointInteger),
		closedBetween(3, 6).OfPoint(cqltypes.PointLong),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 {
		t.Fatalf("collapse gave %d intervals, want 1", len(out))
	}
	if got, want := answerOf(out[0].Extreme(true), nil), "9223372036854775807"; got != want {
		t.Errorf("the maximum of the collapsed interval = %s, want %s", got, want)
	}
}

// An unknown end is up to the maximum of the type the interval shares with the
// point (CQL 1.5.3, Developer's Guide, Implicit Conversions; ELM, Interval).
func TestContainsAPointOfAWiderType(t *testing.T) {
	const past = 2147483648
	for _, point := range []cqltypes.PointType{cqltypes.PointInteger, cqltypes.PointUnknown} {
		high := cqltypes.NewInterval(fptypes.NewInteger(1), nil, true, false).OfPoint(point)
		low := cqltypes.NewInterval(nil, fptypes.NewInteger(5), false, true).OfPoint(point)
		for _, r := range []struct {
			iv    cqltypes.Interval
			point fptypes.Value
		}{
			{high, fptypes.NewInteger(past)},
			{high, fptypes.NewDecimalFromInt(past)},
			{high, fptypes.NewQuantityFromDecimal(decimal.NewFromInt(past), "1")},
			{low, fptypes.NewInteger(-past - 1)},
			{low, fptypes.NewDecimalFromInt(-past - 1)},
			{low, fptypes.NewQuantityFromDecimal(decimal.NewFromInt(-past-1), "1")},
		} {
			if got := answerOf(IntervalContains(r.iv, r.point)); got != "null" {
				t.Errorf("%v (point %d) contains %v = %s, want null", r.iv, point, r.point, got)
			}
		}
	}
}

// Collapse does not write in the list it is given: the race detector sees it
// too.
func TestCollapseLeavesTheListOfTheCaller(t *testing.T) {
	for name, list := range map[string][]cqltypes.Interval{
		"two": {closedFrom(1, cqltypes.PointInteger), closedBetween(2, 5).OfPoint(cqltypes.PointLong)},
		"three": {
			closedFrom(1, cqltypes.PointInteger), closedBetween(2, 5),
			closedBetween(3, 6).OfPoint(cqltypes.PointLong),
		},
	} {
		before := slices.Clone(list)
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := IntervalCollapse(list, nil); err != nil {
					t.Error(err)
				}
				if _, err := ExpandIntervalsUpTo(list, nil, 100); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		if !slices.Equal(list, before) {
			t.Errorf("%s: the list is %v (points %d, %d), was %v", name, list, list[0].Point, list[1].Point, before)
		}
	}
}
