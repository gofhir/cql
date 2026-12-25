package types

import (
	"fmt"
	"time"

	fptypes "github.com/gofhir/fhirpath/types"
)

// CQL precision levels, from coarsest to finest. Millisecond is a level of its own
// where a precision is stated (`millisecond of`), but a comparison without one
// reads seconds and milliseconds as a single precision, a Decimal, and an absent
// millisecond as .0, as FHIRPath does: CQL 1.5.3, Author's Guide, "Comparing Dates
// and Times" (https://cql.hl7.org/N1A/02-authorsguide.html), "with seconds and
// milliseconds treated as a single precision using a Decimal". So @T10:30:00 and
// @T10:30:00.0 are equal, and @T10:30:00 is before @T10:30:00.500 (plan 032).
const (
	precYear = iota
	precMonth
	precDay
	precHour
	precMinute
	precSecond
	precMillisecond
)

// temporalValue is a temporal broken into components on the CQL precision scale,
// held in the frame it was written in. Normalizing to UTC is a decision about a
// pair of values, not about one of them, so the offset travels alongside the
// components rather than being folded into them here.
type temporalValue struct {
	parts     [7]int
	precision int
	hasOffset bool
	offset    int // minutes east of UTC
}

// temporalPartsOf breaks a temporal value into its components. Absent month and day
// take their lowest value, as fptypes does, so that a low-precision value can still
// be placed on a clock when a pair needs normalizing.
// Reports ok=false for anything that is not a Date, DateTime or Time.
func temporalPartsOf(v fptypes.Value) (value temporalValue, ok bool) {
	lowest := func(component int) int {
		if component == 0 {
			return 1
		}
		return component
	}

	switch t := v.(type) {
	case fptypes.DateTime:
		precision := int(t.Precision())
		if precision > precMillisecond {
			precision = precMillisecond
		}
		// EffectiveOffset, so an offset the caller supplied as a default counts as
		// known. Reading HasTZ alone made this treat a defaulted value as having
		// no offset, which sent the pair to compareAcrossAbsentOffset and its
		// 26-hour window when the offset was in fact settled.
		offset, hasOffset := t.EffectiveOffset()
		return temporalValue{
			parts: [7]int{t.Year(), lowest(t.Month()), lowest(t.Day()),
				t.Hour(), t.Minute(), t.Second(), t.Millisecond()},
			precision: precision,
			hasOffset: hasOffset,
			offset:    offset,
		}, true
	case fptypes.Date:
		// A date carries no offset, and its precision is already on the shared scale
		return temporalValue{
			parts:     [7]int{t.Year(), lowest(t.Month()), lowest(t.Day()), 0, 0, 0, 0},
			precision: int(t.Precision()),
		}, true
	case fptypes.Time:
		// Time precision counts from the hour, so it shifts onto the shared scale
		precision := int(t.Precision()) + precHour
		if precision > precMillisecond {
			precision = precMillisecond
		}
		return temporalValue{
			parts:     [7]int{0, 1, 1, t.Hour(), t.Minute(), t.Second(), t.Millisecond()},
			precision: precision,
		}, true
	}
	return value, false
}

// inUTC re-expresses the components at UTC so two values written against different
// offsets can be read on the same footing.
func (v temporalValue) inUTC() temporalValue {
	instant := time.Date(
		v.parts[precYear], time.Month(v.parts[precMonth]), v.parts[precDay],
		v.parts[precHour], v.parts[precMinute], v.parts[precSecond],
		v.parts[precMillisecond]*1e6,
		time.FixedZone("", v.offset*60),
	).UTC()

	shifted := v
	shifted.parts = [7]int{
		instant.Year(), int(instant.Month()), instant.Day(),
		instant.Hour(), instant.Minute(), instant.Second(), instant.Nanosecond() / 1e6,
	}
	shifted.offset = 0
	return shifted
}

