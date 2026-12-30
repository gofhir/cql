package sema

import (
	"fmt"
	"strings"

	"github.com/gofhir/cql/ast"
)

// Result is what one pass over a library decided.
type Result struct {
	// Types is the type of every expression the pass reached, keyed by node.
	// One it reached and could not work out is present, with Unknown: absence
	// means the pass never got there, which is a different thing and worth
	// being able to tell apart. Use TypeOf, which answers Unknown for both.
	Types map[ast.Expression]Type

	// Conversions is where an implicit conversion has to happen for an
	// expression to mean what it says, keyed by the node being converted.
	//
	// The reference translator inserts these into the tree it emits. Recording
	// them beside the tree instead keeps the AST a record of what was written —
	// which is what the ELM importer, the evaluator and the position stamps all
	// assume — while still saying where a FHIRHelpers call belongs.
	//
	// A numeric promotion is recorded here too, with no Function: the Integer
	// in `{1, 2.5}` reaching Decimal is ToDecimal in the reference translator's
	// tree, and a system function, not a FHIRHelpers one. ConversionsByDefine
	// lists only the conversions that call something.
	Conversions map[ast.Expression]Conversion

	// Defines is the type of each named expression in the library.
	Defines map[string]Type

	// ConversionsByDefine is the same information grouped by the definition the
	// conversion falls inside, which is the shape the reference translator's
	// output is compared against: it says what a definition needs converted,
	// not which node needs it.
	ConversionsByDefine map[string][]Conversion

	// DatePromotionsByDefine is how many Date to DateTime promotions each
	// definition holds, the conversions ConversionsByDefine leaves out because
	// they call no function. It is what the reference translator's ToDateTime
	// nodes are compared against, definition by definition (plan 019).
	DatePromotionsByDefine map[string]int

	// Narrowings is the branch a choice-typed operand was read as, keyed by the
	// node, for the places where the surrounding expression decides which branch
	// it is asking about.
	//
	// FHIR stores Observation.value as one of eleven types, and a comparison names
	// which one it means by what it compares against: `O.value >= 190 'mg/dL'` is
	// about the Quantity branch. The reference translator writes that down as
	// `as Quantity`, and `as` is null for a value on another branch — so a row
	// whose value is a CodeableConcept drops out of the query rather than failing
	// it, or being counted as unequal.
	//
	// It cannot be worked out at evaluation. A FHIR string and a written literal
	// are the same value by then, so "did this come from a choice element" has no
	// answer there; only the phase that typed the operand knows.
	Narrowings map[ast.Expression]Type

	// Overloads is the overload of includes, included in and during the static
	// types select, keyed by the timing expression (see Overload).
	Overloads map[ast.Expression]Overload

	// Diagnostics is everything found, in source order.
	Diagnostics Diagnostics
}

// NarrowingFor returns the branch this phase read a choice-typed operand as.
//
// The evaluator asks it to tell "the branch being compared" from "another branch
// of the same element", which are the same value to it otherwise.
func (r *Result) NarrowingFor(expr ast.Expression) (Type, bool) {
	if r == nil || expr == nil {
		return nil, false
	}
	t, ok := r.Narrowings[expr]
	return t, ok
}

// ConversionFor returns the conversion this phase decided an expression needs
// before the context around it can use it.
//
// It is what lets the evaluator apply a decision instead of making one. The
// evaluator can only ask "what does the model convert this value's type to",
// which answers nothing when a type declares more than one conversion and
// nothing at all where the operator never thought to ask — which is most of
// arithmetic and all of comparison.
func (r *Result) ConversionFor(expr ast.Expression) (Conversion, bool) {
	if r == nil || expr == nil {
		return Conversion{}, false
	}
	conv, ok := r.Conversions[expr]
	return conv, ok
}

// TypeOf returns the type inferred for an expression.
func (r *Result) TypeOf(expr ast.Expression) Type {
	if t, ok := r.Types[expr]; ok {
		return t
	}
	return Unknown
}

