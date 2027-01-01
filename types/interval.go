// Package types defines CQL-specific types that extend the FHIRPath type system.
package types

import (
	"errors"
	"fmt"
	"math"

	fptypes "github.com/gofhir/fhirpath/types"
)

// Interval represents a CQL Interval<T> with closed/open boundaries.
// T must be an ordered type (Integer, Decimal, DateTime, Date, Time, Quantity).
type Interval struct {
	Low        fptypes.Value
	High       fptypes.Value
	LowClosed  bool
	HighClosed bool
	// Point is the point type where the bounds do not tell it. Equality ignores it.
	Point PointType
}

// NewInterval creates a new Interval.
func NewInterval(low, high fptypes.Value, lowClosed, highClosed bool) Interval {
	return Interval{
		Low:        low,
		High:       high,
		LowClosed:  lowClosed,
		HighClosed: highClosed,
	}
}

// Type returns "Interval".
func (i Interval) Type() string {
	return "Interval"
}

// Start is the first point the interval includes.
//
// An open boundary excludes its own value, so the starting point is the
// successor of it: the start of Interval(1, 5) is 2, not 1. A type with no
// successor cannot name that point — String has none — so there the boundary
// stands for itself rather than failing the expression.
//
// A boundary at the limit of its type is different: the successor of the last
// representable DateTime does not exist, and answering with the excluded
// boundary would name a point the interval does not contain. That is an error
// and it travels.
func (i Interval) Start() (fptypes.Value, error) {
	if i.Low == nil || i.LowClosed || !HasSuccessor(i.Low) {
		return i.Low, nil
	}
	return Successor(i.Low)
}

// End is the last point the interval includes, by the same rule.
func (i Interval) End() (fptypes.Value, error) {
	if i.High == nil || i.HighClosed || !HasSuccessor(i.High) {
		return i.High, nil
	}
	return Predecessor(i.High)
}

// Equal reports whether two intervals cover the same points.
//
// The specification is explicit that this is decided by the boundaries "as
// determined by the Start and End operators", so it compares those and not the
// values as written: Interval(1, 5) and Interval[2, 4] are the same interval
// over integers, and comparing the literal boundaries and their closures made
// them unequal. That answer reached seven operations, since `=`, `~`, distinct,
// contains, in, and list intersect and except all come through here.
func (i Interval) Equal(other fptypes.Value) bool {
	// An uncertainty is written as a closed interval, so one with these bounds is
	// this interval. See Uncertainty.
	if u, isUncertainty := other.(Uncertainty); isUncertainty {
		return u.Equal(i)
	}
	o, ok := other.(Interval)
	if !ok {
		return false
	}
	if !written(&i, &o) {
		i, o = ClosedPair(i, o)
	}
	return samePoint(i.Low, i.LowClosed, o.Low, o.LowClosed, Successor, valuesEqual) &&
		samePoint(i.High, i.HighClosed, o.High, o.HighClosed, Predecessor, valuesEqual)
}

// Equivalent is Equal with equivalence for the points, which differs from
// equality only in how it treats null.
func (i Interval) Equivalent(other fptypes.Value) bool {
	if u, isUncertainty := other.(Uncertainty); isUncertainty {
		return u.Equivalent(i)
	}
	o, ok := other.(Interval)
	if !ok {
		return false
	}
	if !written(&i, &o) {
		i, o = ClosedPair(i, o)
	}
	return samePoint(i.Low, i.LowClosed, o.Low, o.LowClosed, Successor, valuesEquivalent) &&
		samePoint(i.High, i.HighClosed, o.High, o.HighClosed, Predecessor, valuesEquivalent)
}

