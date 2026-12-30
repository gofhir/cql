package sema

import (
	"strings"

	"github.com/gofhir/cql/ast"
)

// inferQuery types a CQL query.
//
// The shape of the answer follows the sources: a query over a list yields a
// list, a query over a single value yields a single value, and `aggregate`
// yields whatever it accumulated, list or not. What it yields *of* is the
// return clause, or the source element when there is none — a tuple of the
// aliases when there is more than one source, which is what a multi-source
// query without a return means.
func (c *checker) inferQuery(e *ast.Query) Type {
	scope := map[string]Type{}
	elements := make([]TupleElement, 0, len(e.Sources))
	overList := false

	for _, src := range e.Sources {
		t := c.infer(src.Source)
		element := t
		if l, ok := t.(*List); ok {
			element = l.Element
			overList = true
		}
		scope[src.Alias] = element
		elements = append(elements, TupleElement{Name: src.Alias, Type: element})
	}

	c.pushScope(scope)
	outerImplicit := c.implicit
	if len(elements) == 1 {
		// A single-source query is what makes an unqualified property mean a
		// property of the thing being iterated.
		c.implicit = elements[0].Type
	}
	defer func() {
		c.implicit = outerImplicit
		c.popScope()
	}()

	// Let bindings see the aliases and each other, in order.
	for _, let := range e.Let {
		scope[let.Identifier] = c.infer(let.Expression)
	}

	for _, with := range e.With {
		c.inferRelationship(with.Source, with.Condition)
	}
	for _, without := range e.Without {
		c.inferRelationship(without.Source, without.Condition)
	}

	if e.Where != nil {
		c.expect(e.Where, Boolean)
	}

	if e.Aggregate != nil {
		return c.inferAggregate(e.Aggregate)
	}

	result := Unknown
	switch {
	case e.Return != nil:
		result = c.infer(e.Return.Expression)
	case len(elements) == 1:
		result = elements[0].Type
	case len(elements) > 1:
		result = NewTuple(elements)
	}

	// Sort keys are expressions over the result, so they are typed with the
	// result element in scope rather than the sources.
	if e.Sort != nil {
		c.inferSortKeys(e.Sort, result)
	}

	if overList {
		return &List{Element: result}
	}
	return result
}

// inferRelationship types a with/without clause: its source binds an alias for
// the duration of the such-that condition, and nothing beyond it.
func (c *checker) inferRelationship(source *ast.AliasedSource, condition ast.Expression) {
	if source == nil {
		return
	}
	t := c.infer(source.Source)
	element := t
	if l, ok := t.(*List); ok {
		element = l.Element
	}
	c.pushScope(map[string]Type{source.Alias: element})
	if condition != nil {
		c.expect(condition, Boolean)
	}
	c.popScope()
}

// inferAggregate types an aggregate clause, whose expression accumulates into
// $total.
//
// $total starts as the starting expression's type, or as the accumulating
// expression's own type where there is no starting clause — which needs one
// pass with $total unknown before the type is available. That first pass is
// speculative: the second reaches everything it did, and letting both report
// gave every diagnostic inside an aggregate twice.
func (c *checker) inferAggregate(agg *ast.AggregateClause) Type {
	total := Unknown
	if agg.Starting != nil {
		total = c.infer(agg.Starting)
	}
	walk := func(bound Type) Type {
		c.pushScope(map[string]Type{"$total": bound, agg.Identifier: bound})
		defer c.popScope()
		return c.infer(agg.Expression)
	}

	if agg.Starting != nil {
		return walk(total)
	}
	t := c.speculate(func() Type { return walk(Unknown) })
	// Now that the accumulator's type is known, type the body again with
	// $total bound, so that expressions using it are recorded correctly. This
	// is the pass that reports.
	return walk(t)
}

// inferSortKeys types the expressions a sort orders by, with the element being
// sorted in scope as $this.
func (c *checker) inferSortKeys(s *ast.SortClause, element Type) {
	if len(s.ByItems) == 0 {
		return
	}
	c.pushScope(map[string]Type{"$this": element})
	outer := c.implicit
	c.implicit = element
	for _, item := range s.ByItems {
		c.infer(item.Expression)
	}
	c.implicit = outer
	c.popScope()
}

