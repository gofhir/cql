package eval

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	fptypes "github.com/gofhir/fhirpath/types"

	"github.com/gofhir/cql/compiler"
	cqltypes "github.com/gofhir/cql/types"
)

// Two values of the model are equal where their elements are (gofhir/cql#198,
// docs/plans/041-model-values-by-element.md). CQL 1.5.3 (N1A), Appendix B,
// Equal: for structured types "the values for all elements that have values,
// by name, are equal", and Distinct "uses equality comparison semantics as
// defined in the Equal operator". The rule of units is that of System.Quantity.
// Java 5.8.0 and cql-execution 3.3.2 keep the same pairs apart, but for the
// IndexOf of the value with an id, where Java answers 0 and cql-execution -1.
//
// The library runs without the semantic phase, so that nothing converts the
// values, which are what parameters hold: that is how `=` and `!=` are reached
// with two of them.
func TestModelValuesAreComparedByElement(t *testing.T) {
	lib, err := compiler.Compile(`library T version '1.0'
parameter G Any
parameter X Any
parameter Gs List<Any>
parameter Xs List<Any>
parameter Mixed List<Any>
define Equal: G = X
define NotEqual: G != X
define Case: case G when X then 1 else 2 end
define PointFrom: point from Interval[G, X]
define Distinct: Count(distinct Mixed)
define UnionOf: Count(Gs union Xs)
define ExceptOf: Count(Gs except Xs)
define IntersectOf: Count(Gs intersect Xs)
define ListEqual: Gs = Xs
define TupleEqual: Tuple { q: G } = Tuple { q: X }
define IndexOfX: IndexOf(Gs, X)
define Includes: Gs includes Xs
define AggregateDistinct: Mixed M aggregate distinct A starting 0: A + 1
`)
	if err != nil {
		t.Fatal(err)
	}
	const g = `{"value":1,"unit":"g","system":"http://unitsofmeasure.org","code":"g"}`
	object := func(s string) fptypes.Value { return fptypes.NewObjectValue([]byte(s)) }
	for _, p := range []struct {
		name, other string
		same        bool
	}{
		{"mg", `{"value":1000,"unit":"mg","system":"http://unitsofmeasure.org","code":"mg"}`, false},
		{"gram", `{"value":1,"unit":"gram","system":"http://unitsofmeasure.org","code":"g"}`, false},
		{"gu", `{"value":1,"unit":"g"}`, false},
		{"gid", `{"id":"x","value":1,"unit":"g","system":"http://unitsofmeasure.org","code":"g"}`, false},
		{"lt", `{"value":1,"comparator":"<","unit":"g","system":"http://unitsofmeasure.org","code":"g"}`, false},
		{"1.0 g", `{"value":1.0,"unit":"g","system":"http://unitsofmeasure.org","code":"g"}`, true},
	} {
		// A list of one and one, and one past distinctPairwiseUpTo, have the
		// same answers. `=` of two lists reads their elements in order.
		for _, n := range []int{1, 21} {
			var gs, xs, mixed fptypes.Collection
			for range n {
				gs, xs = append(gs, object(g)), append(xs, object(p.other))
				mixed = append(mixed, object(g), object(p.other))
			}
			count := map[bool]string{true: "1", false: "2"}[p.same]
			ctx := NewContext(context.Background(), lib)
			ctx.Parameters["G"], ctx.Parameters["X"] = object(g), object(p.other)
			ctx.Parameters["Gs"] = cqltypes.NewList(gs)
			ctx.Parameters["Xs"] = cqltypes.NewList(xs)
			ctx.Parameters["Mixed"] = cqltypes.NewList(mixed)
			want := map[string]string{
				"Equal":             strconv.FormatBool(p.same),
				"NotEqual":          strconv.FormatBool(!p.same),
				"Case":              map[bool]string{true: "1", false: "2"}[p.same],
				"Distinct":          count,
				"UnionOf":           count,
				"ExceptOf":          map[bool]string{true: "0", false: "1"}[p.same],
				"IntersectOf":       map[bool]string{true: "1", false: "0"}[p.same],
				"ListEqual":         strconv.FormatBool(p.same),
				"TupleEqual":        strconv.FormatBool(p.same),
				"IndexOfX":          map[bool]string{true: "0", false: "-1"}[p.same],
				"Includes":          strconv.FormatBool(p.same),
				"AggregateDistinct": count,
			}
			for name, expected := range want {
				got, err := NewEvaluator(ctx).EvaluateExpression(name)
				if err != nil || got == nil || got.String() != expected {
					t.Errorf("%s, %d of each: %s = %v (%v), want %s", p.name, n, name, got, err, expected)
				}
			}
			// Point From is an error where the interval holds more than one point.
			got, err := NewEvaluator(ctx).EvaluateExpression("PointFrom")
			switch {
			case p.same && (err != nil || got == nil):
				t.Errorf("%s: PointFrom = %v (%v), want the point", p.name, got, err)
			case !p.same && (err == nil || !strings.Contains(err.Error(), "unit interval")):
				t.Errorf("%s: PointFrom = %v (%v), want an error", p.name, got, err)
			}
		}
	}
}

// A null beside an element (_given) is an item with no value, and an element
// left out is none: both have no value, so the two names are equal (CQL 1.5.3,
// Appendix B, Equal) and have to share their bucket.
func TestDistinctOfNamesWithAndWithoutANullElement(t *testing.T) {
	const element = `"_given":[{"extension":[{"url":"u","valueString":"x"}]}]`
	for _, n := range []int{2, distinctPairwiseUpTo + 10} {
		c := make(fptypes.Collection, n)
		for i := range c {
			name := `{` + element + `}`
			if i%2 == 1 {
				name = `{` + element + `,"given":[null]}`
			}
			c[i] = fptypes.NewObjectValue([]byte(name))
		}
		if got := len(distinctPositions(c, nil)); got != 1 {
			t.Errorf("distinct of %d names keeps %d, want 1", n, got)
		}
	}
}

