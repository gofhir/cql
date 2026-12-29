package sema

import (
	"strings"

	"github.com/gofhir/cql/ast"
)

// infer returns the type of an expression, recording it and everything it
// found on the way.
//
// Every branch ends in a type. Where one cannot be worked out the answer is
// Unknown, never a panic and never an abort: the pass has to reach the end of
// the library to report everything in it.
func (c *checker) infer(expr ast.Expression) Type {
	if expr == nil {
		return Unknown
	}
	switch e := expr.(type) {
	case *ast.Literal:
		return c.record(e, literalType(e.ValueType))
	case *ast.IdentifierRef:
		return c.record(e, c.inferIdentifier(e))
	case *ast.Retrieve:
		return c.record(e, c.inferRetrieve(e))
	case *ast.Query:
		return c.record(e, c.inferQuery(e))
	case *ast.BinaryExpression:
		return c.record(e, c.inferBinary(e))
	case *ast.UnaryExpression:
		return c.record(e, c.inferUnary(e))
	case *ast.MemberAccess:
		return c.record(e, c.inferMemberAccess(e))
	case *ast.FunctionCall:
		return c.record(e, c.inferFunctionCall(e))
	case *ast.IndexAccess:
		return c.record(e, c.inferIndexAccess(e))
	case *ast.IfThenElse:
		return c.record(e, c.inferIf(e))
	case *ast.CaseExpression:
		return c.record(e, c.inferCase(e))
	case *ast.IntervalExpression:
		return c.record(e, c.inferIntervalConstructor(e))
	case *ast.ListExpression:
		return c.record(e, c.inferListConstructor(e))
	case *ast.TupleExpression:
		return c.record(e, c.inferTupleConstructor(e))
	case *ast.InstanceExpression:
		return c.record(e, c.inferInstance(e))
	case *ast.IsExpression:
		c.infer(e.Operand)
		return c.record(e, Boolean)
	case *ast.BooleanTestExpression:
		c.infer(e.Operand)
		return c.record(e, Boolean)
	case *ast.AsExpression:
		c.infer(e.Operand)
		return c.record(e, c.resolveTypeSpecifier(e.Type))
	case *ast.CastExpression:
		c.infer(e.Operand)
		return c.record(e, c.resolveTypeSpecifier(e.Type))
	case *ast.ConvertExpression:
		return c.record(e, c.inferConvert(e))
	case *ast.BetweenExpression:
		return c.record(e, c.inferBetween(e))
	case *ast.TimingExpression:
		return c.record(e, c.inferTiming(e))
	case *ast.MembershipExpression:
		return c.record(e, c.inferMembership(e))
	case *ast.DurationBetween:
		c.promoteDatePair(e.Low, c.expectTemporalOrNumeric(e.Low), e.High, c.expectTemporalOrNumeric(e.High))
		return c.record(e, Integer)
	case *ast.DifferenceBetween:
		c.promoteDatePair(e.Low, c.expectTemporalOrNumeric(e.Low), e.High, c.expectTemporalOrNumeric(e.High))
		return c.record(e, Integer)
	case *ast.DurationOf:
		c.inferIntervalOperand(e.Operand, e)
		return c.record(e, Integer)
	case *ast.DifferenceOf:
		c.inferIntervalOperand(e.Operand, e)
		return c.record(e, Integer)
	case *ast.DateTimeComponentFrom:
		return c.record(e, c.inferComponentFrom(e))
	case *ast.TypeExtent:
		return c.record(e, c.resolveNamedType(e.Type))
	case *ast.CodeExpression:
		return c.record(e, Code)
	case *ast.ConceptExpression:
		return c.record(e, Concept)
	case *ast.ExternalConstant:
		// %-constants come from outside the library, with nothing declaring
		// what they are.
		return c.record(e, Unknown)
	case *ast.ThisExpression:
		return c.record(e, c.implicitOr(Unknown))
	case *ast.IndexExpression:
		return c.record(e, Integer)
	case *ast.TotalExpression:
		if t, ok := c.lookup("$total"); ok {
			return c.record(e, t)
		}
		return c.record(e, Unknown)
	case *ast.SetAggregateExpression:
		return c.record(e, c.inferSetAggregate(e))
	}
	return c.record(expr, Unknown)
}

func literalType(kind ast.LiteralType) Type {
	switch kind {
	case ast.LiteralBoolean:
		return Boolean
	case ast.LiteralString:
		return String
	case ast.LiteralInteger:
		return Integer
	case ast.LiteralLong:
		return Long
	case ast.LiteralDecimal:
		return Decimal
	case ast.LiteralDate:
		return Date
	case ast.LiteralDateTime:
		return DateTime
	case ast.LiteralTime:
		return Time
	case ast.LiteralQuantity:
		return Quantity
	case ast.LiteralRatio:
		return Ratio
	case ast.LiteralNull:
		// `null` is of no particular type; it takes the one the context wants,
		// which is what Any means here.
		return Any
	}
	return Unknown
}

