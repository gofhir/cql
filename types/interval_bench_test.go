package types

import (
	"testing"

	fptypes "github.com/gofhir/fhirpath/types"
)

// Contains and Includes over known bounds, the path a query takes for every
// resource: reading an open null as unknown must not cost it anything.
func BenchmarkIntervalContains(b *testing.B) {
	n := func(v int64) fptypes.Value { return fptypes.NewInteger(v) }
	interval := NewInterval(n(1), n(10), true, false)
	point := n(5)
	b.ReportAllocs()
	for b.Loop() {
		if ok, err := interval.Contains(point); err != nil || !ok {
			b.Fatal(ok, err)
		}
	}
}

func BenchmarkIntervalIncludes(b *testing.B) {
	n := func(v int64) fptypes.Value { return fptypes.NewInteger(v) }
	outer, inner := NewInterval(n(1), n(10), true, false), NewInterval(n(2), n(8), false, true)
	b.ReportAllocs()
	for b.Loop() {
		if ok, err := outer.Includes(inner); err != nil || !ok {
			b.Fatal(ok, err)
		}
	}
}
