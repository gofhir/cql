package types

import fptypes "github.com/gofhir/fhirpath/types"

// ModelValuesEqual answers the equality of two values of the model, element by
// element, and reports whether both are. A model's type is a structured type,
// equal where "the values for all elements that have values" are (CQL 1.5.3,
// Appendix B, Equal). ObjectValue.Equal is FHIRPath's, which reads two FHIR
// Quantities as quantities, so that 1 g is 1000 mg and <1 g.
func ModelValuesEqual(a, b fptypes.Value) (equal, decided bool) {
	x, ok := a.(*fptypes.ObjectValue)
	if !ok {
		return false, false
	}
	y, ok := b.(*fptypes.ObjectValue)
	if !ok {
		return false, false
	}
	return x.EqualElements(y), true
}

// EqualValues is the equality of two values: a model's by element, any other
// by its type's. Every equality between two values of any type goes through it
// or through ModelValuesEqual.
func EqualValues(a, b fptypes.Value) bool {
	if equal, decided := ModelValuesEqual(a, b); decided {
		return equal
	}
	return a.Equal(b)
}
