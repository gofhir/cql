package eval

import (
	"errors"
	"math"
	"strings"

	"github.com/shopspring/decimal"

	fptypes "github.com/gofhir/fhirpath/types"

	"github.com/gofhir/cql/ast"
	"github.com/gofhir/cql/funcs"
	"github.com/gofhir/cql/sema"
	cqltypes "github.com/gofhir/cql/types"
)

// An Integer is 32 bits and a Long 64, and a result past its type is null:
// "if the result of the operation cannot be represented, the result is null".
// The engine holds both in an int64, so the 64-bit edge is caught where the
// operation is computed, and the 32-bit one here, from the static type — a
// value of 2147483648 is a Long's and not an Integer's, and only the plan
// tells the two apart. Without a plan, as for imported ELM, only the 64-bit
// edge is caught.
//
// Both wrapped before: 2147483647 + 1 was 2147483648, still an Integer, and
// a Long product past its edge came back as the low 64 bits of the product.
// The reference engine wraps both; the specification says null.

// integerArithmetic is the system functions whose Integer result is an
// arithmetic one, the result the specification's overflow rule is about.
// Widths and counts are left as they are. A duration, a difference and an age
// are not arithmetic: their result is an Integer by their own rule, null past
// the 32 bits (plan 022), and the nodes that carry them are certain Integers.
var integerArithmetic = []string{"Abs", "Sum", "Product", "Power", "ToInteger"}

// fixedInteger is the system functions whose result is an Integer whatever
// their operands are, so it is one for certain.
var fixedInteger = []string{
	"Count", "Length", "ToInteger", "Truncate", "Floor", "Ceiling",
	"IndexOf", "PositionOf", "LastPositionOf", "Precision",
}

// ageFunctions is the age functions, AgeIn<Unit>, AgeIn<Unit>At and the
// Calculate forms, of the seven units: each is a duration from the birth, and so
// an Integer whatever its operands are.
var ageFunctions = func() []string {
	names := make([]string, 0, 28)
	for _, unit := range []string{"Years", "Months", "Weeks", "Days", "Hours", "Minutes", "Seconds"} {
		for _, prefix := range []string{"AgeIn", "CalculateAgeIn"} {
			names = append(names, prefix+unit, prefix+unit+"At")
		}
	}
	return names
}()

// namedIn reports whether name is one of names, in any case: a fluent call is
// matched so, `x.abs()` as `Abs(x)`. EqualFold allocates nothing, as lowering
// the name on every call did.
func namedIn(name string, names []string) bool {
	for _, n := range names {
		if strings.EqualFold(name, n) {
			return true
		}
	}
	return false
}

// pastInteger reports whether v is an Integer value past the 32 bits of one,
// computed by node from operands that are Integers for certain.
//
// The static type alone does not say so. Sema gives an expression it cannot
// type no type, and an operation between it and an Integer the Integer's: a
// Long from an included library plus 1 is typed an Integer, and was nulled.
// So the 32-bit edge holds only where every operand is an Integer for
// certain — see certainInteger — and elsewhere the 64-bit one, caught in the
// operation, is all there is. The walk runs only for a value already past 32
// bits, so it costs nothing on the way an answer usually takes.
func (e *Evaluator) pastInteger(node ast.Expression, v fptypes.Value) bool {
	if e.ctx.Plan == nil || !pastInteger32(v) {
		return false
	}
	return e.certainInteger(node, certainty{})
}

// pastInteger32 reports whether v is an Integer past the 32 bits, or an
// uncertainty of Integers with a bound past them: one bound that cannot be
// represented makes the whole uncertainty null (plan 022, D1).
func pastInteger32(v fptypes.Value) bool {
	switch x := v.(type) {
	case fptypes.Integer:
		return x.Value() < math.MinInt32 || x.Value() > math.MaxInt32
	case cqltypes.Uncertainty:
		return pastInteger32(x.Low) || pastInteger32(x.High)
	}
	return false
}