// inferIdentifier resolves a name the way CQL scoping says to: innermost
// binding first, then the library's own declarations, and only then as a
// property of whatever is implicitly in scope.
func (c *checker) inferIdentifier(e *ast.IdentifierRef) Type {
	if e.Library != "" {
		// A name qualified by an included library. Resolving it needs that
		// library's AST, which this pass is not given; saying nothing is
		// better than reporting a name that is very likely fine.
		return Unknown
	}
	if t, ok := c.lookup(e.Name); ok {
		return t
	}
	if t, ok := c.params[e.Name]; ok {
		return t
	}
	if _, ok := c.defNodes[e.Name]; ok {
		return c.typeOfDefine(e.Name)
	}
	if t, ok := c.terminology[e.Name]; ok {
		return t
	}
	// The context statement introduces a definition of its own name: in
	// `context Patient`, `Patient` is the patient being evaluated.
	if named, ok := c.contextType.(*Named); ok && named.Name == e.Name {
		return c.contextType
	}
	// Last, an unqualified property of what is implicitly in scope — the query
	// alias inside a query, the context outside one.
	//
	// When there is nothing in scope to be a property *of*, the name is
	// undefined and saying so is the whole point. When what is in scope could
	// not be typed, it is not: the property may well exist on whatever that
	// turns out to be, and blaming the author for a type this phase failed to
	// work out is how a checker earns its reputation for crying wolf.
	if !IsUnknown(c.implicit) {
		if t, ok := c.propertyOf(c.implicit, e.Name, e); ok {
			return t
		}
	} else if len(c.scopes) > 0 {
		return Unknown
	}
	// An alias this library included is defined, whatever is behind it. This
	// phase is given one library and not the graph it sits in, so `FH.ToString`
	// resolves to Unknown rather than to a type — but calling the alias
	// undefined would report every use of every included library, which is
	// most of the calls a real measure makes.
	if c.isIncludeAlias(e.Name) {
		return Unknown
	}
	c.reportf(e, SeverityError, "%s is not defined", e.Name)
	return Unknown
}

// isIncludeAlias reports whether a name is how this library refers to one it
// included — the `called` clause, or the library's own name when there is none.
func (c *checker) isIncludeAlias(name string) bool {
	if c.lib == nil {
		return false
	}
	for _, inc := range c.lib.Includes {
		if inc.Alias == name || (inc.Alias == "" && inc.Name == name) {
			return true
		}
		// `include FHIRHelpers version '4.0.1'` is referred to by its last
		// qualified segment when no alias is given.
		if inc.Alias == "" && lastSegment(inc.Name) == name {
			return true
		}
	}
	return false
}

func lastSegment(qualified string) string {
	if i := strings.LastIndex(qualified, "."); i >= 0 {
		return qualified[i+1:]
	}
	return qualified
}

func (c *checker) implicitOr(fallback Type) Type {
	if c.implicit != nil && !IsUnknown(c.implicit) {
		return c.implicit
	}
	return fallback
}

// inferRetrieve types a data access. A retrieve always yields a list, even when
// the data has one row or none.
func (c *checker) inferRetrieve(e *ast.Retrieve) Type {
	if e.Codes != nil {
		c.infer(e.Codes)
	}
	if e.DateRange != nil {
		c.infer(e.DateRange)
	}
	if e.Context != nil {
		c.infer(e.Context)
	}
	if e.ResourceType == nil {
		return &List{Element: Unknown}
	}
	return &List{Element: c.resolveNamedType(e.ResourceType)}
}

// inferMemberAccess resolves a dotted property against the model.
func (c *checker) inferMemberAccess(e *ast.MemberAccess) Type {
	source := c.infer(e.Source)
	t, ok := c.propertyOf(source, e.Member, e)
	if ok {
		return t
	}
	if IsUnknown(source) {
		return Unknown // already reported wherever the source went wrong
	}
	c.reportf(e, SeverityError, "%s has no element %s", source, e.Member)
	return Unknown
}

// propertyOf resolves one property of one type, reporting nothing: callers
// decide whether a miss is an error, because an unqualified identifier that is
// not a property is a different mistake from a dotted one that is not.
//
// A property of a list is the property of its elements, gathered back into a
// list and flattened one level. The reference translator allows it and writes
// it as a query over the list, Flatten around it when the property is itself a
// list; the evaluator does the same (see elementOfEach). Where this phase is
// looser is a list of lists, which the translator refuses and this types by
// reading through it — and the evaluator reads through it too, so the value is
// what the type says. The evaluator flattens by the value of each entry and
// this by the element's type; they differ only for an element whose type is a
// choice of a list and something else, which the translator refuses as well.
func (c *checker) propertyOf(source Type, name string, at ast.Expression) (Type, bool) {
	switch s := source.(type) {
	case nil:
		return nil, false
	case unknownType:
		return Unknown, true
	case *List:
		inner, ok := c.propertyOf(s.Element, name, at)
		if !ok {
			return nil, false
		}
		if _, alreadyList := inner.(*List); alreadyList {
			return inner, true // flattened, as FHIRPath collections are
		}
		return &List{Element: inner}, true
	case *Tuple:
		return s.Element(name)
	case *Choice:
		// A property of a choice is whatever it is on the branches that have
		// it. Branches without it are not an error: narrowing by `as` is how
		// CQL says which branch was meant, and the property exists on the one
		// the author intends.
		var found []Type
		for _, branch := range s.Types {
			if t, ok := c.propertyOf(branch, name, at); ok {
				found = append(found, t)
			}
		}
		if len(found) == 0 {
			return nil, false
		}
		return NewChoice(found), true
	case *Named:
		return c.namedProperty(s, name, at)
	}
	return nil, false
}