// samePoint reports whether two boundaries name the same included point.
//
// Where the two are written the same way there is nothing to normalize and the
// values are compared directly — which is also the common case, and keeps the
// arithmetic off it. Where they differ, the open one is stepped inwards to the
// point it actually includes.
//
// Two boundaries that differ in closure over a type with no successor are not
// the same point and cannot be made so: Interval('a','z') and Interval['a','z']
// differ at both ends, and dropping the closure from the comparison made them
// equal. The same holds when the step fails at the limit of the type, where
// there is no successor to name.
func samePoint(
	a fptypes.Value, aClosed bool,
	b fptypes.Value, bClosed bool,
	step func(fptypes.Value) (fptypes.Value, error),
	eq func(x, y fptypes.Value) bool,
) bool {
	if aClosed == bClosed {
		return eq(a, b)
	}
	pointOf := func(v fptypes.Value, closed bool) (fptypes.Value, bool) {
		if v == nil || closed {
			return v, true
		}
		if !HasSuccessor(v) {
			return nil, false
		}
		stepped, err := step(v)
		if err != nil || stepped == nil {
			return nil, false
		}
		return stepped, true
	}
	aPoint, ok := pointOf(a, aClosed)
	if !ok {
		return false
	}
	bPoint, ok := pointOf(b, bClosed)
	if !ok {
		return false
	}
	return eq(aPoint, bPoint)
}

// String returns a text representation.
func (i Interval) String() string {
	open := "["
	if !i.LowClosed {
		open = "("
	}
	cl := "]"
	if !i.HighClosed {
		cl = ")"
	}
	low := "null"
	if i.Low != nil {
		low = i.Low.String()
	}
	high := "null"
	if i.High != nil {
		high = i.High.String()
	}
	return fmt.Sprintf("Interval%s%s, %s%s", open, low, high, cl)
}

// IsEmpty returns false for Interval.
func (i Interval) IsEmpty() bool {
	return false
}

// Contains checks if a point value is within the interval.
//
// The two bounds are the two arguments of And, as in Includes. An open null
// bound is unknown (see errUnknownBound): `Interval[1, null) contains 100` is
// that error, which the caller turns into null, and `contains 1` is true, since
// the end is never before the start.
func (i Interval) Contains(point fptypes.Value) (bool, error) {
	if point == nil {
		return false, nil
	}
	comp, ok := point.(fptypes.Comparable)
	if !ok {
		return false, fmt.Errorf("cannot compare %s", point.Type())
	}
	if i.openNullLow() || i.openNullHigh() {
		i, comp = i.sharedWith(comp)
	}
	lowOk, lowErr := i.lowAdmits(comp)
	if lowErr != nil && !UndecidableComparison(lowErr) || lowErr == nil && !lowOk {
		return false, lowErr
	}
	highOk, highErr := i.highAdmits(comp)
	return AndOfComparisons(lowOk, lowErr, highOk, highErr)
}

// sharedWith is i and point in the type they have in common, which is the one an
// open null is read in: it may be any value up to the extreme of that type.
func (i Interval) sharedWith(point fptypes.Comparable) (Interval, fptypes.Comparable) {
	i, p := promoteNumbers(i, NewInterval(point, point, true, true))
	if n, ok := p.Low.(fptypes.Integer); ok && (n.Value() < math.MinInt32 || n.Value() > math.MaxInt32) {
		i.Point = PointLong
	}
	if c, ok := p.Low.(fptypes.Comparable); ok {
		point = c
	}
	return i, point
}

// lowAdmits is whether the point is not before the interval.
func (i Interval) lowAdmits(point fptypes.Comparable) (bool, error) {
	if i.Low == nil {
		if i.LowClosed {
			return true, nil
		}
		return atOrBefore(i.startRange(), exactly(endpoint{value: point}))
	}
	cmp, err := CompareTemporal(point, i.Low)
	if err != nil {
		return false, err
	}
	return cmp > 0 || cmp == 0 && i.LowClosed, nil
}

// highAdmits is whether the point is not after the interval.
func (i Interval) highAdmits(point fptypes.Comparable) (bool, error) {
	if i.High == nil {
		if i.HighClosed {
			return true, nil
		}
		return atOrBefore(exactly(endpoint{value: point}), i.endRange())
	}
	cmp, err := CompareTemporal(point, i.High)
	if err != nil {
		return false, err
	}
	return cmp < 0 || cmp == 0 && i.HighClosed, nil
}

