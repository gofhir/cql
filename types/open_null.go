package types

import "errors"

// An open null bound is not "no bound": the point is unknown, somewhere between
// the other bound of its interval and the minimum or maximum of the point type
// (CQL 1.5.3, Author's Guide, Interval Values,
// https://cql.hl7.org/N1A/02-authorsguide.html#interval-values; ELM, Interval,
// https://cql.hl7.org/N1A/04-logicalspecification.html#interval). A comparison
// with it is true or false only where it is so for every point it could be.

// errUnknownBound is the comparison an open null leaves undecided. It is an
// undecidable comparison (UndecidableComparison), and not a temporal one: there
// is no coarser precision to retry it at.
var errUnknownBound = errors.New("cannot compare with an open null bound, which is unknown")

// pointRange is what is known of a point: it is one from min to max. A known
// point is both.
type pointRange struct{ min, max endpoint }

func exactly(p endpoint) pointRange { return pointRange{p, p} }

func (i Interval) openNullLow() bool  { return i.Low == nil && !i.LowClosed }
func (i Interval) openNullHigh() bool { return i.High == nil && !i.HighClosed }

// startRange is the starting point of i. Where the successor of an open low
// bound does not exist, the bound stands for it, as in StartPoints.
func (i Interval) startRange() pointRange {
	switch {
	case i.openNullLow():
		r := pointRange{i.extremeRange(false).min, i.extremeRange(true).max}
		if !i.openNullHigh() {
			r.max = i.endRange().max
		}
		return r
	case i.Low == nil:
		return i.extremeRange(false)
	}
	start, err := i.Start()
	if err != nil {
		start = i.Low
	}
	return exactly(endpoint{value: start})
}

// endRange is startRange for the ending point.
func (i Interval) endRange() pointRange {
	switch {
	case i.openNullHigh():
		r := pointRange{i.extremeRange(false).min, i.extremeRange(true).max}
		if !i.openNullLow() {
			r.min = i.startRange().min
		}
		return r
	case i.High == nil:
		return i.extremeRange(true)
	}
	end, err := i.End()
	if err != nil {
		end = i.High
	}
	return exactly(endpoint{value: end})
}

// PointsApart reports that i and other cannot have the same starting point, or the
// same ending point, whatever their open nulls stand for. Intervals for which it holds
// are not equal (CQL 1.5.3, Appendix B, Equal,
// https://cql.hl7.org/N1A/09-b-cqlreference.html#equal).
func (i Interval) PointsApart(other Interval) bool {
	return apart(i.startRange(), other.startRange()) || apart(i.endRange(), other.endRange())
}

// apart reports two ranges with no point in common. Ranges that cannot be compared are
// not told apart.
func apart(x, y pointRange) bool {
	less, err := before(x, y)
	if err == nil && less {
		return true
	}
	more, err := before(y, x)
	return err == nil && more
}

// atOrBefore is x <= y: true if it is for every point the two could be, false
// if for none, and errUnknownBound otherwise.
func atOrBefore(x, y pointRange) (bool, error) {
	always, err := compareEndpoints(x.max, y.min, true)
	if err != nil || always == 1 {
		return always == 1, err
	}
	ever, err := compareEndpoints(x.min, y.max, true)
	if err != nil || ever == 0 {
		return false, err
	}
	return false, errUnknownBound
}

// before is atOrBefore for x < y.
func before(x, y pointRange) (bool, error) {
	// x < y is the negation of x >= y, which compareEndpoints answers.
	sometimesNot, err := compareEndpoints(x.max, y.min, false)
	if err != nil || sometimesNot == 0 {
		return sometimesNot == 0 && err == nil, err
	}
	never, err := compareEndpoints(x.min, y.max, false)
	if err != nil || never == 1 {
		return false, err
	}
	return false, errUnknownBound
}