// namedProperty resolves a property of a named type: an element the model
// declares, or the identity accessors CQL puts on its own types.
func (c *checker) namedProperty(s *Named, name string, at ast.Expression) (Type, bool) {
	if s.Model == systemModel {
		return systemProperty(s, name)
	}
	if c.model == nil {
		return Unknown, true // no model to ask; not the author's mistake
	}
	if t, ok := c.model.ElementType(s.String(), name); ok {
		return t, true
	}
	// A property the model does not declare on the type itself may still be
	// reachable through the conversion the model declares for it — `.value` on
	// a FHIR primitive, which is what makes `Enc.status.value` a String.
	for _, mc := range c.model.ConversionsFrom(s.String()) {
		target := ParseTypeName(mc.To)
		if t, ok := c.propertyOf(target, name, at); ok {
			return t, true
		}
	}
	return c.choiceProperty(s, name, at)
}

// choiceProperty resolves the name FHIR gives one branch of a choice element,
// and warns that no other CQL tool will.
//
// The model declares Observation.value[x] as `value`, and the FHIR JSON the
// evaluator reads calls the field valueQuantity. Resolving it is what lets a
// library written against this engine read that data; the reference translator
// refuses the same name outright, with "Member valueQuantity not found for type
// Observation".
//
// It was added believing FHIRHelpers wrote choice elements this way. It does not,
// and neither does any published eCQM library: the accesses that prompted it were
// in this repository's own tests. So the diagnostics it silenced were correct,
// which is why resolving the name now comes with a warning rather than in
// silence.
func (c *checker) choiceProperty(s *Named, name string, at ast.Expression) (Type, bool) {
	// The split point is where the type name begins, and FHIR capitalizes it.
	for i := 1; i < len(name); i++ {
		if name[i] < 'A' || name[i] > 'Z' {
			continue
		}
		base, suffix := name[:i], name[i:]
		declared, ok := c.model.ElementType(s.String(), base)
		if !ok {
			continue
		}
		if branch, ok := choiceBranch(declared, suffix); ok {
			// s.Name already excludes the model qualifier, and a backbone
			// element's name contains a dot of its own: unqualifying it again
			// reported Component.valueQuantity for an
			// Observation.Component.valueQuantity.
			//
			// The suggested form names the branch, not the branch wrapped in the
			// List a repeating choice element resolves to — `value as
			// List<FHIR.Quantity>` is not CQL anyone can write. No element of the
			// embedded 4.0.1 model is both a choice and a list, but an injected
			// model could have one.
			c.reportf(at, SeverityWarning,
				"%s.%s is the FHIR JSON field name, not an element the model declares; "+
					"write `%s as %s` — the reference translator refuses this form",
				s.Name, name, base, suggestedCast(branch))
			return branch, true
		}
	}
	return nil, false
}

// suggestedCast is the type to name in a cast that reaches this branch. A
// repeating choice resolves to a list of branches, and the cast is written
// against the branch.
func suggestedCast(branch Type) Type {
	if list, ok := branch.(*List); ok {
		return list.Element
	}
	return branch
}

// choiceBranch picks the branch of a choice whose type name matches a suffix.
func choiceBranch(declared Type, suffix string) (Type, bool) {
	// A repeating choice element arrives as List<Choice<…>>; the branch it
	// names is still a single value per element.
	if list, ok := declared.(*List); ok {
		if branch, ok := choiceBranch(list.Element, suffix); ok {
			return &List{Element: branch}, true
		}
		return nil, false
	}
	choice, ok := declared.(*Choice)
	if !ok {
		return nil, false
	}
	for _, branch := range choice.Types {
		// FHIR writes its primitives lower case — FHIR.dateTime against the
		// effectiveDateTime that reads it — so the comparison ignores case.
		if strings.EqualFold(unqualifiedName(branch), suffix) {
			return branch, true
		}
	}
	return nil, false
}

// unqualifiedName is a type's name without its model prefix.
func unqualifiedName(t Type) string {
	named, ok := t.(*Named)
	if !ok {
		return ""
	}
	return named.Name
}

// systemProperty covers the properties CQL defines on its own types.
func systemProperty(s *Named, name string) (Type, bool) {
	switch s.Name {
	case "Quantity":
		switch name {
		case "value":
			return Decimal, true
		case "unit":
			return String, true
		}
	case "Ratio":
		switch name {
		case "numerator", "denominator":
			return Quantity, true
		}
	case "Code":
		switch name {
		case "code", "system", "version", "display":
			return String, true
		}
	case "Concept":
		switch name {
		case "codes":
			return &List{Element: Code}, true
		case "display":
			return String, true
		}
	case "ValueSet":
		switch name {
		case "id", "version":
			return String, true
		case "codesystems":
			return &List{Element: CodeSystem}, true
		}
	case "CodeSystem":
		switch name {
		case "id", "version":
			return String, true
		}
	case "Any":
		return Unknown, true
	}
	return nil, false
}