// Includes checks if this interval includes another interval entirely.
//
// CQL 1.5.3, Appendix B, Includes (https://cql.hl7.org/N1A/09-b-cqlreference.html):
// "if the starting point of the first interval is less than or equal to the
// starting point of the second interval, and the ending point of the first
// interval is greater than or equal to the ending point of the second interval.
// [...] This operator uses the semantics described in the Start and End
// operators to determine interval boundaries". So it compares the starting
// points and the ending points, not the bounds as they are written: the
// successor of an open low bound and the predecessor of an open high one. The
// written comparison answered false for `Interval(4, 9] included in Interval[5, 9]`
// (plan 031).
//
// The two comparisons are the two arguments of And (CQL 1.5.3, And): one that
// cannot be decided next to one that is false is false, and next to true it is
// the undecidable error the caller turns into null.
//
// An open null bound of either interval is unknown (see errUnknownBound). A
// closed one keeps its rule: it is included only by a null bound. Where the
// successor or the predecessor of a bound does not exist, at the limit of its
// type, Start and End fail by an earlier decision and the bounds are compared as
// written, which is a known non-conformance (CQL 1.5.3, Successor: "If the
// argument is already the maximum value for the type, a null is returned").
func (i Interval) Includes(other Interval) (bool, error) {
	if !written(&i, &other) {
		i, other = ClosedPair(i, other)
	}
	lowOk, lowErr := i.includesLow(other)
	if lowErr != nil && !UndecidableComparison(lowErr) {
		return false, lowErr
	}
	highOk, highErr := i.includesHigh(other)
	return AndOfComparisons(lowOk, lowErr, highOk, highErr)
}

// ProperlyIncludes is Includes and "they are not the same interval" (CQL 1.5.3,
// Properly Includes), the two as the arguments of And: i starts before other or
// ends after it. Over an open null that is not known from equality, which takes
// two unknown bounds for the same one.
func (i Interval) ProperlyIncludes(other Interval) (bool, error) {
	if !written(&i, &other) {
		i, other = ClosedPair(i, other)
	}
	included, err := i.Includes(other)
	if err != nil && !UndecidableComparison(err) {
		return false, err
	}
	earlier, earlierErr := i.startsBefore(other)
	later, laterErr := other.endsBefore(i)
	// Larger is the Or of the two: the negation of the And of their negations.
	same, sameErr := AndOfComparisons(!earlier, earlierErr, !later, laterErr)
	return AndOfComparisons(included, err, !same, sameErr)
}

// rangedLow reports two low bounds compared as the ranges of what they may be: an open
// null, or a null on one side only, open or of a type not told.
func (i Interval) rangedLow(other Interval) bool {
	return i.openNullLow() || other.openNullLow() || (i.Low == nil) != (other.Low == nil)
}

// rangedHigh is rangedLow for the high bounds.
func (i Interval) rangedHigh(other Interval) bool {
	return i.openNullHigh() || other.openNullHigh() || (i.High == nil) != (other.High == nil)
}

// startsBefore is whether i starts before other, asked of an interval that
// includes it: over known bounds, that their starting points are not the same.
func (i Interval) startsBefore(other Interval) (bool, error) {
	if i.rangedLow(other) {
		return before(i.startRange(), other.startRange())
	}
	return !samePoint(i.Low, i.LowClosed, other.Low, other.LowClosed, Successor, valuesEqual), nil
}

// endsBefore is startsBefore for the ending points.
func (i Interval) endsBefore(other Interval) (bool, error) {
	if i.rangedHigh(other) {
		return before(i.endRange(), other.endRange())
	}
	return !samePoint(i.High, i.HighClosed, other.High, other.HighClosed, Predecessor, valuesEqual), nil
}

