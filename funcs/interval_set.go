package funcs

import (
	"errors"
	"fmt"
	"math"

	"github.com/shopspring/decimal"

	cqltypes "github.com/gofhir/cql/types"
	fptypes "github.com/gofhir/fhirpath/types"
)

// IntervalSize returns the size of the interval: "(end of argument – start of
// argument) + point-size, where point-size is determined by successor of minimum T
// – minimum T" (CQL 1.5.3, Appendix B, Size): 1 for Integer and Long, and 1e-8 for
// Decimal and Quantity. The point size of a Quantity is in the unit of the width,
// which is the one unit it can be added in (plan 033, D3). A sum past the 64 bits
// of an Integer is null; the 32 bits of an Integer are the evaluator's, from the
// static type.
func IntervalSize(interval cqltypes.Interval) (fptypes.Value, error) {
	interval = interval.Closed()
	if interval.Low == nil || interval.High == nil {
		return nil, nil
	}
	w, err := IntervalWidth(interval)
	if err != nil || w == nil {
		return nil, err
	}
	switch x := w.(type) {
	case fptypes.Integer:
		if x.Value() == math.MaxInt64 {
			return nil, nil
		}
		return withinPoints(interval, x.Value()+1), nil
	case fptypes.Decimal:
		return decimalToValue(x.Value().Add(sizePoint)), nil
	case fptypes.Quantity:
		return fptypes.NewQuantityFromDecimal(x.Value().Add(sizePoint), x.Unit()), nil
	}
	return w, nil
}

// withinPoints is n as the width or the size of an interval, or null where the points are
// known to be Integers and n is past their 32 bits (CQL 1.5.3, Appendix B, Arithmetic
// Operators: "overflow and underflow will result in null").
func withinPoints(interval cqltypes.Interval, n int64) fptypes.Value {
	if interval.OfIntegers() && (n > math.MaxInt32 || n < math.MinInt32) {
		return nil
	}
	return fptypes.NewInteger(n)
}

// sizePoint is the point size of a Decimal and a Quantity, the successor of the
// minimum less the minimum.
var sizePoint = decimal.RequireFromString("0.00000001")