// inferIndexAccess types expr[i].
func (c *checker) inferIndexAccess(e *ast.IndexAccess) Type {
	source := c.infer(e.Source)
	c.expect(e.Index, Integer)
	if l, ok := source.(*List); ok {
		return l.Element
	}
	if IsUnknown(source) {
		return Unknown
	}
	if s, ok := source.(*Named); ok && Equal(s, String) {
		return String // indexing a string yields a one-character string
	}
	c.reportf(e, SeverityError, "%s cannot be indexed", source)
	return Unknown
}

// inferIf types if-then-else: the condition must be a Boolean, and the result
// is what both branches together are.
func (c *checker) inferIf(e *ast.IfThenElse) Type {
	c.expect(e.Condition, Boolean)
	then := c.infer(e.Then)
	if e.Else == nil {
		return then
	}
	result := Common(then, c.infer(e.Else), c.model)
	c.coerceRecorded(e.Then, result)
	c.coerceRecorded(e.Else, result)
	return result
}

func (c *checker) inferCase(e *ast.CaseExpression) Type {
	var comparand Type
	if e.Comparand != nil {
		comparand = c.infer(e.Comparand)
	}
	result := Unknown
	for _, item := range e.Items {
		if comparand == nil {
			c.expect(item.When, Boolean)
		} else {
			c.expect(item.When, comparand)
		}
		result = Common(result, c.infer(item.Then), c.model)
	}
	if e.Else != nil {
		result = Common(result, c.infer(e.Else), c.model)
	}
	// Every branch reaches the type they have in common, exactly as an if's two
	// branches do. Leaving this out made `case when true then Q else 2 'mg' end`
	// behave differently from the same thing written with `if`.
	for _, item := range e.Items {
		c.coerceRecorded(item.Then, result)
	}
	c.coerceRecorded(e.Else, result)
	return result
}

// inferIntervalConstructor types Interval[low, high].
func (c *checker) inferIntervalConstructor(e *ast.IntervalExpression) Type {
	low, high := Unknown, Unknown
	if e.Low != nil {
		low = c.infer(e.Low)
	}
	if e.High != nil {
		high = c.infer(e.High)
	}
	point := Common(low, high, c.model)
	if IsUnknown(point) || Equal(point, Any) {
		// Interval[null, null] says nothing about its points; neither does an
		// interval over something this phase could not type.
		return &Interval{Point: Unknown}
	}
	// Both bounds reach the point type, as a list's elements reach theirs:
	// Interval[1, 2.5] is an Interval<Decimal> with a Decimal start, and
	// Interval[@2020-03-01, @2020-03-01T10:00:00.000] an Interval<DateTime> with
	// a DateTime start. Only a numeric or a Date promotion is recorded here; a
	// bound read from FHIR is converted where it is used, as it was.
	c.promoteRecorded(e.Low, point, true)
	c.promoteRecorded(e.High, point, true)
	return &Interval{Point: point}
}

func (c *checker) inferListConstructor(e *ast.ListExpression) Type {
	if e.TypeSpec != nil {
		declared := c.resolveTypeSpecifier(e.TypeSpec)
		for _, el := range e.Elements {
			c.expect(el, declared)
		}
		return &List{Element: declared}
	}
	element := Unknown
	for _, el := range e.Elements {
		element = Common(element, c.infer(el), c.model)
	}
	// Every element has to reach the type they have in common, which is what
	// makes `{ Obs.value as FHIR.Quantity, 2 'mg' }` a list of two quantities
	// rather than a list of one quantity and one FHIR object that Sum walks
	// straight past.
	for _, el := range e.Elements {
		c.coerceRecorded(el, element)
	}
	return &List{Element: element}
}

func (c *checker) inferTupleConstructor(e *ast.TupleExpression) Type {
	elements := make([]TupleElement, 0, len(e.Elements))
	for _, el := range e.Elements {
		elements = append(elements, TupleElement{Name: el.Name, Type: c.infer(el.Expression)})
	}
	return NewTuple(elements)
}

// inferInstance types `TypeName { field: value }`, checking each field against
// what the model says that element is.
func (c *checker) inferInstance(e *ast.InstanceExpression) Type {
	t := c.resolveNamedType(e.Type)
	for _, el := range e.Elements {
		want, ok := c.propertyOf(t, el.Name, e)
		if !ok {
			c.infer(el.Expression)
			if !IsUnknown(t) && c.model != nil {
				c.reportf(e, SeverityError, "%s has no element %s", t, el.Name)
			}
			continue
		}
		c.expect(el.Expression, want)
	}
	return t
}

func (c *checker) inferConvert(e *ast.ConvertExpression) Type {
	operand := c.infer(e.Operand)
	if e.ToType != nil {
		return c.resolveTypeSpecifier(e.ToType)
	}
	if e.ToUnit != "" {
		return Quantity
	}
	return operand
}