// AndOfComparisons is the And of two comparisons, each of which is true, false
// or an error that says it cannot be decided (UndecidableComparison): false if
// either is false, whatever the other is, and otherwise that error if either is
// one. An error that is not an undecidable comparison is the caller's to
// return before asking this, and is returned here if it is left.
func AndOfComparisons(first bool, firstErr error, second bool, secondErr error) (bool, error) {
	for _, err := range []error{firstErr, secondErr} {
		if err != nil && !UndecidableComparison(err) {
			return false, err
		}
	}
	if firstErr == nil && !first || secondErr == nil && !second {
		return false, nil
	}
	if firstErr != nil {
		return false, firstErr
	}
	if secondErr != nil {
		return false, secondErr
	}
	return true, nil
}

// StartPoints are the points two intervals' starting points are compared at:
// the successor of an open low bound, and the bound itself where it is closed
// or has no successor. Where either step fails, at the limit of its type, both
// are the bounds as written, so that a comparison of them is the one made before
// the starting point was read (see Includes).
func StartPoints(a, b Interval) (first, second fptypes.Value) {
	sa, errA := a.Start()
	sb, errB := b.Start()
	if errA != nil || errB != nil {
		return a.Low, b.Low
	}
	return sa, sb
}

// EndPoints is StartPoints for the ending points: the predecessor of an open
// high bound.
func EndPoints(a, b Interval) (first, second fptypes.Value) {
	ea, errA := a.End()
	eb, errB := b.End()
	if errA != nil || errB != nil {
		return a.High, b.High
	}
	return ea, eb
}

// EndsWithin is whether the ending point of other, or its starting point where low is true,
// is within that end of i: one half of Includes.
func (i Interval) EndsWithin(other Interval, low bool) (bool, error) {
	if low {
		return i.includesLow(other)
	}
	return i.includesHigh(other)
}

// includesLow is whether the starting point of i is at or before that of other.
func (i Interval) includesLow(other Interval) (bool, error) {
	if i.rangedLow(other) {
		return atOrBefore(i.startRange(), other.startRange())
	}
	if other.Low == nil || i.Low == nil {
		return other.Low != nil || i.Low == nil, nil
	}
	if _, ok := other.Low.(fptypes.Comparable); !ok {
		return false, fmt.Errorf("cannot compare %s", other.Low.Type())
	}
	sa, errA := i.Start()
	sb, errB := other.Start()
	if errA != nil || errB != nil {
		return i.containsBound(other.Low, other.LowClosed, true)
	}
	cmp, err := CompareTemporal(sa, sb)
	if err != nil {
		return false, err
	}
	return cmp <= 0, nil
}

// includesHigh is whether the ending point of other is at or before that of i.
func (i Interval) includesHigh(other Interval) (bool, error) {
	if i.rangedHigh(other) {
		return atOrBefore(other.endRange(), i.endRange())
	}
	if other.High == nil || i.High == nil {
		return other.High != nil || i.High == nil, nil
	}
	if _, ok := other.High.(fptypes.Comparable); !ok {
		return false, fmt.Errorf("cannot compare %s", other.High.Type())
	}
	ea, errA := i.End()
	eb, errB := other.End()
	if errA != nil || errB != nil {
		return i.containsBound(other.High, other.HighClosed, false)
	}
	cmp, err := CompareTemporal(eb, ea)
	if err != nil {
		return false, err
	}
	return cmp <= 0, nil
}

// containsBound checks if a boundary point is within this interval.
func (i Interval) containsBound(val fptypes.Value, closed, isLow bool) (bool, error) {
	if val == nil {
		if isLow {
			return i.Low == nil, nil
		}
		return i.High == nil, nil
	}
	comp, ok := val.(fptypes.Comparable)
	if !ok {
		return false, fmt.Errorf("cannot compare %s", val.Type())
	}
	if isLow && i.Low != nil {
		cmp, err := CompareTemporal(comp, i.Low)
		if err != nil {
			return false, err
		}
		if cmp < 0 {
			return false, nil
		}
		if cmp == 0 && closed && !i.LowClosed {
			return false, nil
		}
	}
	if !isLow && i.High != nil {
		cmp, err := CompareTemporal(comp, i.High)
		if err != nil {
			return false, err
		}
		if cmp > 0 {
			return false, nil
		}
		if cmp == 0 && closed && !i.HighClosed {
			return false, nil
		}
	}
	return true, nil
}