// stepsPastInteger reports whether the end, or the start, of an interval is a
// step off the 32 bits of an Integer, where there is no such value: `end of
// Interval[1, 2)` steps from a bound, and from -2147483648 it leaves the type.
// Only an interval whose static point type is Long holds such a step; with no
// static type, as for imported ELM, it is null too (plan 037, resolution a). A
// bound already past the 32 bits is a Long's, and is stepped as one.
func (e *Evaluator) stepsPastInteger(expr ast.Expression, iv cqltypes.Interval, end bool) bool {
	bound, closed, step := iv.Low, iv.LowClosed, iv.Start
	if end {
		bound, closed, step = iv.High, iv.HighClosed, iv.End
	}
	if closed || bound == nil || pastInteger32(bound) {
		return false
	}
	point, err := step()
	if err != nil || !pastInteger32(point) {
		return false
	}
	if e.ctx.Plan == nil {
		return true
	}
	t, ok := e.ctx.Plan.TypeOf(expr).(*sema.Interval)
	return !ok || !isNamedType(t.Point, sema.Long)
}

// certainty is what a walk has settled about each definition it met: a
// definition used twice is walked once, and one that refers to itself is not
// certain.
type certainty map[settled]certain

// settled is what a walk settles about a definition: that it is an Integer,
// a list of them, or an interval whose low or high boundary is one. Each is
// its own question, kept apart from the name: a text joining the two, as
// "low of I" did, is also the name a definition may have (review 2 of plan
// 013).
type settled struct {
	what settledWhat
	name string
}

type settledWhat uint8

const (
	settledInteger settledWhat = iota
	settledList
	settledLow
	settledHigh
)

type certain uint8

const (
	walking certain = iota + 1
	isCertain
	notCertain
)

// certainInteger reports whether expr is an Integer for certain: typed one, and
// built only from what is — literals, typed nulls and the extents of the type,
// the arithmetic and the aggregates of certain Integers, the system functions
// whose result is an Integer whatever they are given, and the definitions of
// this library made of them. A reference sema cannot follow — an included
// library, an alias, a let, an operand, a sort key's column, an Any — is not,
// since a Long can stand behind it.
func (e *Evaluator) certainInteger(expr ast.Expression, seen certainty) bool {
	if !isIntegerType(e.ctx.Plan.TypeOf(expr)) {
		return false
	}
	switch x := expr.(type) {
	case *ast.Literal, *ast.TypeExtent:
		return true
	case *ast.AsExpression:
		// (null as Integer), or a certain Integer stated as one. Anything else
		// cast to Integer may be a Long, which the cast does not tell apart.
		if lit, ok := x.Operand.(*ast.Literal); ok && lit.ValueType == ast.LiteralNull {
			return true
		}
		return e.certainInteger(x.Operand, seen)
	case *ast.BinaryExpression:
		switch x.Operator {
		case ast.OpAdd, ast.OpSubtract, ast.OpMultiply, ast.OpDiv, ast.OpMod, ast.OpPower:
			return e.certainInteger(x.Left, seen) && e.certainInteger(x.Right, seen)
		}
	case *ast.UnaryExpression:
		return e.certainUnary(x, seen)
	case *ast.DurationBetween, *ast.DifferenceBetween, *ast.DurationOf, *ast.DifferenceOf:
		// A duration or a difference is an Integer whatever it measures (CQL
		// 1.5.3, Appendix B), and null where the count is past the 32 bits.
		return true
	case *ast.FunctionCall:
		return e.certainCall(x, seen)
	case *ast.IdentifierRef:
		// The name is read where it is written; the definition's own names are
		// read in its library's scope, as it evaluates — not under the aliases
		// and lets of the query it was referenced from.
		stmt := e.definitionOf(x)
		if stmt == nil {
			return false
		}
		root := e.inLibraryScope()
		return root.certainDefinition(settled{settledInteger, x.Name}, stmt.Expression, seen, root.certainInteger)
	}
	return false
}