// Check infers the type of every expression in a library and reports what it
// finds, all of it, in one pass.
//
// It never stops early. An expression it cannot type becomes Unknown, which
// every rule accepts and propagates, so one unresolved name yields one
// diagnostic rather than one per enclosing expression — the recovery the
// reference translator gets from badExpression(), by another route.
//
// The model may be nil. A library that uses no data model still has types, and
// refusing to check it would make the phase unusable for the arithmetic and
// interval tests that need no model at all.
func Check(lib *ast.Library, m Model) *Result {
	c := &checker{
		model:          m,
		lib:            lib,
		types:          map[ast.Expression]Type{},
		conversions:    map[ast.Expression]Conversion{},
		convByDefine:   map[string][]Conversion{},
		datePromotions: map[string]int{},
		narrowings:     map[ast.Expression]Type{},
		overloads:      map[ast.Expression]Overload{},
		defines:        map[string]Type{},
		defNodes:       map[string]*ast.ExpressionDef{},
		funcNodes:      map[string][]*ast.FunctionDef{},
		inProgress:     map[string]bool{},
		params:         map[string]Type{},
		terminology:    map[string]Type{},
	}
	c.run()
	return &Result{
		Types:                  c.types,
		Conversions:            c.conversions,
		Narrowings:             c.narrowings,
		Overloads:              c.overloads,
		ConversionsByDefine:    c.convByDefine,
		DatePromotionsByDefine: c.datePromotions,
		Defines:                c.defines,
		Diagnostics:            c.diags.sorted(),
	}
}

// checker holds one pass's state.
type checker struct {
	model Model
	lib   *ast.Library

	types          map[ast.Expression]Type
	conversions    map[ast.Expression]Conversion
	narrowings     map[ast.Expression]Type
	overloads      map[ast.Expression]Overload
	convByDefine   map[string][]Conversion
	datePromotions map[string]int
	diags          Diagnostics

	defines    map[string]Type
	defNodes   map[string]*ast.ExpressionDef
	funcNodes  map[string][]*ast.FunctionDef
	inProgress map[string]bool

	params      map[string]Type
	terminology map[string]Type // codesystems, valuesets, codes and concepts

	// scopes are the names bound by enclosing constructs: query aliases, let
	// bindings, function operands. Innermost last.
	scopes []map[string]Type

	// implicit is what an unqualified property access resolves against — the
	// query alias in scope, or the context type outside a query. It is what
	// makes `period` mean `Enc.period` inside `from [Encounter] Enc`.
	implicit Type

	currentDefine string
	contextType   Type

	// speculative counts how deep the pass is inside an inference whose
	// findings another pass will arrive at again. See speculate.
	speculative int
}

func (c *checker) run() {
	c.collectTerminology()
	c.collectParameters()
	c.resolveContext()

	for _, fn := range c.lib.Functions {
		c.funcNodes[fn.Name] = append(c.funcNodes[fn.Name], fn)
	}
	for _, def := range c.lib.Statements {
		c.defNodes[def.Name] = def
	}
	c.promoteParameterDefaults()
	// Walk in source order rather than following references, so that a
	// diagnostic's position is the first place a reader would look. Definitions
	// referenced before they are declared are resolved on demand and memoized.
	for _, def := range c.lib.Statements {
		c.typeOfDefine(def.Name)
	}
	for _, fn := range c.lib.Functions {
		c.checkFunction(fn)
	}
}

// collectTerminology records what the vocabulary declarations name. A valueset
// is a ValueSet, and `code in "Diabetes"` needs that to be true statically as
// much as it does at evaluation.
func (c *checker) collectTerminology() {
	for _, cs := range c.lib.CodeSystems {
		c.terminology[cs.Name] = CodeSystem
	}
	for _, vs := range c.lib.ValueSets {
		c.terminology[vs.Name] = ValueSet
	}
	for _, code := range c.lib.Codes {
		c.terminology[code.Name] = Code
	}
	for _, concept := range c.lib.Concepts {
		c.terminology[concept.Name] = Concept
	}
}

func (c *checker) collectParameters() {
	for _, p := range c.lib.Parameters {
		switch {
		case p.Type != nil:
			c.params[p.Name] = c.resolveTypeSpecifier(p.Type)
		case p.Default != nil:
			// A parameter with no declared type is the type of its default,
			// which is how `parameter MP default Interval[...]` is read.
			c.params[p.Name] = c.infer(p.Default)
		default:
			c.params[p.Name] = Unknown
		}
	}
}