// helpers

// valuesEqual is where a list, a tuple, a ratio and an interval boundary all
// decide whether two of their elements are the same, which is why the temporal
// rule belongs here rather than at each of them.
//
// Value.Equal compares types, so a Date and a DateTime naming the same day were
// unequal — and fixing that for the `=` operator alone left every composite
// holding one contradicting the operator, in the same shape the fix was argued
// from:
//
//	start of A = start of B   true
//	end of A   = end of B     true
//	A = B                     false
//
// Also list equality, `in`, `distinct`, `IndexOf` and tuples, all of which read
// their elements through here.
func valuesEqual(a, b fptypes.Value) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil || ModelAgainstSystem(a, b) {
		return false
	}
	if equal, decided := ModelValuesEqual(a, b); decided {
		return equal
	}
	a, b = PairWithQuantity(a, b)
	if equal, decided := temporalValuesEqual(a, b); decided {
		return equal
	}
	return a.Equal(b)
}

func valuesEquivalent(a, b fptypes.Value) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	// Only the settled case is taken from the comparison. Equivalence answers
	// where equality will not — "equivalence never yields null in CQL, whatever
	// the precisions" — so a pair the comparison declines is handed to Equivalent
	// rather than called unequal. Routing it through the same rule as valuesEqual
	// made `@2012-03-10T10:20:00` stop being equivalent to itself once one side
	// carried a default, and cost 15 conformance cases.
	a, b = PairWithQuantity(a, b)
	if equal, decided := temporalValuesEqual(a, b); decided && equal {
		return true
	}
	return a.Equivalent(b)
}

// TemporalValuesEqual is temporalValuesEqual, exported so that the equality
// paths in eval — list membership, distinct, IndexOf, tuple equality — reach the
// same decision. They hold the same kinds of value and must not disagree with a
// list about whether two of them are the same.
//
// It reports a pair that cannot be settled as not equal, which is the answer for
// somewhere that has no null to hold. Callers that do have one — the `=` operator
// — ask TemporalEquality instead and keep the third case.
func TemporalValuesEqual(a, b fptypes.Value) (equal, decided bool) {
	switch TemporalEquality(a, b) {
	case TemporallyEqual:
		return true, true
	case TemporallyUnequal, TemporallyUnknown:
		return false, true
	default:
		return false, false
	}
}

// TemporalVerdict is what comparing two temporal values settles, kept apart from
// what any one operator does about it.
type TemporalVerdict int

const (
	// NotTemporal means the pair is not two temporal values and this rule has
	// nothing to say about it.
	NotTemporal TemporalVerdict = iota
	// TemporallyEqual and TemporallyUnequal are settled answers.
	TemporallyEqual
	TemporallyUnequal
	// TemporallyUnknown is the pair CQL cannot settle: specified to different
	// precisions, agreeing on everything they share. `=` answers null here and
	// membership answers "not the same value" — the same verdict, two policies,
	// which is why the verdict is reported rather than decided here.
	TemporallyUnknown
)

