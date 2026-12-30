package funcs

import (
	fptypes "github.com/gofhir/fhirpath/types"

	cqltypes "github.com/gofhir/cql/types"
)

// intervalPhrase is an operator or a timing phrase over two intervals.
type intervalPhrase func(a, b cqltypes.Interval) (fptypes.Value, error)

// overEitherPoint answers phrase for two intervals. Where they are of Integers or of Longs
// and it is not known which, a closed null is one of two extremes, and the answer is the one
// both give, or null.
func overEitherPoint(a, b cqltypes.Interval, phrase intervalPhrase) (fptypes.Value, error) {
	if !cqltypes.EitherPoint(a, b) {
		return phrase(a, b)
	}
	short, err := phrase(a.OfPoint(cqltypes.PointInteger), b.OfPoint(cqltypes.PointInteger))
	if err != nil || short == nil {
		return nil, err
	}
	long, err := phrase(a.OfPoint(cqltypes.PointLong), b.OfPoint(cqltypes.PointLong))
	if err != nil || long == nil || !short.Equal(long) {
		return nil, err
	}
	return short, nil
}