// inferBetween types `x between low and high`, which is a pair of comparisons
// and so a Boolean.
func (c *checker) inferBetween(e *ast.BetweenExpression) Type {
	// The operand is what converts, not the bounds: `Obs.value as FHIR.Quantity
	// between 1 'mg' and 20 'mg'` compares a system Quantity against two
	// literals, and asking the literals to become FHIR.Quantity — which is what
	// inferring the operand plainly did — converts nothing and compares a
	// FHIR value against a system one.
	operand := c.arithmeticOperand(e.Operand)
	// A choice operand is the other way round again: the bounds are what name the
	// branch, because `between` *is* `>= low and <= high`. Checking the bounds
	// against the choice reported the operand's own type back at the author —
	// "expected Choice<FHIR.Quantity, FHIR.CodeableConcept, …>, got Quantity" —
	// and refused every branch, the one being asked about included. So
	// `O.value between 100 'mg/dL' and 200 'mg/dL'` did not compile at all, while
	// `O.value in Interval[100 'mg/dL', 200 'mg/dL']` and the conjunction it is
	// defined as both did.
	if choice, isChoice := operand.(*Choice); isChoice {
		// The bounds still have to agree with each other — that check moved
		// rather than went away. Skipping it let
		// `O.value between 100 'mg/dL' and 'abc'` compile in silence, while the
		// same mismatch without a choice was reported.
		bounds := c.infer(e.Low)
		c.expect(e.High, bounds)
		if !c.narrowChoiceOperand(e.Operand, operand, bounds) && !IsUnknown(bounds) {
			// No branch reaches what the bounds are, so no value of this element
			// can be between them. The comparison operators say the same thing in
			// the same words when nothing converts either way.
			c.reportf(e, SeverityWarning, "no branch of %s can be between two %ss", choice, bounds)
		}
		return Boolean
	}
	// Otherwise the three have to meet at a type they share, not at the operand's
	// own. Taking the operand as the pattern made `between` refuse a promotion
	// the two spellings it is defined as both perform:
	//
	//	150 between 100.0 and 200.0      expected System.Integer, got System.Decimal
	//	150 >= 100.0 and 150 <= 200.0    true
	//	150 in Interval[100.0, 200.0]    true
	//
	// Interval[] is the one that shows why: it takes the Common of its own two
	// bounds, so the interval `in` builds is over decimals and the integer is
	// compared against it. This is that, with the operand in the pot as well.
	// Only the ones that agree are gathered. Common answers a Choice for a pair
	// that meets nowhere, and folding that back in loses the operand: for
	// `'abc' between 100 and 200` the nested Common lands on Integer, which the
	// two bounds satisfy, so nothing was reported and the String went to the
	// evaluator to fail there — a diagnostic turned into a runtime error.
	// The operand starts the fold rather than joining it, which is what keeps it
	// reachable: Common answers a type one of its two arguments already reaches,
	// so beginning at the operand and only ever widening from there leaves the
	// operand able to reach the result. A guard that re-checked that afterwards
	// was written and then removed — it fired for nothing in the conformance
	// corpus, the published measures or the eCQM cases, because there is no pair
	// for it to fire on.
	low, high := c.infer(e.Low), c.infer(e.High)
	want := operand
	for _, bound := range []Type{low, high} {
		if joined := Common(want, bound, c.model); !isSpread(joined) {
			want = joined
		}
	}
	c.expectTyped(e.Low, low, want)
	c.expectTyped(e.High, high, want)
	// A Date operand between DateTime bounds is the DateTime the translator
	// converts it to, in both comparisons `between` is made of.
	c.promoteDate(e.Operand, operand, want)
	return Boolean
}

// isSpread reports a type that stands for "these do not meet" rather than for a
// type both sides reach — which is what Common answers for a pair with nothing
// in common, and what an operand this phase could not type has.
func isSpread(t Type) bool {
	if IsUnknown(t) {
		return true
	}
	_, choice := t.(*Choice)
	return choice
}

// inferTiming types the interval timing operators. Every one of them answers a
// Boolean; what they need is for their operands to be intervals or points, and
// a FHIR.Period is an interval only after the model's conversion is applied —
// which is exactly the conversion this records.
func (c *checker) inferTiming(e *ast.TimingExpression) Type {
	left := c.inferTimingOperand(e.Left)
	right := c.inferTimingOperand(e.Right)
	// `during` is a synonym of `included in`, and `includes` is the same question
	// from the other side, so a point on one side and an interval on the other is
	// the membership above wearing different words. It names a branch the same way.
	if iv, ok := right.(*Interval); ok {
		c.narrowChoiceOperand(e.Left, left, iv.Point)
	}
	if iv, ok := left.(*Interval); ok {
		c.narrowChoiceOperand(e.Right, right, iv.Point)
	}
	c.recordOverload(e, left, right)
	c.promoteTiming(e, left, right)
	return Boolean
}

// promoteTiming records the Date promotion of a timing expression: whichever
// operand is a Date, or holds Dates, where the other is a DateTime or holds
// DateTimes (plan 019). A point and the interval or list that holds it are
// reconciled only in the direction the translator resolves, the point as the
// element of `in`, `during` and `included in` and as the second operand of
// `includes`: it refuses the others (`Interval<DateTime> during Date`), and
// they are left as they were.
func (c *checker) promoteTiming(e *ast.TimingExpression, left, right Type) {
	switch e.Operator.Kind {
	case ast.TimingIncludes:
		if c.promoteDateInDirect(e.Right, right, e.Left, left) {
			return
		}
	case ast.TimingIncludedIn, ast.TimingDuring:
		if c.promoteDateInDirect(e.Left, left, e.Right, right) {
			return
		}
	}
	c.promoteDatePair(e.Left, left, e.Right, right)
}