// TemporalEquality answers equality for two temporal values without choosing what
// an operator should do with an unsettled pair.
//
// Collapsing "unknown" into "not equal" for everyone made a container claim what
// its own elements decline: `@2020-01-01T10:00:00Z = @2020-01-01T10:00:00.0Z` is
// null, and an interval with those bounds answered false while `start of` and
// `end of` both answered null — the very contradiction interval equality was
// fixed to remove in v1.15.2, one level up.
func TemporalEquality(a, b fptypes.Value) TemporalVerdict {
	if a == nil || b == nil {
		return NotTemporal
	}
	if !fptypes.IsTemporal(a) || !fptypes.IsTemporal(b) {
		return NotTemporal
	}
	cmp, err := CompareTemporal(a, b)
	// Deliberately narrower than AmbiguousTemporalComparison, which reports the
	// offset case as undecidable too. Do not "unify" these: the difference is
	// measured, and the next paragraph is why.
	if errors.Is(err, fptypes.ErrPrecisionMismatch) {
		return TemporallyUnknown
	}
	if err != nil {
		// Any other reason the comparison could not be made — an offset one side
		// was told to assume and the other was not, which is what a literal
		// compared against a value from a data provider looks like. Answering
		// anything there would make a literal stop matching the data it
		// describes, and cost 15 conformance cases when a first attempt did.
		return NotTemporal
	}
	if cmp == 0 {
		return TemporallyEqual
	}
	return TemporallyUnequal
}

// temporalValuesEqual answers equality for two temporals for the places inside
// types that hold values — a list, a tuple, a ratio, an interval boundary. None
// of them has a null to return: a list either holds a value or it does not. So a
// pair that cannot be settled is two values rather than one.
//
//	@2020-06-15T23:00:00.0 = @2020-06-16T04:00:00Z       null
//	@2020-06-15T23:00:00.0 in { @2020-06-16T04:00:00Z }  true      ← claimed more
//
// Before this, `distinct` folded two such values into one, `union` and `intersect`
// treated them as one item, and IndexOf matched. Two values not known to be equal
// stay two values.
//
// The `=` operator is not one of these places. It can return null and has to, so
// it asks TemporalEquality and keeps the unknown.
func temporalValuesEqual(a, b fptypes.Value) (equal, decided bool) {
	return TemporalValuesEqual(a, b)
}

// ErrOverlapUnknown is what Overlaps returns where the answer is null: an open null bound
// or two points that cannot be ordered leave it undecided. It is an undecidable comparison
// (UndecidableComparison), so a caller that reads null from those reads null from this.
var ErrOverlapUnknown = fmt.Errorf("overlaps is unknown: %w", fptypes.ErrPrecisionMismatch)

// endpoint is a starting or ending point as Overlaps compares it: a value, or the minimum
// (inf -1) or maximum (inf +1) of the type that a closed null bound stands for, or unknown
// (an open null bound, or a bound that cannot be stepped).
type endpoint struct {
	value   fptypes.Value
	inf     int
	unknown bool
	null    bool // unknown because the bound is an open null
}

func (i Interval) endpointOf(end bool) endpoint {
	bound, closed := i.Low, i.LowClosed
	if end {
		bound, closed = i.High, i.HighClosed
	}
	switch {
	case bound == nil && closed && end:
		return endpoint{inf: 1}
	case bound == nil && closed:
		return endpoint{inf: -1}
	case bound == nil:
		return endpoint{unknown: true, null: true}
	}
	var v fptypes.Value
	var err error
	if end {
		v, err = i.End()
	} else {
		v, err = i.Start()
	}
	if err != nil || v == nil {
		return endpoint{unknown: true} // a bound that cannot be stepped is unknown
	}
	return endpoint{value: v}
}

// compareEndpoints is whether x <= y (le) or x >= y as an answer: 1 true, 0 false, -1 unknown.
func compareEndpoints(x, y endpoint, atMost bool) (int, error) {
	if x.unknown || y.unknown {
		return -1, nil
	}
	var cmp int
	switch {
	case x.inf != 0 || y.inf != 0:
		cmp = x.inf - y.inf
	default:
		var err error
		if cmp, err = CompareTemporal(x.value, y.value); err != nil {
			if UndecidableComparison(err) {
				return -1, nil
			}
			return -1, err
		}
	}
	if (atMost && cmp <= 0) || (!atMost && cmp >= 0) {
		return 1, nil
	}
	return 0, nil
}