// CompareTemporal orders two values under CQL's precision rule, deferring to
// fptypes for everything except the one place the two specifications disagree.
//
// fptypes decides the comparison first, which keeps its handling of timezones, of
// Date against DateTime, and of the coarser precision mismatches it already reports.
// The extra step here is the precision: when both values agree on every component
// they share but one is specified to a finer precision than the other, the answer is
// unknown and ErrPrecisionMismatch is returned, the same sentinel fptypes uses. The
// second and the millisecond are one precision, so a value to the second and one to
// the millisecond share the millisecond, and fptypes' answer stands.
//
// The normalization rule below mirrors fptypes exactly, and has to. Reading one
// value at UTC while the other stays in local components compares two different
// frames: @2020-06-01T02:00:00+05:00 falls on the 31st of May at UTC, so against the
// date @2020-05-31 it would look equal as far as both are specified, and a
// comparison fptypes settles would be reported as unknown.
//
//	@T15:59:59 vs @T15:59:59.999   // -1, as in FHIRPath: one Decimal precision
//	@T15:59 vs @T15:59:59.999      // unknown: the minute has no second to compare
func CompareTemporal(a, b fptypes.Value) (int, error) {
	// A bare number next to a quantity is a quantity of the default unit. This is
	// the one place every ordering in the engine passes through — the interval
	// operators, the timing phrases in funcs, and the comparison operators
	// themselves — so the rule is applied here rather than at each of them.
	a, b = PairWithQuantity(a, b)
	if cmp, applies, err := compareAcrossPartialOffsets(a, b); applies {
		return cmp, err
	}
	ordered, ok := a.(fptypes.Comparable)
	if !ok {
		return 0, fmt.Errorf("cannot compare %s", a.Type())
	}
	cmp, err := ordered.Compare(b)
	if err != nil {
		if decided, ok := compareAcrossAbsentOffset(a, b); ok {
			return decided, nil
		}
		return cmp, err
	}

	left, leftOK := temporalPartsOf(a)
	right, rightOK := temporalPartsOf(b)
	if !leftOK || !rightOK || left.precision == right.precision {
		return cmp, nil
	}

	// Offsets only come into play when both values carry one and they differ,
	// which is the only case fptypes converts for
	if left.hasOffset && right.hasOffset && left.offset != right.offset {
		left = left.inUTC()
		right = right.inUTC()
	}

	shared := left.precision
	if right.precision < shared {
		shared = right.precision
	}
	// Seconds and milliseconds are one precision: a value that writes the second
	// has the millisecond .0, so two values that write either are specified to the
	// same precision and what fptypes decided stands.
	if shared >= precSecond {
		return cmp, nil
	}
	for level := precYear; level <= shared; level++ {
		if left.parts[level] != right.parts[level] {
			// Decided by a component both values specify
			return cmp, nil
		}
	}
	return 0, fptypes.ErrPrecisionMismatch
}

// compareAcrossPartialOffsets orders two DateTimes, one of them specified to
// the hour and the other to the hour or finer, whose offsets differ by
// something other than whole hours, as @2020-01-01T10+05:30 against
// @2020-01-01T05Z or @2020-01-01T05:00Z, and reports whether the pair is one.
//
// The specification compares precision by precision and says nothing of how
// to normalize such a pair, and each engine reads it its own way: the Java
// engine brings the second value to the first one's offset, cql-execution
// another rule, fhirpath v1.16.6 the instant 04:30Z. Each value is a span of
// its own clock, as long as its precision: at UTC the hour of 10+05:30 runs
// from 04:30 to 05:30, across two hours of the other's, and the minute 05:00Z
// lies inside it. So the two are ordered when their spans do not overlap, and
// where they do the order is unknown: the precision rule's null, one value
// holding a minute the other does not. This engine answered so before
// v1.16.6, and the user decided it stays (docs/plans/008-fhirpath-1-16.md,
// «Decisión del usuario: offsets parciales»).
func compareAcrossPartialOffsets(a, b fptypes.Value) (cmp int, applies bool, err error) {
	left, leftOK := a.(fptypes.DateTime)
	right, rightOK := b.(fptypes.DateTime)
	if !leftOK || !rightOK || left.Precision() < fptypes.DTHourPrecision || right.Precision() < fptypes.DTHourPrecision ||
		left.Precision() != fptypes.DTHourPrecision && right.Precision() != fptypes.DTHourPrecision {
		return 0, false, nil
	}
	leftOffset, leftHas := left.EffectiveOffset()
	rightOffset, rightHas := right.EffectiveOffset()
	if !leftHas || !rightHas || (leftOffset-rightOffset)%60 == 0 {
		return 0, false, nil
	}
	leftStart, leftEnd := clockSpan(left, leftOffset)
	rightStart, rightEnd := clockSpan(right, rightOffset)
	switch {
	case !leftEnd.After(rightStart):
		return -1, true, nil
	case !rightEnd.After(leftStart):
		return 1, true, nil
	}
	return 0, true, fptypes.ErrPrecisionMismatch
}

// clockSpan is the stretch of time a DateTime specified to the hour or finer
// names, at its offset: an hour, a minute, a second or a millisecond.
func clockSpan(dt fptypes.DateTime, offset int) (start, end time.Time) {
	zone := time.FixedZone("", offset*60)
	day := func(h, m, s, ms int) time.Time {
		return time.Date(dt.Year(), time.Month(dt.Month()), dt.Day(), h, m, s, ms*int(time.Millisecond), zone)
	}
	switch dt.Precision() {
	case fptypes.DTHourPrecision:
		start = day(dt.Hour(), 0, 0, 0)
		return start, start.Add(time.Hour)
	case fptypes.DTMinutePrecision:
		start = day(dt.Hour(), dt.Minute(), 0, 0)
		return start, start.Add(time.Minute)
	case fptypes.DTSecondPrecision:
		start = day(dt.Hour(), dt.Minute(), dt.Second(), 0)
		return start, start.Add(time.Second)
	}
	start = day(dt.Hour(), dt.Minute(), dt.Second(), dt.Millisecond())
	return start, start.Add(time.Millisecond)
}

// Legal timezone offsets run from -12:00 to +14:00, so a value that does not
// write one names an instant somewhere in a 26-hour window.
const (
	offsetWindowEarliest = 14 * 60 // minutes: the offset that puts the instant earliest at UTC
	offsetWindowLatest   = 12 * 60 // and the one that puts it latest
)

