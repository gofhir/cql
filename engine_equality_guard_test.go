package cql

import (
	"bytes"
	"context"
	"encoding/json"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// equalityCallers are the only functions that may call Equal between two
// values of any type, with why. Equal of a value of the model is FHIRPath's,
// which reads two FHIR Quantities as quantities, where CQL compares them by
// element (docs/plans/041-model-values-by-element.md).
var equalityCallers = map[string]string{
	"types.EqualValues":       "the equality itself, after ModelValuesEqual",
	"types.valuesEqual":       "element equality, after ModelValuesEqual",
	"eval.elementEquality":    "element equality, after ModelValuesEqual",
	"eval.sameValue":          "element equality, after ModelValuesEqual",
	"eval.intervalArithmetic": "the collapse of an uncertainty, which holds results of arithmetic only",
	"funcs.overEitherPoint":   "two answers of a phrase, which are truth values",
}

// TestEqualityOfValuesGoesThroughTheModel fails where eval, types or funcs
// compare two values without the rule of the model's: a call of Equal on a
// fptypes.Value or an object, or of a method of Collection that calls it.
func TestEqualityOfValuesGoesThroughTheModel(t *testing.T) {
	// The export data of the packages and their dependencies, from the build
	// cache, so that they type-check without reading their sources.
	out, err := exec.CommandContext(context.Background(), "go", "list", "-export", "-deps", "-json=ImportPath,Export", "./eval", "./types", "./funcs").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	exports := map[string]string{}
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		var p struct{ ImportPath, Export string }
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		exports[p.ImportPath] = p.Export
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		return os.Open(exports[path])
	})

	found := map[string]bool{}
	for _, dir := range []string{"eval", "types", "funcs"} {
		paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		var files []*ast.File
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, perr := parser.ParseFile(fset, path, nil, 0)
			if perr != nil {
				t.Fatal(perr)
			}
			files = append(files, f)
		}
		info := &types.Info{Selections: map[*ast.SelectorExpr]*types.Selection{}}
		pkg, err := (&types.Config{Importer: imp}).Check("github.com/gofhir/cql/"+dir, fset, files, info)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			for _, decl := range f.Decls {
				where := pkg.Name() + ".(package level)"
				if fn, ok := decl.(*ast.FuncDecl); ok {
					where = pkg.Name() + "." + fn.Name.Name
				}
				ast.Inspect(decl, func(n ast.Node) bool {
					sel, ok := n.(*ast.SelectorExpr)
					if !ok || !comparesValues(info.Selections[sel]) {
						return true
					}
					found[where] = true
					if _, ok := equalityCallers[where]; !ok {
						t.Errorf("%s: %s compares two values with Equal; use EqualValues or ModelValuesEqual",
							fset.Position(sel.Pos()), where)
					}
					return true
				})
			}
		}
	}
	for where, why := range equalityCallers {
		if !found[where] {
			t.Errorf("%s no longer calls Equal (%s); take it out of equalityCallers", where, why)
		}
	}
}

// comparesValues reports whether a selection is a method that compares values
// by their own Equal: Equal of an interface that is a fptypes.Value, or of an
// object, and the methods of fptypes.Collection and EqualityIndex that call it.
func comparesValues(s *types.Selection) bool {
	if s == nil || s.Kind() == types.FieldVal {
		return false
	}
	const fhirpath = "github.com/gofhir/fhirpath/types."
	recv := strings.TrimPrefix(s.Recv().String(), "*")
	name := s.Obj().Name()
	if recv == fhirpath+"EqualityIndex" {
		return true // its every method finds an item by Equal
	}
	if recv == fhirpath+"Collection" {
		return slices.Contains([]string{"Contains", "Distinct", "IsDistinct", "Union", "Intersect", "Exclude", "SubsetOf", "SupersetOf"}, name)
	}
	if name != "Equal" {
		return false
	}
	if recv == fhirpath+"ObjectValue" {
		return true
	}
	// Value, or an interface that embeds it.
	i, ok := s.Recv().Underlying().(*types.Interface)
	if !ok {
		return false
	}
	params := s.Obj().Type().(*types.Signature).Params()
	return i.NumMethods() > 0 && params.Len() == 1 && params.At(0).Type().String() == fhirpath+"Value"
}