// promoteParameterDefaults converts the default of a parameter to its declared
// type, as the translator writes ToDateTime into `parameter MP
// Interval<DateTime> default Interval[@2020-03-01, @2020-03-05]` (probe019p).
// Only the Date promotion and what a declared type with an interval asks are
// recorded, and nothing is checked. It runs once every parameter, function and definition is known, since a default
// may name one declared after it.
func (c *checker) promoteParameterDefaults() {
	for _, p := range c.lib.Parameters {
		if p.Type == nil || p.Default == nil {
			continue
		}
		got, want := c.infer(p.Default), c.params[p.Name]
		conv, ok := Convertible(got, want, c.model)
		if ok && !IsUnknown(got) && marksPoints(want) {
			c.convertToDeclared(p.Default, conv)
			continue
		}
		c.promoteDate(p.Default, got, want)
	}
}

// convertToDeclared is convert for a value given to a declared type. Where the
// type has intervals that say their point type, the conversion is recorded even
// if the value is already inferred to be of it, or holds them in a tuple: an
// element of it may not be. The evaluator converts only the elements of a tuple
// that hold an interval.
func (c *checker) convertToDeclared(expr ast.Expression, conv Conversion) {
	_, recorded := c.conversions[expr]
	got := c.types[expr]
	// What convert records by itself it also counts, and is left to it.
	if c.speculative == 0 && !recorded && conv.Function == "" && !IsUnknown(got) &&
		!DatePromotion(got, conv.Target) && marksPoints(conv.Target) {
		c.conversions[expr] = conv
		return
	}
	c.convert(expr, conv)
}

// resolveContext works out what the context statement names, which is the type
// an unqualified property access resolves against outside a query.
//
// A library may change context part-way through, and the last one wins here
// because the AST does not say which statements followed which context:
// Library.Contexts is a list of its own, detached from Library.Statements.
// Getting that right needs the builder to record the context each definition
// was written under, which is a change to the AST and not to this phase.
func (c *checker) resolveContext() {
	c.contextType = Unknown
	for _, ctx := range c.lib.Contexts {
		name := ctx.Name
		if c.model != nil {
			name = c.model.ContextType(ctx.Name)
		}
		model := ctx.Model
		if model == "" {
			model = c.defaultModel()
		}
		c.contextType = &Named{Model: model, Name: unqualify(name)}
	}
}

// defaultModel is the model a bare type name belongs to: the one the library
// declared with `using`, or System when it declared none.
func (c *checker) defaultModel() string {
	for _, u := range c.lib.Usings {
		if u.Name != "" && u.Name != systemModel {
			return u.Name
		}
	}
	return systemModel
}

// typeOfDefine returns the type of a named expression, computing it on first
// use and remembering it.
//
// A definition that refers to itself is given Unknown rather than being
// followed: the alternative is a stack overflow, and CQL has no recursive
// definitions to lose by refusing.
func (c *checker) typeOfDefine(name string) Type {
	if t, ok := c.defines[name]; ok {
		return t
	}
	def, ok := c.defNodes[name]
	if !ok {
		return Unknown
	}
	if c.inProgress[name] {
		c.reportf(def.Expression, SeverityError, "%s is defined in terms of itself", name)
		c.defines[name] = Unknown
		return Unknown
	}
	c.inProgress[name] = true
	// This is the pass that owns the definition, whoever reaches it first: its
	// type is memoized and no later pass visits it again. A speculative call
	// site that gets here first would drop its findings for good.
	savedSpeculative := c.speculative
	c.speculative = 0
	t := c.isolated(name, func() Type { return c.infer(def.Expression) })
	c.speculative = savedSpeculative
	delete(c.inProgress, name)

	c.defines[name] = t
	return t
}

