package funcs

import (
	"testing"

	fptypes "github.com/gofhir/fhirpath/types"

	cqltypes "github.com/gofhir/cql/types"
)

// No CQL reaches IntervalPointFrom with two values of the model. CQL 1.5.3,
// Appendix B, Point From: a unit interval is one whose start equals its end,
// and two values of a structured type are equal by their elements
// (docs/plans/041-model-values-by-element.md).
func TestPointFromAnIntervalOfModelValues(t *testing.T) {
	object := func(s string) fptypes.Value { return fptypes.NewObjectValue([]byte(s)) }
	g := object(`{"value":1,"unit":"g"}`)
	for _, tt := range []struct {
		high string
		unit bool
	}{
		{`{"value":1.0,"unit":"g"}`, true},
		{`{"value":1,"unit":"g","comparator":"<"}`, false},
		{`{"value":1000,"unit":"mg"}`, false},
	} {
		got, err := IntervalPointFrom(cqltypes.NewInterval(g, object(tt.high), true, true))
		// Where the interval holds more points the operator is an error, which
		// the evaluator raises; what matters here is that it gives no point.
		if tt.unit && err != nil || (got != nil) != tt.unit {
			t.Errorf("point from Interval[%s, %s] = %v, %v", g, tt.high, got, err)
		}
	}
}