// certainUnary is certainInteger of a unary operation: a sign or a step of a
// certain Integer, or the start or end of an interval whose boundary is one.
func (e *Evaluator) certainUnary(x *ast.UnaryExpression, seen certainty) bool {
	switch x.Operator {
	case ast.OpNegate, ast.OpPositive, ast.OpSuccessorOf, ast.OpPredecessorOf:
		return e.certainInteger(x.Operand, seen)
	case ast.OpStartOf, ast.OpEndOf:
		return e.certainBoundary(x.Operand, x.Operator == ast.OpStartOf, seen)
	case ast.OpWidthOf:
		return e.certainWidth(x.Operand, seen)
	}
	return false
}

// certainWidth reports whether the width or the size of an interval is an Integer
// for certain: both of its boundaries are (plan 033).
func (e *Evaluator) certainWidth(interval ast.Expression, seen certainty) bool {
	return e.certainBoundary(interval, true, seen) && e.certainBoundary(interval, false, seen)
}

// certainBoundary reports whether the low boundary of an interval, or its
// high, is an Integer for certain: of an interval written in place, or held by
// a definition of this library, read as certainInteger reads one. A boundary
// is settled apart from the definition's own certainty.
func (e *Evaluator) certainBoundary(expr ast.Expression, low bool, seen certainty) bool {
	switch x := expr.(type) {
	case *ast.IntervalExpression:
		if low {
			return e.certainInteger(x.Low, seen)
		}
		return e.certainInteger(x.High, seen)
	case *ast.IdentifierRef:
		stmt := e.definitionOf(x)
		if stmt == nil {
			return false
		}
		key := settled{settledHigh, x.Name}
		if low {
			key = settled{settledLow, x.Name}
		}
		root := e.inLibraryScope()
		return root.certainDefinition(key, stmt.Expression, seen, func(def ast.Expression, seen certainty) bool {
			return root.certainBoundary(def, low, seen)
		})
	}
	return false
}

func isIntegerType(t sema.Type) bool { return isNamedType(t, sema.Integer) }

// isNamedType reports whether t is the named type want.
func isNamedType(t sema.Type, want *sema.Named) bool {
	n, ok := t.(*sema.Named)
	return ok && n.Model == want.Model && n.Name == want.Name
}

// definitionOf is the definition of this library a name refers to, or nil:
// for a qualified name, a name an alias or a let stands in front of, and an
// unqualified name in a sort key, which is the column of the same name first.
func (e *Evaluator) definitionOf(n *ast.IdentifierRef) *ast.ExpressionDef {
	if n.Library != "" || e.ctx.Library == nil || e.ctx.InSortKey || e.ctx.boundLocally(n.Name) {
		return nil
	}
	for _, stmt := range e.ctx.Library.Statements {
		if stmt.Name == n.Name {
			return stmt
		}
	}
	return nil
}

// certainDefinition is check of a definition's expression, settled once per
// walk. A definition met again while it is being walked refers to itself.
func (e *Evaluator) certainDefinition(key settled, expr ast.Expression, seen certainty,
	check func(ast.Expression, certainty) bool) bool {
	switch seen[key] {
	case walking, notCertain:
		return false
	case isCertain:
		return true
	}
	seen[key] = walking
	if check(expr, seen) {
		seen[key] = isCertain
		return true
	}
	seen[key] = notCertain
	return false
}

// certainCall is certainInteger for a call: a system function whose result is
// an Integer whatever it is given, or one of certain Integers.
func (e *Evaluator) certainCall(n *ast.FunctionCall, seen certainty) bool {
	if n.Library != "" || e.funcs[n.Name] != nil {
		return false
	}
	operands := n.Operands
	if n.Source != nil {
		operands = append([]ast.Expression{n.Source}, operands...)
	}
	switch {
	case namedIn(n.Name, []string{"Abs", "Power"}):
		for _, operand := range operands {
			if !e.certainInteger(operand, seen) {
				return false
			}
		}
		return true
	case namedIn(n.Name, []string{"Width", "Size"}):
		return len(operands) == 1 && e.certainWidth(operands[0], seen)
	case namedIn(n.Name, []string{"Sum", "Product", "Max", "Min"}):
		return len(operands) == 1 && e.certainList(operands[0], seen)
	}
	return namedIn(n.Name, fixedInteger) || namedIn(n.Name, ageFunctions)
}

