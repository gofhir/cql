package types

import (
	"testing"

	fptypes "github.com/gofhir/fhirpath/types"
)

// The pairs of docs/plans/041-model-values-by-element.md (gofhir/cql#198), each
// against modelG. CQL 1.5.3 (N1A), Appendix B, Equal: for structured types
// "the values for all elements that have values, by name, are equal"; the rule
// of units is that of System.Quantity, which a FHIR.Quantity is not until it is
// converted. Java 5.8.0 and cql-execution 3.3.2 answer the same.
const modelG = `{"value":1,"unit":"g","system":"http://unitsofmeasure.org","code":"g"}`

var modelPairs = []struct {
	name, other string
	equal       bool
}{
	{"mg", `{"value":1000,"unit":"mg","system":"http://unitsofmeasure.org","code":"mg"}`, false},
	{"another unit text", `{"value":1,"unit":"gram","system":"http://unitsofmeasure.org","code":"g"}`, false},
	{"no system nor code", `{"value":1,"unit":"g"}`, false},
	{"an id", `{"id":"x","value":1,"unit":"g","system":"http://unitsofmeasure.org","code":"g"}`, false},
	{"a comparator", `{"value":1,"comparator":"<","unit":"g","system":"http://unitsofmeasure.org","code":"g"}`, false},
	{"the value written 1.0", `{"value":1.0,"unit":"g","system":"http://unitsofmeasure.org","code":"g"}`, true},
}

func TestModelValuesAreEqualByElement(t *testing.T) {
	object := func(s string) fptypes.Value { return fptypes.NewObjectValue([]byte(s)) }
	for _, p := range modelPairs {
		a, b := object(modelG), object(p.other)
		for _, order := range [][2]fptypes.Value{{a, b}, {b, a}} {
			x, y := order[0], order[1]
			if equal, decided := ModelValuesEqual(x, y); !decided || equal != p.equal {
				t.Errorf("%s: ModelValuesEqual(%s, %s) = %t, %t; want %t, true", p.name, x, y, equal, decided, p.equal)
			}
			if got := EqualValues(x, y); got != p.equal {
				t.Errorf("%s: EqualValues(%s, %s) = %t", p.name, x, y, got)
			}
			// The equality of the elements of lists, tuples and intervals.
			if got := valuesEqual(x, y); got != p.equal {
				t.Errorf("%s: valuesEqual(%s, %s) = %t", p.name, x, y, got)
			}
		}
	}
}

// What is not two values of the model is left to the value's own type.
func TestOnlyTwoModelValuesAreDecidedByElement(t *testing.T) {
	object := fptypes.NewObjectValue([]byte(modelG))
	for _, pair := range [][2]fptypes.Value{
		{object, fptypes.NewInteger(1)},
		{fptypes.NewInteger(1), object},
		{fptypes.NewInteger(1), fptypes.NewInteger(1)},
		{nil, object},
	} {
		if _, decided := ModelValuesEqual(pair[0], pair[1]); decided {
			t.Errorf("ModelValuesEqual(%v, %v) decided", pair[0], pair[1])
		}
	}
	if !EqualValues(fptypes.NewInteger(1), fptypes.NewInteger(1)) {
		t.Error("EqualValues(1, 1) is false")
	}
}