// IntervalWidth returns the width of the interval, "(end of argument – start of
// argument)" (CQL 1.5.3, Appendix B, Width): the points an open boundary leaves
// out are not counted, in every type that has a successor. An Integer or a Long
// moves in by 1, a Decimal or a Quantity by 1e-8 (plan 033); bounds of two numeric
// types are promoted to the type they have in common before the step. A result
// past the 64 bits of a Long is null, or past the 32 of an Integer where the points
// are known to be so.
func IntervalWidth(interval cqltypes.Interval) (fptypes.Value, error) {
	interval = interval.Closed()
	if interval.Low == nil || interval.High == nil {
		return nil, nil
	}

	low := interval.Low
	high := interval.High

	// A bare number next to a Quantity is a Quantity, and an Integer next to a
	// Decimal is a Decimal, before the boundaries step: Interval(1, 4.0] starts at
	// 1.00000001, not at 2.
	low, high = cqltypes.PairWithQuantity(low, high)
	switch l := low.(type) {
	case fptypes.Integer:
		if _, ok := high.(fptypes.Decimal); ok {
			low = decimalToValue(l.ToDecimal().Value())
		}
	case fptypes.Decimal:
		if hi, ok := high.(fptypes.Integer); ok {
			high = decimalToValue(hi.ToDecimal().Value())
		}
	}
	switch low.(type) {
	case fptypes.Integer, fptypes.Decimal, fptypes.Quantity:
		var err error
		if !interval.LowClosed {
			if low, err = cqltypes.Successor(low); err != nil {
				return nil, nilPastRange(err)
			}
			if !withinItsType(low) {
				return nil, nil
			}
		}
		if !interval.HighClosed {
			if high, err = cqltypes.Predecessor(high); err != nil {
				return nil, nilPastRange(err)
			}
			if !withinItsType(high) {
				return nil, nil
			}
		}
	}

	// Integers are the discrete case, where the subtraction has to fit the 64 bits.
	if li, ok := low.(fptypes.Integer); ok {
		if hi, ok := high.(fptypes.Integer); ok {
			lo, hi := li.Value(), hi.Value()
			if lo < 0 && hi > math.MaxInt64+lo || lo > 0 && hi < math.MinInt64+lo {
				return nil, nil
			}
			return withinPoints(interval, hi-lo), nil
		}
	}

	// Everything else is `high - low`, which is what width is defined as, so it
	// is asked of the same subtraction rather than done again here.
	//
	// Doing it again here was wrong three ways, and each wrong way was a
	// confident answer rather than a refusal:
	//
	//	width of Interval[100 'cm', 2 'm']   -98 'cm'   2 'm' - 100 'cm' is 1 'm'
	//	width of Interval[500 'mg', 1 'g']   -499 'mg'  and 0.5 'g'
	//	width of Interval[1 'cm', 1 's']     0 'cm'     and null
	//
	// It subtracted the two magnitudes and kept the low bound's unit, so any pair
	// written in two scales of one dimension came out by the ratio between them —
	// negative whenever the high bound's unit was the larger. Two dimensions that
	// cannot be subtracted at all came out as 0. fptypes.Quantity.Subtract
	// converts first and reports the incompatible pair, which is the whole of
	// what was missing.
	//
	// A bare number at one end gets the default unit, like anywhere else, so a
	// mixed-bound interval has a width instead of answering null.
	if lq, ok := low.(fptypes.Quantity); ok {
		if hq, ok := high.(fptypes.Quantity); ok {
			diff, err := cqltypes.AddQuantities(hq, lq, true)
			if err != nil {
				// No unit both can be stated in is a width that does not exist,
				// which CQL answers with null rather than a failure — the same
				// reading every other operator over such a pair takes.
				if cqltypes.IncompatibleUnits(err) {
					return nil, nil
				}
				return nil, err
			}
			return diff, nil
		}
	}

	// The numeric pair, which needs no unit and may mix Integer with Decimal:
	// `width of Interval[1, 2.5]` answered null while `2.5 - 1` answered 1.5.
	if ln, ok := low.(fptypes.Numeric); ok {
		if hn, ok := high.(fptypes.Numeric); ok {
			return decimalToValue(hn.ToDecimal().Value().Sub(ln.ToDecimal().Value())), nil
		}
	}

	// DateTime/Date/Time intervals: width is not defined
	if _, ok := low.(fptypes.DateTime); ok {
		return nil, fmt.Errorf("width is not defined for DateTime intervals")
	}
	if _, ok := low.(fptypes.Date); ok {
		return nil, fmt.Errorf("width is not defined for Date intervals")
	}
	if _, ok := low.(fptypes.Time); ok {
		return nil, fmt.Errorf("width is not defined for Time intervals")
	}

	return nil, nil
}

// withinItsType reports whether a stepped boundary is still a value of its type: a
// Decimal or a Quantity past maximum Decimal, in its own unit, has no such value,
// and start of answers null for it (stepWithinItsType), so the width does too.
func withinItsType(v fptypes.Value) bool {
	switch x := v.(type) {
	case fptypes.Decimal:
		return WithinDecimal(x.Value())
	case fptypes.Quantity:
		return WithinDecimal(x.Value())
	}
	return true
}

// nilPastRange is no error for a step past the range of its type, where there is
// no width to give, and the error otherwise.
func nilPastRange(err error) error {
	if errors.Is(err, cqltypes.ErrPastRange) {
		return nil
	}
	return err
}

// IntervalPointFrom extracts a point from a unit interval (where low = high and both closed).
func IntervalPointFrom(interval cqltypes.Interval) (fptypes.Value, error) {
	interval = interval.Closed()
	if interval.Low == nil || interval.High == nil {
		return nil, nil
	}
	if !interval.LowClosed || !interval.HighClosed {
		return nil, nil
	}
	if cqltypes.EqualValues(interval.Low, interval.High) {
		return interval.Low, nil
	}
	return nil, nil
}

// IntervalProperlyIncludes checks if a properly includes b (includes but not equal).
func IntervalProperlyIncludes(a, b cqltypes.Interval) (fptypes.Value, error) {
	result, err := a.ProperlyIncludes(b)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return fptypes.NewBoolean(result), nil
}

// IntervalProperlyIncludedIn checks if a is properly included in b.
func IntervalProperlyIncludedIn(a, b cqltypes.Interval) (fptypes.Value, error) {
	return IntervalProperlyIncludes(b, a)
}

