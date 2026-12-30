package funcs

import (
	"math"
	"slices"
	"sort"

	"github.com/shopspring/decimal"

	cqltypes "github.com/gofhir/cql/types"
	fptypes "github.com/gofhir/fhirpath/types"
)

// maxCollapseSteps is the most units of a step that are counted: a step beyond it
// reaches whatever lies on the calendar or the clock, and is not added.
const maxCollapseSteps = 1 << 40

// collapseMode is how a list of intervals decides that two of them are one.
type collapseMode int

const (
	// collapseMeets joins what overlaps or meets, which is all that a list of
	// Decimals or Quantities with no per says (backlog 1c53).
	collapseMeets collapseMode = iota
	// collapseNumbers joins when low <= high + per, unrounded.
	collapseNumbers
	// collapseTemporal joins when low' <= high' + per, both cut to per's precision.
	collapseTemporal
)

// collapseStep is the reading of `per` that a whole list collapses under.
type collapseStep struct {
	mode   collapseMode
	perVal fptypes.Value

	// Numbers.
	amount decimal.Decimal

	// Temporals. unit is empty when no unit can be read, and then nothing is cut
	// and the step is nothing.
	unit    string
	n       int  // whole units of the step
	huge    bool // more units than are counted: it reaches any bound
	perRank int
	isTime  bool
}

// newCollapseStep reads per for a list. An omitted per is «constructed based on
// the coarsest precision of the boundaries of the intervals in the input set»:
// one unit of it for temporals, 1 for Integers.
func newCollapseStep(intervals []cqltypes.Interval, perVal fptypes.Value) collapseStep {
	s := collapseStep{mode: collapseMeets, perVal: perVal}
	temporal, allIntegers, defined := false, true, 0
	for _, iv := range intervals {
		for _, b := range []fptypes.Value{iv.Low, iv.High} {
			if b == nil {
				continue
			}
			defined++
			if isTemporalValue(b) {
				if !temporal {
					_, s.isTime = b.(fptypes.Time)
				}
				temporal = true
			}
			if _, ok := b.(fptypes.Integer); !ok {
				allIntegers = false
			}
		}
	}
	amount, perUnit, usable := expandGetStep(perVal)
	switch {
	case temporal:
		s.mode = collapseTemporal
		s.setTemporalStep(intervals, amount, perUnit, usable)
	case perVal == nil && allIntegers && defined > 0:
		s.mode, s.amount = collapseNumbers, decimal.NewFromInt(1)
	case perVal != nil && usable:
		s.mode, s.amount = collapseNumbers, amount
	}
	return s
}

func (s *collapseStep) setTemporalStep(intervals []cqltypes.Interval, amount decimal.Decimal, perUnit string, usable bool) {
	if !usable {
		return
	}
	unit := perUnit
	if unit == "" || unit == "1" {
		var ok bool
		if unit, ok = coarsestTemporalUnit(intervals); !ok {
			return
		}
	}
	unit, err := normalizeTemporalUnit(unit)
	if err != nil {
		return
	}
	// An omitted per is one unit of the coarsest precision; an explicit per of 0 is
	// a step of none, which joins only what overlaps or touches at that precision.
	n := 1
	if s.perVal != nil && amount.IsZero() {
		n = 0
	}
	if !amount.IsZero() {
		whole := amount.Truncate(0).BigInt()
		switch {
		case !whole.IsInt64() || whole.Int64() > maxCollapseSteps:
			s.huge = true
		default:
			n = int(whole.Int64())
		}
	}
	if unit == "week" {
		// A week is seven days.
		unit = "day"
		if n > math.MaxInt/7 {
			s.huge = true
		} else {
			n *= 7
		}
	}
	s.unit, s.n, s.perRank = unit, n, temporalUnitPrecision(unit)
}

// cut reads a temporal bound at the precision of per, in its own digits. A bound
// less precise than per is left as written, and so is anything that is not a
// temporal.
func (s collapseStep) cut(v fptypes.Value) fptypes.Value {
	if s.mode != collapseTemporal || s.unit == "" || v == nil || temporalRank(v) < s.perRank {
		return v
	}
	if t, ok := truncateTemporal(v, s.unit); ok {
		return t
	}
	return v
}

// start is `start of` the interval, cut to per's precision; nil is no low bound.
func (s collapseStep) start(iv cqltypes.Interval) fptypes.Value {
	low := iv.Low
	if low == nil {
		return nil
	}
	if !iv.LowClosed {
		if succ, err := cqltypes.Successor(low); err == nil && succ != nil {
			low = succ
		}
	}
	return s.cut(low)
}

