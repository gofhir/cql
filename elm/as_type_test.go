package elm

import (
	"reflect"
	"testing"

	"github.com/gofhir/cql/ast"
)

// The reference translator writes the type of an As that names one type as the
// attribute asType, and writes asTypeSpecifier only for the types that have no
// name (ELM, As: "asType ... or asTypeSpecifier",
// https://cql.hl7.org/N1A/04-logicalspecification.html#as).
func TestImportReadsTheTypeOfAnAs(t *testing.T) {
	const integer = "{urn:hl7-org:elm-types:r1}Integer"
	for name, c := range map[string]struct {
		node string
		want ast.NamedType
	}{
		"the System model": {`"asType":"{urn:hl7-org:elm-types:r1}Integer"`, ast.NamedType{Namespace: "System", Name: "Integer"}},
		"the FHIR model":   {`"asType":"{http://hl7.org/fhir}Quantity"`, ast.NamedType{Namespace: "FHIR", Name: "Quantity"}},
		"the specifier wins": {
			`"asType":"{urn:hl7-org:elm-types:r1}Long","asTypeSpecifier":` +
				`{"type":"NamedTypeSpecifier","name":"` + integer + `"}`,
			ast.NamedType{Namespace: "System", Name: "Integer"},
		},
	} {
		for _, strict := range []bool{false, true} {
			src := `{"type":"As","operand":{"type":"Null"},` + c.node
			if strict {
				src += `,"strict":true`
			}
			var node ExpressionNode
			if err := node.UnmarshalJSON([]byte(src + "}")); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			// What was read is written back.
			raw, err := node.MarshalJSON()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			var again ExpressionNode
			if err := again.UnmarshalJSON(raw); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			// And the library this engine exports from what it imported says the same.
			exported := TranslateExpression(ImportExpression(&again))
			if a, b := typeOfAs(ImportExpression(&again)), typeOfAs(ImportExpression(exported)); !reflect.DeepEqual(a, b) {
				t.Errorf("%s: type %+v after the export, %+v before", name, b, a)
			}
			var got ast.TypeSpecifier
			switch e := ImportExpression(&again).(type) {
			case *ast.AsExpression:
				if strict {
					t.Errorf("%s: a strict As imported as `as`", name)
				}
				got = e.Type
			case *ast.CastExpression:
				if !strict {
					t.Errorf("%s: an As imported as a cast", name)
				}
				got = e.Type
			}
			if !reflect.DeepEqual(got, &c.want) {
				t.Errorf("%s (strict %t): type %+v, want %+v", name, strict, got, c.want)
			}
		}
	}
}

func typeOfAs(e ast.Expression) ast.TypeSpecifier {
	switch e := e.(type) {
	case *ast.AsExpression:
		return e.Type
	case *ast.CastExpression:
		return e.Type
	}
	return nil
}