// IntervalMeetsBefore checks if interval a ends exactly where b starts: the
// ending point of a is equal to the predecessor of the starting point of b
// (CQL 1.5.3, Appendix B, Meets, https://cql.hl7.org/N1A/09-b-cqlreference.html#meets).
func IntervalMeetsBefore(a, b cqltypes.Interval) (fptypes.Value, error) {
	return overEitherPoint(a, b, intervalMeetsBeforeAt)
}

func intervalMeetsBeforeAt(a, b cqltypes.Interval) (fptypes.Value, error) {
	pr := promoteIntervals(a, b) // as meets: one numeric type before any point is stepped
	return intervalMeetsPoints(pr[0], pr[1], false)
}

// IntervalMeetsAfter checks if interval a starts exactly where b ends: the
// starting point of a is equal to the successor of the ending point of b.
func IntervalMeetsAfter(a, b cqltypes.Interval) (fptypes.Value, error) {
	return overEitherPoint(a, b, intervalMeetsAfterAt)
}

func intervalMeetsAfterAt(a, b cqltypes.Interval) (fptypes.Value, error) {
	pr := promoteIntervals(a, b)
	return intervalMeetsPoints(pr[1], pr[0], true)
}

// expandGetStep extracts the step amount and unit from a per value (Quantity or
// Integer/Decimal), and reports whether the step is one an expansion can walk.
//
// A negative step is not. An expansion starts at the low bound and walks toward
// the high one, so a step that points the other way names no sequence — and each
// of the four paths had invented a different answer for it:
//
//	expand {Interval[1, 3]} per -1          normalized the step to 1
//	expand {Interval[1.0, 3.0]} per -1.0    10001 intervals, down to -10000
//	expand {…@2018-01-04]} per -1 day       10001 of them, each one backwards
//	expand {Interval[1 'cm', 3 'cm']}…      the empty list
//
// The middle two are the reason this is not left alone: every value they produce
// lies outside the interval that was asked about, and the temporal one reports
// intervals whose high bound precedes their low. Ten thousand of each, because
// only the runaway guard of the time stopped them.
//
// The empty list is the answer the four now share. It is the only one that does
// not invent something: normalizing to 1 reads `per -1` as `per 1`, which is a
// guess about what the author meant, and the conformance corpus has no case for a
// negative step to prefer one reading over the other.
//
// A zero step is left as it was — all four already read it as "no step given",
// which is the unit interval of the point type.
func expandGetStep(perVal fptypes.Value) (amount decimal.Decimal, unit string, usable bool) {
	switch v := perVal.(type) {
	case nil:
		return decimal.Zero, "", true
	case fptypes.Quantity:
		amount, unit = v.Value(), v.Unit()
	case fptypes.Integer:
		amount = decimal.NewFromInt(v.Value())
	case fptypes.Decimal:
		amount = v.Value()
	}
	return amount, unit, !amount.IsNegative()
}

// DefaultMaxExpandSize is the largest expansion the expand
// functions produce. It is large enough for a year per hour or a
// day per second, and small enough that an expansion asked of an interval of a
// trillion points fails instead of taking the process's memory with it.
const DefaultMaxExpandSize = 100000

// ErrExpandTooLarge is the error an expansion past its limit ends with. It used
// to stop at 10001 elements and return them as the answer, so a week per minute
// had 10001 minutes in it, not 10080, and Count over it said so without an
// error: a result that is wrong in silence, which is the one thing a limit must
// not produce. A retrieve past its limit already failed rather than truncate.
var ErrExpandTooLarge = errors.New("expand would produce more elements than the limit")

// ExpandLimitError reports an expansion that reached limit and has more to go.
// It wraps ErrExpandTooLarge, and is exported so that a caller limiting
// several expansions together reports the limit in the same words.
func ExpandLimitError(limit int) error {
	return fmt.Errorf("%w (%d)", ErrExpandTooLarge, limit)
}

// overLimit reports whether a result of n elements is past limit. A limit of
// zero or less is none.
func overLimit(n, limit int) bool {
	return limit > 0 && n > limit
}