// compareAcrossAbsentOffset orders a pair where one value writes a timezone
// offset and the other does not.
//
// fptypes declines this pair. It reports the precision-mismatch sentinel for it,
// even where both values are specified to the same precision, and that part was a
// defect: the message says something false about its own cause. Reported upstream
// and fixed there — gofhir/fhirpath now carries a distinct ErrOffsetMismatch, so
// the two reasons can be told apart.
//
// What upstream is not changing is the answer, and it is right not to. FHIRPath
// makes the default offset a policy decision — "whether or not to provide a
// default timezone offset is a policy decision... In the simplest case, no
// default timezone offset is provided" — and that engine provides none. A
// comparison it cannot place has no answer rather than a wrong one.
//
// So this is not a patch waiting for an upstream fix. It is the difference
// between the two specifications, and it stays:
//
//	CQL, DateTime Literals: "If no timezone offset is specified, the timezone
//	offset of the evaluation request timestamp is used" — and extracting it gives
//	"the timezone offset of the evaluation request, not null".
//
// CQL names a default where FHIRPath leaves it open, which is why an engine for
// one declines and an engine for the other must not. An earlier version of this
// comment also cited FHIRPath's "either both values have no timezone offset
// specified, or both values are converted to a common timezone offset" as though
// it agreed. It does not: it states the condition under which a comparison can be
// made, not that one always can, and reading it as support was wrong.
//
// This does not reach for the evaluation request's offset, which types has no way
// to ask for — so it is narrower than CQL permits, not wider. It answers only
// where the answer does not depend on it: the
// unwritten offset leaves an instant uncertain across a 26-hour window, so the
// order is knowable exactly when that whole window — widened by whatever the
// coarser precision leaves open — falls on one side. Ten months apart is
// knowable; an hour apart is not, and stays unknown.
//
// That is the same rule the uncertainty operators follow, for the same reason:
// knowable outside the range, unknown inside. Widening rather than narrowing is
// deliberate. Every value this declines was already being declined, so the only
// thing an over-wide margin costs is an answer that was not being given anyway,
// while an over-narrow one would state an order that the offset could reverse.
func compareAcrossAbsentOffset(a, b fptypes.Value) (int, bool) {
	// Both sides have to be a DateTime. Only a DateTime can write an offset, so
	// only a DateTime can have omitted one — a Date has no time of day to place
	// and a Time has no day to place it on, and neither absence is the one this
	// resolves. Naming the type that qualifies rather than listing the ones that
	// do not is what keeps this from widening on its own: a first version excluded
	// Date and forgot Time, and since a Time reports no offset and lands at year
	// zero on the clock below, the gap cleared the margin and an order was
	// returned for a pair fhirpath had refused outright. `@2020-03-05T10:00:00Z >
	// @T10:00:00` answered true, while the same pair with no offset written kept
	// erroring — so the compensation invented both an order and a disagreement.
	if _, ok := a.(fptypes.DateTime); !ok {
		return 0, false
	}
	if _, ok := b.(fptypes.DateTime); !ok {
		return 0, false
	}

	left, leftOK := temporalPartsOf(a)
	right, rightOK := temporalPartsOf(b)
	if !leftOK || !rightOK || left.hasOffset == right.hasOffset {
		return 0, false
	}

	// Both sides on one clock: the written offset resolved, the unwritten one
	// read as if it were UTC so the window below can be measured from it.
	leftAt := left.inUTC().instant()
	rightAt := right.inUTC().instant()

	// How far apart they have to be for no offset to reorder them. The window is
	// one-sided per operand, and the coarser precision widens it because a value
	// specified to the day names any instant within that day.
	margin := time.Duration(offsetWindowEarliest+offsetWindowLatest) * time.Minute
	margin += coarserSpan(left.precision, right.precision)

	gap := leftAt.Sub(rightAt)
	switch {
	case gap <= -margin:
		return -1, true
	case gap >= margin:
		return 1, true
	}
	return 0, false
}

// instant places the components on the clock. The components are already at UTC
// by the time this is called, so the zone is fixed rather than assumed.
func (v temporalValue) instant() time.Time {
	return time.Date(
		v.parts[precYear], time.Month(v.parts[precMonth]), v.parts[precDay],
		v.parts[precHour], v.parts[precMinute], v.parts[precSecond],
		v.parts[precMillisecond]*1e6, time.UTC)
}

// coarserSpan reports how much the coarser of two precisions leaves open. A value
// written to the day names any instant in that day, so the span is what has to be
// added to the offset window before an order can be called.
//
// The year and month spans take their longest reading — 366 and 31 days — since
// widening only ever declines an answer, never states a wrong one.
func coarserSpan(a, b int) time.Duration {
	coarser := a
	if b < coarser {
		coarser = b
	}
	switch coarser {
	case precYear:
		return 366 * 24 * time.Hour
	case precMonth:
		return 31 * 24 * time.Hour
	case precDay:
		return 24 * time.Hour
	case precHour:
		return time.Hour
	case precMinute:
		return time.Minute
	case precSecond:
		return time.Second
	}
	return time.Millisecond
}