// end is `end of` the interval, cut to per's precision; nil is no high bound.
func (s collapseStep) end(iv cqltypes.Interval) fptypes.Value {
	high := iv.High
	if high == nil {
		return nil
	}
	if !iv.HighClosed {
		if pred, err := cqltypes.Predecessor(high); err == nil && pred != nil {
			high = pred
		}
	}
	return s.cut(high)
}

// reaches reports whether low <= high + per.
func (s collapseStep) reaches(high, low fptypes.Value) bool {
	switch s.mode {
	case collapseNumbers:
		return s.numbersReach(high, low)
	case collapseTemporal:
		return s.temporalReaches(high, low)
	}
	return false
}

func (s collapseStep) numbersReach(high, low fptypes.Value) bool {
	_, hq := high.(fptypes.Quantity)
	_, lq := low.(fptypes.Quantity)
	if hq || lq {
		q, ok := high.(fptypes.Quantity)
		if !ok {
			return false
		}
		step := s.amount
		if pq, isQ := s.perVal.(fptypes.Quantity); isQ && pq.Unit() != "" && pq.Unit() != "1" {
			converted, ok := fptypes.NewQuantityFromDecimal(s.amount, pq.Unit()).ConvertTo(q.Unit())
			if !ok {
				return false
			}
			step = converted.Value()
		}
		advanced := fptypes.NewQuantityFromDecimal(q.Value().Add(step), q.Unit())
		cmp, err := compareVals(advanced, low)
		return err == nil && cmp >= 0
	}
	hn, hok := high.(fptypes.Numeric)
	ln, lok := low.(fptypes.Numeric)
	if !hok || !lok {
		return false
	}
	return ln.ToDecimal().Value().LessThanOrEqual(hn.ToDecimal().Value().Add(s.amount))
}

func (s collapseStep) temporalReaches(high, low fptypes.Value) bool {
	// Whether the two can be told apart at all: an undecided comparison does not
	// merge.
	apart, err := compareVals(low, high)
	if err != nil {
		return false
	}
	if apart <= 0 || s.unit == "" {
		return apart <= 0
	}
	if s.huge {
		return true
	}
	if s.isTime {
		return s.timeReaches(high, low)
	}
	advanced, err := DateAdd(high, s.n, s.unit)
	if err != nil || advanced == nil {
		// A step that leaves the calendar reaches whatever the calendar holds.
		return true
	}
	cmp, err := compareVals(advanced, low)
	return err == nil && cmp >= 0
}

// timeReaches is temporalReaches for a Time, which wraps past midnight when added
// to: a step that wraps has reached the end of the day, and with it any bound
// after where it set off from.
func (s collapseStep) timeReaches(high, low fptypes.Value) bool {
	unitMs := map[string]int{"hour": 3600000, precMinute: 60000, precSecond: 1000, precMillisecond: 1}[s.unit]
	if unitMs == 0 {
		return false
	}
	if s.n > 24*3600000/unitMs {
		return true
	}
	advanced, err := DateAdd(high, s.n, s.unit)
	if err != nil || advanced == nil {
		return false
	}
	if back, backErr := compareVals(advanced, high); backErr == nil && back < 0 {
		return true
	}
	cmp, err := compareVals(advanced, low)
	return err == nil && cmp >= 0
}

// IntervalCollapse collapses a list of intervals into the intervals that cover
// the same points with no two of them within a step of each other (CQL 1.5.3,
// Collapse).
//
// Two intervals in order of their low bound are one when they overlap or when
// low' <= high' + per, the bounds first read as `start of` and `end of` and, for
// temporals, cut to the precision of per. With a step of one unit that is
// overlapping or meeting at that precision. The result is their union at the
// bounds as written: the first low, and the greatest high, where a tie in value
// goes to the closed bound and a null high is the greatest.
func IntervalCollapse(intervals []cqltypes.Interval, perVal fptypes.Value) ([]cqltypes.Interval, error) {
	if len(intervals) == 0 {
		return nil, nil
	}
	intervals = promoteIntervals(slices.Clone(intervals)...) // one numeric type before any point is taken
	step := newCollapseStep(intervals, perVal)

	sorted := make([]cqltypes.Interval, len(intervals))
	copy(sorted, intervals)
	order := newCollapseOrder(intervals)
	order.sample = sampleBound(intervals)
	sort.SliceStable(sorted, func(i, j int) bool {
		return order.lowLess(sorted[i], sorted[j])
	})

	groups := []collapseGroup{step.newGroup(sorted[0])}
	for _, iv := range sorted[1:] {
		last := &groups[len(groups)-1]
		if step.joins(*last, iv) {
			last.absorb(order, step.newGroup(iv))
			continue
		}
		groups = append(groups, step.newGroup(iv))
	}
	result := make([]cqltypes.Interval, len(groups))
	for i, g := range groups {
		result[i] = g.iv
	}
	return result, nil
}