// isolated runs an inference as though it were the only one in the library:
// with an empty scope stack, the library's context as what unqualified
// properties resolve against, and its own name on any diagnostic.
//
// It exists because inference is re-entrant. A definition may be reached for
// the first time from the middle of another one's query, and a function body
// from a call site inside one — and whatever was in scope there is not in scope
// here. Leaving the caller's scopes in place let a definition resolve a free
// name against the *caller's* query alias: `define Q: [Encounter] E where Later
// is not null` with `define Later: E` typed Later as an Encounter and reported
// nothing, and memoized that. Which of the two was declared first decided
// whether the library checked clean.
func (c *checker) isolated(define string, infer func() Type) Type {
	savedScopes, savedDefine, savedImplicit := c.scopes, c.currentDefine, c.implicit
	c.scopes, c.currentDefine, c.implicit = nil, define, c.contextType
	t := infer()
	c.scopes, c.currentDefine, c.implicit = savedScopes, savedDefine, savedImplicit
	return t
}

// speculate runs an inference whose findings will be arrived at again, and
// drops what it finds on the way.
//
// A function body with no declared return type has to be typed from each call
// site, to bind operands the declaration left untyped — and again by
// checkFunction, which is the pass that owns it. Only one of them may report:
// otherwise a single mistake in a helper comes back once per caller, and a
// conversion inside the helper is filed under whoever called it rather than
// under the helper.
func (c *checker) speculate(infer func() Type) Type {
	c.speculative++
	t := infer()
	c.speculative--
	return t
}

// checkFunction types a function body with its operands in scope. This is the
// pass that owns a body: the diagnostics and conversions inside it are recorded
// here, under the function's own name, however many call sites it has.
func (c *checker) checkFunction(fn *ast.FunctionDef) {
	if fn.Body == nil {
		return // external: the declaration is all there is
	}
	scope := map[string]Type{}
	for _, op := range fn.Operands {
		scope[op.Name] = c.resolveTypeSpecifier(op.Type)
	}
	body := c.isolated(fn.Name, func() Type {
		c.pushScope(scope)
		defer c.popScope()
		return c.infer(fn.Body)
	})

	// A declared return type is a claim about the body, and one worth checking:
	// `define function F() returns Integer: 'x'` is wrong wherever it is called
	// from, and saying so at the definition is the only place it can be fixed.
	if fn.ReturnType == nil {
		return
	}
	declared := c.resolveTypeSpecifier(fn.ReturnType)
	if IsUnknown(declared) || IsUnknown(body) {
		return
	}
	if _, ok := Convertible(body, declared, c.model); !ok {
		c.reportf(fn.Body, SeverityError,
			"%s returns %s but its body is %s", fn.Name, declared, body)
	}
}

// typeOfFunction returns what a function defined in this library returns.
//
// A declared return type is taken at its word; without one the body is typed,
// which needs the operands bound to the argument types, since a function whose
// operand is untyped is only as specific as its call site.
func (c *checker) typeOfFunction(fn *ast.FunctionDef, args []Type) Type {
	if fn.ReturnType != nil {
		return c.resolveTypeSpecifier(fn.ReturnType)
	}
	if fn.Body == nil {
		return Unknown
	}
	key := "function " + fn.Name
	if c.inProgress[key] {
		return Unknown // recursive, and nothing to unwind to
	}
	c.inProgress[key] = true
	scope := map[string]Type{}
	for i, op := range fn.Operands {
		declared := c.resolveTypeSpecifier(op.Type)
		if IsUnknown(declared) && i < len(args) {
			declared = args[i]
		}
		scope[op.Name] = declared
	}
	t := c.speculate(func() Type {
		return c.isolated(fn.Name, func() Type {
			c.pushScope(scope)
			defer c.popScope()
			return c.infer(fn.Body)
		})
	})
	delete(c.inProgress, key)
	return t
}

// --- scopes ---

func (c *checker) pushScope(scope map[string]Type) { c.scopes = append(c.scopes, scope) }
func (c *checker) popScope()                       { c.scopes = c.scopes[:len(c.scopes)-1] }

// bound reports whether a name is bound in scope: an alias, a let or an operand.
func (c *checker) bound(name string) bool {
	_, ok := c.lookup(name)
	return ok
}