// An element beside a value does not take the value out of the key: names that
// differ in their family stay in buckets of their own.
func TestNamesWithAnElementFillTheirOwnBuckets(t *testing.T) {
	buckets := map[string]bool{}
	for i := range 256 {
		key, ok := distinctBucket(fptypes.NewObjectValue(fmt.Appendf(nil,
			`{"family":"F%d","_family":{"extension":[{"url":"u"}]}}`, i)))
		if !ok {
			t.Fatal("no bucket")
		}
		buckets[key] = true
	}
	if len(buckets) != 256 {
		t.Errorf("256 names fill %d buckets", len(buckets))
	}
}

// Names that differ only in an extension are told apart by it: in one bucket, a
// list of them is compared pair by pair.
func TestNamesThatDifferInAnExtensionFillTheirOwnBuckets(t *testing.T) {
	for _, name := range []string{
		`{"_family":{"extension":[{"url":"u","valueString":"%d"}]}}`,
		`{"given":[null],"_given":[{"extension":[{"url":"u","valueString":"%d"}]}]}`,
		`{"given":[null,null],"_given":[null,{"extension":[{"url":"u","valueString":"%d"}]}]}`,
		`{"given":[null,"Ann"],"_given":[{"extension":[{"url":"u","valueString":"%d"}]}]}`,
		`{"family":"F","_family":{"extension":[{"url":"u","valueString":"%d"}]}}`,
	} {
		buckets := map[string]bool{}
		for i := range 64 {
			key, _ := distinctBucket(fptypes.NewObjectValue(fmt.Appendf(nil, name, i)))
			buckets[key] = true
		}
		if len(buckets) != 64 {
			t.Errorf("64 names as %s fill %d buckets", name, len(buckets))
		}
	}
}

// Two objects that are equal share their bucket, however the elements with no
// value are written; otherwise a long list keeps both and a short one does not.
func TestEqualObjectsShareABucketWhateverHasNoValue(t *testing.T) {
	const ext = `{"extension":[{"url":"u","valueString":"x"}]}`
	objects := make([]*fptypes.ObjectValue, 0, 1344)
	for _, given := range []string{"", `"given":null`, `"given":[]`, `"given":[null]`, `"given":[null,null]`, `"given":["A"]`, `"given":["A",null]`, `"given":[null,"A"]`} {
		for _, element := range []string{"", `"_given":null`, `"_given":[]`, `"_given":[null]`, `"_given":[` + ext + `]`, `"_given":[` + ext + `,null]`, `"_given":[null,` + ext + `]`, `"_given":[{}]`, `"_given":[{"id":"a"}]`, `"_given":[{"extension":[]}]`, `"_given":[{"extension":[{}]}]`, `"_given":[{"id":null}]`} {
			for _, family := range []string{"", `"family":"F"`, `"_family":` + ext, `"family":null,"_family":` + ext, `"_family":{}`, `"period":{}`, `"period":{"start":null}`} {
				members := make([]string, 0, 3)
				for _, m := range []string{given, element, family} {
					if m != "" {
						members = append(members, m)
					}
				}
				name := "{" + strings.Join(members, ",") + "}"
				objects = append(objects, fptypes.NewObjectValue([]byte(name)),
					fptypes.NewObjectValue([]byte(`{"name":[`+name+`]}`)))
			}
		}
	}
	equal := 0
	for i, a := range objects {
		keyA, okA := distinctBucket(a)
		for _, b := range objects[i+1:] {
			if !sameValue(a, b) {
				continue
			}
			equal++
			if keyB, okB := distinctBucket(b); okA && okB && keyA != keyB {
				t.Errorf("%s and %s are equal, in buckets %q and %q", a, b, keyA, keyB)
			}
		}
	}
	if equal < 100 {
		t.Errorf("only %d pairs equal: the pool holds too few", equal)
	}
}

// The key of an object reads three levels of it, so its cost does not grow with
// what lies below: to learn that a child holds something is not to walk it. The
// items are written before linkId, the order that made it walk them all.
func TestTheKeyOfADeepObjectDoesNotWalkIt(t *testing.T) {
	var group func(depth int) string
	group = func(depth int) string {
		if depth == 0 {
			return `{"linkId":"q"}`
		}
		item := group(depth - 1)
		return `{"item":[` + item + `,` + item + `],"linkId":"q"}`
	}
	allocs := func(depth int) float64 {
		text := []byte(group(depth))
		return testing.AllocsPerRun(5, func() {
			distinctBucket(fptypes.NewObjectValue(text))
		})
	}
	shallow, deep := allocs(5), allocs(9)
	if deep > 2*shallow {
		t.Errorf("the key of nine levels takes %.0f allocations, of five %.0f", deep, shallow)
	}
}

// BenchmarkDistinctOfQuantities is distinct over FHIR quantities, all
// different and each written twice, short of and past distinctPairwiseUpTo.
func BenchmarkDistinctOfQuantities(b *testing.B) {
	for _, n := range []int{30, 2000} {
		for _, copies := range []int{1, 2} {
			c := make(fptypes.Collection, n)
			for i := range c {
				c[i] = fptypes.NewObjectValue(fmt.Appendf(nil,
					`{"value":%d,"unit":"mg","system":"http://unitsofmeasure.org","code":"mg"}`, i%(n/copies)))
			}
			b.Run(fmt.Sprintf("n=%d/copies=%d", n, copies), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					distinctPositions(c, nil)
				}
			})
		}
	}
}