// certainList reports whether expr is a list of certain Integers: a list
// literal of them, or a definition of this library that is one. The key of a
// list definition is apart from an Integer one's, since a walk can ask both.
func (e *Evaluator) certainList(expr ast.Expression, seen certainty) bool {
	switch x := expr.(type) {
	case *ast.ListExpression:
		for _, element := range x.Elements {
			if !e.certainInteger(element, seen) {
				return false
			}
		}
		return true
	case *ast.IdentifierRef:
		stmt := e.definitionOf(x)
		if stmt == nil {
			return false
		}
		root := e.inLibraryScope()
		return root.certainDefinition(settled{settledList, x.Name}, stmt.Expression, seen, root.certainList)
	}
	return false
}

// withinInteger is v, or null when it is an Integer past the 32 bits of one.
func (e *Evaluator) withinInteger(node ast.Expression, v fptypes.Value, err error) (fptypes.Value, error) {
	if err != nil || !e.pastInteger(node, v) {
		return v, err
	}
	return nil, nil
}

// boundaryWithinItsType is stepWithinItsType for `start of` and `end of`, whose
// result is also null where the step from a bound inside the 32 bits leaves them
// and the operand is known to be an Interval<Integer>. A bound already past them
// is a Long's even there: the overload of a function is chosen at evaluation.
// With no static type, as for imported ELM, the value stands: it may be a Long's.
func (e *Evaluator) boundaryWithinItsType(node *ast.UnaryExpression, bound, v fptypes.Value, err error) (fptypes.Value, error) {
	v, err = e.stepWithinItsType(node, v, err)
	if err != nil || pastInteger32(bound) || e.ctx.Plan == nil || !pastInteger32(v) {
		return v, err
	}
	if t, ok := e.ctx.Plan.TypeOf(node.Operand).(*sema.Interval); ok && isIntegerType(t.Point) {
		return nil, nil
	}
	return v, nil
}

// stepWithinItsType is the result of a step — successor of, predecessor of,
// and the start or end of an interval open at a boundary, which is a step from
// it — or null where there is no such value of the type: past the calendar,
// the clock or a Long (types.ErrPastRange), past the largest Decimal, or an
// Integer past its 32 bits. CQL 1.5.3, Appendix B, Successor: "If the argument
// is already the maximum value for the type, a null is returned"; Start is
// "the successor of the low value" of an open boundary (plan 013). The 32-bit
// edge is the static type's, so it holds only for an Integer for certain.
func (e *Evaluator) stepWithinItsType(node ast.Expression, v fptypes.Value, err error) (fptypes.Value, error) {
	if errors.Is(err, cqltypes.ErrPastRange) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch x := v.(type) {
	case fptypes.Decimal:
		if !funcs.WithinDecimal(x.Value()) {
			return nil, nil
		}
	case fptypes.Quantity:
		if !funcs.WithinDecimal(x.Value()) {
			return nil, nil
		}
	}
	return e.withinInteger(node, v, nil)
}

// exactInteger is the result of an exact int64 operation, null where it lies
// past the 64 bits.
func exactInteger(v fptypes.Integer, err error) (fptypes.Value, error) {
	if errors.Is(err, fptypes.ErrIntegerRange) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return v, nil
}

// integerOfExact is a whole number computed exactly, as a Sum or a Product of
// Integers is, or null where it lies past the 64 bits. The total is what has
// to fit, not each step: Sum({maximum Long, 1L, -1L}) is the largest Long.
func integerOfExact(d decimal.Decimal) fptypes.Value {
	if !d.IsInteger() || d.LessThan(minInt64) || d.GreaterThan(maxInt64) {
		return nil
	}
	return fptypes.NewInteger(d.IntPart())
}

var (
	minInt64 = decimal.NewFromInt(math.MinInt64)
	maxInt64 = decimal.NewFromInt(math.MaxInt64)
)