// collapseGroup is the intervals that have been merged into one: the interval they form, the
// known reach of the group (the greatest end that is known, or nil), whether it has no end at
// all, and the starts that later intervals are compared with.
type collapseGroup struct {
	iv         cqltypes.Interval
	reach      fptypes.Value
	unbounded  bool
	groupStart fptypes.Value
	unionStart fptypes.Value
}

func (s collapseStep) newGroup(iv cqltypes.Interval) collapseGroup {
	reach, unbounded := s.reachOf(iv)
	return collapseGroup{iv: iv, reach: reach, unbounded: unbounded, groupStart: s.start(iv), unionStart: startOfLow(iv)}
}

// joins reports whether the interval is one with the group.
func (s collapseStep) joins(g collapseGroup, iv cqltypes.Interval) bool {
	low := s.start(iv)
	// The known reach of the group: the greatest end that is known, or its start where
	// none is. An open null high is unknown and adds nothing to it (plan 034).
	known := g.reach
	if known == nil {
		known = g.groupStart
	}
	openNullLow := iv.Low == nil && !iv.LowClosed
	switch {
	case !openNullLow && (low == nil || g.unbounded) && s.mode != collapseMeets:
		return true
	case !openNullLow && g.unbounded && g.iv.Low == nil && g.iv.LowClosed:
		// Every point of the type, which two null bounds may no longer tell.
		return true
	case sameStart(startOfLow(iv), g.unionStart):
		// Two starts that are the same value at the same precision overlap.
		return true
	case (openNullLow || s.mode == collapseMeets) && (g.unbounded || known != nil):
		// Contact has to be proven: an unknown low (an open null) or an unknown high
		// joins nothing, whatever the mode. A closed null high is the maximum of the type.
		var span cqltypes.Interval
		if g.unbounded {
			span = cqltypes.NewInterval(g.iv.Low, nil, g.iv.LowClosed, true)
		} else {
			span = cqltypes.NewInterval(g.iv.Low, known, g.iv.LowClosed, true)
		}
		return isTrueAnswer(intervalOverlapsAt(span, iv)) ||
			isTrueAnswer(IntervalMeets(span, iv)) || isTrueAnswer(IntervalMeets(iv, span))
	case known == nil || openNullLow:
		return false
	}
	return s.reaches(known, low)
}

// absorb merges the group h into g: the high that reaches further, and the greater known
// reach (equal reaches: the finer unit, plan 034, D1, whatever the order).
func (g *collapseGroup) absorb(order collapseOrder, h collapseGroup) {
	if g.iv.Low == nil && g.iv.LowClosed && isExtremeOf(order.typed(g.iv), h.iv.Low, h.iv.LowClosed, false) {
		g.iv.Low = h.iv.Low // the same point, written out
	}
	if order.greaterHigh(h.iv, g.iv) {
		g.iv.High, g.iv.HighClosed = h.iv.High, h.iv.HighClosed
	}
	if g.iv.Low == nil && !g.iv.LowClosed && h.iv.Low != nil && h.iv.LowClosed && isTypeExtreme(h.iv.Low, false) {
		// The minimum of the type, written out, is a known low and wins an unknown one (an open
		// null), as in union (plan 034, review round 3).
		g.iv.Low, g.iv.LowClosed = h.iv.Low, h.iv.LowClosed
		g.groupStart, g.unionStart = h.groupStart, h.unionStart
	}
	if g.groupStart == nil {
		g.groupStart = h.groupStart
	}
	switch {
	case h.unbounded:
		g.unbounded = true
	case h.reach == nil:
		// An open null high: unknown, the known reach stays.
	case g.reach == nil:
		g.reach = h.reach
	default:
		if cmp, err := compareVals(h.reach, g.reach); err == nil && (cmp > 0 || cmp == 0 && finerUnit(h.reach, g.reach)) {
			g.reach = h.reach
		}
	}
}

// reachOf is the known end an interval starts a group with, and whether it has no end at
// all: a closed null high is unbounded, and an open one is unknown (nil, not unbounded).
func (s collapseStep) reachOf(iv cqltypes.Interval) (reach fptypes.Value, unbounded bool) {
	return s.end(iv), iv.High == nil && iv.HighClosed
}