// promoteDateInDirect is promoteDateIn where the container is a list or an
// interval and the element is not one of the same kind, and reports whether it
// recorded anything.
func (c *checker) promoteDateInDirect(element ast.Expression, et Type, container ast.Expression, ct Type) bool {
	before := len(c.conversions)
	switch ct.(type) {
	case *List, *Interval:
	default:
		return false
	}
	// Two lists, or two intervals, are reconciled as wholes.
	switch et.(type) {
	case *List:
		if _, ok := ct.(*List); ok {
			return false
		}
	case *Interval:
		if _, ok := ct.(*Interval); ok {
			return false
		}
	}
	c.promoteDateIn(element, et, container, ct)
	return len(c.conversions) != before
}

// inferTimingOperand types one side of a timing expression, converting a model
// type into the interval it stands for where the model says how.
func (c *checker) inferTimingOperand(expr ast.Expression) Type {
	t := c.infer(expr)
	if _, ok := t.(*Interval); ok {
		return t
	}
	if converted, ok := c.convertToInterval(expr, t); ok {
		return converted
	}
	return t // a point operand, which the timing operators also accept
}

// convertToInterval applies a model-declared conversion whose target is an
// interval, recording it against the node so a caller can see where the
// reference translator would have inserted a FHIRHelpers call.
func (c *checker) convertToInterval(expr ast.Expression, t Type) (Type, bool) {
	named, ok := t.(*Named)
	if !ok || c.model == nil || named.Model == systemModel {
		return nil, false
	}
	for _, mc := range c.model.ConversionsFrom(named.String()) {
		target := ParseTypeName(mc.To)
		if _, isInterval := target.(*Interval); !isInterval {
			continue
		}
		c.convert(expr, Conversion{Cost: costModel, Function: mc.Function, Target: target})
		return target, true
	}
	return nil, false
}

// inferIntervalOperand types an operand that has to be an interval, and returns
// its point type.
func (c *checker) inferIntervalOperand(expr, at ast.Expression) Type {
	t := c.inferTimingOperand(expr)
	if iv, ok := t.(*Interval); ok {
		return iv.Point
	}
	// A choice element with an interval branch, such as Observation.effective,
	// is one once the model's conversion is applied to that branch. A value of
	// another branch is null at evaluation, as the Java translator has it.
	if choice, ok := t.(*Choice); ok {
		branches := make([]Type, len(choice.Types))
		onlyIntervals := true
		for i, branch := range choice.Types {
			branches[i] = branch
			if _, ok := branch.(*Interval); ok {
				continue
			}
			onlyIntervals = false
			if iv, ok := c.containerForm(branch).(*Interval); ok {
				branches[i] = iv
			}
		}
		t = NewChoice(branches)
		// `width of` is not defined for a temporal interval, and a choice that
		// only the conversion makes one is not taken as an interval there.
		if u, ok := at.(*ast.UnaryExpression); ok && u.Operator == ast.OpWidthOf && !onlyIntervals && temporalBranches(branches) {
			c.reportf(at, SeverityError, "expected an interval, got %s", choice)
			return Unknown
		}
		// The branches may all be one interval once converted.
		if iv, ok := t.(*Interval); ok {
			return iv.Point
		}
	}
	// A choice every branch of which is an interval is an interval as far as
	// this operator is concerned, and its point type is the choice of theirs.
	// FHIR reaches this constantly: Condition.onset is a choice, so a helper
	// that normalizes it returns Choice<Interval<Quantity>, Interval<DateTime>>,
	// and `start of` that was reported as applied to something that is not an
	// interval — when every branch of it is one.
	if points, ok := intervalPointsOfChoice(t); ok {
		return points
	}
	if IsUnknown(t) {
		return Unknown
	}
	c.reportf(at, SeverityError, "expected an interval, got %s", t)
	return Unknown
}

// temporalBranches reports whether every interval among the branches is one of
// Date, DateTime or Time.
func temporalBranches(branches []Type) bool {
	for _, branch := range branches {
		iv, ok := branch.(*Interval)
		if ok && !Equal(iv.Point, Date) && !Equal(iv.Point, DateTime) && !Equal(iv.Point, Time) {
			return false
		}
	}
	return true
}

// intervalPointsOfChoice reports the point types of the interval branches of a
// choice, and nothing when it has none: an operator that needs an interval is a
// mistake on a choice that never is one.
func intervalPointsOfChoice(t Type) (Type, bool) {
	choice, ok := t.(*Choice)
	if !ok {
		return nil, false
	}
	points := make([]Type, 0, len(choice.Types))
	for _, branch := range choice.Types {
		iv, ok := branch.(*Interval)
		if !ok {
			continue
		}
		points = append(points, iv.Point)
	}
	if len(points) == 0 {
		return nil, false
	}
	return NewChoice(points), true
}

