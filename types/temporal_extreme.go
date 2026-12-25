package types

import fptypes "github.com/gofhir/fhirpath/types"

// ExtremeLike is the minimum or maximum value of the type of sample, or nil
// when there is no sample to take the type from.
func ExtremeLike(sample fptypes.Value, maximum bool) fptypes.Value {
	var kind string
	switch sample.(type) {
	case fptypes.Date:
		kind = "date"
	case fptypes.DateTime:
		kind = "datetime"
	case fptypes.Time:
		kind = "time"
	default:
		return nil
	}
	v, err := TemporalExtreme(kind, maximum)
	if err != nil {
		return nil
	}
	return v
}

// TemporalExtreme is the minimum or maximum value of a temporal type, by its
// lower-case name. It is what `minimum DateTime` and the rest evaluate to, and
// what a closed null bound stands for, so the two are always the same value.
//
// A DateTime's is stated at UTC, as the specification and the reference engine
// give it. Not the evaluation offset: at an eastern one the minimum would sit
// before the start of the range it defines, and at a western one the maximum
// past its end. A stated Z moves neither.
func TemporalExtreme(kind string, maximum bool) (fptypes.Value, error) {
	switch kind {
	case "datetime":
		if maximum {
			return fptypes.NewDateTime("9999-12-31T23:59:59.999Z")
		}
		return fptypes.NewDateTime("0001-01-01T00:00:00.000Z")
	case "date":
		if maximum {
			return fptypes.NewDate("9999-12-31")
		}
		return fptypes.NewDate("0001-01-01")
	case "time":
		if maximum {
			return fptypes.NewTime("23:59:59.999")
		}
		return fptypes.NewTime("00:00:00.000")
	}
	return nil, nil
}