// isTrueAnswer reads an answer that failed as not true: a merge is best effort.
func isTrueAnswer(v fptypes.Value, err error) bool {
	return err == nil && isTrue(v)
}

// collapseOrder is how a list is ordered and its highs compared. It is decided
// once per call, over the whole list.
//
// A DateTime coarser than the hour that writes no offset (and was given none for
// the evaluation) has no instant: its span reaches across the offsets, and every
// rule that placed it next to values that have an instant (the order by instant,
// the high that reaches further) broke a list that main covered right (plan 029,
// review rounds 1 and 2). So a list with one such bound is a legacy list: it
// behaves exactly as on main, ordered with the boundaries completed without an
// offset (lowboundaryOf, highboundaryOf), and keeping the first's high when two
// highs cannot be ordered. Any other list has an instant per bound, completed at
// the offset the evaluation gave, and the 029 rules apply.
type collapseOrder struct {
	legacy bool
	// sample is a bound of the list, which tells the point type of a group that
	// is left with two null bounds.
	sample fptypes.Value
}

// sampleBound is a bound of the list, or nil where they are all null.
func sampleBound(intervals []cqltypes.Interval) fptypes.Value {
	for _, iv := range intervals {
		if iv.Low != nil {
			return iv.Low
		}
		if iv.High != nil {
			return iv.High
		}
	}
	return nil
}

// typed is iv with something that tells its point type, for its Extreme.
func (o collapseOrder) typed(iv cqltypes.Interval) cqltypes.Interval {
	if iv.Low == nil && iv.High == nil && iv.Point == cqltypes.PointUnknown {
		iv.Low = o.sample
	}
	return iv
}

// lowLess is a total order on the intervals by where they start: a null
// low first, then by the first instant of the start (a temporal completed with its
// minimum values), then a closed low before an open one, then the less precise low
// first. The start of an open low is its successor, at the low's own precision: so
// Interval(@2021-01, @2021-02] starts in 2021-02 and sorts after [@2021-01-10, ...].
// Comparing the written values would call two lows of different precision that
// cannot be told apart a tie, which is not transitive.
func (o collapseOrder) lowLess(a, b cqltypes.Interval) bool {
	if a.Low == nil || b.Low == nil {
		if a.Low == nil && b.Low == nil {
			// A closed null low is the minimum of the type, a known start; an open one is
			// unknown (plan 034): the known one first, and then by the high.
			if a.LowClosed != b.LowClosed {
				return a.LowClosed
			}
			return o.highLess(a, b)
		}
		return a.Low == nil
	}
	if cmp := o.compare(startOfLow(a), startOfLow(b), LowBoundary, lowboundaryOf); cmp != 0 {
		return cmp < 0
	}
	if a.LowClosed != b.LowClosed {
		return a.LowClosed
	}
	if r := temporalRank(a.Low) - temporalRank(b.Low); r != 0 {
		return r < 0
	}
	if finerUnit(a.Low, b.Low) != finerUnit(b.Low, a.Low) {
		return finerUnit(a.Low, b.Low)
	}
	return o.highLess(a, b)
}

// highLess breaks a tie of the starts so that the order is total over
// whole intervals: a null high first, then the end that may reach further, then a
// closed high before an open one, then the less precise high first.
func (o collapseOrder) highLess(a, b cqltypes.Interval) bool {
	if a.High == nil || b.High == nil {
		return a.High == nil && b.High != nil
	}
	if cmp := o.compare(endOfHigh(a), endOfHigh(b), HighBoundary, highboundaryOf); cmp != 0 {
		return cmp > 0
	}
	if a.HighClosed != b.HighClosed {
		return a.HighClosed
	}
	if finerUnit(a.High, b.High) != finerUnit(b.High, a.High) {
		return finerUnit(a.High, b.High)
	}
	return temporalRank(a.High) < temporalRank(b.High)
}

// endOfHigh is the high of the interval, or its predecessor when the high is open,
// kept at the precision it is written in.
func endOfHigh(iv cqltypes.Interval) fptypes.Value {
	if !iv.HighClosed {
		if pred, err := cqltypes.Predecessor(iv.High); err == nil && pred != nil {
			return pred
		}
	}
	return iv.High
}

// sameStart reports whether two starts are the same value at the same precision.
func sameStart(a, b fptypes.Value) bool {
	if a == nil || b == nil || temporalRank(a) != temporalRank(b) {
		return false
	}
	cmp, err := compareVals(a, b)
	return err == nil && cmp == 0
}