func (c *checker) inferMembership(e *ast.MembershipExpression) Type {
	left := c.infer(e.Left)
	right := c.infer(e.Right)
	// `in` accepts a list, an interval or a valueset on the right; `contains`
	// is the same operator with its operands the other way round.
	if e.Operator == "contains" {
		left, right = right, left
	}
	// A choice element asked whether it is in a range is asked about the branch
	// the range is made of, the same way a comparison names a branch by what it
	// compares against — `in` and `contains` are `>= low and <= high`, and CQL
	// makes `during` a synonym of `included in`, so all four spellings have to
	// agree about which branch they mean.
	element := e.Left
	if e.Operator == "contains" {
		element = e.Right
	}
	// A choice is a container where a branch is one once converted, as
	// Observation.effective is by its Period. No branch is chosen here: the
	// value says which it is (see evalMembership). With one container among the
	// branches, the element is typed against it as against a plain container.
	if choice, ok := right.(*Choice); ok {
		if forms := c.containerBranches(choice, e.Precision == ""); len(forms) == 1 {
			right = forms[0]
		} else if len(forms) > 1 {
			right = Unknown
		}
	}
	// Only for an interval. The specification splits the two containers on exactly
	// this point:
	//
	//	in an interval: "If the first argument is null, the result is null."
	//	in a list:      "If the first argument is null, the result is true if the
	//	                 list contains any null elements, and false otherwise."
	//
	// So a branch the range is not about is unanswerable, and a branch a list does
	// not hold is simply not in it. Narrowing the list case made
	// `O.value in {190 'mg/dL'}` null while `distinct` and `IndexOf` over the same
	// pair still answered "two values" — the split v1.20.0 drew between a
	// container that has a null to return and one that does not, broken on one
	// side of it.
	if iv, isInterval := right.(*Interval); isInterval {
		c.narrowChoiceOperand(element, left, iv.Point)
	}
	// The Date of a membership in DateTimes is converted, or the Dates the
	// container holds (plan 019).
	container := e.Right
	if e.Operator == "contains" {
		container = e.Left
	}
	c.promoteDateIn(element, left, container, right)
	switch right.(type) {
	case *List, *Interval, unknownType, nil:
		return Boolean
	}
	if n, ok := right.(*Named); ok {
		switch n.Name {
		case "ValueSet", "CodeSystem", "Vocabulary", "Concept", "Any":
			return Boolean
		}
		// A FHIR type that converts to an interval — a Period — is a legal
		// right operand once converted.
		if e.Operator == "contains" {
			if _, ok := c.convertToInterval(e.Left, right); ok {
				return Boolean
			}
		} else if _, ok := c.convertToInterval(e.Right, right); ok {
			return Boolean
		}
	}
	c.reportf(e, SeverityError, "%s is not something a value can be in", right)
	return Boolean
}

// containerBranches are the branches of a choice that are containers once
// converted: an interval, or a list where no precision is stated.
func (c *checker) containerBranches(choice *Choice, lists bool) []Type {
	var forms []Type
	for _, branch := range choice.Types {
		switch form := c.containerForm(branch).(type) {
		case *Interval:
			forms = append(forms, form)
		case *List:
			if lists {
				forms = append(forms, form)
			}
		}
	}
	return forms
}

// inferComponentFrom types `year from x` and its siblings.
func (c *checker) inferComponentFrom(e *ast.DateTimeComponentFrom) Type {
	c.infer(e.Operand)
	switch e.Component {
	case "date":
		return Date
	case "time":
		return Time
	case "timezoneoffset":
		return Decimal
	}
	return Integer
}

// expectStep checks the `per` of an expand or a collapse, which names how wide
// one step is and so has to be a quantity or a number.
//
// Both spellings reach here, so the message names the one the author wrote: a
// diagnostic about a `collapse` that says "expand" sends the reader to the wrong
// line.
//
// This phase inferred it and threw the type away. The evaluator reads a step it
// does not recognize as *no step given*, so `expand {Interval[1, 10]} per 'abc'`
// expanded by one and said nothing — the author got an answer to a question they
// had not asked. Every other way of getting it wrong is reported, and this was the
// hole.
//
// A bare number is allowed because the expansion reads one: over an interval of
// integers `per 2` is two of them, and over quantities it is two of whatever the
// interval is measured in. The temporal spellings — `per day`, `per 2 days`,
// `per hour` — are quantities by the time they reach here.
func (c *checker) expectStep(expr ast.Expression, kind string) {
	t := c.infer(expr)
	if IsUnknown(t) || Equal(t, Any) || Equal(t, Quantity) || isNumeric(t) {
		return
	}
	// A model type that converts to a quantity is fine — the evaluator performs
	// that conversion. A list is not, even though CQL declares a one-element list
	// convertible to its element: this engine does not perform *that* one
	// anywhere, so `{2} + 3` is an error and `per {2}` expanded by one rather than
	// by two. Accepting it here and ignoring it there is the very silence this
	// check exists to close.
	if _, isList := t.(*List); !isList {
		if _, ok := Convertible(t, Quantity, c.model); ok {
			return
		}
	}
	article := "a"
	if kind == "expand" {
		article = "an"
	}
	c.reportf(expr, SeverityError,
		"the step of %s %s is a quantity or a number, not %s", article, kind, t)
}

// inferSetAggregate types `expand` and `collapse`, both of which take a list of
// intervals and answer one.
func (c *checker) inferSetAggregate(e *ast.SetAggregateExpression) Type {
	operand := c.infer(e.Operand)
	if e.Per != nil {
		c.expectStep(e.Per, e.Kind)
	}
	if l, ok := operand.(*List); ok {
		if _, isInterval := l.Element.(*Interval); isInterval {
			return operand
		}
		if e.Kind == "expand" {
			// Expanding a list of intervals per a quantity yields the points
			// themselves when the interval type is not preserved.
			return operand
		}
	}
	return operand
}