// lookup finds a name in the innermost scope that binds it.
func (c *checker) lookup(name string) (Type, bool) {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if t, ok := c.scopes[i][name]; ok {
			return t, true
		}
	}
	return nil, false
}

// --- diagnostics ---

func (c *checker) reportf(at ast.Expression, sev Severity, format string, args ...any) {
	if c.speculative > 0 {
		return
	}
	pos, _ := ast.PositionOf(at)
	c.diags = append(c.diags, Diagnostic{
		Position: pos,
		Severity: sev,
		Message:  fmt.Sprintf(format, args...),
		Define:   c.currentDefine,
	})
}

// convert records that an expression has to be converted before the context it
// sits in can use it.
//
// Recording it twice — once against the node, once against the definition it
// falls inside — is what lets the same decision be read two ways: a rewriter
// needs the node, and a diff against the reference translator needs the
// definition, because that is the granularity its ELM reports.
func (c *checker) convert(expr ast.Expression, conv Conversion) {
	if c.speculative > 0 {
		return
	}
	// A model function followed by a Date promotion is one conversion: the
	// FHIR.date of `Patient.birthDate` reaches a Date through FHIRHelpers.ToDate
	// when an operand converts it, and a DateTime next to a DateTime when the
	// operator it sits in asks for that. The function stays, and the target
	// becomes the DateTime (see eval.applyPlannedConversion).
	if prev, already := c.conversions[expr]; already {
		if prev.Function != "" && DatePromotion(prev.Target, conv.Target) {
			prev.Target = conv.Target
			c.conversions[expr] = prev
			c.retargetByDefine(prev)
			c.datePromotions[c.currentDefine]++
		}
		return
	}
	// A conversion that names no function is recorded only when it is a
	// promotion: a numeric one, which the reference translator writes as
	// ToDecimal and ToQuantity (leaving it unrecorded left `{1, 1.0}` holding an
	// Integer and a Decimal), or Date to DateTime, which it writes as ToDateTime
	// next to a DateTime (plan 019; the decision of the #132 to leave it out is
	// reverted there).
	if conv.Function == "" && !NumericPromotion(c.types[expr], conv.Target) && !DatePromotion(c.types[expr], conv.Target) {
		return
	}
	c.conversions[expr] = conv
	// ConversionsByDefine is the FHIRHelpers calls a definition needs, which is
	// what the reference translator's output is compared against; a promotion
	// calls nothing.
	if conv.Function != "" {
		c.convByDefine[c.currentDefine] = append(c.convByDefine[c.currentDefine], conv)
	}
	if conv.Function == "" && DatePromotion(c.types[expr], conv.Target) {
		c.datePromotions[c.currentDefine]++
	}
}

// retargetByDefine keeps the conversion listed under its definition in step with
// the one recorded against its node, which a Date promotion has just retargeted.
func (c *checker) retargetByDefine(conv Conversion) {
	list := c.convByDefine[c.currentDefine]
	for i := range list {
		if list[i].Function == conv.Function && list[i].Elementwise == conv.Elementwise && DatePromotion(list[i].Target, conv.Target) {
			list[i].Target = conv.Target
			return
		}
	}
}

// narrow records which branch of a choice an expression was read as.
//
// It is recorded against the node and only where the surrounding expression
// settles the question — a comparison names the branch by what it compares
// against. Recording it nowhere else is deliberate: a choice used where any
// branch will do has not been narrowed, and saying it had would make the
// evaluator drop values the expression never excluded.
func (c *checker) narrow(expr ast.Expression, branch Type) {
	if expr == nil || branch == nil || c.speculative > 0 {
		return
	}
	if _, already := c.narrowings[expr]; already {
		return
	}
	c.narrowings[expr] = branch
}

// record remembers an expression's type and hands it back, so that inference
// rules can end in `return c.record(expr, t)`.
func (c *checker) record(expr ast.Expression, t Type) Type {
	if t == nil {
		t = Unknown
	}
	c.types[expr] = t
	return t
}

// --- type specifiers ---