// startOfLow is the low of the interval, or its successor when the low is open,
// kept at the precision it is written in.
func startOfLow(iv cqltypes.Interval) fptypes.Value {
	if !iv.LowClosed {
		if succ, err := cqltypes.Successor(iv.Low); err == nil && succ != nil {
			return succ
		}
	}
	return iv.Low
}

// greaterHigh reports whether the high bound of a is the one the union takes over
// that of b: the one whose ending point is the greater (Start and End, plan 034), the
// closed one on a tie, and a null one over any value. When the two highs cannot be ordered as written (a day against an
// hour with an offset, a DateTime that writes no offset against one that does),
// the one that may reach further wins: the one whose last possible instant is
// the later, so no interval it reaches is left outside the union. On a legacy
// list (see collapseOrder) the first's high is kept instead.
func (o collapseOrder) greaterHigh(a, b cqltypes.Interval) bool {
	switch {
	case b.High == nil && a.High == nil:
		return a.HighClosed && !b.HighClosed
	case b.High == nil:
		// A known maximum, written out, wins an unknown high (an open null), as in union,
		// and a closed null, the same point.
		return !b.HighClosed && isClosedHighExtreme(a) || b.HighClosed && isExtremeOf(o.typed(b), a.High, a.HighClosed, true)
	case a.High == nil:
		return a.HighClosed && !isExtremeOf(o.typed(a), b.High, b.HighClosed, true) || !a.HighClosed && !isClosedHighExtreme(b)
	}
	// By the ending points: a closed bound ties with an open one a step before it.
	ea, eb := endOfHigh(a), endOfHigh(b)
	if o.legacy {
		ea, eb = a.High, b.High // a legacy list is main's: the bounds as written (plan 029)
	}
	cmp, err := compareVals(ea, eb)
	if err != nil {
		return !o.legacy && o.compare(ea, eb, HighBoundary, highboundaryOf) > 0
	}
	if cmp == 0 && a.HighClosed == b.HighClosed {
		return finerUnit(a.High, b.High) // equal ends: the finer unit wins (plan 034, D1)
	}
	return cmp > 0 || cmp == 0 && a.HighClosed && !b.HighClosed
}

// isExtremeOf is whether a bound written out is the point the closed null of iv stands for.
func isExtremeOf(iv cqltypes.Interval, bound fptypes.Value, closed, maximum bool) bool {
	ext := iv.Extreme(maximum)
	if ext == nil || bound == nil || !closed {
		return false
	}
	cmp, err := compareVals(bound, ext)
	return err == nil && cmp == 0
}

func isTemporalValue(v fptypes.Value) bool {
	switch v.(type) {
	case fptypes.DateTime, fptypes.Date, fptypes.Time:
		return true
	}
	return false
}

// newCollapseOrder decides how the intervals are ordered: legacy when any bound
// is an unplaced coarse DateTime (see collapseOrder).
func newCollapseOrder(intervals []cqltypes.Interval) collapseOrder {
	for _, iv := range intervals {
		if isUnplacedCoarse(iv.Low) || isUnplacedCoarse(iv.High) {
			return collapseOrder{legacy: true}
		}
	}
	return collapseOrder{}
}

// isUnplacedCoarse reports whether v is a DateTime specified to less than the
// hour that has no offset, written or by default.
func isUnplacedCoarse(v fptypes.Value) bool {
	dt, ok := v.(fptypes.DateTime)
	if !ok || dt.Precision() >= fptypes.DTHourPrecision {
		return false
	}
	_, placed := dt.EffectiveOffset()
	return !placed
}

// boundaryFn completes a temporal to its boundary at the given precision.
type boundaryFn func(v, precision fptypes.Value) (fptypes.Value, error)

// compare orders two bounds by the instant each completes to with placed
// (LowBoundary or HighBoundary, which keep the offset of the evaluation). When
// that cannot be ordered, or on a legacy list, they are completed with bare
// (lowboundaryOf or highboundaryOf, which add no offset) and compared as on main.
func (o collapseOrder) compare(a, b fptypes.Value, placed, bare boundaryFn) int {
	if !o.legacy {
		if cmp, err := compareVals(complete(a, placed), complete(b, placed)); err == nil {
			return cmp
		}
	}
	cmp, _ := compareVals(complete(a, bare), complete(b, bare)) //nolint:errcheck // best-effort order
	return cmp
}

// complete is a temporal completed to its boundary at the greatest precision,
// and anything else as it is.
func complete(v fptypes.Value, boundary boundaryFn) fptypes.Value {
	if !isTemporalValue(v) {
		return v
	}
	if out, err := boundary(v, fptypes.NewInteger(17)); err == nil && out != nil {
		return out
	}
	return v
}