// expectTemporalOrNumeric types an operand of a duration or difference, which
// both need something that can be subtracted, and answers the type it has once
// a model type is converted.
func (c *checker) expectTemporalOrNumeric(expr ast.Expression) Type {
	if expr == nil {
		return Unknown
	}
	t := c.infer(expr)
	if named, ok := t.(*Named); ok && named.Model != systemModel && c.model != nil {
		// A FHIR dateTime is a System.DateTime once converted, and every
		// duration between two of them depends on it.
		if converted, ok := c.convertToSystem(expr, named); ok {
			return converted
		}
	}
	return t
}

// convertToSystem applies the model's conversion from a model type to a system
// one, recording it. Where the model declares several, the one this takes is
// the only one that is not itself a model type — conversions do not chain.
func (c *checker) convertToSystem(expr ast.Expression, from *Named) (Type, bool) {
	for _, mc := range c.model.ConversionsFrom(from.String()) {
		target := ParseTypeName(mc.To)
		if !IsSystem(target) {
			continue
		}
		c.convert(expr, Conversion{Cost: costModel, Function: mc.Function, Target: target})
		return target, true
	}
	return nil, false
}

// coerceRecorded records the conversion an expression needs to reach a type,
// without typing it again.
//
// It is what expect() does minus the inference and the diagnostic, for the
// places that work out a common type *from* their parts and only then know what
// each part has to become — the elements of a list, the branches of an if. Those
// cannot use expect: it would walk each part a second time, and reaching the
// common type is never an error, since the common type was derived from them.
func (c *checker) coerceRecorded(expr ast.Expression, want Type) {
	if expr == nil || IsUnknown(want) {
		return
	}
	got, ok := c.types[expr]
	if !ok || IsUnknown(got) || Equal(got, want) {
		return
	}
	if conv, ok := Convertible(got, want, c.model); ok {
		c.convert(expr, conv)
	}
}

// promoteRecorded is coerceRecorded for the places that only promote: it records
// the conversion when it is a numeric promotion, or a Date promotion where dates
// is true, and nothing else.
func (c *checker) promoteRecorded(expr ast.Expression, want Type, dates bool) {
	if expr == nil || IsUnknown(want) {
		return
	}
	if got, ok := c.types[expr]; ok && (NumericPromotion(got, want) || dates && DatePromotion(got, want)) {
		c.coerceRecorded(expr, want)
	}
}

// promoteDate records that an expression of type got is promoted from a Date to
// the DateTime want, directly or inside a list or an interval, and reports
// whether it was. It records nothing else: the comparison and timing operators
// work out which side to convert from the types of both, and a numeric or model
// conversion at those places is not part of plan 019.
func (c *checker) promoteDate(expr ast.Expression, got, want Type) bool {
	if expr == nil || !DatePromotion(got, want) {
		return false
	}
	c.convert(expr, Conversion{Cost: costImplicit, Target: want})
	return true
}

// promoteDatePair promotes whichever of two operands is the Date where the other
// is a DateTime, as the reference translator inserts ToDateTime on the Date
// side of `=`, `<`, `between`, the time phrases, and the operators of two
// intervals or two lists (plan 019).
func (c *checker) promoteDatePair(a ast.Expression, at Type, b ast.Expression, bt Type) {
	if !c.promoteDate(a, at, bt) {
		c.promoteDate(b, bt, at)
	}
}

// promoteDateIn is promoteDatePair for an element and the list or interval that
// holds it, in the direction the translator resolves: the element is promoted
// to the container's element type, or the container to one of the element's.
func (c *checker) promoteDateIn(element ast.Expression, et Type, container ast.Expression, ct Type) {
	var wanted, widened Type
	switch k := ct.(type) {
	case *List:
		wanted, widened = k.Element, &List{Element: et}
	case *Interval:
		wanted, widened = k.Point, &Interval{Point: et}
	default:
		return
	}
	if !c.promoteDate(element, et, wanted) {
		c.promoteDate(container, ct, widened)
	}
}

// expect types an expression and checks it against the type the context needs,
// recording the conversion where one is required and reporting where none
// exists.
func (c *checker) expect(expr ast.Expression, want Type) {
	if expr == nil {
		return
	}
	c.expectTyped(expr, c.infer(expr), want)
}

// expectTyped is expect() for an expression this phase has already typed.
//
// It exists for the callers that work out the type they want *from* their
// operands, and so cannot use expect: inferring is not memoized, so walking an
// operand a second time reports every diagnostic inside it twice. It is the same
// check and the same wording, minus the walk — the pairing coerceRecorded has
// with convert, for the places that also need to be told when nothing reaches.
func (c *checker) expectTyped(expr ast.Expression, got, want Type) {
	if expr == nil || IsUnknown(got) || IsUnknown(want) {
		return
	}
	conv, ok := Convertible(got, want, c.model)
	if !ok {
		c.reportf(expr, SeverityError, "expected %s, got %s", want, got)
		return
	}
	c.convert(expr, conv)
}