// quantityExpansion reduces an interval of quantities to the decimal problem
// underneath it: both bounds and the step as magnitudes in one unit, plus the
// unit to put back afterwards.
//
// Expansion had no quantity case at all. The ladder in both expand functions ran
// Integer, Decimal, DateTime, Date, Time and then fell off the end, so
// `expand {Interval[1 'cm', 3 'cm']} per 1 'cm'` answered the empty list while
// the same shape in integers gave three intervals — nothing expanded, in silence.
//
// A step written without a unit is read in the interval's own unit, which is what
// the temporal case already does with `per 1 day` and what an author writing
// `per 1` over an interval in centimeters means. A step in another dimension
// converts to nothing, and there the empty list is the right answer rather than
// an accident.
func quantityExpansion(interval cqltypes.Interval, perAmount decimal.Decimal, perUnit string) (lo, hi, step decimal.Decimal, unit string, ok bool) {
	lq, lok := interval.Low.(fptypes.Quantity)
	hq, hok := interval.High.(fptypes.Quantity)
	if !lok || !hok {
		return lo, hi, step, "", false
	}
	unit = lq.Unit()
	// A calendar duration against its UCUM code is the pair CQL declines to
	// decide, and every other operator over it answers null: `1 'year' = 1 'a'`,
	// `3 'a' - 1 'year'` and the width of an interval between them. ConvertTo is
	// happy to turn one into the other, so without this expand alone would have
	// treated the pair as settled and expanded it.
	if IsCalendarUCUMDurationPair(unit, hq.Unit()) {
		return lo, hi, step, "", false
	}
	high, converted := hq.ConvertTo(unit)
	if !converted {
		return lo, hi, step, "", false
	}
	step = decimal.NewFromInt(1)
	switch {
	case perAmount.IsZero():
		// No step given: the unit interval of the point type, which for a
		// quantity is one of whatever it is measured in.
	case perUnit == "":
		step = perAmount
	case IsCalendarUCUMDurationPair(unit, perUnit):
		return lo, hi, step, "", false
	default:
		perQ, stepConverted := fptypes.NewQuantityFromDecimal(perAmount, perUnit).ConvertTo(unit)
		if !stepConverted {
			return lo, hi, step, "", false
		}
		step = perQ.Value()
	}
	if step.IsZero() {
		return lo, hi, step, "", false
	}
	return lq.Value(), high.Value(), step, unit, true
}

// temporalUnitPrecision returns the precision level for a temporal unit (lower = coarser).
func temporalUnitPrecision(unit string) int {
	switch unit {
	case "year":
		return 0
	case "month":
		return 1
	case "week":
		return 2
	case "day":
		return 3
	case "hour":
		return 4
	case precMinute:
		return 5
	case precSecond:
		return 6
	case precMillisecond:
		return 7
	}
	return 3
}

// temporalStep is the whole number of units a temporal expansion advances by,
// and whether it advances at all. No step given is one unit.
//
// A fractional step is cut to its whole units, as the reference engine cuts
// it: `per 1.5 days` walks a day at a time there too. A step under one unit,
// `per 0.5 days`, is cut to none, and a walk of none would stay on its first
// value for ever — it did, with no limit to stop it, and cql-execution still
// does. It names no sequence, as a negative step names none, and the reference
// engine answers the empty list for it.
func temporalStep(perAmount decimal.Decimal) (amount int, walks bool) {
	if perAmount.IsZero() {
		return 1, true
	}
	whole := perAmount.Truncate(0).BigInt()
	if !whole.IsInt64() {
		// Too many units to count: no whole partition fits.
		return 0, false
	}
	amount = int(whole.Int64())
	return amount, amount >= 1
}

// normalizeTemporalUnit normalizes unit strings to singular form, folding UCUM
// codes onto their calendar keyword first so that `per 1 'd'` steps like `per 1 day`.
//
// Anything that cannot step a temporal value is reported rather than passed on. A
// unit that does not advance the cursor used to run the expansion loop to its
// iteration cap; returning an empty list instead would still be a wrong answer
// wearing the face of a right one.
func normalizeTemporalUnit(unit string) (string, error) {
	normalized, err := normalizeDurationUnit(unit)
	if err != nil {
		return "", err
	}
	switch normalized {
	case "years", "year":
		return "year", nil
	case "months", "month":
		return "month", nil
	case "weeks", "week":
		return "week", nil
	case "days", "day":
		return "day", nil
	case "hours", "hour":
		return "hour", nil
	case "minutes", precMinute:
		return precMinute, nil
	case "seconds", precSecond:
		return precSecond, nil
	case "milliseconds", precMillisecond:
		return precMillisecond, nil
	}
	return "", fmt.Errorf("%q is not a temporal unit", unit)
}

// IntervalExpand expands an interval into a list of unit intervals per the given per quantity.