// inferFunctionCall types an invocation: a function this library defines, or
// one of the operators the specification defines as a function.
func (c *checker) inferFunctionCall(e *ast.FunctionCall) Type {
	// `C.Helper(x)` where C is an included library. Only the ELM importer sets
	// Library; the text parser builds this as a fluent call with the alias as
	// its source, so without this the alias is counted as a first argument and
	// resolved against *this* library's overloads — a local Helper(Integer,
	// Integer) would make `C.Helper('x')` report an overload failure on valid
	// CQL, and `C.Helper(3)` type as the local function's return.
	//
	// The operands are still inferred, so a mistake inside the arguments is
	// still found; it is the call itself whose type this pass cannot know.
	//
	// A name bound in scope is not the include, as at run time: in
	// `({10}) Inc return Inc.Thrice()` Inc is the row.
	if src, ok := e.Source.(*ast.IdentifierRef); ok && src.Library == "" && c.isIncludeAlias(src.Name) && !c.bound(src.Name) {
		for _, operand := range e.Operands {
			c.infer(operand)
		}
		return Unknown
	}

	args := make([]Type, 0, len(e.Operands)+1)
	exprs := make([]ast.Expression, 0, len(e.Operands)+1)
	if e.Source != nil {
		// A method-style call passes its source as the first argument, which is
		// how both fluent functions and the FHIRPath-style operators read.
		args = append(args, c.infer(e.Source))
		exprs = append(exprs, e.Source)
	}
	for _, operand := range e.Operands {
		args = append(args, c.infer(operand))
		exprs = append(exprs, operand)
	}

	if e.Library != "" {
		// Defined in an included library, whose AST this pass is not given.
		return Unknown
	}
	overloads, ok := c.funcNodes[e.Name]
	if ok && e.Source != nil {
		// A method-style call is to a fluent function, as at run time. Where
		// none of this library's functions of the name is fluent the call is
		// refused: the reference translator resolves it by signature, to one
		// of them or to a system function, and refuses it there, since neither
		// is fluent.
		if overloads = ast.FluentOverloads(overloads); len(overloads) == 0 {
			c.reportf(e, SeverityError, "%s is called with fluent syntax on %s, and no function of the name is fluent",
				e.Name, describeArgs(args))
			return Unknown
		}
	}
	if ok {
		if fn, convs := c.resolveOverload(overloads, args); fn != nil {
			// An argument that had to be converted to reach the operand it was
			// passed to needs that conversion recorded, exactly as one that had
			// to be converted to reach an operator does. Resolving the overload
			// already worked out what each costs; dropping the answer meant
			// `Shout(Enc.status)` needing FHIRHelpers.ToString recorded nothing.
			for i, conv := range convs {
				if i < len(exprs) {
					c.convertToDeclared(exprs[i], conv)
				}
			}
			return c.typeOfFunction(fn, args)
		}
		c.reportf(e, SeverityError, "no overload of %s takes %s", e.Name, describeArgs(args))
		return Unknown
	}
	// A function CQL defines itself. The table gives return types and not
	// operand types, so an argument needing conversion is recorded only for the
	// functions that cannot work without it — see systemArgFunctions.
	if wantsSystemArguments(e.Name) {
		for i, arg := range args {
			if want := systemFormOf(arg, c.model); want != nil {
				c.coerceRecorded(exprs[i], want)
				args[i] = want
			}
		}
	}
	if t, ok := systemFunctionType(e.Name, args, c.model); ok {
		// Coalesce answers one of its arguments, and each has to reach the type
		// they have in common, as the parts of a list do: Coalesce(1, 2.5) is a
		// Decimal whichever argument it answers. Only the numeric promotion and
		// the Date promotion are recorded; a FHIR argument is answered as it was.
		// With a null first the translator resolves Coalesce(null, @2020-03-01,
		// @2020-03-01T10:00:00.000) to a Choice and converts nothing (elmconv-c
		// D0, D1), so the dates are promoted only where the first is not a null.
		if strings.EqualFold(e.Name, "Coalesce") && len(exprs) > 1 {
			dates := !isAny(c.types[exprs[0]])
			for _, arg := range exprs {
				c.promoteRecorded(arg, t, dates)
			}
		}
		// Power with a negative exponent written as one is a Decimal, as the
		// operator ^ is: see the OpPower case in inferBinary.
		if strings.EqualFold(e.Name, "Power") && len(exprs) == 2 &&
			(Equal(t, Integer) || Equal(t, Long)) && isNegativeLiteral(exprs[1]) {
			return Decimal
		}
		return t
	}
	// Reported as a warning, not an error: this table covers what the engine
	// implements, and a library may legitimately call something it does not yet
	// know — a fluent function reached through an include, most of all. Being
	// wrong about that should not make a library refuse to compile.
	c.reportf(e, SeverityWarning, "unknown function %s", e.Name)
	return Unknown
}

// resolveOverload picks the overload whose operands the arguments reach most
// cheaply, which is what makes an exact match beat one that needs a conversion.
// It answers with the conversions that reaching it takes, one per argument, so
// the caller can record them.
//
// Ties keep the one declared first. Reporting the ambiguity would be more
// correct and less useful: overloads that tie are ones whose operand types
// convert to each other, and a library that declares them has already decided
// it does not care which runs.
func (c *checker) resolveOverload(overloads []*ast.FunctionDef, args []Type) (*ast.FunctionDef, []Conversion) {
	var (
		best      *ast.FunctionDef
		bestConvs []Conversion
		bestCost  int
	)
	for _, fn := range overloads {
		if len(fn.Operands) != len(args) {
			continue
		}
		cost, ok := 0, true
		convs := make([]Conversion, len(args))
		for i, op := range fn.Operands {
			want := c.resolveTypeSpecifier(op.Type)
			if IsUnknown(want) {
				continue // an untyped operand accepts anything, at no cost
			}
			conv, fits := Convertible(args[i], want, c.model)
			if !fits {
				ok = false
				break
			}
			convs[i] = conv
			cost += conv.Cost
		}
		if !ok {
			continue
		}
		if best == nil || cost < bestCost {
			best, bestConvs, bestCost = fn, convs, cost
		}
	}
	return best, bestConvs
}

func describeArgs(args []Type) string {
	if len(args) == 0 {
		return "no arguments"
	}
	names := make([]string, len(args))
	for i, a := range args {
		names[i] = a.String()
	}
	return "(" + strings.Join(names, ", ") + ")"
}