// resolveTypeSpecifier turns what an author wrote into a type.
func (c *checker) resolveTypeSpecifier(spec ast.TypeSpecifier) Type {
	switch s := spec.(type) {
	case nil:
		return Unknown
	case *ast.NamedType:
		return c.resolveNamedType(s)
	case *ast.ListType:
		return &List{Element: c.resolveTypeSpecifier(s.ElementType)}
	case *ast.IntervalType:
		return &Interval{Point: c.resolveTypeSpecifier(s.PointType)}
	case *ast.TupleType:
		elements := make([]TupleElement, 0, len(s.Elements))
		for _, e := range s.Elements {
			elements = append(elements, TupleElement{Name: e.Name, Type: c.resolveTypeSpecifier(e.Type)})
		}
		return NewTuple(elements)
	case *ast.ChoiceType:
		branches := make([]Type, 0, len(s.Types))
		for _, t := range s.Types {
			branches = append(branches, c.resolveTypeSpecifier(t))
		}
		return NewChoice(branches)
	}
	return Unknown
}

// resolveNamedType decides what model an unqualified type name belongs to.
//
// The data model wins where it declares the name, and CQL's own types answer
// for everything else. The two collide in exactly two places — FHIR declares a
// Quantity and a Ratio, and so does CQL — and there the model is what an author
// means: `value as Quantity` inside FHIRHelpers narrows a FHIR choice element,
// and the same file writes `System.Quantity` when it means the other one.
//
// Nothing else collides, because FHIR spells its primitives in lower case:
// `Integer` is System.Integer and FHIR.integer is a different type, spelled
// differently. Which is why this asks the model rather than guessing from a
// list of names.
//
// A qualified name is spelled the way every other route spells it: the model
// qualifier is the first segment and the rest is the name, so
// FHIR.Encounter.Hospitalization is model FHIR and name
// Encounter.Hospitalization — FHIR names a backbone element after the type that
// owns it. The parser divides it the other way, last segment as the name, which
// for a nested type gave model "FHIR.Encounter" and name "Hospitalization":
// identical when printed, a different type when compared, so a parameter
// declared as exactly the argument's type was rejected.
func (c *checker) resolveNamedType(n *ast.NamedType) Type {
	if n == nil || n.Name == "" {
		return Unknown
	}
	if n.Namespace != "" {
		// Two readings of the same text, and the model says which one exists.
		// `FHIR.Encounter.Hospitalization` is model FHIR and name
		// Encounter.Hospitalization; `Encounter.Hospitalization` on its own is
		// that same name with the qualifier left off, not a Hospitalization in a
		// model called Encounter. Deciding it by comparing the first segment
		// against the declared model instead was wrong twice over: a `using`
		// with an alias is referred to by the alias, and a library with no
		// `using` at all still writes FHIR.Period.
		full := n.Namespace + "." + n.Name
		if _, rest, _ := strings.Cut(full, "."); c.model != nil {
			if c.model.HasType(rest) {
				return ParseTypeName(full)
			}
			if c.model.HasType(full) {
				return &Named{Model: c.defaultModel(), Name: full}
			}
		}
		// No model to ask, or neither reading names a type it declares. Take the
		// text as the parser divided it rather than invent a division.
		return &Named{Model: n.Namespace, Name: n.Name}
	}
	model := c.defaultModel()
	if model != systemModel && c.model != nil && c.model.HasType(n.Name) {
		return &Named{Model: model, Name: n.Name}
	}
	if isSystemTypeName(n.Name) {
		return &Named{Model: systemModel, Name: n.Name}
	}
	return &Named{Model: model, Name: n.Name}
}

// systemTypeNames are the type names CQL defines itself.
var systemTypeNames = map[string]bool{
	"Any": true, "Boolean": true, "Integer": true, "Long": true,
	"Decimal": true, "String": true, "Date": true, "DateTime": true,
	"Time": true, "Quantity": true, "Ratio": true, "Code": true,
	"Concept": true, "Vocabulary": true, "ValueSet": true, "CodeSystem": true,
}

func isSystemTypeName(name string) bool { return systemTypeNames[name] }

// IsSystemTypeName reports whether name is a type CQL defines itself, the
// System model's: Any, Integer, Code, ValueSet and the rest.
func IsSystemTypeName(name string) bool { return systemTypeNames[name] }