func and3(a, b int) int {
	switch {
	case a == 0 || b == 0:
		return 0
	case a < 0 || b < 0:
		return -1
	}
	return 1
}

// Overlaps checks if two intervals share any points: the ending point of each at or after the
// starting point of the other (CQL 1.5.3, Overlaps, over Start and End, with the and of three
// values), and, where that is unknown, whether the starting or ending point of one is
// certainly in the other. An answer that stays unknown is returned as ErrOverlapUnknown,
// which UndecidableComparison reads as null. The operators in funcs answer the same.
func (i Interval) Overlaps(other Interval) (bool, error) {
	i, other = promoteNumbers(i, other)
	var p [4]endpoint // startA, endA, startB, endB
	for n, iv := range [2]Interval{i, other} {
		for k, end := range [2]bool{false, true} {
			p[n*2+k] = iv.endpointOf(end)
		}
	}
	startA, endA, startB, endB := p[0], p[1], p[2], p[3]
	reaches, err := compareEndpoints(endA, startB, false)
	if err != nil {
		return false, err
	}
	starts, err := compareEndpoints(startA, endB, true)
	if err != nil {
		return false, err
	}
	if c := and3(reaches, starts); c >= 0 {
		return c == 1, nil
	}
	for _, w := range [][3]endpoint{{startA, startB, endB}, {endA, startB, endB}, {startB, startA, endA}, {endB, startA, endA}} {
		lo, hi, err := witnessIn(w[0], w[1], w[2])
		if err != nil {
			return false, err
		}
		if and3(lo, hi) == 1 {
			return true, nil
		}
	}
	return false, ErrOverlapUnknown
}

// witnessIn is whether the point is between first and last, as two answers (1 true, 0 false,
// -1 unknown). An open null bound is the unknown end of its interval: it holds the point only
// where the point is the other bound of that same interval, whose known end is in it whatever
// the unknown one is (plan 034).
func witnessIn(point, first, last endpoint) (lo, hi int, err error) {
	switch {
	case point.unknown:
		return -1, 1, nil
	case first.null || last.null:
		same := first
		if first.null {
			same = last
		}
		if same.unknown {
			return -1, 1, nil
		}
		if lo, err = compareEndpoints(point, same, true); err != nil {
			return 0, 0, err
		}
		hi, err = compareEndpoints(same, point, true)
		return lo, hi, err
	}
	if lo, err = compareEndpoints(first, point, true); err != nil {
		return 0, 0, err
	}
	hi, err = compareEndpoints(point, last, true)
	return lo, hi, err
}

// promoteNumbers writes the numeric bounds of two intervals in the type they have in common
// before any open bound is stepped or a closed null is read: an Integer next to a Decimal is a
// Decimal, and a bare number next to a Quantity a Quantity of unit 1 (CQL 1.5.3, Implicit
// Conversions).
func promoteNumbers(a, b Interval) (first, second Interval) {
	var hasDecimal, hasQuantity, bare bool
	for _, v := range [4]fptypes.Value{a.Low, a.High, b.Low, b.High} {
		switch v.(type) {
		case fptypes.Quantity:
			hasQuantity = true
		case fptypes.Decimal:
			hasDecimal, bare = true, true
		case fptypes.Integer:
			bare = true
		}
	}
	if !bare || !hasDecimal && !hasQuantity {
		return a, b
	}
	conv := func(v fptypes.Value) fptypes.Value {
		switch n := v.(type) {
		case fptypes.Integer:
			if hasQuantity {
				return fptypes.NewQuantityFromDecimal(n.ToDecimal().Value(), "1")
			}
			return fptypes.NewDecimalFromInt(n.Value())
		case fptypes.Decimal:
			if hasQuantity {
				return fptypes.NewQuantityFromDecimal(n.Value(), "1")
			}
		}
		return v
	}
	return a.WithBounds(conv(a.Low), conv(a.High)), b.WithBounds(conv(b.Low), conv(b.High))
}
