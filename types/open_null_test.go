package types

import (
	"fmt"
	"testing"

	fptypes "github.com/gofhir/fhirpath/types"
)

// An open null bound is unknown, which is undecidable and not temporal: there is
// no coarser precision to retry it at (CQL 1.5.3, Author's Guide, Interval
// Values).
func TestTheUnknownBoundIsNotATemporalAmbiguity(t *testing.T) {
	_, err := NewInterval(fptypes.NewInteger(1), nil, true, false).Contains(fptypes.NewInteger(100))
	if err == nil {
		t.Fatal("Interval[1, null) contains 100 is decided; want the unknown bound")
	}
	for _, e := range []error{err, fmt.Errorf("in: %w", err)} {
		if !UndecidableComparison(e) {
			t.Errorf("UndecidableComparison(%v) = false", e)
		}
		if AmbiguousTemporalComparison(e) {
			t.Errorf("AmbiguousTemporalComparison(%v) = true", e)
		}
	}
}
