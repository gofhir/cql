package eval

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/shopspring/decimal"

	"github.com/gofhir/cql/ast"
	"github.com/gofhir/cql/funcs"
	"github.com/gofhir/cql/sema"
	cqltypes "github.com/gofhir/cql/types"
	fptypes "github.com/gofhir/fhirpath/types"
)

// A comparison that could not be made is null in CQL, and the predicates for it
// live in `types`, where funcs can read the same ones: UndecidableComparison for
// either reason, and AmbiguousTemporalComparison for the temporal one alone. Two
// copies of that rule, one here and one in funcs, had drifted apart until an
// interval operation raised an error where the same question asked of two scalars
// answered null.
//
// The narrow one is asked at exactly four places, each of which does something
// other than return null:
//
//   - temporalEquality, already gated on both values being temporal, so the two
//     questions coincide there and the narrower name says which it means;
//   - compareValues, which retries at the precision both sides state;
//   - membershipAtPrecision, which retries at the precision the phrase named;
//   - listContainsValueTriState, where an undecided pair is two values rather
//     than a null, because a list has no null to hold.
//
// A retry at a shared precision means nothing for two quantities of different
// dimensions, so handing those callers the wider question would be wrong rather
// than merely broad.

// temporalEquality decides equality for two temporal values the same way the
// ordering operators decide their comparison, and reports handled=false for
// anything that is not a pair of temporals.
//
// It exists because Value.Equal answers with a bool and has nowhere to say
// "unknown": @2017-09-01T00:00:00 = @2017-09-01T00:00:00.000 is null in CQL, the
// answer the ordering operators already give for that pair.
//
// It returns the comparison as well as the uncertainty, which is what fixed a
// contradiction. Equal reads the types and Compare reads the values, so a Date
// and a DateTime naming the same day to the same precision were ordered as equal
// and reported as unequal:
//
//	@2020-03-01 <  @2020-03-01T   false     — not less
//	@2020-03-01 >  @2020-03-01T   false     — not greater
//	@2020-03-01 <= @2020-03-01T   true      — less or equal
//	@2020-03-01 >= @2020-03-01T   true      — greater or equal
//	@2020-03-01 =  @2020-03-01T   false     ← cannot be
//
// Four operators placed the pair as equal and the fifth disagreed. There is no
// case in the conformance corpus comparing a Date against a DateTime, so nothing
// external settles it — and nothing needs to, because the engine's own answers do.
// This is how v1.15.2 settled interval equality too.
func temporalEquality(left, right fptypes.Value) (fptypes.Value, bool) {
	if !fptypes.IsTemporal(left) || !fptypes.IsTemporal(right) {
		return nil, false
	}
	cmp, err := cqltypes.CompareTemporal(left, right)
	if cqltypes.AmbiguousTemporalComparison(err) {
		return nil, true // unknown: they agree as far as both are specified
	}
	if err != nil {
		return nil, false // not this function's to answer
	}
	return fptypes.NewBoolean(cmp == 0), true
}

// elementVerdict is what comparing two elements of a container settles.
type elementVerdict int

const (
	elementsEqual elementVerdict = iota
	elementsUnequal
	elementsUnknown
)

// elementEquality compares two values held inside a container, keeping the case
// neither equal nor unequal rather than folding it into one of them.
func elementEquality(a, b fptypes.Value) elementVerdict {
	if a == nil && b == nil {
		return elementsEqual
	}
	if a == nil || b == nil {
		return elementsUnknown
	}
	if cqltypes.ModelAgainstSystem(a, b) {
		return elementsUnequal
	}
	if equal, decided := cqltypes.ModelValuesEqual(a, b); decided {
		if equal {
			return elementsEqual
		}
		return elementsUnequal
	}
	// A bare number held next to a quantity is a quantity of the default unit,
	// the same as anywhere else. Without this a container was less sure than the
	// values it holds rather than more: `150 in {150 '1'}` was true while
	// `{150} = {150 '1'}` was false, and the dimensions check just below could
	// not see a pair it was never shown as two quantities.
	a, b = cqltypes.PairWithQuantity(a, b)
	switch cqltypes.TemporalEquality(a, b) {
	case cqltypes.TemporallyEqual:
		return elementsEqual
	case cqltypes.TemporallyUnequal:
		return elementsUnequal
	case cqltypes.TemporallyUnknown:
		return elementsUnknown
	}
	// Two quantities of different dimensions are the other pair that cannot be
	// settled, and a container may not be more certain than what it holds: with
	// `1 'cm2' = 1 'cm'` null, a list of one of each answering false is the same
	// contradiction one level up that this function exists to remove.
	if incomparableQuantities(a, b) {
		return elementsUnknown
	}
	if v, nested := containerVerdict(a, b); nested {
		return v
	}
	if a.Equal(b) {
		return elementsEqual
	}
	return elementsUnequal
}

// containerVerdict compares two values that hold other values, element by
// element, and reports what their elements settle.
//
// A container cannot be more certain than the values it holds. `=` on a pair of
// DateTimes specified to different precisions is null, and an interval with those
// bounds answered false while `start of` and `end of` on the same pair both
// answered null — the contradiction interval equality was fixed to remove in
// v1.15.2, one level up. Membership is the other case and keeps its own answer:
// it has no null to hold, so two values not known to be equal stay two values.
//
// Order decides, as tuple equality already decided it: an element that differs
// settles the answer even when a later one is unknown, and an unknown one settles
// it when it comes first.
func containerVerdict(left, right fptypes.Value) (elementVerdict, bool) {
	verdictOf := func(pairs [][2]fptypes.Value) elementVerdict {
		for _, p := range pairs {
			switch elementEquality(p[0], p[1]) {
			case elementsUnequal:
				return elementsUnequal
			case elementsUnknown:
				return elementsUnknown
			}
		}
		return elementsEqual
	}

	switch l := left.(type) {
	case cqltypes.List:
		r, ok := right.(cqltypes.List)
		if !ok {
			return elementsUnequal, false
		}
		if len(l.Values) != len(r.Values) {
			return elementsUnequal, true
		}
		pairs := make([][2]fptypes.Value, 0, len(l.Values))
		for i := range l.Values {
			pairs = append(pairs, [2]fptypes.Value{l.Values[i], r.Values[i]})
		}
		return verdictOf(pairs), true

	case cqltypes.Interval:
		r, ok := right.(cqltypes.Interval)
		// An uncertainty is written as a closed interval and answers for itself.
		if !ok {
			return elementsUnequal, false
		}
		if _, isUncertainty := right.(cqltypes.Uncertainty); isUncertainty {
			return elementsUnequal, false
		}
		// An open null is some point, and a closed one of an Integer or a Long not
		// told is one of two: either may be what the other side cannot be.
		if openNull(l) || openNull(r) || cqltypes.EitherPoint(l, r) {
			if a, b := cqltypes.ClosedPair(l, r); a.PointsApart(b) {
				return elementsUnequal, true
			}
		}
		if l.LowClosed != r.LowClosed || l.HighClosed != r.HighClosed {
			if !openNull(l) && !openNull(r) && !cqltypes.EitherPoint(l, r) {
				return elementsUnequal, false
			}
			// The starting or the ending point of an open null is not known, nor
			// that of a closed one of an Integer or a Long, which is not told.
			l, r = cqltypes.ClosedPair(l, r)
			ls, rs := cqltypes.StartPoints(l, r)
			le, re := cqltypes.EndPoints(l, r)
			start, end := elementEquality(ls, rs), elementEquality(le, re)
			// Two closed nulls on a side are the extreme of whichever type it is.
			sameLow := l.Low == nil && r.Low == nil && l.LowClosed && r.LowClosed
			sameHigh := l.High == nil && r.High == nil && l.HighClosed && r.HighClosed
			if sameLow {
				start = elementsEqual
			}
			if sameHigh {
				end = elementsEqual
			}
			switch {
			case start == elementsUnequal || end == elementsUnequal:
				return elementsUnequal, true
			case !sameLow && (ls == nil || rs == nil) || !sameHigh && (le == nil || re == nil):
				return elementsUnknown, true // an unknown next to an unknown too
			case start == elementsUnknown || end == elementsUnknown:
				return elementsUnknown, true
			}
			return elementsEqual, true
		}
		l, r = cqltypes.ClosedPair(l, r)
		return verdictOf([][2]fptypes.Value{{l.Low, r.Low}, {l.High, r.High}}), true

	case cqltypes.Code:
		r, ok := right.(cqltypes.Code)
		if !ok {
			return elementsUnequal, false
		}
		return codeVerdict(l, r), true

	case cqltypes.Concept:
		r, ok := right.(cqltypes.Concept)
		if !ok {
			return elementsUnequal, false
		}
		return conceptVerdict(l, r), true

	case cqltypes.Ratio:
		r, ok := right.(cqltypes.Ratio)
		if !ok {
			return elementsUnequal, false
		}
		return verdictOf([][2]fptypes.Value{
			{l.Numerator, r.Numerator},
			{l.Denominator, r.Denominator},
		}), true
	}
	return elementsUnequal, false
}

// codeVerdict is `=` on two Codes. CQL 1.5 compares a structured type as "a
// conjunction of equality comparisons" of its elements, so, unlike the walk of
// a list, order does not decide: an element that differs makes it false
// wherever it is, and only then an element null on one side makes it null.
// The Java engine (3.26.0 and 5.4.0) answers null whenever an element is null on one side;
// plan 004 follows the specification.
func codeVerdict(a, b cqltypes.Code) elementVerdict {
	return conjunction(
		elementTextVerdict(a.Code, b.Code),
		elementTextVerdict(a.Display, b.Display),
		elementTextVerdict(a.System, b.System),
		elementTextVerdict(a.Version, b.Version),
	)
}

// conceptVerdict is `=` on two Concepts: the conjunction of their codes, a
// list compared in order, and their displays.
func conceptVerdict(a, b cqltypes.Concept) elementVerdict {
	codes := elementsUnequal
	if len(a.Codes) == len(b.Codes) {
		verdicts := make([]elementVerdict, len(a.Codes))
		for i := range a.Codes {
			verdicts[i] = codeVerdict(a.Codes[i], b.Codes[i])
		}
		codes = conjunction(verdicts...)
	}
	return conjunction(codes, elementTextVerdict(a.Display, b.Display))
}

// elementTextVerdict compares two String elements: null on both sides is the
// same, null on one side is unknown, and texts compare exactly.
func elementTextVerdict(a, b *string) elementVerdict {
	switch {
	case a == nil && b == nil:
		return elementsEqual
	case a == nil || b == nil:
		return elementsUnknown
	case *a == *b:
		return elementsEqual
	}
	return elementsUnequal
}

// conjunction is the three-valued and of element comparisons: false if any
// is false, else null if any is null, else true.
func conjunction(verdicts ...elementVerdict) elementVerdict {
	result := elementsEqual
	for _, v := range verdicts {
		switch v {
		case elementsUnequal:
			return elementsUnequal
		case elementsUnknown:
			result = elementsUnknown
		}
	}
	return result
}

// containerEquality is containerVerdict as the `=` operator answers it.
func containerEquality(left, right fptypes.Value) (fptypes.Value, bool) {
	v, handled := containerVerdict(left, right)
	if !handled {
		return nil, false
	}
	if v == elementsUnknown {
		return nil, true
	}
	return fptypes.NewBoolean(v == elementsEqual), true
}

// calendarUCUMQuantities reports whether two values are quantities measured in a
// calendar year or month on one side and the matching UCUM code on the other,
// which is the pairing CQL declines to decide. See funcs.IsCalendarUCUMDurationPair.
func calendarUCUMQuantities(left, right fptypes.Value) bool {
	lq, lok := left.(fptypes.Quantity)
	rq, rok := right.(fptypes.Quantity)
	return lok && rok && funcs.IsCalendarUCUMDurationPair(lq.Unit(), rq.Unit())
}

// incomparableQuantities reports two quantities whose dimensions differ, or whose
// units have no exact conversion, which is a comparison with no answer rather than
// a negative one.
//
// CQL says it twice, once for equality and once for ordering, and names an
// example of each:
//
//	define "QuantityNotEqualIsNull": 3.5 'cm2' != 3.5 'cm'
//	define "QuantityLessIsNull":     3.6 'cm2' < 3.5 'cm'
//
//	"the dimensions of each quantity must be the same, but not necessarily the
//	 unit… Attempting to operate on quantities with invalid units will result in
//	 a null."
//
// The engine gave that pair three different answers: `=` was false, `!=` true,
// and `<` an error that took the whole define with it. One rule, three readings —
// and the conformance corpus has no case for either example, which is why 1823/0
// coexisted with it.
//
// Whether two units are commensurable is fhirpath's question and it answers it:
// Quantity.Decidable is the same predicate its own `=` uses to return empty for
// `1 'kg' = 1 'm'`. Asking it beats a second implementation of unit algebra here,
// and it is the reason this is a small change. It also leaves out a logarithmic,
// tangent or square-root scale against another unit, `2 'B' = 100 '1'`: the
// library has no exact conversion between them, so `=` has no more of an answer
// than `<` has.
//
// Equivalence is deliberately not included. `~` never returns null in CQL — it
// answers whether two values are the same to the precision at hand — so
// `1 'kg' ~ 1 'm'` is false, and fhirpath agrees.
func incomparableQuantities(left, right fptypes.Value) bool {
	lq, lok := left.(fptypes.Quantity)
	rq, rok := right.(fptypes.Quantity)
	return lok && rok && !lq.Decidable(rq)
}

// queryCombo holds one combination of alias bindings from a multi-source query.
type queryCombo struct {
	aliases map[string]fptypes.Value
}

// Evaluator interprets CQL AST nodes.
type Evaluator struct {
	ctx           *Context
	funcs         map[string][]*ast.FunctionDef            // local overloads
	includedFuncs map[string]map[string][]*ast.FunctionDef // alias → name → overloads
}

// NewEvaluator creates a new evaluator for the given context.
//
// The function registries are memoized per library rather than rebuilt here.
// This runs on every user function call, and the official FHIRHelpers declares
// 297 functions: rebuilding those maps per call accounted for 64% of everything
// a measure evaluation allocated.
func NewEvaluator(ctx *Context) *Evaluator {
	return &Evaluator{
		ctx:           ctx,
		funcs:         ctx.functionRegistry(ctx.Library),
		includedFuncs: ctx.includedFunctionRegistry(),
	}
}

// inLibraryScope is the evaluator for a definition's scope — see
// Context.definitionScope — and this one when it already is, as at the top of
// a definition, so that reading one definition from another costs nothing.
func (e *Evaluator) inLibraryScope() *Evaluator {
	if scope := e.ctx.definitionScope(); scope != e.ctx {
		return e.withContext(scope)
	}
	return e
}

// withContext returns a lightweight evaluator sharing the same function registry
// but using a different context. Avoids re-building the funcs map on each iteration.
func (e *Evaluator) withContext(ctx *Context) *Evaluator {
	return &Evaluator{ctx: ctx, funcs: e.funcs, includedFuncs: e.includedFuncs}
}

// EvaluateLibrary evaluates all expression definitions in the library.
func (e *Evaluator) EvaluateLibrary() (map[string]fptypes.Value, error) {
	if e.ctx.Library == nil {
		return nil, fmt.Errorf("no library to evaluate")
	}
	results := make(map[string]fptypes.Value)
	for _, stmt := range e.ctx.Library.Statements {
		e.ctx.StatementContext = stmt.Context
		val, err := e.inLibraryScope().Eval(stmt.Expression)
		if err != nil {
			return nil, fmt.Errorf("error evaluating '%s': %w", stmt.Name, err)
		}
		// A private definition is still evaluated — the public ones may be built
		// on it — but it is not part of what the library offers, so it is not
		// part of what the caller is handed.
		e.ctx.Definitions[stmt.Name] = val
		if stmt.AccessLevel != ast.AccessPrivate {
			results[stmt.Name] = val
		}
	}
	return results, nil
}

// EvaluateExpression evaluates a named expression by name.
func (e *Evaluator) EvaluateExpression(name string) (fptypes.Value, error) {
	// Access is decided from the declaration, before the memoized results are
	// consulted. That cache fills as the library evaluates its own definitions
	// and is pre-seeded with declared codes and concepts, so checking it first
	// let a private definition escape as soon as anything had read it — the
	// same hazard evalIncludedDefinition guards against, on the wrong side of
	// the memo.
	if e.ctx.Library != nil {
		for _, stmt := range e.ctx.Library.Statements {
			if stmt.Name == name && stmt.AccessLevel == ast.AccessPrivate {
				return nil, fmt.Errorf("expression %q is private to the library", name)
			}
		}
	}
	// Check if already evaluated
	if val, ok := e.ctx.Definitions[name]; ok {
		return val, nil
	}
	// Find the expression definition
	if e.ctx.Library != nil {
		for _, stmt := range e.ctx.Library.Statements {
			if stmt.Name != name {
				continue
			}
			e.ctx.StatementContext = stmt.Context
			// In the definition's scope, as a referenced definition is: the
			// scope handed here may sit under a query's aliases.
			val, err := e.inLibraryScope().Eval(stmt.Expression)
			if err != nil {
				return nil, err
			}
			e.ctx.Definitions[name] = val
			return val, nil
		}
	}
	return nil, fmt.Errorf("expression '%s' not found", name)
}

// cancelCheckInterval is how many Eval calls pass between two checks of the Go
// context. Checking on every node would put a channel receive on the hottest
// path in the evaluator; checking never is what let a timeout go unnoticed until
// the whole evaluation had finished.
const cancelCheckInterval = 256

// Eval evaluates a single AST expression node and returns a Value.
//
// It is also where the two bounds on an evaluation are enforced — nesting depth
// and cancellation — because it is the one path every node goes through.
func (e *Evaluator) Eval(expr ast.Expression) (fptypes.Value, error) {
	if expr == nil {
		return nil, nil
	}
	if e.ctx.evalTicks != nil {
		*e.ctx.evalTicks++
		if *e.ctx.evalTicks >= cancelCheckInterval {
			*e.ctx.evalTicks = 0
			if err := e.ctx.checkCanceled(); err != nil {
				return nil, err
			}
		}
	}
	if e.ctx.MaxDepth <= 0 || e.ctx.depth == nil {
		result, err := e.evalAndConvert(expr)
		return result, withPosition(err, expr)
	}
	*e.ctx.depth++
	if *e.ctx.depth > e.ctx.MaxDepth {
		*e.ctx.depth--
		return nil, fmt.Errorf("%w: expression nests deeper than %d", ErrMaxDepthExceeded, e.ctx.MaxDepth)
	}
	result, err := e.evalAndConvert(expr)
	*e.ctx.depth--
	return result, withPosition(err, expr)
}

// evalAndConvert evaluates an expression and applies whatever conversion the
// semantic phase decided it needs.
//
// Doing it here, once, is the whole point. The alternative — and what this
// replaces — is each operator asking the model whether the value it was handed
// needs converting, which meant every operator that nobody thought to teach
// simply did not convert: arithmetic on a FHIR.Quantity failed outright, and
// `Obs.value as FHIR.Quantity = 9.1 'mg'` answered false. The phase decides
// against the node, so applying it against the node covers every context the
// node can appear in, including the ones no operator inspects — an element of a
// list, an argument, a branch of an if.
func (e *Evaluator) evalAndConvert(expr ast.Expression) (fptypes.Value, error) {
	result, err := e.eval(expr)
	if err != nil || result == nil || e.ctx.Plan == nil {
		return result, err
	}
	conv, ok := e.ctx.Plan.ConversionFor(expr)
	if !ok {
		return result, nil
	}
	return e.applyPlannedConversion(conv, result)
}

// applyPlannedConversion runs one decided conversion over a value.
//
// A conversion that fails to produce anything leaves the value alone rather
// than turning it into null: the phase decides from types, and a value that
// does not fit what it expected — a list where a single value was inferred,
// most of all — is better handed on unconverted, to fail at the operator that
// actually cares, than silently emptied here.
func (e *Evaluator) applyPlannedConversion(conv sema.Conversion, v fptypes.Value) (fptypes.Value, error) {
	if conv.Function == "" {
		promoted, err := e.promoteDates(promoteNumbers(v, conv.Target), conv.Target)
		return promoted, err
	}
	// A model conversion may be followed by a numeric promotion, and the target
	// says so: FHIR.integer reaching a Decimal is FHIRHelpers.ToInteger and
	// then ToDecimal, as the reference translator writes it. Applying only the
	// function left `Coalesce(FHIR.integer { value: 1 }, 2.5)` an Integer.
	var converted fptypes.Value
	var err error
	if conv.Elementwise {
		converted, err = e.convertEachElement(conv, v)
	} else {
		converted, err = e.callConversion(conv.Function, v)
	}
	if err != nil {
		return nil, err
	}
	if converted == nil {
		return v, nil
	}
	// A model function may be followed by a Date promotion as well: a FHIR.date
	// reaching a DateTime is FHIRHelpers.ToDate and then ToDateTime.
	if promotesNumbers(conv.Target) {
		converted = promoteNumbers(converted, conv.Target)
	}
	return e.promoteDates(converted, conv.Target)
}

// promoteDates applies the Date promotion the semantic phase recorded, following
// the shape of the type it promotes to as promoteNumbers does: each element of a
// list, both bounds of an interval, or the value itself. A Date is converted
// with ToDateTime and placed at the request's offset like any DateTime entering
// the engine, as the explicit `ToDateTime` is (plan 019); a value that is not a
// Date is left as it is.
func (e *Evaluator) promoteDates(v fptypes.Value, to sema.Type) (fptypes.Value, error) {
	promoted, _, err := e.promoteDatesIn(v, to)
	return promoted, err
}

func (e *Evaluator) promoteDatesIn(v fptypes.Value, to sema.Type) (fptypes.Value, bool, error) {
	switch t := to.(type) {
	case *sema.List:
		list, ok := v.(cqltypes.List)
		if !ok {
			return v, false, nil
		}
		var out fptypes.Collection
		for i, el := range list.Values {
			promoted, changed, err := e.promoteDatesIn(el, t.Element)
			if err != nil {
				return nil, false, err
			}
			if changed && out == nil {
				out = make(fptypes.Collection, len(list.Values))
				copy(out, list.Values[:i])
			}
			if out != nil {
				out[i] = promoted
			}
		}
		if out == nil {
			return v, false, nil
		}
		return cqltypes.NewList(out), true, nil
	case *sema.Tuple:
		tuple, ok := v.(cqltypes.Tuple)
		if !ok {
			return v, false, nil
		}
		var out map[string]fptypes.Value
		for _, el := range t.Elements {
			// An element with no interval is left as written.
			if !sema.HoldsInterval(el.Type) {
				continue
			}
			promoted, changed, err := e.promoteDatesIn(tuple.Elements[el.Name], el.Type)
			if err != nil {
				return nil, false, err
			}
			if !changed {
				continue
			}
			if out == nil {
				out = maps.Clone(tuple.Elements)
			}
			out[el.Name] = promoted
		}
		if out == nil {
			return v, false, nil
		}
		tuple.Elements = out
		return tuple, true, nil
	case *sema.Interval:
		iv, ok := v.(cqltypes.Interval)
		if !ok {
			return v, false, nil
		}
		low, lowChanged, err := e.promoteDatesIn(iv.Low, t.Point)
		if err != nil {
			return nil, false, err
		}
		high, highChanged, err := e.promoteDatesIn(iv.High, t.Point)
		if err != nil {
			return nil, false, err
		}
		if !lowChanged && !highChanged {
			return v, false, nil
		}
		return iv.WithBounds(low, high), true, nil
	}
	if !sema.Equal(to, sema.DateTime) {
		return v, false, nil
	}
	date, ok := v.(fptypes.Date)
	if !ok {
		return v, false, nil
	}
	converted, err := funcs.ToDateTime(date)
	if err != nil || converted == nil {
		return v, false, err
	}
	return e.situate(converted), true, nil
}

// promoteNumbers applies a numeric promotion the semantic phase recorded — the
// ones it records without a function, see sema.NumericPromotion — following
// the shape of the type it promotes to: each element of a list, both bounds of
// an interval, or the value itself. `{1, 1.0}` is a List<Decimal>, `if c then
// 1 else 2.5` a Decimal and `{1 'mg', 2}` a list of two Quantities, as the
// reference translator makes them by inserting ToDecimal and ToQuantity.
//
// A value that is not the number the phase expected is left as it is, the way
// a conversion that produces nothing leaves it.
func promoteNumbers(v fptypes.Value, to sema.Type) fptypes.Value {
	promoted, _ := promoteNumbersIn(v, to)
	return promoted
}

// promoteNumbersIn is promoteNumbers reporting whether anything changed, which
// is how a list knows whether to copy itself. Comparing the values instead
// panics on the ones Go cannot compare — a list or a Concept holds a slice.
func promoteNumbersIn(v fptypes.Value, to sema.Type) (fptypes.Value, bool) {
	switch t := to.(type) {
	case *sema.List:
		list, ok := v.(cqltypes.List)
		if !ok {
			return v, false
		}
		var out fptypes.Collection
		for i, el := range list.Values {
			promoted, changed := promoteNumbersIn(el, t.Element)
			if changed && out == nil {
				out = make(fptypes.Collection, len(list.Values))
				copy(out, list.Values[:i])
			}
			if out != nil {
				out[i] = promoted
			}
		}
		if out == nil {
			return v, false
		}
		return cqltypes.NewList(out), true
	case *sema.Tuple:
		tuple, ok := v.(cqltypes.Tuple)
		if !ok {
			return v, false
		}
		var out map[string]fptypes.Value
		for _, el := range t.Elements {
			// An element with no interval is left as written.
			if !sema.HoldsInterval(el.Type) {
				continue
			}
			promoted, changed := promoteNumbersIn(tuple.Elements[el.Name], el.Type)
			if !changed {
				continue
			}
			if out == nil {
				out = maps.Clone(tuple.Elements)
			}
			out[el.Name] = promoted
		}
		if out == nil {
			return v, false
		}
		tuple.Elements = out
		return tuple, true
	case *sema.Interval:
		iv, ok := v.(cqltypes.Interval)
		if !ok {
			return v, false
		}
		// A Long interval says so: its bounds are the same values.
		if isNamedType(t.Point, sema.Long) {
			// v, not iv: boxing an unchanged one allocates.
			if long := ofLongs(iv); long.Point != iv.Point {
				return long, true
			}
			return v, false
		}
		low, lowChanged := promoteNumbersIn(iv.Low, t.Point)
		high, highChanged := promoteNumbersIn(iv.High, t.Point)
		if !lowChanged && !highChanged && (iv.Point == cqltypes.PointUnknown || !promotesNumbers(t.Point)) {
			return v, false
		}
		return iv.WithBounds(low, high).OfPoint(cqltypes.PointUnknown), true
	}
	switch {
	case v == nil:
		return nil, false
	case sema.Equal(to, sema.Decimal):
		if i, ok := v.(fptypes.Integer); ok {
			return fptypes.NewDecimalFromInt(i.Value()), true
		}
	case sema.Equal(to, sema.Quantity):
		switch v.(type) {
		case fptypes.Integer, fptypes.Decimal:
			return fptypes.NewQuantityFromDecimal(toDecimal(v), "1"), true
		}
	}
	return v, false
}

// promotesNumbers reports whether a type has a Decimal or a Quantity in it —
// one a number could be promoted to — so a model conversion to anything else
// is not walked a second time for nothing.
func promotesNumbers(t sema.Type) bool {
	switch t := t.(type) {
	case *sema.List:
		return promotesNumbers(t.Element)
	case *sema.Interval:
		return promotesNumbers(t.Point)
	case *sema.Tuple:
		return slices.ContainsFunc(t.Elements, func(el sema.TupleElement) bool { return promotesNumbers(el.Type) })
	}
	return sema.Equal(t, sema.Decimal) || sema.Equal(t, sema.Quantity)
}

// convertEachElement applies a conversion to every element of a collection,
// which is what a List<FHIR.Period> reaching List<Interval<DateTime>> needs:
// the function converts a Period, not a list of them, and calling it on the
// list would be calling it on the wrong thing.
func (e *Evaluator) convertEachElement(conv sema.Conversion, v fptypes.Value) (fptypes.Value, error) {
	if iv, ok := v.(cqltypes.Interval); ok {
		// An interval converts at its boundaries: Interval<FHIR.Quantity>
		// reaching Interval<System.Quantity> converts the two points, and
		// calling the function on the interval yields nothing at all.
		low, err := e.callConversion(conv.Function, iv.Low)
		if err != nil {
			return nil, err
		}
		high, err := e.callConversion(conv.Function, iv.High)
		if err != nil {
			return nil, err
		}
		if low == nil && high == nil {
			return v, nil
		}
		converted := iv
		if low != nil {
			converted.Low = low
		}
		if high != nil {
			converted.High = high
		}
		return converted, nil
	}
	list, ok := v.(cqltypes.List)
	if !ok {
		// Inferred as a list and evaluated as a single value: convert it as
		// one rather than refusing, since a one-element list and its element
		// are the same thing to CQL.
		single := sema.Conversion{Function: conv.Function}
		if list, isList := conv.Target.(*sema.List); isList {
			single.Target = list.Element
		}
		return e.applyPlannedConversion(single, v)
	}
	out := make(fptypes.Collection, 0, len(list.Values))
	for _, item := range list.Values {
		converted, err := e.callConversion(conv.Function, item)
		if err != nil {
			return nil, err
		}
		if converted == nil {
			converted = item
		}
		out = append(out, converted)
	}
	return cqltypes.List{Values: out}, nil
}

func (e *Evaluator) eval(expr ast.Expression) (result fptypes.Value, err error) {
	if tl := e.ctx.TraceListener; tl != nil {
		tl.OnEnter(expr)
		defer func() { tl.OnExit(expr, result, err) }()
	}
	switch n := expr.(type) {
	case *ast.Literal:
		return e.evalLiteral(n)
	case *ast.IdentifierRef:
		return e.evalIdentifierRef(n)
	case *ast.BinaryExpression:
		return e.evalBinary(n)
	case *ast.UnaryExpression:
		return e.evalUnary(n)
	case *ast.IfThenElse:
		return e.evalIfThenElse(n)
	case *ast.CaseExpression:
		return e.evalCase(n)
	case *ast.IsExpression:
		return e.evalIs(n)
	case *ast.AsExpression:
		return e.evalAs(n)
	case *ast.BooleanTestExpression:
		return e.evalBooleanTest(n)
	case *ast.FunctionCall:
		return e.evalFunctionCall(n)
	case *ast.MemberAccess:
		return e.evalMemberAccess(n)
	case *ast.IndexAccess:
		return e.evalIndexAccess(n)
	case *ast.Retrieve:
		return e.evalRetrieve(n)
	case *ast.Query:
		return e.evalQuery(n)
	case *ast.IntervalExpression:
		return e.evalIntervalExpr(n)
	case *ast.TupleExpression:
		return e.evalTupleExpr(n)
	case *ast.ListExpression:
		return e.evalListExpr(n)
	case *ast.CodeExpression:
		return e.evalCodeExpr(n)
	case *ast.ConceptExpression:
		return e.evalConceptExpr(n)
	case *ast.ExternalConstant:
		return e.evalExternalConstant(n)
	case *ast.ThisExpression:
		return e.ctx.This, nil
	case *ast.IndexExpression:
		return fptypes.NewInteger(int64(e.ctx.Index)), nil
	case *ast.TotalExpression:
		return e.ctx.Total, nil
	case *ast.MembershipExpression:
		return e.evalMembership(n)
	case *ast.BetweenExpression:
		return e.evalBetween(n)
	case *ast.DurationBetween:
		return e.evalDurationBetween(n)
	case *ast.DifferenceBetween:
		return e.evalDifferenceBetween(n)
	case *ast.DateTimeComponentFrom:
		return e.evalDateTimeComponentFrom(n)
	case *ast.ConvertExpression:
		return e.evalConvert(n)
	case *ast.CastExpression:
		return e.evalCast(n)
	case *ast.TypeExtent:
		return e.evalTypeExtent(n)
	case *ast.InstanceExpression:
		return e.evalInstanceExpr(n)
	case *ast.TimingExpression:
		return e.evalTimingExpr(n)
	case *ast.SetAggregateExpression:
		return e.evalSetAggregate(n)
	case *ast.DurationOf:
		operand, err := e.Eval(n.Operand)
		if err != nil {
			return nil, err
		}
		operand, err = e.coerceToSystem(operand)
		if err != nil {
			return nil, err
		}
		if iv, ok := operand.(cqltypes.Interval); ok {
			return e.measureStartToEnd(n, iv, func(start, end fptypes.Value) (fptypes.Value, error) {
				return funcs.DurationBetweenAt(start, end, n.Precision, e.evaluationFrame())
			})
		}
		return nil, nil
	case *ast.DifferenceOf:
		operand, err := e.Eval(n.Operand)
		if err != nil {
			return nil, err
		}
		operand, err = e.coerceToSystem(operand)
		if err != nil {
			return nil, err
		}
		if iv, ok := operand.(cqltypes.Interval); ok {
			return e.measureStartToEnd(n, iv, func(start, end fptypes.Value) (fptypes.Value, error) {
				return funcs.DifferenceBetweenAt(start, end, n.Precision, e.evaluationFrame())
			})
		}
		return nil, nil
	default:
		return nil, fmt.Errorf("unsupported expression type: %T", expr)
	}
}

// ---------------------------------------------------------------------------
// Literal evaluation
// ---------------------------------------------------------------------------

func (e *Evaluator) evalLiteral(n *ast.Literal) (fptypes.Value, error) {
	switch n.ValueType {
	case ast.LiteralNull:
		return nil, nil
	case ast.LiteralBoolean:
		return fptypes.NewBoolean(n.Value == "true"), nil
	case ast.LiteralString:
		return fptypes.NewString(n.Value), nil
	case ast.LiteralInteger:
		v, err := strconv.ParseInt(n.Value, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid integer: %s", n.Value)
		}
		// CQL integers are 32-bit: valid range is -2^31 to 2^31-1
		if v < math.MinInt32 || v > math.MaxInt32 {
			return nil, fmt.Errorf("integer overflow: %s", n.Value)
		}
		return fptypes.NewInteger(v), nil
	case ast.LiteralLong:
		v, err := strconv.ParseInt(n.Value, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid long: %s", n.Value)
		}
		return fptypes.NewInteger(v), nil
	case ast.LiteralDecimal:
		// At most 28 integer digits and 8 places of value (plan 011).
		if err := validateCQLDecimal(n.Value); err != nil {
			return nil, err
		}
		return fptypes.NewDecimal(n.Value)
	case ast.LiteralDate:
		return fptypes.NewDate(n.Value)
	case ast.LiteralDateTime:
		// Strip trailing 'T' when no time component follows (e.g., "2015-02-10T" -> "2015-02-10")
		dtVal := strings.TrimSuffix(n.Value, "T")
		dt, err := cqltypes.NewDateTime(dtVal)
		if err != nil {
			return nil, err
		}
		// CQL: "If no timezone offset is supplied, the timezone offset of the
		// evaluation request timestamp is assumed." A written offset is left
		// alone, and this does not rewrite what the value prints as — 22
		// conformance cases require a bare literal to evaluate to itself.
		//
		// Without it a comparison the engine could not place had no answer, which
		// is right for FHIRPath and wrong here: FHIRPath makes the default a
		// policy decision and provides none, CQL names it.
		_, seconds := e.ctx.EvaluationTimestamp.Zone()
		return cqltypes.WithDefaultOffset(dt, time.Duration(seconds)*time.Second), nil
	case ast.LiteralTime:
		// Time carries no finer precision than the millisecond, so anything written past
		// the third fractional digit is dropped rather than rejected: @T23:59:59.10000 is
		// @T23:59:59.100.
		timeVal := n.Value
		if dotIdx := strings.LastIndex(timeVal, "."); dotIdx >= 0 {
			if frac := timeVal[dotIdx+1:]; len(frac) > 3 {
				timeVal = timeVal[:dotIdx+1] + frac[:3]
			}
		}
		t, err := cqltypes.NewTime(timeVal)
		if err != nil {
			return nil, err
		}
		// Validate time component ranges
		if t.Hour() > 23 || t.Minute() > 59 || t.Second() > 59 || t.Millisecond() > 999 {
			return nil, fmt.Errorf("invalid time: %s", n.Value)
		}
		return t, nil
	case ast.LiteralQuantity:
		return fptypes.NewQuantity(n.Value)
	case ast.LiteralRatio:
		// Two Quantity literals and a ':' (plan 014, decision D), each read
		// as a Quantity literal is: a calendar keyword unquoted, or a unit
		// UCUM does not know, is as valid here as there. It was a String.
		left, right, ok := funcs.RatioSides(n.Value)
		if !ok {
			return nil, fmt.Errorf("invalid ratio: %s", n.Value)
		}
		numerator, err := ratioSide(left)
		if err != nil {
			return nil, err
		}
		denominator, err := ratioSide(right)
		if err != nil {
			return nil, err
		}
		return cqltypes.NewRatio(numerator, denominator), nil
	default:
		return fptypes.NewString(n.Value), nil
	}
}

// ratioSide reads a side of a Ratio literal as a Quantity literal, and a
// number written without a unit has "a unit of '1' (the default unit)" (CQL
// 1.5.3, Appendix B, ToQuantity), as in `1:2`.
func ratioSide(s string) (fptypes.Quantity, error) {
	q, err := fptypes.NewQuantity(s)
	if err != nil || q.Unit() != "" {
		return q, err
	}
	return fptypes.NewQuantityFromDecimal(q.Value(), "1"), nil
}

// ---------------------------------------------------------------------------
// Identifier resolution
// ---------------------------------------------------------------------------

func (e *Evaluator) evalIdentifierRef(n *ast.IdentifierRef) (fptypes.Value, error) {
	// Inside a sort key an unqualified identifier names a column of the result,
	// and the column wins over a query alias of the same name: in
	// `({Tuple{A: 1}}) A sort by A` the key is the column, not the whole tuple.
	if e.ctx.InSortKey {
		if v, ok := e.elementOf(e.ctx.This, n.Name, n); ok {
			return v, nil
		}
	}
	val, ok := e.ctx.ResolveIdentifier(n.Name)
	if ok {
		return val, nil
	}
	// Check if the identifier refers to the context resource type (e.g. "Patient").
	// In CQL, `context Patient` makes `Patient` resolve to the current context resource.
	if e.ctx.Library != nil && len(e.ctx.ContextValue) > 0 {
		for _, ctxDef := range e.ctx.Library.Contexts {
			if ctxDef.Name == n.Name {
				obj := e.ctx.GetContextObject()
				if obj != nil {
					return obj, nil
				}
			}
		}
	}

	// Lazily evaluate library expression definitions referenced by name.
	// This handles CQL like: define "A": true  define "B": "A" and false
	// where "B" references "A" via IdentifierRef.
	//
	// A definition is the library's, and evaluates in the library's scope, not
	// in the query or the function it is referenced from. In the caller's, an
	// alias or an operand of the caller stood in for a name of the definition:
	// with `define Y: 1` and `define D: Y + 1`, `({10}) Y return D` was {11},
	// where it is {2} — and the 11 was memoized as D for everything after.
	if e.ctx.Library != nil {
		for _, stmt := range e.ctx.Library.Statements {
			if stmt.Name == n.Name {
				result, err := e.inLibraryScope().Eval(stmt.Expression)
				if err != nil {
					return nil, wrapUnlessLimit(err, "evaluating referenced expression %q", n.Name)
				}
				e.ctx.Definitions[n.Name] = result
				return result, nil
			}
		}
	}
	// A parameter the caller did not supply falls back to its declared default.
	// The default is an expression — CQL allows `default Interval[@2020-01-01,
	// @2020-12-31]` — so it is evaluated here rather than at parse time, and
	// cached, since ChildScope shares the parameter map with its parent.
	//
	// A parameter declared with neither a default nor a supplied value is null,
	// not an error: declaring an optional parameter is legitimate, and null is
	// what the rest of CQL does with a missing value.
	if e.ctx.Library != nil {
		for _, p := range e.ctx.Library.Parameters {
			if p.Name != n.Name {
				continue
			}
			if p.Default == nil {
				return nil, nil
			}
			// In the library's scope, as a definition is: an alias of the
			// parameter's name stood in for it, and was cached as its value.
			result, err := e.inLibraryScope().Eval(p.Default)
			if err != nil {
				return nil, wrapUnlessLimit(err, "evaluating default for parameter %q", n.Name)
			}
			if p.Type != nil && e.ctx.Plan == nil {
				result, _ = e.asDeclared(result, p.Type, e.ctx.Library, false)
			}
			e.ctx.Parameters[n.Name] = result
			return result, nil
		}
	}
	// A sort key naming no column of *this* element is null, not an error: an
	// optional FHIR element is absent from some resources and present on others,
	// and `[Patient] P sort by birthDate` must not fail on the ones without it.
	// Whether the key names nothing anywhere is decided once by sortKeyIsTypo,
	// before any comparison happens.
	if e.ctx.InSortKey {
		return nil, nil
	}
	// Anywhere else, a name that resolves to nothing is a mistake: answering
	// with the name itself hides it behind a plausible-looking String.
	return nil, fmt.Errorf("unknown identifier %q", n.Name)
}

// evaluationNow renders the evaluation's frozen timestamp as a value, for the
// operators that take an "as of" argument and would otherwise read the clock.
// An age computed against a different instant than Today() answers in the same
// expression is the same inconsistency, one function further out.
func (e *Evaluator) evaluationNow() fptypes.Value {
	v, err := funcs.NowAt(e.ctx.EvaluationTimestamp)
	if err != nil {
		return nil
	}
	return v
}

// isUnconvertedFHIR reports whether a value is still a FHIR object after
// coercion had its chance, which means no conversion was declared for it or its
// type could not be told — an empty object has nothing to infer a type from.
func isUnconvertedFHIR(v fptypes.Value) bool {
	_, ok := v.(*fptypes.ObjectValue)
	return ok
}

// retrieveLimit is what a provider is asked for: one more than the caller will
// accept.
//
// Asking for exactly the maximum makes the refusal below unreachable — a
// provider that honors the limit returns exactly that many rows, len(results)
// never exceeds it, and the population is silently truncated, which is the one
// outcome the limit exists to prevent. One extra row is how the engine can tell
// "there were more" from "that was all".
func retrieveLimit(maxSize int) int {
	if maxSize <= 0 {
		return 0
	}
	return maxSize + 1
}

// libraryName is a library's declared name, or "" when it is anonymous.
func libraryName(lib *ast.Library) string {
	if lib == nil || lib.Identifier == nil {
		return ""
	}
	return lib.Identifier.Name
}

// wrapUnlessLimit adds context to an evaluation error, except when the error is
// one of the resource limits.
//
// Those two travel up through as many frames as the expression was deep, and
// each frame naming itself is what turned `define A: A` into a 380 KB error
// message once the depth limit made ten thousand levels reachable. The limit
// errors already say everything useful, so they are passed through untouched.
func wrapUnlessLimit(err error, format string, args ...interface{}) error {
	if errors.Is(err, ErrMaxDepthExceeded) || errors.Is(err, ErrMaxRetrieveSizeExceeded) ||
		errors.Is(err, ErrMaxExpandSizeExceeded) {
		return err
	}
	return fmt.Errorf(fmt.Sprintf(format, args...)+": %w", err)
}

// choiceProperty reads an element that FHIR names after its type. A choice like
// Observation.effective is stored as effectiveDateTime or effectivePeriod, never
// as `effective`, so the model is what says which spellings to look for.
//
// This is the spelling the published measures use — 36 uses of `.effective`, 10 of
// `.onset` and 16 of `.performed` across the 19 eCQM libraries, against zero of any
// concrete one.
func (e *Evaluator) choiceProperty(v fptypes.Value, name string) (fptypes.Value, bool) {
	obj, isObject := v.(*fptypes.ObjectValue)
	if !isObject || e.ctx.ModelInfo == nil {
		return nil, false
	}
	path := obj.Type() + "." + name
	if !e.ctx.ModelInfo.IsChoiceType(path) {
		return nil, false
	}
	ei, known := e.ctx.ModelInfo.ElementInfoByPath(path)
	if !known {
		return nil, false
	}
	for _, choiceType := range ei.ChoiceTypes {
		// FHIR names the branch for its type with the first letter capitalized,
		// and the model spells the primitive types in lower case: FHIR.dateTime
		// is the type, effectiveDateTime is the field.
		suffix := choiceType
		if idx := strings.LastIndex(choiceType, "."); idx >= 0 {
			suffix = choiceType[idx+1:]
		}
		found := obj.GetCollection(name + capitalizeFirst(suffix))
		if found.Count() == 0 {
			continue
		}
		// The branch that matched is the declared type of what was just read, so a
		// FHIR dateTime written without a time is a DateTime here too.
		for i, val := range found {
			found[i] = e.situate(AsDeclaredType(choiceType, val))
		}
		if found.Count() == 1 {
			return found[0], true
		}
		return cqltypes.NewList(found), true
	}
	return nil, false
}

// elementOf reads a named element off a value, reporting whether the value has
// one at all.
//
// It is the whole of what "a name applied to a single value" means in this
// engine — a list is member access's to read through, entry by entry, and is
// not a row with columns (see elementOfEach) — and it is one function because
// the language has three spellings for it and they have to answer alike:
//
//	sort by effective         the only one CQL allows — "alias references are
//	                          neither required nor allowed in the sort"
//	sort by $this.effective    the accessor the sort clause does provide
//	O.effective                a member access, and `sort by O.effective`, which
//	                           this engine accepts although the spec does not
//
// The conformant spelling was the one going through the poorer reader, and it
// disagreed with the other two about three things, each measured:
//
//	({1 'mg'}) X sort by value    error: unknown sort key "value"
//	({1 'mg'}) X sort by X.value  1 'mg'
//
//	recordedDate is Date          true   — read raw, as the JSON typed it
//	C.recordedDate is Date        false  — a DateTime, as the model declares it
//
// and, unmeasured but structural, a DateTime read without an offset that nothing
// placed at the request's — the population v1.20.0 exists to keep empty.
//
// The value returned is therefore the one a member access would give, promoted
// and placed. What the caller does with "absent" is its own: a member access
// answers null, and a sort key tells a typo from an optional element by it.
//
// `at` is the expression the name was written as, and may be nil. It is used
// only to ask the semantic phase what type it inferred; the model answers the
// same question without it, and is the half that works across library
// boundaries.
func (e *Evaluator) elementOf(v fptypes.Value, name string, at ast.Expression) (fptypes.Value, bool) {
	// `.value` on a system primitive is the primitive itself. The official
	// ModelInfo models FHIR.string as an object with a value element, so the
	// official FHIRHelpers is written as coding.code.value — while the evaluator
	// navigates raw JSON, where coding.code already is the scalar. This bridges
	// the two without wrapping every primitive.
	//
	// The rule is deliberately narrow. If `.value` on any value returned that
	// value, a mistyped someString.value would stop failing and quietly answer
	// the string, turning a typo into a silence.
	if name == "value" && isSystemPrimitive(v) {
		return v, true
	}
	// The clinical types carry named elements too. Materializing Code and
	// Concept as real values rather than labeled Tuples took their member
	// access away with them, and `ToConcept(x).codes` is exactly what the
	// official FHIRHelpers is written against.
	switch src := v.(type) {
	case cqltypes.Code:
		switch name {
		case "code":
			return optionalElement(src.Code), true
		case "system":
			return optionalElement(src.System), true
		case "display":
			return optionalElement(src.Display), true
		case "version":
			return optionalElement(src.Version), true
		}
	case cqltypes.Ratio:
		switch name {
		case "numerator":
			return src.Numerator, true
		case "denominator":
			return src.Denominator, true
		}
	case cqltypes.Concept:
		switch name {
		case "codes":
			codes := make(fptypes.Collection, 0, len(src.Codes))
			for _, c := range src.Codes {
				codes = append(codes, c)
			}
			return cqltypes.NewList(codes), true
		case "display":
			return optionalElement(src.Display), true
		}
	}
	// A System.Quantity has value and unit elements. FHIRHelpers.ToQuantity
	// returns one, and `FHIRHelpers.ToQuantity(o.valueQuantity).value` is a
	// common enough shape that it is worth naming: without this the accessor
	// answered null on a perfectly good Quantity.
	if q, ok := v.(fptypes.Quantity); ok {
		switch name {
		case "value":
			return newDecimalFromD(q.Value()), true
		case "unit":
			return optionalString(q.Unit()), true
		}
	}
	switch src := v.(type) {
	case cqltypes.Tuple:
		return src.Get(name)
	case *fptypes.ObjectValue:
		// The value comes out of JSON, where a FHIR dateTime and a FHIR date are
		// both a string; the model is what says which. See asPlannedType.
		result := src.GetCollection(name)
		// The owner's type is only needed when there is a Date to reconsider,
		// and src.Type() infers it by walking the object's fields — paying that
		// on every member access cost more than the whole promotion saves.
		for i, val := range result {
			if _, isDate := val.(fptypes.Date); isDate {
				result[i] = e.asPlannedType(at, src.Type(), name, val)
			}
			// Every DateTime out of JSON is placed at the request's offset, not
			// only the ones promoted from a Date above. A value that already
			// states an offset is untouched. See situate.
			result[i] = e.situate(result[i])
		}
		switch result.Count() {
		case 0:
			// FHIR names a choice element after its type: Observation.effective is
			// written effectiveDateTime or effectivePeriod, never `effective`.
			return e.choiceProperty(src, name)
		case 1:
			return result[0], true
		default:
			return cqltypes.NewList(result), true
		}
	}
	return nil, false
}

// elementOfEach reads a named element off every entry of a list.
//
// A name applied to a list is a query over it: the reference translator writes
// `Patient.name.family` as
//
//	Patient.name $this where $this.family is not null return all $this.family
//
// and wraps it in Flatten when the element itself repeats, as `given` does. So
// the answer is a list, without the entries whose element is null, with
// duplicates kept, one level flatter — and an empty list when no entry has one.
// Flatten keeps nulls inside an entry's list: `({Tuple{a: {1, null}}}).a` is
// {1, null}, as both reference engines answer.
//
// A repeating FHIR element arrives as a list only with two or more entries;
// with one it is that entry, and the name is read off it directly. Before this
// a list had no elements at all, so a patient with two names had a null
// `Patient.name.family` and a Count(Patient.name.period) of 0.
//
// It is member access's, not elementOf's. elementOf also answers whether a
// name is a column of a sort row, and a row that is a list has no columns:
// `sort by a` over list rows is rejected by the translator, while
// `sort by $this.a` is a member access and navigates.
//
// Whether an entry's element is flattened is decided by its value, where the
// translator decides it by the element's type. Over FHIR data and valid CQL the
// two agree: an element is a list exactly when it is declared to repeat. They
// part only on lists the translator refuses — `({Tuple{a: 1}, Tuple{a: {2}}}).a`
// is a list of Any, which has no element a.
//
// An entry that is itself a list is read through the same way. The translator
// rejects `({{Tuple{a: 1}}}).a`, but the semantic phase accepts it and types it
// List<Integer> — see propertyOf — and skipping the entry made the value {}
// where the type promised the 1.
func (e *Evaluator) elementOfEach(src cqltypes.List, name string, at ast.Expression) fptypes.Value {
	out := make(fptypes.Collection, 0, len(src.Values))
	for _, item := range src.Values {
		var v fptypes.Value
		if nested, ok := item.(cqltypes.List); ok {
			v = e.elementOfEach(nested, name, at)
		} else {
			v, _ = e.elementOf(item, name, at)
		}
		switch v := v.(type) {
		case nil:
		case cqltypes.List:
			out = append(out, v.Values...)
		default:
			out = append(out, v)
		}
	}
	return cqltypes.NewList(out)
}

// ---------------------------------------------------------------------------
// Binary operators
// ---------------------------------------------------------------------------

func (e *Evaluator) evalBinary(n *ast.BinaryExpression) (fptypes.Value, error) {
	// Short-circuit for logical operators
	switch n.Operator {
	case ast.OpAnd:
		left, err := e.Eval(n.Left)
		if err != nil {
			return nil, err
		}
		if isFalse(left) {
			return fptypes.NewBoolean(false), nil
		}
		right, err := e.Eval(n.Right)
		if err != nil {
			return nil, err
		}
		if left == nil || right == nil {
			if isFalse(right) {
				return fptypes.NewBoolean(false), nil
			}
			return nil, nil
		}
		return fptypes.NewBoolean(isTrue(left) && isTrue(right)), nil

	case ast.OpOr:
		left, err := e.Eval(n.Left)
		if err != nil {
			return nil, err
		}
		if isTrue(left) {
			return fptypes.NewBoolean(true), nil
		}
		right, err := e.Eval(n.Right)
		if err != nil {
			return nil, err
		}
		if left == nil || right == nil {
			if isTrue(right) {
				return fptypes.NewBoolean(true), nil
			}
			return nil, nil
		}
		return fptypes.NewBoolean(isTrue(left) || isTrue(right)), nil

	case ast.OpImplies:
		left, err := e.Eval(n.Left)
		if err != nil {
			return nil, err
		}
		if isFalse(left) {
			return fptypes.NewBoolean(true), nil
		}
		right, err := e.Eval(n.Right)
		if err != nil {
			return nil, err
		}
		if isTrue(left) {
			if right == nil {
				return nil, nil
			}
			return fptypes.NewBoolean(isTrue(right)), nil
		}
		// left is null
		if isTrue(right) {
			return fptypes.NewBoolean(true), nil
		}
		return nil, nil
	}

	left, err := e.Eval(n.Left)
	if err != nil {
		return nil, err
	}
	right, err := e.Eval(n.Right)
	if err != nil {
		return nil, err
	}

	// Comparing or equating values means comparing what they stand for, so a FHIR
	// value reaching one of these is converted the way the model says — the same
	// step the timing operators, the membership operators and the interval
	// accessors already take.
	//
	// The semantic phase converts these where it can, and for a FHIR choice
	// element it cannot: `Observation.value` is typed Choice<FHIR.Quantity,
	// FHIR.CodeableConcept, FHIR.string, …> and there is no way to say at compile
	// time which branch the data will carry, so which conversion applies is not
	// decidable there. It is decidable here, where the value is in hand.
	//
	//	LDL.value >= 190 'mg/dL'   errored: cannot compare Quantity
	//	LDL.value  = 190 'mg/dL'   answered false
	//
	// while `LDL.valueQuantity >= 190 'mg/dL'` — the same element, named by its
	// branch, which the phase types as a plain FHIR.Quantity — answered correctly.
	// The second of those is the worse one: an error gets looked at, and a measure
	// quietly reporting false does not. FHIR347 decides an exclusion on that line.
	switch n.Operator {
	case ast.OpEqual, ast.OpNotEqual, ast.OpLess, ast.OpLessOrEqual,
		ast.OpGreater, ast.OpGreaterOrEqual:
		// A choice element is asked about one branch, and a row on another branch
		// is not being asked about at all. Tested before the conversion below,
		// which is what erases the branch: an ObjectValue still says
		// "CodeableConcept" here and says "Concept" afterwards.
		//
		// Equivalence is deliberately not in this list, and its absence is the
		// same rule it takes everywhere else: `~` never returns null in CQL, so a
		// value on another branch is simply not equivalent. A first pass had it
		// here and made `O.value ~ 190 'mg/dL'` null, which the two existing
		// assertions about `~` did not catch because they compare quantities
		// rather than branches.
		if e.onAnotherBranch(n.Left, left) || e.onAnotherBranch(n.Right, right) {
			return nil, nil
		}
		fallthrough
	case ast.OpEquivalent, ast.OpNotEquivalent:
		if left, err = e.coerceToSystem(left); err != nil {
			return nil, err
		}
		if right, err = e.coerceToSystem(right); err != nil {
			return nil, err
		}
	}

	// Null propagation for most operators
	if left == nil || right == nil {
		switch n.Operator {
		case ast.OpEqual, ast.OpNotEqual, ast.OpLess, ast.OpLessOrEqual, ast.OpGreater, ast.OpGreaterOrEqual:
			return nil, nil
		case ast.OpEquivalent:
			return fptypes.NewBoolean(left == nil && right == nil), nil
		case ast.OpNotEquivalent:
			return fptypes.NewBoolean(left != nil || right != nil), nil
		case ast.OpUnion:
			// For a list the null is an empty list, and the union is the other
			// operand's unique elements: "if either argument is null, it is
			// considered an empty list". The static type says it is a list, so
			// a repeating FHIR element with one entry, which arrives
			// unwrapped, is still one: its union with an absent element was
			// null before. For an interval, union with null is null. A single
			// value that is neither (scalarShape) is the other operand as it
			// is. Two nulls are null, unless their static types say they were
			// lists, which `(null as List<Integer>)` does.
			switch e.setShape(n, left, right) {
			case listShape:
				return e.evalSetOp(ast.OpUnion, left, right)
			case scalarShape:
				if left == nil {
					return right, nil
				}
				return left, nil
			}
			return nil, nil
		case ast.OpConcatenate:
			ls, rs := "", ""
			if left != nil {
				ls = left.String()
			}
			if right != nil {
				rs = right.String()
			}
			return fptypes.NewString(ls + rs), nil
		case ast.OpExcept:
			// A null second argument of a list except is an empty list, and
			// the result is still the first list's unique elements. Interval
			// except with a null is null, which is what the reference engine
			// answers; it used to return the interval. A single value that is
			// neither is itself, as for union. A null first argument is null.
			if left == nil {
				return nil, nil
			}
			switch e.setShape(n, left, nil) {
			case listShape:
				return e.evalSetOp(ast.OpExcept, left, nil)
			case scalarShape:
				return left, nil
			}
			return nil, nil
		case ast.OpIntersect:
			// list intersect null = null
			return nil, nil
		case ast.OpIn, ast.OpContains:
			// CQL: null in/contains needs special handling — pass through to evalInContains
			return e.evalInContains(n.Operator, left, right)
		case ast.OpAdd:
			// CQL: string + null = null (null propagation for string concat too)
			return nil, nil
		default:
			return nil, nil
		}
	}

	// A bare number next to a quantity is a quantity of the default unit, which is
	// a fact about the number rather than about any one operator.
	//
	// Only equality is named here, and the ordering operators are deliberately
	// absent: every ordering in this engine reaches CompareTemporal, which applies
	// the rule once for all of them. Naming them here as well was measured and
	// changed nothing — including the interval-against-scalar paths, which take
	// their own route. Equality does not pass through there, so it is applied here.
	//
	// And it is per operator rather than to every pair on the way in, because
	// concatenation renders what it is given: `150 + ' mg'` must not start
	// producing "150 '1' mg".
	switch n.Operator {
	case ast.OpEqual, ast.OpNotEqual, ast.OpEquivalent, ast.OpNotEquivalent:
		left, right = cqltypes.PairWithQuantity(left, right)
	}

	switch n.Operator {
	case ast.OpEqual:
		// CQL: Tuple equality returns null if any element comparison involves null
		if lt, lok := left.(cqltypes.Tuple); lok {
			if rt, rok := right.(cqltypes.Tuple); rok {
				return tupleEqual(lt, rt)
			}
		}
		if calendarUCUMQuantities(left, right) || incomparableQuantities(left, right) {
			return nil, nil
		}
		if res, handled := temporalEquality(left, right); handled {
			return res, nil
		}
		if res, handled := uncertainEquality(left, right); handled {
			return res, nil
		}
		if res, handled := containerEquality(left, right); handled {
			return res, nil
		}
		return fptypes.NewBoolean(cqltypes.EqualValues(left, right)), nil
	case ast.OpNotEqual:
		if lt, lok := left.(cqltypes.Tuple); lok {
			if rt, rok := right.(cqltypes.Tuple); rok {
				eq, err := tupleEqual(lt, rt)
				if err != nil {
					return nil, err
				}
				if eq == nil {
					return nil, nil
				}
				return fptypes.NewBoolean(!isTrue(eq)), nil
			}
		}
		if calendarUCUMQuantities(left, right) || incomparableQuantities(left, right) {
			return nil, nil
		}
		if res, handled := temporalEquality(left, right); handled {
			if res == nil {
				return nil, nil
			}
			return fptypes.NewBoolean(!isTrue(res)), nil
		}
		if res, handled := uncertainEquality(left, right); handled {
			if res == nil {
				return nil, nil
			}
			return fptypes.NewBoolean(!isTrue(res)), nil
		}
		if res, handled := containerEquality(left, right); handled {
			if res == nil {
				return nil, nil
			}
			return fptypes.NewBoolean(!isTrue(res)), nil
		}
		return fptypes.NewBoolean(!cqltypes.EqualValues(left, right)), nil
	case ast.OpEquivalent:
		// CQL: Tuple equivalence with different shapes is an error
		if lt, lok := left.(cqltypes.Tuple); lok {
			if rt, rok := right.(cqltypes.Tuple); rok {
				if len(lt.Elements) != len(rt.Elements) {
					return nil, fmt.Errorf("tuple equivalence requires tuples with the same elements")
				}
			}
		}
		return fptypes.NewBoolean(cqlEquivalent(left, right)), nil
	case ast.OpNotEquivalent:
		// CQL: Tuple equivalence with different shapes is an error
		if lt, lok := left.(cqltypes.Tuple); lok {
			if rt, rok := right.(cqltypes.Tuple); rok {
				if len(lt.Elements) != len(rt.Elements) {
					return nil, fmt.Errorf("tuple equivalence requires tuples with the same elements")
				}
			}
		}
		return fptypes.NewBoolean(!cqlEquivalent(left, right)), nil

	case ast.OpLess, ast.OpLessOrEqual, ast.OpGreater, ast.OpGreaterOrEqual:
		// An uncertainty answers where the whole range agrees and null where it
		// straddles the value, which is what the corpus asks of `months between
		// … > 5`. An interval takes the same path: the comparison is about the
		// range either way.
		if iv, ok := asRange(left); ok {
			return compareIntervalWithScalar(iv, right, n.Operator)
		}
		if iv, ok := asRange(right); ok {
			// Flip the comparison direction
			flipped := n.Operator
			switch flipped {
			case ast.OpLess:
				flipped = ast.OpGreater
			case ast.OpLessOrEqual:
				flipped = ast.OpGreaterOrEqual
			case ast.OpGreater:
				flipped = ast.OpLess
			case ast.OpGreaterOrEqual:
				flipped = ast.OpLessOrEqual
			}
			return compareIntervalWithScalar(iv, left, flipped)
		}

		cmp, err := cqltypes.CompareTemporal(left, right)
		if err != nil {
			// Either reason a comparison could not be made: a precision or offset
			// one side states and the other does not, or two quantities with no
			// unit both can be stated in — `3.6 'cm2' < 3.5 'cm'` is the
			// specification's own QuantityLessIsNull.
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			// A pair that cannot be ordered and did not come from a narrowed
			// choice is an authoring mistake — `1 'mg' >= 'abc'` — and still
			// fails. The branch case is decided above, from the plan, before the
			// conversion erases the evidence.
			return nil, err
		}
		switch n.Operator {
		case ast.OpLess:
			return fptypes.NewBoolean(cmp < 0), nil
		case ast.OpLessOrEqual:
			return fptypes.NewBoolean(cmp <= 0), nil
		case ast.OpGreater:
			return fptypes.NewBoolean(cmp > 0), nil
		case ast.OpGreaterOrEqual:
			return fptypes.NewBoolean(cmp >= 0), nil
		}

	case ast.OpAdd, ast.OpSubtract, ast.OpMultiply, ast.OpDivide, ast.OpDiv, ast.OpMod, ast.OpPower:
		v, err := e.evalArithmetic(n.Operator, left, right)
		return e.withinInteger(n, v, err)

	case ast.OpConcatenate:
		return fptypes.NewString(left.String() + right.String()), nil

	case ast.OpXor:
		return fptypes.NewBoolean(isTrue(left) != isTrue(right)), nil

	case ast.OpUnion:
		return e.evalSetOperation(n, left, right, funcs.IntervalUnion)
	case ast.OpIntersect:
		return e.evalSetOperation(n, left, right, funcs.IntervalIntersect)
	case ast.OpExcept:
		return e.evalSetOperation(n, left, right, funcs.IntervalExcept)

	case ast.OpIn, ast.OpContains:
		return e.evalInContains(n.Operator, left, right)
	}

	return nil, fmt.Errorf("unsupported binary operator: %d", n.Operator)
}

// ---------------------------------------------------------------------------
// Arithmetic
// ---------------------------------------------------------------------------

func (e *Evaluator) evalArithmetic(op ast.BinaryOp, left, right fptypes.Value) (fptypes.Value, error) {
	// Handle uncertainty intervals: Interval op scalar → apply op to both bounds
	leftRange, leftIsRange := asRange(left)
	rightRange, rightIsRange := asRange(right)
	if leftIsRange || rightIsRange {
		// div and mod are not supported on uncertainty intervals
		if op == ast.OpDiv || op == ast.OpMod {
			return nil, fmt.Errorf("integer division (div/mod) is not supported on uncertainty intervals")
		}
		// Uncertain in, uncertain out: an arithmetic result built from a value
		// the engine could not pin down cannot be pinned down either, and it has
		// to stay distinguishable from an interval for equality and the
		// aggregates to keep answering correctly.
		uncertain := isUncertainty(left) || isUncertainty(right)
		if leftIsRange {
			return intervalArithmetic(e, leftRange, right, op, false, uncertain)
		}
		return intervalArithmetic(e, rightRange, left, op, true, uncertain)
	}

	// Try integer arithmetic first
	li, liOk := left.(fptypes.Integer)
	ri, riOk := right.(fptypes.Integer)
	if liOk && riOk {
		lv, rv := li.Value(), ri.Value()
		// Past the 64 bits a Long holds is null, where it wrapped; the 32 of
		// an Integer are the static type's, and withinInteger's.
		switch op {
		case ast.OpAdd:
			return exactInteger(li.AddExact(ri))
		case ast.OpSubtract:
			return exactInteger(li.SubtractExact(ri))
		case ast.OpMultiply:
			return exactInteger(li.MultiplyExact(ri))
		case ast.OpDivide:
			if rv == 0 {
				return nil, nil // CQL: divide by zero returns null
			}
			return newDecimalFromD(funcs.DivideScaled(decimal.NewFromInt(lv), decimal.NewFromInt(rv))), nil
		case ast.OpDiv:
			if rv == 0 {
				return nil, nil
			}
			return exactInteger(li.Div(ri))
		case ast.OpMod:
			if rv == 0 {
				return nil, nil
			}
			return fptypes.NewInteger(lv % rv), nil
		case ast.OpPower:
			// The operator is the function: one implementation, so `^` and
			// Power agree. A negative power of an Integer is a fraction — 2 ^ -1
			// is the Decimal 0.5, where truncating made it 0 — and one past int64
			// is null, where converting the float wrapped it.
			return funcs.Power(left, right)
		}
	}

	// String + String → concatenation
	if op == ast.OpAdd {
		if ls, lok := left.(fptypes.String); lok {
			if rs, rok := right.(fptypes.String); rok {
				return fptypes.NewString(ls.Value() + rs.Value()), nil
			}
		}
	}

	// DateTime/Date/Time ± Quantity (temporal arithmetic)
	if isTemporalType(left) {
		if rq, ok := right.(fptypes.Quantity); ok {
			amount := int(rq.Value().IntPart())
			unit := rq.Unit()
			switch op {
			case ast.OpAdd:
				return funcs.DateAdd(left, amount, unit)
			case ast.OpSubtract:
				return funcs.DateAdd(left, -amount, unit)
			default:
				return nil, fmt.Errorf("unsupported operator for temporal arithmetic")
			}
		}
	}

	// Quantity ± Quantity
	lq, lqOk := left.(fptypes.Quantity)
	rq, rqOk := right.(fptypes.Quantity)
	// A bare number added to a quantity is a quantity: "when invoked with mixed
	// Decimal and Quantity arguments, the Decimal argument will be implicitly
	// converted to Quantity", and "when a quantity has no units specified, it is
	// treated as a quantity with the default unit ('1')".
	//
	// Only for `+` and `-`. Multiplication and division are the other paragraph,
	// where a bare number scales rather than converts: `2 * 1 'cm'` is 2 'cm', and
	// promoting the 2 would make it 2 '1.cm'.
	//
	// Without this the pair fell through to decimal arithmetic, where a Quantity
	// reads as zero — so `1 + 1 'cm'` answered **1**, the quantity dropped in
	// silence, while `1 'cm' + 1` raised an error. The guard that caught the
	// zero-reading existed on the left operand and not on the right.
	if op == ast.OpAdd || op == ast.OpSubtract {
		if lqOk && !rqOk && isNumeric(right) {
			rq, rqOk = fptypes.NewQuantityFromDecimal(toDecimal(right), "1"), true
		} else if rqOk && !lqOk && isNumeric(left) {
			lq, lqOk = fptypes.NewQuantityFromDecimal(toDecimal(left), "1"), true
		}
	}
	if lqOk && rqOk {
		switch op {
		case ast.OpAdd:
			return quantitySum(cqltypes.AddQuantities(lq, rq, false))
		case ast.OpSubtract:
			return quantitySum(cqltypes.AddQuantities(lq, rq, true))
		case ast.OpMultiply:
			resultVal := lq.Value().Mul(rq.Value())
			resultUnit := multiplyUnits(lq.Unit(), rq.Unit())
			return fptypes.NewQuantityFromDecimal(resultVal, resultUnit), nil
		case ast.OpDivide:
			if rq.Value().IsZero() {
				return nil, nil
			}
			resultVal := lq.Value().Div(rq.Value())
			resultUnit := divideUnits(lq.Unit(), rq.Unit())
			return fptypes.NewQuantityFromDecimal(resultVal, resultUnit), nil
		case ast.OpDiv, ast.OpMod:
			// `div` and `mod` keep the left operand's unit, so the right one has to
			// be stated in it first. Neither did, and both read the two magnitudes
			// as written:
			//
			//	4 'cm' div 2 'm'   was 2 'cm'   — 4 cm div 200 cm is 0
			//	5 'cm' mod 2 'm'   was 1 'cm'   — 5 cm mod 200 cm is 5
			//	1 'cm' div 1 's'   was 1 'cm'   — no unit either can be stated in
			//
			// The first two are wrong for units that convert, which is not about
			// dimensions at all; the third is this change's rule, answered with a
			// number. Converting first settles all three, and it is the same step
			// Add and Subtract take through Quantity.Add.
			rhs, ok := rq.ConvertTo(lq.Unit())
			if !ok {
				return nil, nil
			}
			if rhs.Value().IsZero() {
				return nil, nil
			}
			// A remainder is in the dimension it was taken from, so `mod` keeps the
			// unit: 1 m mod 30 cm is 0.1 m.
			if op == ast.OpMod {
				return fptypes.NewQuantityFromDecimal(lq.Value().Mod(rhs.Value()), lq.Unit()), nil
			}
			// The quotient keeps the left operand's unit, which reads oddly — a
			// whole-number quotient is a count, and `100 'cm' div 30 'cm'` says 3
			// centimeters where it means three times — but it is not this
			// engine's to decide. The conformance corpus settles it:
			//
			//	TruncatedDivide10By5DQuantity: 10.0 'g' div 5.0 'g' = 2.0 'g'
			//
			// A first attempt here asked divideUnits for a dimensionless '1', on
			// the reasoning above, and the corpus said no. What was wrong was the
			// magnitude, not the label.
			// QuoRem truncates exactly; Div rounded to 16 places first, so a
			// quotient just below a whole number became it.
			quotient, _ := lq.Value().QuoRem(rhs.Value(), 0)
			return fptypes.NewQuantityFromDecimal(quotient, lq.Unit()), nil
		default:
			return nil, fmt.Errorf("unsupported operator for quantity arithmetic")
		}
	}
	// Quantity * or / numeric
	if lqOk {
		rd := toDecimal(right)
		switch op {
		case ast.OpMultiply:
			return lq.Multiply(rd), nil
		case ast.OpDivide:
			// "or the right argument is 0, the result is null" (CQL 1.5.3,
			// Appendix B, Divide), as a Quantity divisor is above.
			if rd.IsZero() {
				return nil, nil
			}
			return lq.Divide(rd)
		}
	}
	// numeric * Quantity
	if rqOk {
		ld := toDecimal(left)
		if op == ast.OpMultiply {
			return rq.Multiply(ld), nil
		}
	}

	// Fall back to decimal arithmetic
	ld := toDecimal(left)
	rd := toDecimal(right)
	// toDecimal reads anything it does not recognize as zero, so an operand that
	// is not a number has to be caught before that zero becomes an answer. The
	// check existed for the left operand only, and the asymmetry showed:
	//
	//	1 'cm' ^ 2   error
	//	2 ^ 1 'cm'   1        — 2 ^ 0, the quantity read as zero
	//
	// It is the same asymmetry that made `1 + 1 'cm'` answer 1 while `1 'cm' + 1`
	// failed. Addition and subtraction no longer reach here for that pair, because
	// a bare number beside a quantity is now a quantity; every other operator
	// does, and there is nothing to promote it to.
	if !isNumeric(left) && ld.IsZero() {
		return nil, fmt.Errorf("cannot perform arithmetic on %s", left.Type())
	}
	if !isNumeric(right) && rd.IsZero() {
		return nil, fmt.Errorf("cannot perform arithmetic on %s", right.Type())
	}

	// A Decimal result is brought to the Decimal scale where the reference
	// engine brings it — not after a subtraction. See funcs.ScaleDecimal.
	switch op {
	case ast.OpAdd:
		return newDecimalFromD(funcs.ScaleDecimal(ld.Add(rd))), nil
	case ast.OpSubtract:
		return newDecimalFromD(ld.Sub(rd)), nil
	case ast.OpMultiply:
		return newDecimalFromD(funcs.ScaleDecimal(ld.Mul(rd))), nil
	case ast.OpDivide:
		if rd.IsZero() {
			return nil, nil
		}
		return newDecimalFromD(funcs.DivideScaled(ld, rd)), nil
	case ast.OpDiv:
		if rd.IsZero() {
			return nil, nil
		}
		// QuoRem truncates exactly. Div rounded to 16 places first, so a
		// quotient just below a whole number became it before IntPart saw it.
		//
		// A Decimal, as div(Decimal, Decimal) is, and an Integer argument
		// converted to one: it answered an Integer, so `7.0 div 2` was 3 where
		// both reference engines answer 3.0, and a quotient past int64 but
		// within the Decimal range was null. Past that range it is, as a result
		// that cannot be represented.
		quotient, _ := ld.QuoRem(rd, 0)
		if !funcs.WithinDecimal(quotient) {
			return nil, nil
		}
		return newDecimalFromD(quotient), nil
	case ast.OpMod:
		if rd.IsZero() {
			return nil, nil
		}
		// Scaled, as the reference engine scales a remainder: Exp(1.0) mod 1.0
		// is 0.71828182 there.
		return newDecimalFromD(funcs.ScaleDecimal(ld.Mod(rd))), nil
	case ast.OpPower:
		// See funcs.Power, which this is: a whole-number power computed exactly,
		// any other through the float, and null where there is no number.
		return funcs.Power(left, right)
	}
	return nil, nil
}

// ---------------------------------------------------------------------------
// Set operations
// ---------------------------------------------------------------------------

// evalSetOperation is union, intersect or except of two present operands: the
// interval operation, intervalOp, when setShape says the operation is one and
// both operands convert to intervals, and the list operation otherwise.
func (e *Evaluator) evalSetOperation(n *ast.BinaryExpression, left, right fptypes.Value,
	intervalOp func(a, b cqltypes.Interval) (fptypes.Value, error),
) (fptypes.Value, error) {
	if e.setShape(n, left, right) != listShape {
		lIv, rIv, ok, err := e.asIntervals(left, right)
		if err != nil {
			return nil, err
		}
		if ok {
			return intervalOp(lIv, rIv)
		}
	}
	return e.evalSetOp(n.Operator, left, right)
}

func (e *Evaluator) evalSetOp(op ast.BinaryOp, left, right fptypes.Value) (fptypes.Value, error) {
	lc := toCollection(left)
	rc := toCollection(right)
	stop := e.ctx.newCanceler()
	var result fptypes.Collection
	switch op {
	case ast.OpUnion:
		result = nullSafeUnion(lc, rc, stop)
	case ast.OpIntersect:
		result = nullSafeIntersect(lc, rc, stop)
	case ast.OpExcept:
		result = nullSafeExclude(lc, rc, stop)
	default:
		return nil, nil
	}
	if stop.err != nil {
		return nil, stop.err
	}
	return cqltypes.NewList(result), nil
}

// The list set operations. All three are defined with set semantics — "each
// element will appear in the result at most once" — and compare elements by
// equality with nulls equal to one another, as distinct does. Union keeps each
// first occurrence across both lists; except and intersect test the first list
// against an index of the whole second (keepFirst). Long lists go through a
// valueIndex, so that none searches one list for each element of the other.

// nullSafeUnion is the unique elements of both lists, the first list's first.
// It used to append the first list whole and add only the second's new
// elements, so {1, 1, 2} union {2} kept both ones.
func nullSafeUnion(lc, rc fptypes.Collection, stop *canceler) fptypes.Collection {
	result := make(fptypes.Collection, 0, len(lc)+len(rc))
	if len(lc)+len(rc) <= distinctPairwiseUpTo {
		for _, c := range []fptypes.Collection{lc, rc} {
			for _, item := range c {
				if !nullSafeContains(result, item) {
					result = append(result, item)
				}
			}
		}
		return result
	}
	return indexedUnion(lc, rc, result, stop)
}

// indexedUnion is nullSafeUnion through a valueIndex, appending to result. It
// is its own function so that it can be held to the pairwise answer.
func indexedUnion(lc, rc, result fptypes.Collection, stop *canceler) fptypes.Collection {
	kept := newValueIndex()
	for _, c := range []fptypes.Collection{lc, rc} {
		for _, item := range c {
			if !stop.step() {
				return result
			}
			if kept.addIfAbsent(item) {
				result = append(result, item)
			}
		}
	}
	return result
}

// distinctList is a list's distinct elements, stopped by a cancellation of the
// evaluation, which a list of intervals long enough can outlast: every one is
// compared with every other.
func (e *Evaluator) distinctList(c fptypes.Collection) (fptypes.Value, error) {
	stop := e.ctx.newCanceler()
	result := nullSafeDistinct(c, stop)
	if stop.err != nil {
		return nil, stop.err
	}
	return cqltypes.NewList(result), nil
}

// nullSafeExclude is the unique elements of the first list that the second
// does not hold. It used to keep every element of the first not in the
// second, duplicates included, so {1, 1, 2} except {3} kept both ones.
//
// Each element of the first is tested against the whole second list, its
// duplicates included, and against what has been kept: with an equality that
// is not transitive, testing against the second list's distinct elements
// alone could let through one equal to a duplicate that was dropped.
func nullSafeExclude(lc, rc fptypes.Collection, stop *canceler) fptypes.Collection {
	return keepFirst(lc, rc, false, stop)
}

// nullSafeIntersect is the unique elements of the first list that the second
// also holds.
func nullSafeIntersect(lc, rc fptypes.Collection, stop *canceler) fptypes.Collection {
	return keepFirst(lc, rc, true, stop)
}

// keepFirst is the unique elements of lc whose presence in rc is inRC: except
// keeps those absent from rc, intersect those present. Short lists are
// compared pairwise; long ones through a valueIndex of all of rc. The result
// is never nil, so that an empty except reads as the empty union does.
func keepFirst(lc, rc fptypes.Collection, inRC bool, stop *canceler) fptypes.Collection {
	// Pairwise costs len(lc)·len(rc) comparisons for membership and up to
	// len(lc)² more for the result's own duplicates; an index costs a key for
	// every element of both. Both terms have to be small: bounding the first
	// alone sent `Population except Exclusions` with no exclusions — an empty
	// second list — down the pairwise path, quadratic in the population, where
	// it had been linear: 4000 encounters took 700 ms.
	if len(lc) <= 1 || (len(lc) <= distinctPairwiseUpTo && len(lc)*len(rc) <= distinctPairwiseUpTo*distinctPairwiseUpTo) {
		result := make(fptypes.Collection, 0, len(lc))
		for _, item := range lc {
			if nullSafeContains(rc, item) == inRC && !nullSafeContains(result, item) {
				result = append(result, item)
			}
		}
		return result
	}
	return indexedKeepFirst(lc, rc, inRC, stop)
}

// indexedKeepFirst is keepFirst through a valueIndex. It is its own function
// so that it can be held to the pairwise answer on lists of any length.
func indexedKeepFirst(lc, rc fptypes.Collection, inRC bool, stop *canceler) fptypes.Collection {
	result := make(fptypes.Collection, 0, len(lc))
	second := newValueIndex()
	for _, item := range rc {
		second.add(item)
	}
	kept := newValueIndex()
	for _, item := range lc {
		if !stop.step() {
			return result
		}
		k := keyOf(item)
		if second.holdsKeyed(item, k) == inRC && !kept.holdsKeyed(item, k) {
			result = append(result, item)
			kept.addKeyed(item, k)
		}
	}
	return result
}

// sameValue is element equality for the collection and tuple operations, which
// have no null to return and so cannot use the `=` operator directly.
//
// It exists because fixing `=` for a Date against a DateTime left every operation
// that holds values disagreeing with it: `{@2020-03-01} = {@2020-03-01T}` was
// false, `in` did not match, `distinct` kept both, and IndexOf returned -1. The
// decision comes from cqltypes so that lists inside types and lists here cannot
// answer differently.
func sameValue(a, b fptypes.Value) bool {
	if cqltypes.ModelAgainstSystem(a, b) {
		return false
	}
	if equal, decided := cqltypes.ModelValuesEqual(a, b); decided {
		return equal
	}
	a, b = cqltypes.PairWithQuantity(a, b)
	if equal, decided := cqltypes.TemporalValuesEqual(a, b); decided {
		return equal
	}
	return a.Equal(b)
}

// setKind is whether union, intersect or except is the list operation or the
// interval one: listShape, intervalShape, or unknownShape when neither the
// types nor the values tell.
type setKind int

const (
	unknownShape setKind = iota
	listShape
	intervalShape
	// scalarShape is a single value that is neither a list nor an interval.
	// `5 union null` is not CQL — the reference translator finds no Union
	// for (Integer, Any) — and the semantic phase types it as the Integer, so
	// with a null it is answered as it always was: the value itself, which
	// keeps the result the type the plan says it is.
	scalarShape
)

// setShape decides which set operation n is.
//
// The static type of the whole operation answers first, as the semantic phase
// decided it from the operands' declared types. A runtime value cannot: a
// repeating FHIR element with one entry arrives unwrapped, so a single Period
// from a list of Periods looks like an interval, and Count(Patient.name.period
// union Patient.contact.period) was 0 or 1 for a patient with one of each,
// depending on whether the two overlapped, instead of 2. A null cast to a list
// looks like any other null, and a System.Integer that evaluates to an
// uncertainty looks like an interval.
//
// A list type is the list operation. An interval type, or a FHIR Period or
// Range, is the interval one. A System value's type, a tuple's, or a concrete
// FHIR type's is a single value (scalarShape). Any other type — a choice, a
// supertype, another model's, System.Any, or none at all, as for imported ELM
// and for definitions of included libraries — leaves it to the value, read as
// it is and never converted.
func (e *Evaluator) setShape(n *ast.BinaryExpression, left, right fptypes.Value) setKind {
	if e.ctx.Plan != nil {
		switch t := e.ctx.Plan.TypeOf(n).(type) {
		case *sema.List:
			return listShape
		case *sema.Interval:
			return intervalShape
		case *sema.Named:
			switch {
			case t.Model == "FHIR" && (t.Name == "Period" || t.Name == "Range"):
				return intervalShape
			case t.Model == "System" && t.Name != "Any":
				// Never an interval: an Integer that evaluates to an
				// uncertainty is still an Integer.
				return scalarShape
			case t.Model == "FHIR" && !e.canHoldInterval(t.Name):
				// A FHIR type that neither is nor contains Period or Range is
				// not one either, and needs no conversion to be told so:
				// converting a Quantity with a comparator fails, and asking
				// would fail the evaluation over a question the type answers.
				return scalarShape
			}
		case *sema.Tuple:
			return scalarShape
		}
		// A choice, a supertype such as FHIR.Element, or another model's
		// type can hold an interval or not; the value says which.
	}
	// Without a type that decides, the value decides, as it is: a list is the
	// list operation, an interval the interval one, and anything else is a
	// single value. Nothing is converted to ask. A FHIR Period read through a
	// definition of an included library, which the semantic phase leaves
	// untyped, is one entry of a list of Periods as often as it is an
	// interval; converting it to ask made the union of that one-entry list
	// with null an interval union, and null.
	shape := unknownShape
	for _, v := range []fptypes.Value{left, right} {
		switch v.(type) {
		case nil:
			continue
		case cqltypes.List:
			shape = listShape
		case cqltypes.Interval:
			return intervalShape
		default:
			if shape == unknownShape {
				shape = scalarShape
			}
		}
	}
	return shape
}

// canHoldInterval reports whether a value of the FHIR type name may be a Period
// or a Range: whether either is that type or descends from it, as the model
// declares the chain. Without a model it cannot be told, and the answer is
// yes, which leaves it to the value.
func (e *Evaluator) canHoldInterval(name string) bool {
	if e.ctx.ModelInfo == nil {
		return true
	}
	return e.modelSaysSubtype("Period", name) || e.modelSaysSubtype("Range", name)
}

// nullSafeSame is the element equality of the collection operations: two
// nulls are the same, a null and a value are not, and two values are compared
// with sameValue.
func nullSafeSame(a, b fptypes.Value) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return sameValue(a, b)
}

// nullSafeContains reports whether c holds a value nullSafeSame matches with v.
func nullSafeContains(c fptypes.Collection, v fptypes.Value) bool {
	for _, item := range c {
		if nullSafeSame(item, v) {
			return true
		}
	}
	return false
}

// cqlEquivalent implements CQL equivalence with precision-aware decimal comparison.
func cqlEquivalent(left, right fptypes.Value) bool {
	// Decimal equivalence: compare at the least precision (after stripping trailing zeros)
	if ld, ok := left.(fptypes.Decimal); ok {
		if rd, ok := right.(fptypes.Decimal); ok {
			return decimalEquivalent(ld.Value(), rd.Value())
		}
		if ri, ok := right.(fptypes.Integer); ok {
			return decimalEquivalent(ld.Value(), decimal.NewFromInt(ri.Value()))
		}
	}
	if li, ok := left.(fptypes.Integer); ok {
		if rd, ok := right.(fptypes.Decimal); ok {
			return decimalEquivalent(decimal.NewFromInt(li.Value()), rd.Value())
		}
	}
	// A calendar year or month and its UCUM code name the same span even though CQL
	// will not equate them, so equivalence answers on the magnitude alone.
	if calendarUCUMQuantities(left, right) {
		lq := left.(fptypes.Quantity)
		rq := right.(fptypes.Quantity)
		return lq.Value().Equal(rq.Value())
	}
	// Equivalence cannot differ from equality about whether a Date and a DateTime
	// name the same day — that is a question about the values, not about null. So it
	// takes the shared decision where there is one, and only there.
	//
	// A first version took it everywhere, reading "unknown" as equivalent on the
	// strength of a test expecting `@2017-09-01T00:00:00 ~ @2017-09-01T00:00:00.000`
	// to be true. That test held for a different reason — fhirpath folds seconds and
	// milliseconds into one precision, so Equivalent already matched the instant —
	// and it licensed nothing about a year against a day. The generalization made
	// every precision gap equivalent (`@2020-06-15 ~ @2020` became true, which makes
	// `~` intransitive) and made an unwritten timezone offset equivalent too, for
	// pairs whose instants may be 26 hours apart.
	//
	// Where equality is unknown, equivalence answers what it always answered.
	if res, handled := temporalEquality(left, right); handled && res != nil {
		return isTrue(res)
	}
	return left.Equivalent(right)
}

// decimalEquivalent compares two decimals at the least precision after stripping trailing zeros.
func decimalEquivalent(a, b decimal.Decimal) bool {
	// Strip trailing zeros by converting to string and back
	as := a.String()
	bs := b.String()
	// Count significant decimal places (after stripping trailing zeros)
	aDec := decimalPlaces(as)
	bDec := decimalPlaces(bs)
	// Use the lesser precision
	minDec := aDec
	if bDec < minDec {
		minDec = bDec
	}
	// Round both to the least precision and compare. Rounding, not truncation: at one
	// decimal place 1.55 is 1.6, so 1.5 ~ 1.55 is false. Truncating would discard the
	// digit that decides it and call the two equivalent.
	// minDec is bounded by string decimal place count so it fits in int32.
	aRound := a.Round(int32(minDec)) //nolint:gosec // minDec is derived from decimal place count, always small
	bRound := b.Round(int32(minDec)) //nolint:gosec // minDec is derived from decimal place count, always small
	return aRound.Equal(bRound)
}

// decimalPlaces returns the number of significant decimal places (after removing trailing zeros).
func decimalPlaces(s string) int {
	dotIdx := strings.IndexByte(s, '.')
	if dotIdx < 0 {
		return 0
	}
	frac := s[dotIdx+1:]
	// Strip trailing zeros
	frac = strings.TrimRight(frac, "0")
	return len(frac)
}

// tupleEqual compares two tuples with CQL null semantics:
// If a field is null on both sides, it's treated as matching.
// If a field is null on one side but not the other, the whole comparison returns null.
// If any non-null fields differ, returns false.
func tupleEqual(a, b cqltypes.Tuple) (fptypes.Value, error) {
	if len(a.Elements) != len(b.Elements) {
		return fptypes.NewBoolean(false), nil
	}
	// The first element that does not match settles the answer, so an element that
	// differs and an element that is unknown give different results depending on which
	// comes first: {Id:1,Name:'John'} = {Id:2,Name:null} is false because Id already
	// differs, while {Id:null,Name:'John'} = {Id:1,Name:'James'} is null because Id is
	// unknown before Name is ever reached.
	//
	// Elements are held in a map, so the walk is over sorted keys to make the order
	// deterministic rather than whatever the runtime hands back.
	keys := make([]string, 0, len(a.Elements))
	for k := range a.Elements {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		av := a.Elements[k]
		bv, exists := b.Elements[k]
		if !exists {
			return fptypes.NewBoolean(false), nil
		}
		// Through elementEquality, so a tuple holding a Date does not disagree with
		// the `=` operator about a tuple holding the same day as a DateTime, and a
		// pair the comparison cannot settle leaves the tuple unsettled too rather
		// than being reported as a difference.
		switch elementEquality(av, bv) {
		case elementsUnequal:
			return fptypes.NewBoolean(false), nil
		case elementsUnknown:
			return nil, nil
		}
	}
	return fptypes.NewBoolean(true), nil
}

// nullSafeDistinct removes duplicates from a collection, keeping the first of
// each and treating nulls as equal to one another. Duplicates are decided by
// sameValue, as nullSafeContains decides them; nothing else decides equality.
//
// It used to compare each element with every one kept before it. That was
// quadratic, and once `return` became distinct by default it ran over every
// query result: a return of 5000 resources took a second. Now a value is
// compared only with the kept values it could equal. Strings, booleans,
// numbers and objects go into buckets (distinctBucket), and quantities are
// indexed by unit (quantityIndex). Values with neither are compared with
// everything kept, as before.
//
// A bucket never decides that two values are equal. It only rules out pairs
// that cannot be. Aggregate distinct used to get this wrong: it let a key of
// text decide equality, merging values that differ and splitting values that
// do not.
func nullSafeDistinct(c fptypes.Collection, stop *canceler) fptypes.Collection {
	if len(c) <= 1 {
		return c
	}
	positions := distinctPositions(c, stop)
	result := make(fptypes.Collection, len(positions))
	for i, at := range positions {
		result[i] = c[at]
	}
	return result
}

// distinctPositions is nullSafeDistinct answered as the positions of the
// values it keeps, in order, for a caller that has to keep something else
// alongside each value: aggregate distinct keeps the row the value came from.
func distinctPositions(c fptypes.Collection, stop *canceler) []int {
	// A short list is cheaper to compare pairwise than to index: the buckets
	// cost maps and keys, and most query results for one patient are short.
	if len(c) > distinctPairwiseUpTo {
		return indexedDistinctPositions(c, stop)
	}
	var positions []int
	for at, item := range c {
		if !keptAlready(c, positions, item) {
			positions = append(positions, at)
		}
	}
	return positions
}

// keptAlready is nullSafeContains over the values of c at positions, read in
// place rather than copied into a list of their own.
func keptAlready(c fptypes.Collection, positions []int, item fptypes.Value) bool {
	for _, at := range positions {
		if nullSafeSame(c[at], item) {
			return true
		}
	}
	return false
}

// indexedDistinctPositions is distinctPositions for a list long enough to
// index. It is its own function so that it can be held to the pairwise answer
// on lists of any length, short ones included.
func indexedDistinctPositions(c fptypes.Collection, stop *canceler) []int {
	var positions []int
	kept := newValueIndex()
	for at, item := range c {
		if !stop.step() {
			return positions
		}
		if kept.addIfAbsent(item) {
			positions = append(positions, at)
		}
	}
	return positions
}

// valueIndex holds values so that whether it holds one equal to another, by
// nullSafeSame, is answered without comparing against all of them. Values are
// sorted into the buckets distinctBucket gives, quantities by unit; a value is
// compared with its own bucket and with what can cross into it, never decided
// equal by a key. Values with no bucket are compared with everything.
type valueIndex struct {
	buckets                         map[string][]fptypes.Value
	quantities                      *quantityIndex
	numbers, quantityValues, others []fptypes.Value
	hasNull                         bool
}

func newValueIndex() *valueIndex {
	return &valueIndex{buckets: map[string][]fptypes.Value{}, quantities: newQuantityIndex()}
}

// indexKey is what valueIndex files a value under, computed once per value:
// distinctBucket builds a string, objectKey reads an object's children, and
// keying a value for holds and again for add doubled the allocations of a
// distinct over objects with no id.
type indexKey struct {
	key        string
	bucketed   bool
	quantity   fptypes.Quantity
	isQuantity bool
}

func keyOf(v fptypes.Value) indexKey {
	key, bucketed := distinctBucket(v)
	q, isQuantity := v.(fptypes.Quantity)
	return indexKey{key: key, bucketed: bucketed, quantity: q, isQuantity: isQuantity}
}

func (x *valueIndex) holdsKeyed(v fptypes.Value, k indexKey) bool {
	if v == nil {
		return x.hasNull
	}
	switch {
	case k.bucketed:
		if containsSameValue(x.buckets[k.key], v) || containsSameValue(x.others, v) {
			return true
		}
		// A number can equal a quantity: sameValue reads it as a
		// dimensionless one. Nothing else in a bucket can.
		return isNumber(v) && containsSameValue(x.quantityValues, v)
	case k.isQuantity:
		return x.quantities.holds(k.quantity) || containsSameValue(x.numbers, v) || containsSameValue(x.others, v)
	default:
		// No bucket says what it could equal, so it is compared with every
		// value held, reading them where they are rather than from a copy.
		if containsSameValue(x.others, v) || containsSameValue(x.quantityValues, v) {
			return true
		}
		for _, held := range x.buckets {
			if containsSameValue(held, v) {
				return true
			}
		}
		return false
	}
}

// add puts v in the index.
func (x *valueIndex) add(v fptypes.Value) {
	x.addKeyed(v, keyOf(v))
}

func (x *valueIndex) addKeyed(v fptypes.Value, k indexKey) {
	if v == nil {
		x.hasNull = true
		return
	}
	switch {
	case k.bucketed:
		x.buckets[k.key] = append(x.buckets[k.key], v)
		if isNumber(v) {
			x.numbers = append(x.numbers, v)
		}
	case k.isQuantity:
		x.quantities.add(k.quantity)
		x.quantityValues = append(x.quantityValues, v)
	default:
		x.others = append(x.others, v)
	}
}

// addIfAbsent adds v unless the index holds a value equal to it, keying v
// once for both, and reports whether it added it.
func (x *valueIndex) addIfAbsent(v fptypes.Value) bool {
	if v == nil {
		if x.hasNull {
			return false
		}
		x.hasNull = true
		return true
	}
	k := keyOf(v)
	if x.holdsKeyed(v, k) {
		return false
	}
	x.addKeyed(v, k)
	return true
}

// distinctPairwiseUpTo is the length up to which distinctPositions compares
// pairwise. Measured with BenchmarkEvaluateMeasureShapedLibrary: indexing
// every list cost about a tenth of an evaluation in allocations alone.
const distinctPairwiseUpTo = 32

func isNumber(v fptypes.Value) bool {
	switch v.(type) {
	case fptypes.Integer, fptypes.Decimal:
		return true
	}
	return false
}

// isAmount reports whether v is a number or a quantity.
func isAmount(v fptypes.Value) bool {
	if _, ok := v.(fptypes.Quantity); ok {
		return true
	}
	return isNumber(v)
}

// containsSameValue reports whether c holds a value sameValue matches with v.
func containsSameValue(c []fptypes.Value, v fptypes.Value) bool {
	for _, item := range c {
		if sameValue(item, v) {
			return true
		}
	}
	return false
}

// quantityIndex holds the quantities nullSafeDistinct has kept, by unit.
//
// It answers from the index only where Quantity.Equal does no arithmetic: in
// the same unit, and against a quantity with no unit, the value carries over
// untouched and equality is equality of value. Across two different units the
// quantities are compared with sameValue, one by one, so the conversion is
// UCUM's and the calendar's and not an imitation of them. In the common case,
// a result in a single unit, that loop has nothing to visit.
type quantityIndex struct {
	values map[string]map[string]bool // unit → exact values kept in it
	kept   map[string][]fptypes.Value // unit → the quantities kept in it
}

func newQuantityIndex() *quantityIndex {
	return &quantityIndex{values: map[string]map[string]bool{}, kept: map[string][]fptypes.Value{}}
}

func (x *quantityIndex) add(q fptypes.Quantity) {
	unit := q.Unit()
	if x.values[unit] == nil {
		x.values[unit] = map[string]bool{}
	}
	x.values[unit][q.Value().Rat().RatString()] = true
	x.kept[unit] = append(x.kept[unit], q)
}

func (x *quantityIndex) holds(q fptypes.Quantity) bool {
	unit, value := q.Unit(), q.Value().Rat().RatString()
	if x.values[unit][value] {
		return true
	}
	if unit == "" {
		// Unitless equals any unit by value.
		for _, values := range x.values {
			if values[value] {
				return true
			}
		}
		return false
	}
	if x.values[""][value] {
		return true
	}
	for other, kept := range x.kept {
		if other != unit && other != "" && containsSameValue(kept, q) {
			return true
		}
	}
	return false
}

// distinctBucket is the bucket nullSafeDistinct sorts v into, or false when v
// has none and has to be compared with every kept value.
//
// The one property a bucket has to keep is that two values sameValue matches
// land in the same one. Each case below keeps it for a reason worth writing
// down, since a bucket that split two equal values would keep a duplicate:
//
//   - String and Boolean equal only their own type, by value.
//   - Integer and Decimal equal each other by numeric value, so 1 and 1.0 have
//     to share a bucket: the key is the exact rational, not the text.
//   - An object equals only another object, by its children, so equal objects
//     have equal children (objectKey). fhirpath compares a child number by
//     value and a child string by its text, so a number is keyed by its exact
//     rational and anything else by a reading of its text that equal text
//     cannot vary.
//   - A Tuple equals only another Tuple with the same fields, each equal by the
//     rule sameValue applies, so it is keyed by its field names and each
//     field's own key — when every field has one. A tuple with a field that has
//     none has no bucket.
//   - A Date, and a DateTime coarser than the hour, equal one another by their
//     components (sameValue takes @2020-03-01 and @2020-03-01T as the same), so
//     both are keyed by them. A DateTime at the hour or finer equals another
//     only at the same instant, so it is keyed by the instant ToTime places
//     it at — the offset it states, the one it was given by default, or none.
//
// Quantities go to quantityIndex instead. Everything else has no bucket:
// getting a key wrong costs a wrong answer, while having none costs only time.
// Intervals are the case most worth explaining, since they are common results.
// Equality steps an open bound to its successor, [1, 3] = [1, 4), and compares
// bounds of the same closure directly, where 1 = 1.0 though their successors
// differ. A key of the included point splits (1, 3] from (1.0, 3]; a key of the
// written point splits (1, 3] from [2, 3]. No key of the bounds keeps both, so
// intervals are compared pairwise: 5000 of them take about a fifth of a second.
func distinctBucket(v fptypes.Value) (string, bool) {
	switch x := v.(type) {
	case fptypes.String:
		return "s" + x.Value(), true
	case fptypes.Boolean:
		return "b" + strconv.FormatBool(x.Bool()), true
	case fptypes.Integer:
		// What RatString writes for an integral rational, without the Rat.
		return "n" + strconv.FormatInt(x.Value(), 10), true
	case fptypes.Decimal:
		return "n" + x.Value().Rat().RatString(), true
	case *fptypes.ObjectValue:
		return "o" + objectKey(x, 0), true
	case cqltypes.Tuple:
		names := make([]string, 0, len(x.Elements))
		for name := range x.Elements {
			names = append(names, name)
		}
		sort.Strings(names)
		var b strings.Builder
		b.WriteString("u")
		for _, name := range names {
			b.WriteString(name)
			b.WriteByte('=')
			f := x.Elements[name]
			if f == nil {
				b.WriteByte('-')
				b.WriteByte(';')
				continue
			}
			k, ok := distinctBucket(f)
			if !ok {
				// A field with no bucket may still equal a bucketed one — a
				// dimensionless quantity equals a number, 100 '%' equals 1 —
				// so the tuple cannot be keyed by it. It has no bucket either,
				// and is compared with every kept value.
				return "", false
			}
			b.WriteByte('(')
			b.WriteString(k)
			b.WriteByte(')')
			b.WriteByte(';')
		}
		return b.String(), true
	case fptypes.Date:
		return dateKey(x.Year(), x.Month(), x.Day(), int(x.Precision())), true
	case fptypes.DateTime:
		if x.Precision() < fptypes.DTHourPrecision {
			return dateKey(x.Year(), x.Month(), x.Day(), int(x.Precision())), true
		}
		return "t" + x.ToTime().UTC().Format(time.RFC3339Nano), true
	}
	return "", false
}

// dateKey keys a value coarser than the hour by the components its precision
// states. Date and DateTime number their year, month and day precisions alike.
func dateKey(year, month, day, precision int) string {
	switch precision {
	case 0:
		return fmt.Sprintf("d%04d", year)
	case 1:
		return fmt.Sprintf("d%04d-%02d", year, month)
	}
	return fmt.Sprintf("d%04d-%02d-%02d", year, month, day)
}

// objectKey keys an object for distinctBucket from its children.
//
// An object with an id is keyed by it alone: equal objects have equal ids, and
// a resource then costs one read. Without one, every child that has a value
// is keyed by its count of items and the first two of them, recursively to a
// depth of three. An element key (_given) is a child like any other: where the
// value is null it is all the child has. resourceType is left out, which can
// only put more objects in a bucket, never split equal ones.
func objectKey(o *fptypes.ObjectValue, depth int) string {
	if id, ok := o.Get("id"); ok {
		if s, ok := id.(fptypes.String); ok {
			return "i" + s.Value()
		}
	}
	if depth >= 3 {
		return "?"
	}
	keys := o.Keys()
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		if k == "" || k == "resourceType" {
			continue
		}
		items := valued(o.GetCollection(k))
		if len(items) == 0 {
			continue // null, or nothing: not a child
		}
		b.WriteString(k)
		b.WriteByte('#')
		b.WriteString(strconv.Itoa(len(items)))
		for n, item := range items {
			if n == 2 {
				break
			}
			b.WriteByte(',')
			b.WriteString(childValueKey(item, depth+1))
		}
		b.WriteByte(';')
	}
	return b.String()
}

// valued is the items of c that hold something. A null beside an element
// (_given) has an item with no value, an element left out has no item, and the
// two objects are equal, so their keys have to be. An object with no children
// is no more than one left out.
func valued(c fptypes.Collection) fptypes.Collection {
	if !slices.ContainsFunc(c, holdsNothing) {
		return c
	}
	return slices.DeleteFunc(slices.Clone(c), holdsNothing)
}

// holdsNothing reports an object with no value, or none of whose children holds
// anything. It stops at the first child that does, and asks the simple ones
// first: a deep object is not walked to learn that it holds something.
func holdsNothing(v fptypes.Value) bool {
	o, ok := v.(*fptypes.ObjectValue)
	if !ok {
		return false
	}
	if o.Valueless() {
		return true
	}
	keys := o.Keys()
	for _, k := range keys {
		if c, ok := o.Get(k); ok && c != nil {
			if _, object := c.(*fptypes.ObjectValue); !object {
				return false
			}
		}
	}
	for _, k := range keys {
		if slices.ContainsFunc(o.GetCollection(k), func(v fptypes.Value) bool { return !holdsNothing(v) }) {
			return false
		}
	}
	return true
}

// childValueKey keys one item of an object's child.
func childValueKey(v fptypes.Value, depth int) string {
	switch x := v.(type) {
	case nil:
		return "-"
	case fptypes.String:
		return "s" + x.Value()
	case fptypes.Boolean:
		return "b" + strconv.FormatBool(x.Bool())
	case fptypes.Integer:
		return "n" + strconv.FormatInt(x.Value(), 10)
	case fptypes.Decimal:
		return "n" + x.Value().Rat().RatString()
	case *fptypes.ObjectValue:
		return "{" + objectKey(x, depth) + "}"
	}
	if fptypes.IsTemporal(v) {
		// Read from the child's text, which is identical in equal objects.
		return "t" + v.String()
	}
	return "?"
}

// nullMembership answers includes, included in and during with a null on one
// side by their overload. Over a list or an interval and one of its elements
// they are synonyms of contains and in; over two lists, a null is null. A value
// does not tell the two apart — `{ 's' } includes (null as String)` is false and
// `{ 's' } includes (null as List<String>)` is null — so the static types
// decide, as the translator decides them, and the semantic phase records which
// (sema.Overload). Where it decided none it reports false, and the operator
// goes on as before.
func (e *Evaluator) nullMembership(n *ast.TimingExpression, left, right fptypes.Value) (fptypes.Value, bool, error) {
	if (left != nil && right != nil) || e.ctx.Plan == nil {
		return nil, false, nil
	}
	in := ast.OpContains
	switch n.Operator.Kind {
	case ast.TimingIncludes:
	case ast.TimingIncludedIn, ast.TimingDuring:
		in = ast.OpIn
	default:
		return nil, false, nil
	}
	o, ok := e.ctx.Plan.OverloadOf(n)
	if !ok {
		return nil, false, nil
	}
	if o == sema.ListOverload {
		return nil, true, nil
	}
	v, err := e.evalInContains(in, left, right)
	return v, true, err
}

// notAContainerOf reports whether the value of a choice, whose type does not say
// whether it is a container, is none of the element: neither an interval nor a
// list, a list where a precision is stated, or an interval whose points do not
// order against the element. A null is read as any null container, and an
// operand of one type keeps its errors.
func (e *Evaluator) notAContainerOf(expr ast.Expression, container, element fptypes.Value, precision string) bool {
	if container == nil || !e.isChoice(expr) {
		return false
	}
	switch c := container.(type) {
	case cqltypes.List:
		return precision != ""
	case cqltypes.Interval:
		return !ordersAgainst(element, c)
	}
	return true
}

// isChoice reports whether the static type of expr is a choice.
func (e *Evaluator) isChoice(expr ast.Expression) bool {
	if e.ctx.Plan == nil {
		return false
	}
	_, ok := e.ctx.Plan.TypeOf(expr).(*sema.Choice)
	return ok
}

// ordersAgainst reports whether x, or each bound of an interval x, can be
// compared with the bounds of iv: an error that is not an unknown order is one
// between types that have none.
func ordersAgainst(x fptypes.Value, iv cqltypes.Interval) bool {
	points := []fptypes.Value{x}
	if v, ok := x.(cqltypes.Interval); ok {
		points = []fptypes.Value{v.Low, v.High}
	}
	// An uncertainty is asked by a value of it, which has its type.
	valueOf := func(v fptypes.Value) fptypes.Value {
		if u, ok := v.(cqltypes.Uncertainty); ok {
			return u.Low
		}
		return v
	}
	for _, point := range points {
		for _, bound := range []fptypes.Value{iv.Low, iv.High} {
			point, bound = valueOf(point), valueOf(bound)
			if point == nil || bound == nil {
				continue
			}
			if _, err := cqltypes.CompareTemporal(point, bound); err != nil && !cqltypes.UndecidableComparison(err) {
				return false
			}
		}
	}
	return true
}

func (e *Evaluator) evalInContains(op ast.BinaryOp, left, right fptypes.Value) (fptypes.Value, error) {
	// A FHIR container, as a Period, is asked through the interval the model
	// converts it to, and the element converted with it. The `in` and `contains`
	// of imported ELM come here unconverted; a list is left as it is.
	outer, inner := &right, &left
	if op == ast.OpContains {
		outer, inner = &left, &right
	}
	if e.convertsToScalar(*outer) {
		return nil, nil
	}
	converted, err := e.coerceToSystem(*outer)
	if err != nil {
		return nil, err
	}
	if _, ok := converted.(cqltypes.Interval); ok {
		*outer = converted
		if *inner, err = e.coerceToSystem(*inner); err != nil {
			return nil, err
		}
	}
	// An uncertainty is a point of unknown value, asked about each bound of an
	// interval or each element of a list (plan 016).
	x, container := left, right
	if op == ast.OpContains {
		x, container = right, left
	}
	if res, handled, err := uncertainContained(x, container, false); handled {
		return res, err
	}
	// An interval on both sides is an inclusion question, not a membership one:
	// CQL reads `X in Y` as IncludedIn when X is an interval and as In when it
	// is a point, a distinction the translator makes from static types. Deciding
	// it from the runtime values is the same call this stage makes elsewhere.
	if leftIv, ok := left.(cqltypes.Interval); ok {
		if rightIv, ok := right.(cqltypes.Interval); ok {
			if op == ast.OpIn {
				return funcs.IntervalIncludedIn(leftIv, rightIv)
			}
			return funcs.IntervalIncludedIn(rightIv, leftIv)
		}
	}
	if op == ast.OpIn {
		// left in right: check if left is in the right collection/interval
		if interval, ok := right.(cqltypes.Interval); ok {
			if left == nil {
				return nil, nil // CQL: null in Interval → null
			}
			result, err := interval.Contains(left)
			if err != nil {
				if cqltypes.UndecidableComparison(err) {
					return nil, nil
				}
				return nil, err
			}
			return fptypes.NewBoolean(result), nil
		}
		// List In: a null element is in the list if the list holds a null, and
		// is not otherwise; a null list holds nothing (plan 005).
		return fptypes.NewBoolean(listContainsValue(toCollection(right), left)), nil
	}
	// contains: right in left
	if interval, ok := left.(cqltypes.Interval); ok {
		if right == nil {
			return nil, nil // CQL: Interval contains null → null
		}
		result, err := interval.Contains(right)
		if err != nil {
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			return nil, err
		}
		return fptypes.NewBoolean(result), nil
	}
	// List Contains, the same question from the other side. A null interval
	// reaches here too: it holds no point, and with a null point as well the
	// container decides (ADR 003, decision 6). An interval asked of a null one
	// also answers false here, where Interval Includes says null (backlog 1c12).
	return fptypes.NewBoolean(listContainsValue(toCollection(left), right)), nil
}

// ---------------------------------------------------------------------------
// Unary operators
// ---------------------------------------------------------------------------

func (e *Evaluator) evalUnary(n *ast.UnaryExpression) (fptypes.Value, error) {
	// The most negative Integer has no positive counterpart, so -2147483648 only
	// exists as a whole: evaluating the 2147483648 on its own would overflow before
	// the minus ever applied. Fold the sign into the literal first.
	if n.Operator == ast.OpNegate {
		if lit, ok := n.Operand.(*ast.Literal); ok && lit.ValueType == ast.LiteralInteger {
			if v, err := strconv.ParseInt("-"+lit.Value, 10, 64); err == nil {
				if v < math.MinInt32 || v > math.MaxInt32 {
					return nil, fmt.Errorf("integer overflow: -%s", lit.Value)
				}
				return fptypes.NewInteger(v), nil
			}
		}
	}

	operand, err := e.Eval(n.Operand)
	if err != nil {
		return nil, err
	}
	// The interval operators want an interval, so a FHIR type reaching one is
	// converted the way the model says: `start of encounter.period` is asking
	// about an Interval<DateTime>, not about a FHIR.Period.
	// A scalar of a choice, as a FHIR.Quantity, has no start or end.
	if (n.Operator == ast.OpStartOf || n.Operator == ast.OpEndOf) && e.convertsToScalar(operand) {
		return nil, nil
	}
	switch n.Operator {
	case ast.OpStartOf, ast.OpEndOf, ast.OpWidthOf, ast.OpPointFrom, ast.OpSuccessorOf, ast.OpPredecessorOf:
		operand, err = e.coerceToSystem(operand)
		if err != nil {
			return nil, err
		}
	}

	switch n.Operator {
	case ast.OpNot:
		if operand == nil {
			return nil, nil
		}
		return fptypes.NewBoolean(!isTrue(operand)), nil
	case ast.OpExists:
		if operand == nil {
			return fptypes.NewBoolean(false), nil
		}
		if list, ok := operand.(cqltypes.List); ok {
			// CQL: Exists returns true if collection has any non-null elements
			for _, v := range list.Values {
				if v != nil {
					return fptypes.NewBoolean(true), nil
				}
			}
			return fptypes.NewBoolean(false), nil
		}
		return fptypes.NewBoolean(true), nil
	case ast.OpNegate:
		if operand == nil {
			return nil, nil
		}
		// An uncertainty is negated bound by bound, and the bounds swap:
		// years between @2000 and @2010-05-01 is [9, 10], and its negation
		// [-10, -9]. It was read as zero.
		if u, ok := operand.(cqltypes.Uncertainty); ok {
			v, err := negateUncertainty(u)
			return e.withinInteger(n, v, err)
		}
		v, err := negate(operand)
		if _, isInteger := operand.(fptypes.Integer); isInteger {
			return e.withinInteger(n, v, err)
		}
		return e.orNullOverAnotherBranch(n.Operand, v, err)
	case ast.OpPositive:
		return operand, nil
	case ast.OpDistinct:
		return e.distinctList(toCollection(operand))
	case ast.OpFlatten:
		return e.evalFlatten(operand), nil
	case ast.OpSingletonFrom:
		c := toCollection(operand)
		if c.Count() == 0 {
			return nil, nil
		}
		if c.Count() == 1 {
			return c[0], nil
		}
		return nil, fmt.Errorf("singleton from requires 0 or 1 elements, got %d", c.Count())
	case ast.OpStartOf:
		// The interval knows where it starts: an open boundary excludes its own
		// value, so the first included point is the successor of it. Interval
		// equality needs the same answer, which is why it lives on the type.
		if iv, ok := operand.(cqltypes.Interval); ok {
			iv = e.typed(n.Operand, iv)
			v, err := startOf(iv)
			return e.boundaryWithinItsType(n, iv.Low, v, err)
		}
		return nil, nil
	case ast.OpEndOf:
		if iv, ok := operand.(cqltypes.Interval); ok {
			iv = e.typed(n.Operand, iv)
			v, err := endOf(iv)
			return e.boundaryWithinItsType(n, iv.High, v, err)
		}
		return nil, nil
	case ast.OpWidthOf:
		if iv, ok := operand.(cqltypes.Interval); ok {
			iv = e.typed(n.Operand, iv)
			v, err := funcs.IntervalWidth(iv)
			return e.stepWithinItsType(n, v, err)
		}
		return nil, nil
	case ast.OpSuccessorOf, ast.OpPredecessorOf:
		v, err := e.evalSuccessorPredecessor(n.Operator, operand)
		return e.stepWithinItsType(n, v, err)
	case ast.OpPointFrom:
		if operand == nil {
			return nil, nil
		}
		if iv, ok := operand.(cqltypes.Interval); ok {
			// The included points, not the boundaries as written: Interval(0, 2)
			// contains only 1 and is a unit interval, and reading Low and High
			// said otherwise — the same contradiction interval equality had,
			// where `Interval(0, 2) = Interval[1, 1]` is true.
			iv = e.typed(n.Operand, iv).Closed()
			start, err := iv.Start()
			if err != nil {
				return nil, err
			}
			end, err := iv.End()
			if err != nil {
				return nil, err
			}
			if start != nil && end != nil && cqltypes.EqualValues(start, end) {
				return start, nil
			}
		}
		return nil, fmt.Errorf("point from requires a unit interval")
	}
	return nil, fmt.Errorf("unsupported unary operator: %d", n.Operator)
}

func (e *Evaluator) evalFlatten(val fptypes.Value) fptypes.Value {
	c := toCollection(val)
	result := make(fptypes.Collection, 0, len(c))
	for _, item := range c {
		if item == nil {
			result = append(result, nil)
			continue
		}
		if list, ok := item.(cqltypes.List); ok {
			result = append(result, list.Values...)
		} else {
			result = append(result, item)
		}
	}
	return cqltypes.NewList(result)
}

// evalSuccessorPredecessor answers `successor of` and `predecessor of`. The
// arithmetic lives in types, beside the interval that needs it to say where it
// starts.
func (e *Evaluator) evalSuccessorPredecessor(op ast.UnaryOp, operand fptypes.Value) (fptypes.Value, error) {
	if op == ast.OpSuccessorOf {
		return cqltypes.Successor(operand)
	}
	return cqltypes.Predecessor(operand)
}

// ---------------------------------------------------------------------------
// Conditional
// ---------------------------------------------------------------------------

func (e *Evaluator) evalIfThenElse(n *ast.IfThenElse) (fptypes.Value, error) {
	cond, err := e.Eval(n.Condition)
	if err != nil {
		return nil, err
	}
	if isTrue(cond) {
		return e.Eval(n.Then)
	}
	return e.Eval(n.Else)
}

func (e *Evaluator) evalCase(n *ast.CaseExpression) (fptypes.Value, error) {
	if n.Comparand != nil {
		comp, err := e.Eval(n.Comparand)
		if err != nil {
			return nil, err
		}
		for _, item := range n.Items {
			when, err := e.Eval(item.When)
			if err != nil {
				return nil, err
			}
			if comp != nil && when != nil && cqltypes.EqualValues(comp, when) {
				return e.Eval(item.Then)
			}
		}
	} else {
		for _, item := range n.Items {
			when, err := e.Eval(item.When)
			if err != nil {
				return nil, err
			}
			if isTrue(when) {
				return e.Eval(item.Then)
			}
		}
	}
	return e.Eval(n.Else)
}

// ---------------------------------------------------------------------------
// Type operations
// ---------------------------------------------------------------------------

// subtypeChecker is the part of a model that knows its own type hierarchy. It
// is asked for optionally rather than added to the ModelInfo interface, so a
// model built by hand still works without one.
type subtypeChecker interface {
	IsSubtypeOf(concrete, target string) bool
}

// modelSaysSubtype reports whether the model places concrete under target.
func (e *Evaluator) modelSaysSubtype(concrete, target string) bool {
	checker, ok := e.ctx.ModelInfo.(subtypeChecker)
	return ok && checker.IsSubtypeOf(concrete, target)
}

func (e *Evaluator) evalIs(n *ast.IsExpression) (fptypes.Value, error) {
	operand, err := e.Eval(n.Operand)
	if err != nil {
		return nil, err
	}
	if operand == nil {
		return fptypes.NewBoolean(false), nil
	}
	return fptypes.NewBoolean(e.valueIsOf(operand, n.Type)), nil
}

// valueIsOf reports whether a value is of a type: the answer to `is`, and
// whether a value passes `as` and `cast` of a named type unchanged. A value is
// of its own type, of every type the model says it descends from — a Patient
// is a DomainResource — and of Any, the type every other one descends from.
// The FHIR model's descent is only a FHIR value's: a System Quantity is not a
// FHIR.Element, though the FHIR Quantity of the same name is one. A list is a
// List<T> and an interval an Interval<T> when what they hold is of T, which
// any value is for T Any. (`as` of a list or an interval type keeps the value
// whatever it holds; see evalAs.) A type is matched by its name as it always
// was, whatever model qualifies it: 5 is FHIR.integer.
//
// `x as Any` was null and `x is Any` false for every x, since no value's type
// is named Any; `{ 1, 2 } is List<Any>` was false, since only a named type was
// ever compared.
func (e *Evaluator) valueIsOf(v fptypes.Value, t ast.TypeSpecifier) bool {
	switch t := t.(type) {
	case *ast.NamedType:
		name := t.Name
		if isAnyNamed(t) {
			return true
		}
		vt := v.Type()
		if strings.EqualFold(vt, name) {
			return true
		}
		// A resource is also every type it descends from. Comparing names
		// alone made `x is DomainResource` false for a Patient, which is the
		// whole point of asking. A type of the model's, qualified or not —
		// FHIR.Element, or Element where the library uses FHIR — is only a
		// FHIR value's to descend from.
		if (isSystemType(t) || isFHIRValue(v)) && e.modelSaysSubtype(vt, name) {
			return true
		}
		// CQL: Vocabulary is a supertype of ValueSet and CodeSystem
		return strings.EqualFold(name, "Vocabulary") &&
			(strings.EqualFold(vt, "ValueSet") || strings.EqualFold(vt, "CodeSystem"))
	case *ast.ListType:
		list, ok := v.(cqltypes.List)
		if !ok {
			return false
		}
		for _, item := range list.Values {
			if item != nil && !e.valueIsOf(item, t.ElementType) {
				return false
			}
		}
		return true
	case *ast.IntervalType:
		iv, ok := v.(cqltypes.Interval)
		if !ok {
			return false
		}
		// Intervals of Integers and of Longs hold the same values.
		if otherPoint(iv, t) {
			return false
		}
		return (iv.Low == nil || e.valueIsOf(iv.Low, t.PointType)) &&
			(iv.High == nil || e.valueIsOf(iv.High, t.PointType))
	}
	return false
}

// negate is a number or a quantity negated, null past the range of an int64.
// An Integer's 32 bits are the caller's to check, from the static type.
func negate(v fptypes.Value) (fptypes.Value, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case fptypes.Integer:
		return exactInteger(x.NegateExact())
	case fptypes.Quantity:
		return fptypes.NewQuantityFromDecimal(x.Value().Neg(), x.Unit()), nil
	}
	if !isNumeric(v) {
		return nil, notANumber(v)
	}
	return newDecimalFromD(toDecimal(v).Neg()), nil
}

// negateUncertainty is an uncertainty negated: each bound, swapped.
func negateUncertainty(u cqltypes.Uncertainty) (fptypes.Value, error) {
	low, err := negate(u.High)
	if err != nil {
		return nil, err
	}
	high, err := negate(u.Low)
	if err != nil {
		return nil, err
	}
	return cqltypes.NewUncertainty(low, high), nil
}

// systemItems is a collection with each FHIR element of the data in it as the
// System value it holds, a Quantity element as a Quantity: what an arithmetic
// aggregate reads, as Abs reads its operand. The same collection when it has
// none, which is the common case.
func (e *Evaluator) systemItems(c fptypes.Collection) (fptypes.Collection, error) {
	var out fptypes.Collection
	for i, item := range c {
		if _, isElement := item.(*fptypes.ObjectValue); !isElement {
			if out != nil {
				out = append(out, item)
			}
			continue
		}
		if out == nil {
			out = append(make(fptypes.Collection, 0, len(c)), c[:i]...)
		}
		system, err := e.coerceToSystem(item)
		if err != nil {
			return nil, err
		}
		out = append(out, system)
	}
	if out == nil {
		return c, nil
	}
	return out, nil
}

// firstArgument is the operand a one-argument call reads: its fluent source,
// or its first operand.
func firstArgument(n *ast.FunctionCall) ast.Expression {
	if n.Source != nil {
		return n.Source
	}
	if len(n.Operands) > 0 {
		return n.Operands[0]
	}
	return nil
}

// errNotANumber is a value an arithmetic operator was given that is no
// number. toDecimal reads one as zero, and negation, Abs, Sum, Product and Avg
// of a string or a resource answered 0.
var errNotANumber = errors.New("is not a number or a quantity")

func notANumber(v fptypes.Value) error {
	return fmt.Errorf("%s %w", v.Type(), errNotANumber)
}

// orNullOverAnotherBranch is the answer of Abs, negation, Avg and Product for
// the operand expr: null, where it failed on a value that is no number and the
// operand's static type admits one that is — a choice, of which the run took
// another branch. Both reference engines answer null there: Abs of a
// valueString, one branch of a choice of eleven, is null in each, and an error
// failed a whole evaluation over one patient's data taking it. An operand typed
// as no number at all, a FHIR.date, keeps the error: the reference translator
// refuses that CQL, and null would pass it off as data. So do an Any, which it
// refuses as ambiguous, and an operand evaluated with no plan, which cannot
// tell the two apart.
//
// Negation reaches here over a type the phase could not tell; over a choice
// the semantic check refuses it first.
func (e *Evaluator) orNullOverAnotherBranch(expr ast.Expression, v fptypes.Value, err error) (fptypes.Value, error) {
	if !errors.Is(err, errNotANumber) || !e.admitsANumberAt(expr) {
		return v, err
	}
	return nil, nil
}

// sumOverChoices is Sum of the list expr evaluated to src. Where the list's
// elements are typed to admit a number, each that is none is null to it, as
// both reference engines read it: Sum({ valueString, valueInteger }) is the
// integer. A list typed as no number keeps the error.
//
// The references read the other aggregates otherwise, and they are followed:
// Avg of the same list is null in both, and Product null in the Java engine
// (the integer in cql-execution), so those two answer null for the whole list,
// through orNullOverAnotherBranch.
func (e *Evaluator) sumOverChoices(expr ast.Expression, src fptypes.Value) (fptypes.Value, error) {
	aggregate := e.evalAggregateSum
	if !e.admitsANumberAt(expr) {
		return aggregate(src)
	}
	c, err := e.systemItems(toCollection(src))
	if err != nil {
		return nil, err
	}
	var kept fptypes.Collection
	for i, item := range c {
		if item == nil || isNumeric(item) || isQuantityOrUncertainty(item) {
			if kept != nil {
				kept = append(kept, item)
			}
			continue
		}
		if kept == nil {
			kept = append(make(fptypes.Collection, 0, len(c)), c[:i]...)
		}
		kept = append(kept, nil)
	}
	if kept == nil {
		return aggregate(src)
	}
	return aggregate(cqltypes.NewList(kept))
}

func isQuantityOrUncertainty(v fptypes.Value) bool {
	switch v.(type) {
	case fptypes.Quantity, cqltypes.Uncertainty:
		return true
	}
	return false
}

// admitsANumberAt reports whether the static type of expr — an operand, or an
// aggregate's list — may hold a number while the value at hand is none: a
// choice with a numeric alternative, or a type the phase could not tell. With
// no plan to read, it does not.
func (e *Evaluator) admitsANumberAt(expr ast.Expression) bool {
	return expr != nil && e.ctx.Plan != nil && admitsANumber(e.ctx.Plan.TypeOf(expr))
}

func admitsANumber(t sema.Type) bool {
	switch x := t.(type) {
	case *sema.List:
		return admitsANumber(x.Element)
	case *sema.Choice:
		// A choice of the model's — an element's value[x], whose alternatives
		// are FHIR's — not one CQL made by mixing values: a list literal of a
		// Quantity and a String is a List<System.Any> to the reference
		// translator, which refuses Sum over it.
		for _, alt := range x.Types {
			if isFHIRNumericType(alt) {
				return true
			}
		}
		return false
	}
	// An Any is not: the reference translator refuses Abs(System.Any) and
	// Sum(List<System.Any>) as ambiguous, so `Sum({ 1 'mg', 'abc' })` and
	// `Abs('a' as Any)` keep the error.
	return sema.IsUnknown(t)
}

// isFHIRNumericType reports whether a static type is one of FHIR's numbers or
// quantities, which FHIRHelpers converts to a System one.
func isFHIRNumericType(t sema.Type) bool {
	n, ok := t.(*sema.Named)
	return ok && n.Model == "FHIR" && fhirNumericTypes[n.Name]
}

// fhirNumericTypes is FHIR's numbers and quantities, R4's and its profiles of
// Quantity.
var fhirNumericTypes = map[string]bool{
	"integer": true, "decimal": true, "positiveInt": true, "unsignedInt": true, "integer64": true,
	"Quantity": true, "Age": true, "Duration": true, "Count": true, "Distance": true,
	"SimpleQuantity": true, "MoneyQuantity": true,
}

// isSystemType reports whether a named type is System's: qualified so, or
// unqualified with a System type's name.
func isSystemType(t *ast.NamedType) bool {
	switch t.Namespace {
	case "System":
		return true
	case "":
		return sema.IsSystemTypeName(t.Name)
	}
	return false
}

// isAnyNamed reports whether a named type is Any, System's or unqualified.
func isAnyNamed(t *ast.NamedType) bool {
	return t.Name == "Any" && (t.Namespace == "" || t.Namespace == "System")
}

// isFHIRValue reports whether a value is one of the FHIR model's: a resource
// or an element, a primitive read from one, or an instance CQL built of a
// FHIR type, FHIR.Coding { … } — not one of a System type, System.ValueSet
// { … }. (A read primitive reports its System type's name, so the model's
// descent finds nothing for it; it is a FHIR value for the namespace only.)
func isFHIRValue(v fptypes.Value) bool {
	switch x := v.(type) {
	case *fptypes.ObjectValue:
		return true
	case cqltypes.Tuple:
		return x.TypeOverride != "" && !sema.IsSystemTypeName(x.TypeOverride)
	}
	return fptypes.IsFHIRPrimitive(v)
}

func (e *Evaluator) evalAs(n *ast.AsExpression) (fptypes.Value, error) {
	operand, err := e.Eval(n.Operand)
	if err != nil {
		return nil, err
	}
	if operand == nil {
		return nil, nil
	}
	switch t := n.Type.(type) {
	case *ast.NamedType:
		if e.valueIsOf(operand, t) {
			return operand, nil
		}
	case *ast.ListType:
		// A list keeps its elements whatever the cast names them: the element type is
		// a promise about what the list may hold, not a filter applied to it. Casting
		// to List<Any> is how the conformance suite compares lists of unlike elements
		// at all, so dropping the list here would leave those comparisons null.
		if list, ok := operand.(cqltypes.List); ok {
			return list, nil
		}
	case *ast.IntervalType:
		// An uncertainty casts to the interval the specification writes it as,
		// and this is the only way to ask for that. The conformance corpus notes
		// the gap it fills — "CQL/ELM seem to provide no direct way of selecting
		// the same value" — so an author who needs the bounds as a plain interval
		// says so here, and gets one that compares as an interval.
		if u, ok := operand.(cqltypes.Uncertainty); ok {
			return u.AsInterval(), nil
		}
		if iv, ok := operand.(cqltypes.Interval); ok && !otherPoint(iv, t) {
			return iv, nil
		}
	}
	return nil, nil // safe cast returns null
}

func (e *Evaluator) evalBooleanTest(n *ast.BooleanTestExpression) (fptypes.Value, error) {
	operand, err := e.Eval(n.Operand)
	if err != nil {
		return nil, err
	}
	var result bool
	switch n.TestValue {
	case "null":
		result = operand == nil
	case "true":
		result = isTrue(operand)
	case "false":
		result = isFalse(operand)
	}
	if n.Not {
		result = !result
	}
	return fptypes.NewBoolean(result), nil
}

func (e *Evaluator) evalConvert(n *ast.ConvertExpression) (fptypes.Value, error) {
	operand, err := e.Eval(n.Operand)
	if err != nil {
		return nil, err
	}
	if operand == nil {
		return nil, nil
	}
	if n.ToType != nil {
		if nt, ok := n.ToType.(*ast.NamedType); ok {
			// convert to Quantity is ToQuantity, as the translator lowers it
			// (plan 010). It is here and not in convertToType, which a cast
			// shares and which does not convert to a Quantity.
			if strings.EqualFold(nt.Name, "Quantity") && (nt.Namespace == "" || nt.Namespace == "System") {
				converted, err := funcs.ToQuantity(operand)
				if err != nil {
					return nil, err
				}
				return e.situateConversion(operand, converted), nil
			}
			// convert to Date is ToDate: "If the conversion cannot be
			// performed, the result is null" (CQL 1.5.3, Appendix B, Convert),
			// and a DateTime gives its date (plan 014). A cast does not
			// convert, and keeps convertToType.
			if strings.EqualFold(nt.Name, "Date") && (nt.Namespace == "" || nt.Namespace == "System") {
				return funcs.ToDate(operand)
			}
			// And convert to Ratio is ToRatio: the conversion from String is
			// explicit (CQL 1.5.3, Appendix B, Convert, Table 9-E).
			if strings.EqualFold(nt.Name, "Ratio") && (nt.Namespace == "" || nt.Namespace == "System") {
				return funcs.ToRatio(operand)
			}
			// A Ratio to String is ToString, each Quantity with its unit
			// quoted, so that it reads back (plan 014, review 2).
			if _, ok := operand.(cqltypes.Ratio); ok && strings.EqualFold(nt.Name, "String") && (nt.Namespace == "" || nt.Namespace == "System") {
				return funcs.ToString(operand), nil
			}
			converted, err := convertToType(operand, nt.Name)
			if errors.Is(err, funcs.ErrNotADecimal) {
				return nil, nil // as ToDecimal (see funcs.DecimalFromString)
			}
			if err != nil {
				return nil, err
			}
			return e.situateConversion(operand, converted), nil
		}
	}
	// `convert` gives the bounds and the point type of the intervals in the type
	// asked, a Date becoming a DateTime.
	if n.ToType != nil {
		converted, _ := e.asDeclared(operand, n.ToType, e.ctx.Library, true)
		return converted, nil
	}
	return operand, nil
}

func (e *Evaluator) evalCast(n *ast.CastExpression) (fptypes.Value, error) {
	operand, err := e.Eval(n.Operand)
	if err != nil {
		return nil, err
	}
	if operand == nil {
		return nil, nil
	}
	if nt, ok := n.Type.(*ast.NamedType); ok {
		// A FHIR element from the data cast to a FHIRPath System type is the
		// System value it holds, when that is the type: cast O.value as
		// Quantity is the System Quantity, where converting the element failed.
		// It comes first, as the element's own name matches the type's. Any
		// other goes on to be converted as it was.
		if _, isElement := operand.(*fptypes.ObjectValue); isElement && nt.Namespace != "FHIR" &&
			fptypes.IsSystemTypeName(nt.Name) {
			system, err := e.coerceToSystem(operand)
			if err != nil {
				return nil, fmt.Errorf("cast failed: %w", err)
			}
			if system != nil && system != operand && e.valueIsOf(system, nt) {
				return system, nil
			}
		}
		// A value already of the type is itself: cast 5 as Any is 5, and cast
		// Patient as Patient the Patient, where converting to the type failed.
		if e.valueIsOf(operand, nt) {
			return operand, nil
		}
		val, err := convertToType(operand, nt.Name)
		if err != nil {
			return nil, fmt.Errorf("cast failed: %w", err)
		}
		return e.situateConversion(operand, val), nil
	}
	// "If the argument is not of the specified type at run-time then an exception
	// is thrown" (CQL 1.5.3, Appendix B, As).
	if t, ok := n.Type.(*ast.IntervalType); ok {
		if iv, ok := operand.(cqltypes.Interval); ok && otherPoint(iv, t) {
			return nil, errors.New("cast failed: an interval of Integers is not one of Longs, nor the reverse")
		}
	}
	return operand, nil
}

// situateConversion places the result of a convert or a cast, but only where the
// conversion actually made a DateTime out of something else.
//
// Making one out of text is a door like any other: `convert '2020-06-15T23:00:00'
// to DateTime` and ToDateTime of the same string are the same operation, and they
// were answering differently about the offset. Naming the type a DateTime already
// has is not a door — it produces the value it was given, and placing that value
// would place whatever it happens to be. A DateTime parameter supplied with no
// offset is the case that shows it: `cast P as DateTime` has to answer what P
// answers, and placing the result made it answer the evaluation offset instead.
// (`maximum DateTime` showed it too, until it came to state its own offset.)
func (e *Evaluator) situateConversion(from, to fptypes.Value) fptypes.Value {
	if _, wasDateTime := from.(fptypes.DateTime); wasDateTime {
		return to
	}
	return e.situate(to)
}

func (e *Evaluator) evalTypeExtent(n *ast.TypeExtent) (fptypes.Value, error) {
	if n.Type == nil {
		return nil, nil
	}
	typeName := strings.ToLower(n.Type.Name)
	if n.Extent == "minimum" {
		switch typeName {
		case "integer":
			return fptypes.NewInteger(int64(math.MinInt32)), nil
		case "long":
			return fptypes.NewInteger(int64(math.MinInt64)), nil
		case "decimal":
			d := decimal.RequireFromString("-99999999999999999999.99999999")
			return fptypes.NewDecimal(d.String())
		case "datetime", "date", "time":
			return temporalExtreme(typeName, false)
		case "boolean":
			return nil, fmt.Errorf("minimum is not defined for Boolean")
		default:
			return nil, nil
		}
	}
	switch typeName {
	case "integer":
		return fptypes.NewInteger(int64(math.MaxInt32)), nil
	case "long":
		return fptypes.NewInteger(int64(math.MaxInt64)), nil
	case "decimal":
		d := decimal.RequireFromString("99999999999999999999.99999999")
		return fptypes.NewDecimal(d.String())
	case "datetime", "date", "time":
		return temporalExtreme(typeName, true)
	case "boolean":
		return nil, fmt.Errorf("maximum is not defined for Boolean")
	default:
		return nil, nil
	}
}

// ---------------------------------------------------------------------------
// Function calls
// ---------------------------------------------------------------------------

// resolveOverload picks the best FunctionDef matching the given arguments.
// Matches by operand count. Returns first match or first overload as fallback.
// resolveOverloadByValues picks the overload whose declared operand types best
// fit the arguments actually passed.
//
// Scoring, highest first: the declared type names the value's own type; the
// model places the value's type under the declared one. A candidate that fits
// nothing still beats no candidate at all, which keeps a single same-arity
// overload working whatever it declares.
func (e *Evaluator) resolveOverloadByValues(overloads []*ast.FunctionDef, values []fptypes.Value) *ast.FunctionDef {
	if len(overloads) == 1 {
		return overloads[0]
	}
	var candidates []*ast.FunctionDef
	for _, fd := range overloads {
		if len(fd.Operands) == len(values) {
			candidates = append(candidates, fd)
		}
	}
	switch len(candidates) {
	case 0:
		return overloads[0]
	case 1:
		return candidates[0]
	}

	best, bestScore := candidates[0], -1
	for _, fd := range candidates {
		// Candidates are filtered to exactly this arity above, so the two
		// slices line up; zipping them keeps that visible.
		score := e.scoreOperands(fd.Operands, values)
		if score > bestScore {
			best, bestScore = fd, score
		}
	}
	return best
}

// scoreOperands rates how well a call's arguments fit a candidate's operands.
func (e *Evaluator) scoreOperands(operands []*ast.OperandDef, values []fptypes.Value) int {
	n := len(operands)
	if len(values) < n {
		n = len(values)
	}
	score := 0
	for i := range n {
		score += e.scoreOperand(operands[i], values[i])
	}
	return score
}

// scoreOperand rates how well one argument fits one declared operand type.
func (e *Evaluator) scoreOperand(op *ast.OperandDef, value fptypes.Value) int {
	if op.Type == nil || value == nil {
		return 0
	}
	named, ok := op.Type.(*ast.NamedType)
	if !ok || named.Name == "" {
		return 0
	}
	declared := named.Name
	if i := strings.LastIndex(declared, "."); i >= 0 {
		declared = declared[i+1:]
	}
	actual := value.Type()
	if strings.EqualFold(declared, actual) {
		return 2
	}
	if e.modelSaysSubtype(actual, declared) {
		return 1
	}
	return 0
}

// ensureLibraryLoaded lazily loads an included library by alias using the LibraryLoader.
// It is a no-op if no loader is configured or the library is already loaded.
func (e *Evaluator) ensureLibraryLoaded(alias string) error {
	if e.ctx.Library == nil || e.ctx.LibraryLoader == nil {
		return nil
	}
	for _, inc := range e.ctx.Library.Includes {
		incAlias := inc.Alias
		if incAlias == "" {
			incAlias = inc.Name
		}
		if incAlias != alias {
			continue
		}
		// Recursion guard: detect circular dependencies
		key := inc.Name + "/" + inc.Version
		if e.ctx.loadingLibs == nil {
			e.ctx.loadingLibs = make(map[string]bool)
		}
		if e.ctx.loadingLibs[key] {
			return fmt.Errorf("circular library dependency detected: %s", key)
		}
		e.ctx.loadingLibs[key] = true

		lib, err := e.ctx.LibraryLoader.LoadLibrary(e.ctx.GoCtx, inc.Name, inc.Version)
		if err != nil {
			delete(e.ctx.loadingLibs, key)
			return fmt.Errorf("failed to load library %q v%q: %w", inc.Name, inc.Version, err)
		}
		if lib == nil {
			delete(e.ctx.loadingLibs, key)
			return nil
		}
		e.ctx.IncludedLibraries[alias] = lib
		libFuncs := make(map[string][]*ast.FunctionDef)
		for _, f := range lib.Functions {
			libFuncs[f.Name] = append(libFuncs[f.Name], f)
		}
		e.includedFuncs[alias] = libFuncs
		delete(e.ctx.loadingLibs, key)
		return nil
	}
	return nil
}

func (e *Evaluator) evalFunctionCall(n *ast.FunctionCall) (fptypes.Value, error) {
	// Check for library-qualified call via Source (e.g. FHIRHelpers.ToQuantity(...))
	// Parser produces: FunctionCall{Source: IdentifierRef{Name: "FHIRHelpers"}, Name: "ToQuantity"}
	//
	// Anything bound in scope wins, as for `Alias.Name`: a query alias may share
	// a name with an include, and `({10}) Inc return Inc.Twice()` is a fluent
	// call on the row, not a call into the library that is called Inc.
	if n.Source != nil {
		if idRef, ok := n.Source.(*ast.IdentifierRef); ok && e.namesInclude(idRef.Name) {
			// Lazy-load the library if not yet resolved
			if _, loaded := e.includedFuncs[idRef.Name]; !loaded {
				if err := e.ensureLibraryLoaded(idRef.Name); err != nil {
					return nil, err
				}
			}
			if libFuncs, ok := e.includedFuncs[idRef.Name]; ok {
				overloads, ok := libFuncs[n.Name]
				if !ok {
					return nil, fmt.Errorf("function '%s' not found in library '%s'", n.Name, idRef.Name)
				}
				return e.callOverload(overloads, n.Operands, e.ctx.IncludedLibraries[idRef.Name])
			}
		}
	}

	// Check for library-qualified call via Library field
	if n.Library != "" {
		// Lazy-load the library if not yet resolved
		if _, loaded := e.includedFuncs[n.Library]; !loaded {
			if err := e.ensureLibraryLoaded(n.Library); err != nil {
				return nil, err
			}
		}
		if libFuncs, ok := e.includedFuncs[n.Library]; ok {
			overloads, ok := libFuncs[n.Name]
			if !ok {
				return nil, fmt.Errorf("function '%s' not found in library '%s'", n.Name, n.Library)
			}
			return e.callOverload(overloads, n.Operands, e.ctx.IncludedLibraries[n.Library])
		}
	}

	// Check if it's a library-defined function.
	//
	// A fluent call is to a fluent function, and its source is the first
	// operand: `5.AddK()` is AddK(5). Passing the operands alone left the body
	// reading whatever the caller had bound by that name. A call written so
	// where this library's functions of the name are none of them fluent is
	// refused: the reference translator resolves it by signature, to this
	// library's function or to a system one, and refuses it there, since
	// neither is fluent. An included library's fluent functions are not looked
	// in here, which resolving by signature across libraries would take.
	if overloads, ok := e.funcs[n.Name]; ok {
		if n.Source == nil {
			return e.callOverload(overloads, n.Operands, nil)
		}
		fluent := ast.FluentOverloads(overloads)
		if len(fluent) == 0 {
			return nil, fmt.Errorf("%s is called with fluent syntax, and no function of the name is fluent", n.Name)
		}
		return e.callOverloadOn(fluent, n.Source, n.Operands, nil)
	}
	// Built-in functions handled here
	if namedIn(n.Name, integerArithmetic) {
		v, err := e.evalBuiltinFunction(n)
		return e.withinInteger(n, v, err)
	}
	return e.evalBuiltinFunction(n)
}

// namesInclude reports whether name, as the source of a call, is an include
// and not something bound in scope that shadows it. Only an include's name is
// looked up among the aliases and lets, so a call on anything else pays
// nothing for it.
func (e *Evaluator) namesInclude(name string) bool {
	_, loaded := e.includedFuncs[name]
	return (loaded || e.ctx.hasInclude(name)) && !e.ctx.boundLocally(name)
}

// callOverload evaluates the arguments once, picks the overload their types fit,
// and runs it.
//
// The arguments have to be evaluated before the choice, not after: which
// FHIRHelpers.ToInterval is meant depends on whether it was handed a Period, a
// Range or a Quantity, and that is not visible in the syntax. Scoring only
// literals is why the Period overload used to win every time.
func (e *Evaluator) callOverload(overloads []*ast.FunctionDef, args []ast.Expression, owner *ast.Library) (fptypes.Value, error) {
	return e.callOverloadOn(overloads, nil, args, owner)
}

// callOverloadOn is callOverload with a source, a fluent call's, evaluated
// first as the first argument.
func (e *Evaluator) callOverloadOn(overloads []*ast.FunctionDef, source ast.Expression, args []ast.Expression,
	owner *ast.Library) (fptypes.Value, error) {
	values := make([]fptypes.Value, 0, len(args)+1)
	if source != nil {
		v, err := e.Eval(source)
		if err != nil {
			return nil, err
		}
		values = append(values, v)
	}
	for _, arg := range args {
		v, err := e.Eval(arg)
		if err != nil {
			return nil, err
		}
		values = append(values, v)
	}
	fd := e.resolveOverloadByValues(overloads, values)
	if fd == nil {
		return nil, fmt.Errorf("no overload of %q accepts %d arguments", overloads[0].Name, len(values))
	}
	return e.runFunction(fd, values, owner)
}

// runFunction binds already-evaluated arguments and runs the body.
func (e *Evaluator) runFunction(fd *ast.FunctionDef, values []fptypes.Value, owner *ast.Library) (fptypes.Value, error) {
	if fd.External {
		return nil, fmt.Errorf("external function '%s' not implemented", fd.Name)
	}
	var child *Context
	if owner != nil {
		// A child of the memoized library scope, not a fresh one: the operand
		// bindings are per call, everything else the scope carries is per library.
		child = e.libraryScope(owner).ChildScope()
	} else {
		// The body sees its operands and its library, not its caller's
		// aliases: a function of Y called from a query over Y read the query's.
		child = e.ctx.callScope()
	}
	// The semantic phase records the conversion of an argument of a call within
	// one library. It is not given an included one.
	unrecorded := owner != nil || e.ctx.Plan == nil
	for i, val := range values {
		if i < len(fd.Operands) {
			if unrecorded {
				val, _ = e.asDeclared(val, fd.Operands[i].Type, child.Library, false)
			}
			child.Aliases[fd.Operands[i].Name] = val
		}
	}
	result, err := NewEvaluator(child).Eval(fd.Body)
	if owner != nil {
		err = inLibrary(err, libraryName(owner))
	}
	return result, err
}

func (e *Evaluator) evalBuiltinFunction(n *ast.FunctionCall) (fptypes.Value, error) {
	name := strings.ToLower(n.Name)

	// If source is present, evaluate it first
	var source fptypes.Value
	if n.Source != nil {
		var err error
		source, err = e.Eval(n.Source)
		if err != nil {
			return nil, err
		}
	}

	// resolveSource returns the effective first argument and the remaining operands.
	// For fluent calls (x.func()), source is x and operands are n.Operands.
	// For standalone calls (func(x, ...)), source is nil, so we use Operands[0] as
	// the effective source and Operands[1:] as the remaining operands.
	operands := n.Operands
	resolveSource := func() (fptypes.Value, error) {
		if source != nil {
			return source, nil
		}
		if len(operands) > 0 {
			val, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			operands = operands[1:]
			return val, nil
		}
		return nil, nil
	}

	switch name {
	case "count":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		return funcs.Count(c), nil
	case "exists":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return fptypes.NewBoolean(false), nil
		}
		// CQL: Exists returns true if collection has any non-null elements
		if list, ok := src.(cqltypes.List); ok {
			for _, v := range list.Values {
				if v != nil {
					return fptypes.NewBoolean(true), nil
				}
			}
			return fptypes.NewBoolean(false), nil
		}
		return fptypes.NewBoolean(true), nil
	case "first":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		v, _ := c.First()
		return v, nil
	case "last":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		v, _ := c.Last()
		return v, nil
	case "where":
		return e.evalWhere(source, n.Operands)
	case "select":
		return e.evalSelect(source, n.Operands)
	case "tostring":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.ToString(src), nil
	case "tointeger":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src != nil {
			return convertToType(src, "Integer")
		}
		return nil, nil
	case "todecimal":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src != nil {
			v, err := convertToType(src, "Decimal")
			if errors.Is(err, funcs.ErrNotADecimal) {
				return nil, nil // see funcs.DecimalFromString
			}
			return v, err
		}
		return nil, nil
	case "not":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		return fptypes.NewBoolean(!isTrue(src)), nil
	case "length":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			// CQL: Length(null string) = null, Length(null list) = 0
			// Check if the argument is typed as a list (via "as List<...>" cast)
			if len(n.Operands) > 0 {
				if asExpr, ok := n.Operands[0].(*ast.AsExpression); ok {
					if _, ok := asExpr.Type.(*ast.ListType); ok {
						return fptypes.NewInteger(0), nil
					}
				}
			}
			return nil, nil
		}
		// String length
		if s, ok := src.(fptypes.String); ok {
			return fptypes.NewInteger(int64(len(s.Value()))), nil
		}
		// List length — count all elements including nulls
		if list, ok := src.(cqltypes.List); ok {
			return fptypes.NewInteger(int64(len(list.Values))), nil
		}
		c := toCollection(src)
		return fptypes.NewInteger(int64(c.Count())), nil
	case "coalesce":
		// Coalesce checks source first (for fluent), then all operands.
		// If given a single list argument, iterate its items.
		if source != nil {
			return source, nil
		}
		for _, arg := range n.Operands {
			val, err := e.Eval(arg)
			if err != nil {
				return nil, err
			}
			if val != nil {
				// If the single argument is a list, iterate its items
				if len(n.Operands) == 1 {
					c := toCollection(val)
					if c != nil {
						for _, item := range c {
							if item != nil {
								return item, nil
							}
						}
						return nil, nil
					}
				}
				return val, nil
			}
		}
		return nil, nil
	case "now":
		return funcs.NowAt(e.ctx.EvaluationTimestamp)
	case "today":
		return funcs.TodayAt(e.ctx.EvaluationTimestamp)
	case "sum":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return e.sumOverChoices(firstArgument(n), src)
	case "avg":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		v, err := e.evalAggregateAvg(src)
		return e.orNullOverAnotherBranch(firstArgument(n), v, err)
	case "min":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return e.evalAggregateMinMax(src, true)
	case "max":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return e.evalAggregateMinMax(src, false)
	case "abs":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		v, err := e.evalAbs(src)
		return e.orNullOverAnotherBranch(firstArgument(n), v, err)
	case "flatten":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return e.evalFlatten(src), nil
	case "distinct":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return e.distinctList(toCollection(src))

	// Clinical functions
	case "ageinyears", "ageinmonths", "ageinweeks", "ageindays",
		"ageinhours", "ageinminutes", "ageinseconds",
		"ageinyearsat", "ageinmonthsat", "ageinweeksat", "ageindaysat",
		"ageinhoursat", "ageinminutesat", "ageinsecondsat",
		"calculateageinyears", "calculateageinmonths", "calculateageinweeks", "calculateageindays",
		"calculateageinhours", "calculateageinminutes", "calculateageinseconds",
		"calculateageinyearsat", "calculateageinmonthsat", "calculateageinweeksat", "calculateageindaysat",
		"calculateageinhoursat", "calculateageinminutesat", "calculateageinsecondsat":
		return e.evalAge(name, n.Operands)

	// String functions
	case "upper":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.Upper(src), nil
	case "lower":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.Lower(src), nil
	case "startswith":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) > 0 {
			arg, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			return funcs.StartsWith(src, arg), nil
		}
		return fptypes.NewBoolean(false), nil
	case "endswith":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) > 0 {
			arg, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			return funcs.EndsWith(src, arg), nil
		}
		return fptypes.NewBoolean(false), nil
	case "indexof":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) > 0 {
			arg, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			// CQL spec: IndexOf with a null argument returns null
			if arg == nil {
				return nil, nil
			}
			// If source is a list/collection, do list IndexOf
			if _, isList := src.(cqltypes.List); isList {
				c := toCollection(src)
				for i, item := range c {
					if item != nil && sameValue(item, arg) {
						return fptypes.NewInteger(int64(i)), nil
					}
				}
				return fptypes.NewInteger(-1), nil
			}
			return funcs.IndexOf(src, arg), nil
		}
		return fptypes.NewInteger(-1), nil
	case "matches":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) > 0 {
			arg, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			return funcs.Matches(src, arg), nil
		}
		return fptypes.NewBoolean(false), nil
	case "replacematches":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) >= 2 {
			pat, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			rep, err := e.Eval(operands[1])
			if err != nil {
				return nil, err
			}
			return funcs.ReplaceMatches(src, pat, rep), nil
		}
		return src, nil
	case "combine":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		c := toCollection(src)
		sep := ""
		if len(operands) > 0 {
			s, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			if s != nil {
				sep = s.String()
			}
		}
		return funcs.Combine(c, sep), nil
	case "split":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) > 0 {
			sep, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			if sep != nil {
				return funcs.Split(src, sep.String()), nil
			}
			// null separator → return list with source as single element
			return funcs.SplitNull(src), nil
		}
		return src, nil

	// Statistical aggregate functions
	case "alltrue":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		return funcs.AllTrue(c), nil
	case "anytrue":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		return funcs.AnyTrue(c), nil
	case "populationstddev":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		// This was the one of the five statistics the Quantity fix did not
		// reach: PopulationVariance answered 1 'mg2' and StdDev answered
		// 1.41 'mg', while this answered the bare number 0. The helper it
		// needed already existed.
		if quantities, found, err := quantityOperands(c); found {
			if err != nil {
				return nil, err
			}
			return quantityAggregate(stdDevOfQuantities(quantities, false))
		}
		if _, found := uncertainOperands(c); found {
			return nil, undefinedOverUncertainty("PopulationStdDev")
		}
		return funcs.PopulationStdDev(c), nil
	case "populationvariance":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		if quantities, found, err := quantityOperands(c); found {
			if err != nil {
				return nil, err
			}
			return quantityAggregate(varianceOfQuantities(quantities, false))
		}
		if _, found := uncertainOperands(c); found {
			return nil, undefinedOverUncertainty("PopulationVariance")
		}
		return funcs.PopulationVariance(c), nil
	case "stddev":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		if quantities, found, err := quantityOperands(c); found {
			if err != nil {
				return nil, err
			}
			return quantityAggregate(stdDevOfQuantities(quantities, true))
		}
		if _, found := uncertainOperands(c); found {
			return nil, undefinedOverUncertainty("StdDev")
		}
		return funcs.StdDev(c), nil
	case "variance":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		if quantities, found, err := quantityOperands(c); found {
			if err != nil {
				return nil, err
			}
			return quantityAggregate(varianceOfQuantities(quantities, true))
		}
		if _, found := uncertainOperands(c); found {
			return nil, undefinedOverUncertainty("Variance")
		}
		return funcs.Variance(c), nil

	// Temporal functions
	case "timeofday":
		return funcs.TimeOfDayAt(e.ctx.EvaluationTimestamp)

	// Advanced string functions
	case "positionof":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) > 0 {
			pattern, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			return funcs.PositionOf(src, pattern), nil
		}
		return fptypes.NewInteger(-1), nil
	case "lastpositionof":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) > 0 {
			pattern, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			return funcs.LastPositionOf(src, pattern), nil
		}
		return fptypes.NewInteger(-1), nil
	case "substring":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) > 0 {
			start, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			if start == nil {
				return nil, nil // null start index → null
			}
			length := -1
			if len(operands) > 1 {
				l, err := e.Eval(operands[1])
				if err != nil {
					return nil, err
				}
				if l == nil {
					return nil, nil // null length → null
				}
				if li, ok := l.(fptypes.Integer); ok {
					length = int(li.Value())
				}
			}
			startIdx := 0
			if si, ok := start.(fptypes.Integer); ok {
				startIdx = int(si.Value())
			}
			return funcs.Substring(src, startIdx, length), nil
		}
		return src, nil

	// Advanced list functions
	case "mode":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		return funcs.Mode(c), nil
	case "median":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		// funcs.Median takes numbers only, and a list of doses has none, so the
		// median of any of them was null. Quantities are ordered and averaged
		// here, through Quantity, which keeps their units.
		if quantities, found, err := quantityOperands(c); found {
			if err != nil {
				return nil, err
			}
			return quantityAggregate(medianQuantities(quantities))
		}
		if _, found := uncertainOperands(c); found {
			return nil, undefinedOverUncertainty("Median")
		}
		return funcs.Median(c), nil
	case "geometricmean":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		c := toCollection(src)
		// The last of the aggregates that read a Quantity as zero. See
		// geometricMeanOfQuantities for why that showed up as null.
		if quantities, found, err := quantityOperands(c); found {
			if err != nil {
				return nil, err
			}
			return quantityAggregate(geometricMeanOfQuantities(quantities))
		}
		if _, found := uncertainOperands(c); found {
			return nil, undefinedOverUncertainty("GeometricMean")
		}
		return funcs.GeometricMean(c), nil
	case "tail":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		c := toCollection(src)
		return cqltypes.NewList(funcs.Tail(c)), nil
	case "take":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		if len(operands) > 0 {
			arg, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			if arg == nil {
				return cqltypes.NewList(fptypes.Collection{}), nil
			}
			if ai, ok := arg.(fptypes.Integer); ok {
				c := toCollection(src)
				return cqltypes.NewList(funcs.Take(c, int(ai.Value()))), nil
			}
		}
		return src, nil
	case "skip":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		if len(operands) > 0 {
			arg, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			if ai, ok := arg.(fptypes.Integer); ok {
				c := toCollection(src)
				return cqltypes.NewList(funcs.Skip(c, int(ai.Value()))), nil
			}
		}
		return src, nil

	case "slice":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		list, ok := src.(cqltypes.List)
		if !ok {
			return nil, nil
		}
		// An omitted or null bound falls back to the edge of the list, which is what
		// makes Slice(list) the whole list and Slice(list, 1, null) everything after
		// the first element.
		start, end := 0, len(list.Values)
		if len(operands) >= 1 {
			startVal, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			if startInt, ok := startVal.(fptypes.Integer); ok {
				start = int(startInt.Value())
			}
		}
		if len(operands) >= 2 {
			endVal, err := e.Eval(operands[1])
			if err != nil {
				return nil, err
			}
			if endInt, ok := endVal.(fptypes.Integer); ok {
				end = int(endInt.Value())
			}
		}
		return cqltypes.NewList(funcs.Slice(list.Values, start, end)), nil

	case "sublist":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		list, ok := src.(cqltypes.List)
		if !ok {
			return nil, nil
		}
		if len(operands) < 1 {
			return nil, fmt.Errorf("SubList requires a start index")
		}
		startVal, err := e.Eval(operands[0])
		if err != nil {
			return nil, err
		}
		startInt, ok := startVal.(fptypes.Integer)
		if !ok {
			return nil, nil
		}
		start := int(startInt.Value())
		if start < 0 {
			start = 0
		}
		items := list.Values
		if start >= len(items) {
			return cqltypes.NewList(fptypes.Collection{}), nil
		}
		result := items[start:]
		if len(operands) >= 2 {
			lenVal, err := e.Eval(operands[1])
			if err != nil {
				return nil, err
			}
			if lenInt, ok := lenVal.(fptypes.Integer); ok {
				length := int(lenInt.Value())
				if length >= 0 && length < len(result) {
					result = result[:length]
				}
			}
		}
		cp := make(fptypes.Collection, len(result))
		copy(cp, result)
		return cqltypes.NewList(cp), nil

	case "splitonmatches":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		s, ok := src.(fptypes.String)
		if !ok {
			return nil, nil
		}
		if len(operands) < 1 {
			return nil, fmt.Errorf("SplitOnMatches requires a regex pattern")
		}
		patternVal, err := e.Eval(operands[0])
		if err != nil {
			return nil, err
		}
		pattern, ok := patternVal.(fptypes.String)
		if !ok {
			return nil, nil
		}
		re, err := regexp.Compile(pattern.Value())
		if err != nil {
			return nil, fmt.Errorf("SplitOnMatches: invalid regex %q: %w", pattern.Value(), err)
		}
		parts := re.Split(s.Value(), -1)
		vals := make(fptypes.Collection, len(parts))
		for i, p := range parts {
			vals[i] = fptypes.NewString(p)
		}
		return cqltypes.NewList(vals), nil

	// Null operators
	case "isnull":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return IsNull(src), nil
	case "istrue":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return IsTrue(src), nil
	case "isfalse":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return IsFalse(src), nil

	// DateTime construction
	case "date":
		if len(n.Operands) >= 1 {
			year, err := e.Eval(n.Operands[0])
			if err != nil {
				return nil, err
			}
			var month, day fptypes.Value
			if len(n.Operands) >= 2 {
				month, err = e.Eval(n.Operands[1])
				if err != nil {
					return nil, err
				}
			}
			if len(n.Operands) >= 3 {
				day, err = e.Eval(n.Operands[2])
				if err != nil {
					return nil, err
				}
			}
			return funcs.DateConstructor(year, month, day)
		}
		return nil, nil
	case "datetime":
		if len(n.Operands) >= 1 {
			year, err := e.Eval(n.Operands[0])
			if err != nil {
				return nil, err
			}
			args := make([]fptypes.Value, 8)
			args[0] = year
			for i := 1; i < len(n.Operands) && i < 8; i++ {
				args[i], err = e.Eval(n.Operands[i])
				if err != nil {
					return nil, err
				}
			}
			// A constructor makes a value, so it is a door: unless the caller
			// passed an offset argument, the result assumes the request's. See
			// situate.
			built, err := funcs.DateTimeConstructor(args[0], args[1], args[2], args[3], args[4], args[5], args[6], args[7])
			if err != nil {
				return nil, err
			}
			return e.situate(built), nil
		}
		return nil, nil
	case "time":
		if len(n.Operands) >= 1 {
			args := make([]fptypes.Value, 4)
			for i := 0; i < len(n.Operands) && i < 4; i++ {
				var err error
				args[i], err = e.Eval(n.Operands[i])
				if err != nil {
					return nil, err
				}
			}
			return funcs.TimeConstructor(args[0], args[1], args[2], args[3])
		}
		return nil, nil

	// Interval functions
	case "width":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if iv, ok := src.(cqltypes.Interval); ok {
			iv = e.typedOperand(n, iv)
			v, err := funcs.IntervalWidth(iv)
			return e.stepWithinItsType(n, v, err)
		}
		return nil, nil
	case "size":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if iv, ok := src.(cqltypes.Interval); ok {
			iv = e.typedOperand(n, iv)
			v, err := funcs.IntervalSize(iv)
			return e.stepWithinItsType(n, v, err)
		}
		return nil, nil

	// Math functions
	case "round":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		precision := 0
		if len(operands) > 0 {
			pv, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			if pi, ok := pv.(fptypes.Integer); ok {
				precision = int(pi.Value())
			}
		}
		return funcs.Round(src, precision)

	case "floor":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.Floor(src)

	case "ceiling":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.Ceiling(src)

	case "truncate":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.Truncate(src)

	case "ln":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.Ln(src)

	case "log":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) < 1 {
			return nil, fmt.Errorf("log requires a base argument")
		}
		base, err := e.Eval(operands[0])
		if err != nil {
			return nil, err
		}
		return funcs.Log(src, base)

	case "exp":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.Exp(src)

	case "power":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) < 1 {
			return nil, fmt.Errorf("power requires an exponent argument")
		}
		exp, err := e.Eval(operands[0])
		if err != nil {
			return nil, err
		}
		return funcs.Power(src, exp)

	case "precision":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.Precision(src)

	case "highboundary":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		var prec fptypes.Value
		if len(operands) > 0 {
			prec, err = e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
		}
		bound, err := funcs.HighBoundary(src, prec)
		return e.situateRefinement(src, bound, err)

	case "lowboundary":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		var prec fptypes.Value
		if len(operands) > 0 {
			prec, err = e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
		}
		bound, err := funcs.LowBoundary(src, prec)
		return e.situateRefinement(src, bound, err)

	// Indexer
	case "indexer":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) > 0 {
			arg, err := e.Eval(operands[0])
			if err != nil {
				return nil, err
			}
			if ai, ok := arg.(fptypes.Integer); ok {
				idx := int(ai.Value())
				// String indexer: return character at index
				if sv, ok := src.(fptypes.String); ok {
					str := sv.Value()
					if idx < 0 || idx >= len(str) {
						return nil, nil
					}
					return fptypes.NewString(string(str[idx])), nil
				}
				// Collection indexer
				c := toCollection(src)
				return funcs.Indexer(c, idx), nil
			}
		}
		return nil, nil

	// Concatenate
	case "concatenate":
		var result strings.Builder
		allArgs := make([]fptypes.Value, 0, 1+len(n.Operands))
		if source != nil {
			allArgs = append(allArgs, source)
		}
		for _, op := range n.Operands {
			v, err := e.Eval(op)
			if err != nil {
				return nil, err
			}
			if v == nil {
				return nil, nil // null propagation
			}
			allArgs = append(allArgs, v)
		}
		for _, arg := range allArgs {
			result.WriteString(arg.String())
		}
		return fptypes.NewString(result.String()), nil

	// Conversion functions
	case "todatetime":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		// Placed at the request's offset like any other DateTime entering the
		// engine: a string conversion is a door too. See situate.
		converted, err := funcs.ToDateTime(src)
		if err != nil {
			return nil, err
		}
		return e.situate(converted), nil
	case "totime":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.ToTime(src)
	case "toboolean":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.ToBoolean(src)
	case "toquantity":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.ToQuantity(src)
	case "todate":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		// Not situated: the date of a string is the one written (plan 014).
		return funcs.ToDate(src)
	case "toratio":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.ToRatio(src)
	case "toconcept":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		return funcs.ToConcept(src)

	// Message(source, condition, code, severity, message) — returns the first argument
	case "message":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		// Evaluate remaining operands
		var condition fptypes.Value
		var severity, msg string
		for i, op := range operands {
			val, err := e.Eval(op)
			if err != nil {
				return nil, err
			}
			switch i {
			case 0:
				condition = val
			case 2:
				if s, ok := val.(fptypes.String); ok {
					severity = s.Value()
				}
			case 3:
				if s, ok := val.(fptypes.String); ok {
					msg = s.Value()
				}
			}
		}
		// If condition is true and severity is Error, raise an error
		if isTrue(condition) && strings.EqualFold(severity, "Error") {
			return nil, fmt.Errorf("CQL Message error: %s", msg)
		}
		return src, nil

	// Product aggregate
	case "product":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		v, err := e.evalAggregateProduct(src)
		return e.orNullOverAnotherBranch(firstArgument(n), v, err)

	// ConvertsTo* predicates (CQL 1.5.3 §22)
	// Null in → null out. Never errors. Returns true if conversion would succeed.
	case "convertstostring":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		return fptypes.NewBoolean(true), nil

	case "convertstoboolean":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		// Per CQL spec, only 0 and 1 convert to Boolean for Integer/Decimal.
		// funcs.ToBoolean is too permissive (any non-zero → true), so we check
		// integer range explicitly before delegating.
		switch val := src.(type) {
		case fptypes.Integer:
			v := val.Value()
			return fptypes.NewBoolean(v == 0 || v == 1), nil
		case fptypes.Decimal:
			v := val.Value()
			return fptypes.NewBoolean(v.IsZero() || v.Equal(decimal.NewFromInt(1))), nil
		default:
			result, convErr := funcs.ToBoolean(src)
			return fptypes.NewBoolean(convErr == nil && result != nil), nil
		}

	case "convertstointeger":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		result, convErr := convertToType(src, "integer")
		return fptypes.NewBoolean(convErr == nil && result != nil), nil

	case "convertstodecimal":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		result, convErr := convertToType(src, "decimal")
		return fptypes.NewBoolean(convErr == nil && result != nil), nil

	case "convertstolong":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		switch v := src.(type) {
		case fptypes.Integer:
			return fptypes.NewBoolean(true), nil
		case fptypes.String:
			_, parseErr := strconv.ParseInt(v.Value(), 10, 64)
			return fptypes.NewBoolean(parseErr == nil), nil
		default:
			return fptypes.NewBoolean(false), nil
		}

	case "convertstoquantity":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		result, convErr := funcs.ToQuantity(src)
		return fptypes.NewBoolean(convErr == nil && result != nil), nil

	case "convertstodate":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		// "returns true if its argument is or can be converted to a Date
		// value. See the ToDate operator" (CQL 1.5.3, Appendix B): ToDate's
		// overloads, and what ToDate reads (plan 014).
		switch src.(type) {
		case fptypes.Date, fptypes.DateTime, fptypes.String:
			converted, err := funcs.ToDate(src)
			if err != nil {
				return nil, err
			}
			return fptypes.NewBoolean(converted != nil), nil
		}
		return fptypes.NewBoolean(false), nil

	case "convertstodatetime":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		switch v := src.(type) {
		case fptypes.DateTime:
			return fptypes.NewBoolean(true), nil
		case fptypes.Date:
			return fptypes.NewBoolean(true), nil
		case fptypes.String:
			_, parseErr := cqltypes.NewDateTime(v.Value())
			return fptypes.NewBoolean(parseErr == nil), nil
		default:
			return fptypes.NewBoolean(false), nil
		}

	case "convertstotime":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		switch v := src.(type) {
		case fptypes.Time:
			return fptypes.NewBoolean(true), nil
		case fptypes.String:
			result, convErr := funcs.ToTime(v)
			return fptypes.NewBoolean(convErr == nil && result != nil), nil
		default:
			return fptypes.NewBoolean(false), nil
		}

	case "convertstoratio":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		// What ToRatio converts (plan 014): a Ratio, or a string it reads.
		switch src.(type) {
		case cqltypes.Ratio, fptypes.String:
			converted, err := funcs.ToRatio(src)
			if err != nil {
				return nil, err
			}
			return fptypes.NewBoolean(converted != nil), nil
		}
		return fptypes.NewBoolean(false), nil

	case "anyinvalueset":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) < 1 {
			return nil, fmt.Errorf("AnyInValueSet requires a valueset argument")
		}
		vsName := ""
		if idRef, ok := operands[0].(*ast.IdentifierRef); ok {
			vsName = idRef.Name
		} else {
			val, evalErr := e.Eval(operands[0])
			if evalErr != nil {
				return nil, evalErr
			}
			if s, ok := val.(fptypes.String); ok {
				vsName = s.Value()
			}
		}
		if vsName == "" {
			return nil, fmt.Errorf("AnyInValueSet: could not resolve valueset reference")
		}
		return e.evalAnyInValueSet(src, vsName)

	case "anyincodesystem":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) < 1 {
			return nil, fmt.Errorf("AnyInCodeSystem requires a codesystem argument")
		}
		csName := ""
		if idRef, ok := operands[0].(*ast.IdentifierRef); ok {
			csName = idRef.Name
		} else {
			val, evalErr := e.Eval(operands[0])
			if evalErr != nil {
				return nil, evalErr
			}
			if s, ok := val.(fptypes.String); ok {
				csName = s.Value()
			}
		}
		if csName == "" {
			return nil, fmt.Errorf("AnyInCodeSystem: could not resolve codesystem reference")
		}
		return e.evalAnyInCodeSystem(src, csName)

	case "subsumes":
		left, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) < 1 {
			return nil, fmt.Errorf("Subsumes requires two code arguments")
		}
		right, err := e.Eval(operands[0])
		if err != nil {
			return nil, err
		}
		return e.evalSubsumes(left, right)

	case "subsumedby":
		left, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) < 1 {
			return nil, fmt.Errorf("SubsumedBy requires two code arguments")
		}
		right, err := e.Eval(operands[0])
		if err != nil {
			return nil, err
		}
		return e.evalSubsumedBy(left, right)

	case "expandvalueset":
		vsURL := ""
		// Fluent: source is a string URL
		if source != nil {
			if s, ok := source.(fptypes.String); ok {
				vsURL = s.Value()
			}
		}
		// Standalone: first operand is a ValueSet reference or URL string
		if vsURL == "" && len(operands) > 0 {
			if idRef, ok := operands[0].(*ast.IdentifierRef); ok {
				vsURL, _ = e.ctx.ResolveValueSetURL(idRef.Name)
			}
			if vsURL == "" {
				val, evalErr := e.Eval(operands[0])
				if evalErr != nil {
					return nil, evalErr
				}
				if s, ok := val.(fptypes.String); ok {
					vsURL = s.Value()
				}
			}
		}
		return e.evalExpandValueSet(vsURL)

	case "convertquantity":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) < 1 {
			return nil, fmt.Errorf("ConvertQuantity requires a target unit")
		}
		unitVal, err := e.Eval(operands[0])
		if err != nil {
			return nil, err
		}
		unitStr, ok := unitVal.(fptypes.String)
		if !ok {
			return nil, nil
		}
		return e.evalConvertQuantity(src, unitStr.Value())

	case "canconvertquantity":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if len(operands) < 1 {
			return nil, fmt.Errorf("CanConvertQuantity requires a target unit")
		}
		unitVal, err := e.Eval(operands[0])
		if err != nil {
			return nil, err
		}
		unitStr, ok := unitVal.(fptypes.String)
		if !ok {
			return nil, nil
		}
		return e.evalCanConvertQuantity(src, unitStr.Value())

	// tolong — converts Integer or String to Long (int64).
	// On null, returns null. On invalid input, returns null.
	case "tolong":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		switch v := src.(type) {
		case fptypes.Integer:
			return v, nil // Already int64 internally
		case fptypes.String:
			n, parseErr := strconv.ParseInt(v.Value(), 10, 64)
			if parseErr != nil {
				return nil, nil
			}
			return fptypes.NewInteger(n), nil
		default:
			return nil, nil
		}

	// children — returns all child values of the input object.
	// On null, returns null. On non-object, returns empty list.
	case "children":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		if obj, ok := src.(*fptypes.ObjectValue); ok {
			return cqltypes.NewList(obj.Children()), nil
		}
		return cqltypes.NewList(fptypes.Collection{}), nil

	// descendents/descendants — returns all descendant elements (CQL spec).
	// On null, returns null. On non-null, returns empty list (simplified).
	case "descendents", "descendants":
		src, err := resolveSource()
		if err != nil {
			return nil, err
		}
		if src == nil {
			return nil, nil
		}
		return cqltypes.NewList(fptypes.Collection{}), nil

	default:
		return nil, fmt.Errorf("unknown function: %s", n.Name)
	}
}

// ---------------------------------------------------------------------------
// Member access
// ---------------------------------------------------------------------------

// evalIncludedDefinition resolves `alias.name` against an included library's
// definitions, codes, concepts and value sets. The third return reports whether
// alias named an include at all, so an ordinary member access on a value keeps
// its existing path.
func (e *Evaluator) evalIncludedDefinition(alias, name string) (fptypes.Value, bool, error) {
	if _, loaded := e.ctx.IncludedLibraries[alias]; !loaded {
		// The alias may name an include that is only resolved on demand.
		if !e.ctx.hasInclude(alias) {
			return nil, false, nil
		}
		if err := e.ensureLibraryLoaded(alias); err != nil {
			return nil, true, err
		}
	}
	lib, ok := e.ctx.IncludedLibraries[alias]
	if !ok || lib == nil {
		return nil, false, nil
	}
	scope := e.libraryScope(lib)
	// Codes, concepts and anything already evaluated.
	// Access is decided from the declaration, before the memoized results are
	// consulted: the cache fills as the library evaluates its own definitions, so
	// checking it first let a private define escape as soon as anything inside
	// the library had read it.
	for _, stmt := range lib.Statements {
		if stmt.Name == name && stmt.AccessLevel == ast.AccessPrivate {
			return nil, true, fmt.Errorf("%q is private to library %q", name, alias)
		}
	}
	if v, ok := scope.Definitions[name]; ok {
		return v, true, nil
	}
	if _, ok := scope.ValueSets[name]; ok {
		return cqltypes.NewValueSetRef(name, alias), true, nil
	}
	for _, stmt := range lib.Statements {
		if stmt.Name != name {
			continue
		}
		v, err := NewEvaluator(scope).Eval(stmt.Expression)
		if err != nil {
			return nil, true, fmt.Errorf("evaluating %q of library %q: %w", name, alias, inLibrary(err, libraryName(lib)))
		}
		// Memoize: a CQL definition is evaluated once, and referencing one three
		// times must not issue three retrieves.
		scope.Definitions[name] = v
		return v, true, nil
	}
	return nil, true, fmt.Errorf("library %q has no definition named %q", alias, name)
}

// libraryScope returns the memoized scope for a library, building it on first
// use. Sharing it makes a definition of an included library evaluate once per
// evaluation, and keeps the six maps a library scope carries from being rebuilt
// on every call into that library.
func (e *Evaluator) libraryScope(lib *ast.Library) *Context {
	if lib == nil {
		return e.ctx
	}
	if e.ctx.libraryScopes == nil {
		return e.ctx.LibraryScope(lib)
	}
	if scope, ok := e.ctx.libraryScopes[lib]; ok {
		return scope
	}
	scope := e.ctx.LibraryScope(lib)
	e.ctx.libraryScopes[lib] = scope
	return scope
}

func (e *Evaluator) evalMemberAccess(n *ast.MemberAccess) (fptypes.Value, error) {
	// `Alias.Name` where Alias is an include names a definition of that library,
	// not a property of a value. Only functions were reachable across an include
	// before, so a library's definitions were invisible to the libraries that
	// included it.
	//
	// Anything bound in scope wins, and is checked first: a query alias or a
	// function operand may share a name with an include, and `({…}) H return H.x`
	// is about the row, not about the library that happens to be called H.
	if idRef, ok := n.Source.(*ast.IdentifierRef); ok {
		if _, bound := e.ctx.ResolveIdentifier(idRef.Name); !bound {
			if v, ok, err := e.evalIncludedDefinition(idRef.Name, n.Member); ok {
				return v, err
			}
		}
	}
	source, err := e.Eval(n.Source)
	if err != nil {
		return nil, err
	}
	// A null list is null, not an empty one: both reference engines answer
	// (null as List<Tuple{a Integer}>).a with null.
	if source == nil {
		return nil, nil
	}
	// A list is read entry by entry, which is member access's alone: a sort key
	// asks about a row, and a row that is a list has no columns. See elementOfEach.
	if list, ok := source.(cqltypes.List); ok {
		return e.elementOfEach(list, n.Member, n), nil
	}
	// From here the question is only "what is element `Member` of this value",
	// which is not a question about the member-access syntax: a sort key asks the
	// same one about the same values. It is answered in one place. See elementOf.
	//
	// A name the value does not have is null here. The distinction elementOf
	// reports — absent, as against present and null — is what a sort key needs to
	// tell a typo from an optional element, and what a member access has no use
	// for.
	v, _ := e.elementOf(source, n.Member, n)
	return v, nil
}

// ---------------------------------------------------------------------------
// Index access
// ---------------------------------------------------------------------------

func (e *Evaluator) evalIndexAccess(n *ast.IndexAccess) (fptypes.Value, error) {
	source, err := e.Eval(n.Source)
	if err != nil {
		return nil, err
	}
	idx, err := e.Eval(n.Index)
	if err != nil {
		return nil, err
	}
	if source == nil || idx == nil {
		return nil, nil
	}
	c := toCollection(source)
	i, ok := idx.(fptypes.Integer)
	if !ok {
		return nil, fmt.Errorf("index must be integer, got %s", idx.Type())
	}
	iv := int(i.Value())
	if iv < 0 || iv >= c.Count() {
		return nil, nil
	}
	return c[iv], nil
}

// ---------------------------------------------------------------------------
// Retrieve
// ---------------------------------------------------------------------------

// resolveRetrieveValueSet resolves the value set a retrieve filters by, in the
// library the reference names.
//
// `[Condition: Common."Diabetes"]` means Common's value set, and resolving by
// bare name meant the local one of that name was used instead — the wrong URL,
// silently, where a measure and a shared library both define a set with the same
// name. Which they do: "Diabetes" is exactly the sort of name two libraries
// arrive at independently.
func (e *Evaluator) resolveRetrieveValueSet(ref *ast.IdentifierRef) (string, bool) {
	if ref.Library == "" {
		return e.ctx.ResolveValueSetURL(ref.Name)
	}
	lib, ok := e.ctx.IncludedLibraries[ref.Library]
	if !ok || lib == nil {
		// The alias names no library this evaluation loaded. Falling back to a
		// local set of the same name is how the wrong URL got used; leaving it
		// unresolved lets the ordinary identifier path report the mistake.
		return "", false
	}
	for _, vs := range lib.ValueSets {
		if vs.Name == ref.Name {
			return vs.ID, true
		}
	}
	return "", false
}

func (e *Evaluator) evalRetrieve(n *ast.Retrieve) (fptypes.Value, error) {
	if e.ctx.DataProvider == nil {
		return cqltypes.NewList(nil), nil
	}
	resourceType := ""
	if n.ResourceType != nil {
		resourceType = n.ResourceType.Name
	}
	// Resolve codes/valueset for filtering
	var codes interface{}
	if n.Codes != nil {
		if ref, ok := n.Codes.(*ast.IdentifierRef); ok {
			// Could be a valueset reference
			if url, ok := e.resolveRetrieveValueSet(ref); ok {
				codes = url
			} else {
				val, err := e.Eval(n.Codes)
				if err != nil {
					return nil, err
				}
				codes = val
			}
		} else {
			val, err := e.Eval(n.Codes)
			if err != nil {
				return nil, err
			}
			codes = val
		}
	}
	// Evaluate date range if present
	var dateRange interface{}
	if n.DateRange != nil {
		val, err := e.Eval(n.DateRange)
		if err != nil {
			return nil, fmt.Errorf("retrieve [%s] date range eval: %w", resourceType, err)
		}
		// Only an interval is a range: a list on the right of `during` is a
		// membership question.
		if _, isInterval := val.(cqltypes.Interval); isInterval {
			dateRange = widenForPrecision(val, n.DatePrecision)
		}
	}
	// `[Condition: "Diabetes"]` says which codes to filter by but not which
	// element carries them. That is the model's primary code path, and it was
	// never consulted: every retrieve reached the provider with an empty path,
	// leaving it to guess which element the codes referred to.
	codePath := n.CodePath
	if codePath == "" && codes != nil && e.ctx.ModelInfo != nil {
		codePath = e.ctx.ModelInfo.PrimaryCodePath(resourceType)
	}
	req := RetrieveRequest{
		ResourceType:   resourceType,
		CodePath:       codePath,
		CodeComparator: n.CodeComparator,
		Codes:          codes,
		DatePath:       n.DatePath,
		DateRange:      dateRange,
		DatePrecision:  n.DatePrecision,
		Limit:          retrieveLimit(e.ctx.MaxRetrieveSize),
	}
	if err := e.ctx.applyRetrieveContext(&req); err != nil {
		return nil, err
	}
	results, err := e.ctx.DataProvider.Retrieve(e.ctx.GoCtx, req)
	if observer, ok := e.ctx.TraceListener.(RetrieveObserver); ok {
		observer.OnRetrieve(req, len(results), err)
	}
	if err != nil {
		return nil, fmt.Errorf("retrieve [%s] failed: %w", resourceType, err)
	}
	// Refuse rather than truncate. A quality measure computed over a silently
	// shortened population is wrong without saying so, and a wrong denominator
	// is worse than no answer.
	if e.ctx.MaxRetrieveSize > 0 && len(results) > e.ctx.MaxRetrieveSize {
		return nil, fmt.Errorf("%w: retrieve [%s] returned %d resources, limit is %d",
			ErrMaxRetrieveSizeExceeded, resourceType, len(results), e.ctx.MaxRetrieveSize)
	}
	// Convert JSON results to fhirpath Objects
	values := make(fptypes.Collection, 0, len(results))
	for _, raw := range results {
		obj := fptypes.NewObjectValue([]byte(raw))
		values = append(values, obj)
	}
	return cqltypes.NewList(values), nil
}

// ---------------------------------------------------------------------------
// Query
// ---------------------------------------------------------------------------

func (e *Evaluator) evalQuery(n *ast.Query) (fptypes.Value, error) {
	if len(n.Sources) == 0 {
		return cqltypes.NewList(nil), nil
	}

	// Evaluate all sources and build their collections.
	allSources := make([]fptypes.Collection, len(n.Sources))
	var firstSource fptypes.Value
	for idx, src := range n.Sources {
		val, err := e.Eval(src.Source)
		if err != nil {
			return nil, err
		}
		if idx == 0 {
			firstSource = val
		}
		allSources[idx] = toCollection(val)
	}
	_, sourceIsList := firstSource.(cqltypes.List)

	// Build the cartesian product of all sources as a list of alias maps. This
	// loop evaluates nothing, so the periodic check in Eval never runs here and
	// a product large enough to matter has to be interrupted on its own.
	combos := []queryCombo{{aliases: make(map[string]fptypes.Value)}}
	for idx, src := range n.Sources {
		var next []queryCombo
		for i, c := range combos {
			if i%cancelCheckInterval == 0 {
				if err := e.ctx.checkCanceled(); err != nil {
					return nil, err
				}
			}
			for _, item := range allSources[idx] {
				newAliases := make(map[string]fptypes.Value, len(c.aliases)+1)
				maps.Copy(newAliases, c.aliases)
				newAliases[src.Alias] = item
				next = append(next, queryCombo{aliases: newAliases})
			}
		}
		combos = next
	}

	// Process each combination through filters and return/aggregate.
	//
	// One scope serves the whole loop, rebound per row rather than allocated per
	// row: a Context carries thirty-odd fields and two maps, and over a thousand
	// resources that was the single largest source of garbage in a measure. The
	// scope does not outlive the query — nothing retains it, and values produced
	// from it are plain data — so rebinding is equivalent to the enter/exit scope
	// a stack-based resolver would do.
	var results fptypes.Collection
	// An aggregate reduces the rows every filter let through, here where with,
	// without and where have been applied, instead of reading them back from
	// the unfiltered product, which reapplied only where. A plain aggregate
	// reduces each row as it passes. `aggregate distinct` has to see them all
	// first, so it keeps each with the lets it was filtered with and its index:
	// the reduction then neither evaluates a let a second time nor sees the row
	// under another index. The index is the row's place in the product, as its
	// lets and filters saw it; `$index` is this engine's, since the reference
	// translator refuses it in a query.
	type aggregatedRow struct {
		combo queryCombo
		lets  map[string]fptypes.Value
		index int
	}
	var aggregated []aggregatedRow
	var accumulator fptypes.Value
	if n.Aggregate != nil && n.Aggregate.Starting != nil {
		var err error
		if accumulator, err = e.Eval(n.Aggregate.Starting); err != nil {
			return nil, err
		}
	}
	child := e.ctx.ChildScope()
	childEval := e.withContext(child)
	for i, c := range combos {
		if err := e.ctx.checkCanceled(); err != nil {
			return nil, err
		}
		clear(child.Aliases)
		clear(child.LetBindings)
		maps.Copy(child.Aliases, c.aliases)
		// Set This and Index to the first source's item
		child.This = c.aliases[n.Sources[0].Alias]
		child.Index = i
		for _, let := range n.Let {
			val, err := childEval.Eval(let.Expression)
			if err != nil {
				return nil, err
			}
			child.LetBindings[let.Identifier] = val
		}

		// Check with clauses
		withOk := true
		for _, w := range n.With {
			ok, err := childEval.evalWithClause(w)
			if err != nil {
				return nil, err
			}
			if !ok {
				withOk = false
				break
			}
		}
		if !withOk {
			continue
		}

		// Check without clauses
		withoutOk := true
		for _, w := range n.Without {
			ok, err := childEval.evalWithoutClause(w)
			if err != nil {
				return nil, err
			}
			if !ok {
				withoutOk = false
				break
			}
		}
		if !withoutOk {
			continue
		}

		// Apply where filter
		if n.Where != nil {
			cond, err := childEval.Eval(n.Where)
			if err != nil {
				return nil, err
			}
			if !isTrue(cond) {
				continue
			}
		}

		if n.Aggregate != nil {
			if n.Aggregate.Distinct {
				var lets map[string]fptypes.Value
				if len(child.LetBindings) > 0 {
					lets = maps.Clone(child.LetBindings)
				}
				aggregated = append(aggregated, aggregatedRow{combo: c, lets: lets, index: i})
				continue
			}
			child.Aliases[n.Aggregate.Identifier] = accumulator
			val, err := childEval.Eval(n.Aggregate.Expression)
			if err != nil {
				return nil, err
			}
			accumulator = val
			continue
		}

		// Apply return clause or use the item directly
		switch {
		case n.Return != nil:
			val, err := childEval.Eval(n.Return.Expression)
			if err != nil {
				return nil, err
			}
			// Appended whatever it evaluated to, null included. A query
			// produces one element per source row, and dropping the nulls
			// made the list shorter than the thing it describes: three
			// observations where one has no value returned two elements, so
			// Count answered 2.
			//
			// The two branches below never filtered, and a list written by
			// hand keeps its nulls — `{null, true}` has two elements here.
			// `return all` settles it: its purpose is to remove nothing,
			// since `return` alone means `return distinct`, so a `return all`
			// that removes elements does the one thing the keyword rules out.
			// Under `return` alone the distinct below does collapse repeated
			// nulls into one, as distinct does everywhere.
			results = append(results, val)
		case len(n.Sources) > 1:
			// Multi-source query without return: a Tuple with all aliases
			results = append(results, queryRowValue(c, n.Sources))
		default:
			results = append(results, child.This)
		}
	}

	// A plain aggregate is already reduced; `aggregate distinct` reduces here.
	if n.Aggregate != nil {
		// `aggregate distinct` reduces each distinct row once. A row is the
		// value of its one source, or a Tuple of its sources' values, and rows
		// are compared as distinct compares anything: by sameValue, not by
		// their text, which merged 'nil' with null and split 1 from 1.0.
		if n.Aggregate.Distinct {
			rows := make(fptypes.Collection, len(aggregated))
			for i, row := range aggregated {
				rows[i] = queryRowValue(row.combo, n.Sources)
			}
			stop := e.ctx.newCanceler()
			positions := distinctPositions(rows, stop)
			if stop.err != nil {
				return nil, stop.err
			}
			distinct := make([]aggregatedRow, len(positions))
			for i, at := range positions {
				distinct[i] = aggregated[at]
			}
			aggregated = distinct
		}

		// One scope rebound per row, as the filtering loop does, and for the
		// same reason.
		for _, row := range aggregated {
			if err := e.ctx.checkCanceled(); err != nil {
				return nil, err
			}
			clear(child.Aliases)
			clear(child.LetBindings)
			maps.Copy(child.Aliases, row.combo.aliases)
			maps.Copy(child.LetBindings, row.lets)
			child.This = row.combo.aliases[n.Sources[0].Alias]
			child.Index = row.index
			child.Aliases[n.Aggregate.Identifier] = accumulator

			val, err := childEval.Eval(n.Aggregate.Expression)
			if err != nil {
				return nil, err
			}
			accumulator = val
		}
		return accumulator, nil
	}

	// A return clause is distinct unless it says `all`. A query over several
	// sources with no return clause is too: the reference translator gives it
	// one, a Tuple of the aliases, distinct like any other. A single source
	// with no return clause is left as it is, as the translator leaves it —
	// it emits no return clause there, and the Java engine keeps duplicates.
	if (n.Return != nil && !n.Return.All) || (n.Return == nil && len(n.Sources) > 1) {
		stop := e.ctx.newCanceler()
		results = nullSafeDistinct(results, stop)
		if stop.err != nil {
			return nil, stop.err
		}
	}

	// Apply sort clause
	//
	// Nothing to order, and nothing to judge the key by: whether a name is a
	// column is decided by looking at the rows, and with none of them every key
	// looks invented. `[Observation] O sort by status` failed outright for a
	// patient who simply has no observations, which is the ordinary case rather
	// than an unusual one — a measure that sorts anything aborted on every patient
	// missing that kind of data.
	if n.Sort != nil && len(results) > 0 {
		for _, byItem := range n.Sort.ByItems {
			if e.sortKeyIsTypo(byItem.Expression, n.Sources, results) {
				// The key's own position, not the query's: the mistake is the
				// word in the sort clause, and pointing at the whole query
				// leaves the reader to find it.
				return nil, withPosition(fmt.Errorf("unknown sort key %q: not a column of the query result",
					byItem.Expression.(*ast.IdentifierRef).Name), byItem.Expression)
			}
		}
		var sortErr error
		sort.SliceStable(results, func(i, j int) bool {
			if sortErr != nil {
				return false
			}
			if len(n.Sort.ByItems) > 0 {
				// Sort by explicit expressions
				for _, byItem := range n.Sort.ByItems {
					cmpResult, err := e.compareSortKeys(n.Sources[0].Alias, results[i], results[j], byItem.Expression)
					if err != nil {
						sortErr = err
						return false
					}
					if cmpResult == 0 {
						continue
					}
					if byItem.Direction == ast.SortDesc {
						return cmpResult > 0
					}
					return cmpResult < 0
				}
				return false
			}
			// Sort without 'by' — compare items directly, with nulls low, the same
			// rule the keyed branch above follows. Both are the one sort clause,
			// and they were ordering nulls opposite ways.
			switch {
			case results[i] == nil && results[j] == nil:
				return false
			case results[i] == nil:
				return n.Sort.Direction != ast.SortDesc
			case results[j] == nil:
				return n.Sort.Direction == ast.SortDesc
			}
			cmpResult, err := compareValues(results[i], results[j])
			if err != nil {
				sortErr = err
				return false
			}
			if n.Sort.Direction == ast.SortDesc {
				return cmpResult > 0
			}
			return cmpResult < 0
		})
		if sortErr != nil {
			return nil, sortErr
		}
	}

	// CQL: if the source was a single scalar value (not a list), return a scalar
	if !sourceIsList && len(n.Sources) == 1 && len(results) == 1 {
		return results[0], nil
	}
	return cqltypes.NewList(results), nil
}

// queryRowValue is the value of one row of a query: its one source's value, or
// a Tuple of every source's, as a query over several sources returns it.
func queryRowValue(c queryCombo, sources []*ast.AliasedSource) fptypes.Value {
	if len(sources) == 1 {
		return c.aliases[sources[0].Alias]
	}
	elements := make(map[string]fptypes.Value, len(sources))
	for _, src := range sources {
		elements[src.Alias] = c.aliases[src.Alias]
	}
	return cqltypes.NewTuple(elements)
}

// modelDeclaresElement reports whether a type declares an element.
//
// The model records each one where it is introduced — Observation.id lives on
// Resource, several types up — and following that chain is now ElementInfoByPath's
// job rather than each caller's. This walked it here in its own copy, which is
// what the copy was: `sort by id` over resources that happen to carry no id was
// refused as an invented name while `where O.id is null` on the same rows
// answered perfectly well.
func (e *Evaluator) modelDeclaresElement(typeName, element string) bool {
	if e.ctx.ModelInfo == nil {
		return false
	}
	_, declared := e.ctx.ModelInfo.ElementInfoByPath(typeName + "." + element)
	return declared
}

// sortKeyIsTypo reports whether a bare identifier sort key names nothing at all:
// not a column of any element of the result, not a query alias, and nothing in
// scope. It is deliberately asked once per query rather than once per element,
// because a column missing from *some* elements is an optional element and must
// sort as null, while one missing from every element and resolving nowhere is a
// mistake — and answering it with its own name as a String would give every
// element the same key, leaving the query silently unsorted.
func (e *Evaluator) sortKeyIsTypo(expr ast.Expression, sources []*ast.AliasedSource, results fptypes.Collection) bool {
	id, ok := expr.(*ast.IdentifierRef)
	if !ok {
		return false
	}
	for _, src := range sources {
		if src.Alias == id.Name {
			return false
		}
	}
	for _, item := range results {
		if _, ok := e.elementOf(item, id.Name, id); ok {
			return false
		}
		// Present in none of these rows is not the same as named by nothing. FHIR
		// makes almost every element optional, so an Observation without an
		// `effective` is ordinary — and asking the rows alone made the query fail
		// on exactly the resources that lack the element, which is what a sort key
		// has to tolerate. The model knows whether the type declares it.
		if obj, isObject := item.(*fptypes.ObjectValue); isObject {
			if e.modelDeclaresElement(obj.Type(), id.Name) {
				return false
			}
		}
	}
	if _, ok := e.ctx.ResolveIdentifier(id.Name); ok {
		return false
	}
	if e.ctx.Library != nil {
		for _, stmt := range e.ctx.Library.Statements {
			if stmt.Name == id.Name {
				return false
			}
		}
		for _, p := range e.ctx.Library.Parameters {
			if p.Name == id.Name {
				return false
			}
		}
	}
	return true
}

// sortKeyValue reduces a sort key to something orderable. A repeating element
// yields a list, which has no ordering: a single entry stands for itself, and
// anything longer sorts as null rather than failing the whole query on whichever
// pairs the sort happened to compare.
func sortKeyValue(v fptypes.Value) fptypes.Value {
	if list, isList := v.(cqltypes.List); isList {
		if list.Values.Count() != 1 {
			return nil
		}
		v = list.Values[0]
	}
	// A key with no ordering of its own is left alone, and the comparison reports
	// it: `sort by effective` over a resource carrying an effectivePeriod fails
	// with "cannot compare type Period for sorting".
	//
	// Sorting those as null was tried and reverted. It stops the failure and
	// replaces it with a wrong order: every unorderable key compares equal to
	// every other and lands at the low end, so `Last(… sort by effective)` — the
	// idiom the measures use for "the most recent" — answered with a March
	// dateTime over a December Period. A loud failure is worse than a right
	// answer and better than a quiet wrong one, and giving a Period an order
	// means deciding that it sorts by its start, which is a change to what the
	// language means rather than a repair.
	return v
}

// compareSortKeys evaluates a sort expression against two items and returns their comparison.
func (e *Evaluator) compareSortKeys(alias string, a, b fptypes.Value, expr ast.Expression) (int, error) {
	scopeA := e.ctx.ChildScope()
	scopeA.Aliases[alias] = a
	scopeA.This = a
	scopeA.InSortKey = true
	keyA, err := e.withContext(scopeA).Eval(expr)
	if err != nil {
		return 0, err
	}

	scopeB := e.ctx.ChildScope()
	scopeB.Aliases[alias] = b
	scopeB.This = b
	scopeB.InSortKey = true
	keyB, err := e.withContext(scopeB).Eval(expr)
	if err != nil {
		return 0, err
	}

	// A sort orders nulls low, which is the opposite of what compareValues does
	// for everything else: "they are considered lower than any non-null value,
	// meaning they will appear at the beginning of the list when the data is
	// sorted ascending, and at the end of the list when the data is sorted
	// descending" (CQL, Sorting Query Results).
	//
	// Ranked high instead, a row missing the sort element became whatever the
	// caller reads for "the latest" — `Last(… sort by effective)` answered with an
	// observation that has no date at all, which is the idiom the published
	// measures use to take the most recent result.
	keyA, keyB = sortKeyValue(keyA), sortKeyValue(keyB)
	switch {
	case keyA == nil && keyB == nil:
		return 0, nil
	case keyA == nil:
		return -1, nil
	case keyB == nil:
		return 1, nil
	}
	return compareValues(keyA, keyB)
}

// compareValues returns -1, 0, or 1 for two values. Nulls sort last (after all non-null values).
// For temporal values with different precisions (ambiguous comparison), falls back to
// comparing at the shared precision; when equal, lower precision sorts first.
func compareValues(a, b fptypes.Value) (int, error) {
	if a == nil && b == nil {
		return 0, nil
	}
	if a == nil {
		return 1, nil // nulls sort last
	}
	if b == nil {
		return -1, nil
	}
	// The three callers of this — Min, Max and sort — order bare numbers against
	// quantities the same way every other comparison does.
	a, b = cqltypes.PairWithQuantity(a, b)
	ac, ok := a.(fptypes.Comparable)
	if !ok {
		return 0, fmt.Errorf("cannot compare type %s for sorting", a.Type())
	}
	result, err := ac.Compare(b)
	if err != nil && cqltypes.AmbiguousTemporalComparison(err) {
		// Fall back to component-wise comparison at shared precision.
		//
		// Each side is read against the other, the way the timing operators read
		// them. Reading each side alone said "the other side has a frame"
		// whatever the other side was, so one value was normalized to UTC while the
		// frameless one kept its local digits — two frames lined up component by
		// component. At UTC+14 that put `DateTime(2012, 1, 1)` in 2012 and
		// `DateTime(2012, 1, 1, 12)` in 2011, and `sort asc` ordered the finer value
		// first on the strength of a year the offset had rolled back.
		aComps, aMaxPrec, bComps, bMaxPrec := componentsAtPrecision(a, b, "", nil)
		if aComps != nil && bComps != nil {
			minPrec := aMaxPrec
			if bMaxPrec < minPrec {
				minPrec = bMaxPrec
			}
			for i := 0; i <= minPrec; i++ {
				if aComps[i] < bComps[i] {
					return -1, nil
				}
				if aComps[i] > bComps[i] {
					return 1, nil
				}
			}
			// Equal at shared precision: lower precision sorts first (less specific before more specific)
			if aMaxPrec < bMaxPrec {
				return -1, nil
			}
			if aMaxPrec > bMaxPrec {
				return 1, nil
			}
			return 0, nil
		}
		return 0, nil // can't extract components, treat as equal
	}
	return result, err
}

func (e *Evaluator) evalWithClause(w *ast.WithClause) (bool, error) {
	return e.relationshipMatches(w.Source, w.Condition)
}

func (e *Evaluator) evalWithoutClause(w *ast.WithoutClause) (bool, error) {
	matched, err := e.relationshipMatches(w.Source, w.Condition)
	return !matched, err // without: exclude if any match
}

// relationshipMatches reports whether some item of a with or without source
// satisfies its such-that condition.
//
// The alias is bound only while the condition is evaluated, then put back as
// it was: it is the condition's, not the query's. Left bound, it reached the
// where, return, sort and aggregate clauses evaluated after it, holding
// whichever item was tried last.
func (e *Evaluator) relationshipMatches(src *ast.AliasedSource, condition ast.Expression) (bool, error) {
	source, err := e.Eval(src.Source)
	if err != nil {
		return false, err
	}
	previous, wasBound := e.ctx.Aliases[src.Alias]
	defer func() {
		if wasBound {
			e.ctx.Aliases[src.Alias] = previous
		} else {
			delete(e.ctx.Aliases, src.Alias)
		}
	}()
	for _, item := range toCollection(source) {
		e.ctx.Aliases[src.Alias] = item
		cond, err := e.Eval(condition)
		if err != nil {
			return false, err
		}
		if isTrue(cond) {
			return true, nil
		}
	}
	return false, nil
}

// ---------------------------------------------------------------------------
// Constructors
// ---------------------------------------------------------------------------

func (e *Evaluator) evalIntervalExpr(n *ast.IntervalExpression) (fptypes.Value, error) {
	low, err := e.Eval(n.Low)
	if err != nil {
		return nil, err
	}
	high, err := e.Eval(n.High)
	if err != nil {
		return nil, err
	}
	// CQL: Interval[null, null] evaluates to null
	if low == nil && high == nil {
		return nil, nil
	}
	// Validate: if both bounds are non-null, low must not exceed high
	if low != nil && high != nil {
		if comp, ok := low.(fptypes.Comparable); ok {
			cmp, cmpErr := comp.Compare(high)
			if cmpErr == nil {
				if cmp > 0 {
					return nil, fmt.Errorf("invalid interval: low bound (%v) is greater than high bound (%v)", low, high)
				}
				// Check for empty interval: Interval[5, 5) or Interval(5, 5] where low==high but one side is open
				if cmp == 0 && (!n.LowClosed || !n.HighClosed) {
					return nil, fmt.Errorf("invalid interval: interval is empty (low equals high with open boundary)")
				}
			}
		}
	}
	return cqltypes.NewInterval(low, high, n.LowClosed, n.HighClosed).OfPoint(e.pointTypeOf(n)), nil
}

func (e *Evaluator) evalTupleExpr(n *ast.TupleExpression) (fptypes.Value, error) {
	elements := make(map[string]fptypes.Value)
	for _, elem := range n.Elements {
		val, err := e.Eval(elem.Expression)
		if err != nil {
			return nil, err
		}
		elements[elem.Name] = val
	}
	return cqltypes.NewTuple(elements), nil
}

// optionalElement is an element of a Code or a Concept as CQL reads it: nil is
// null, and the empty String is a String.
func optionalElement(s *string) fptypes.Value {
	if s == nil {
		return nil
	}
	return fptypes.NewString(*s)
}

// optionalString answers null for an element the value does not carry, held
// as a plain string: there absent and empty are the same thing, and answering
// with the empty string would make the element read as set when it never was.
func optionalString(s string) fptypes.Value {
	if s == "" {
		return nil
	}
	return fptypes.NewString(s)
}

// capitalizeFirst upper-cases the first rune, leaving the rest alone. It builds
// the concrete name of a choice element from its type: FHIR spells the type
// dateTime and the element effectiveDateTime.
func capitalizeFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// isSystemPrimitive reports whether a value is one of the CQL system primitives,
// the only types for which `.value` is the identity. Objects, tuples and the
// clinical types are excluded: on those, `.value` names a real element and has
// to keep resolving as one.
func isSystemPrimitive(v fptypes.Value) bool {
	switch v.(type) {
	case fptypes.Boolean, fptypes.String, fptypes.Integer, fptypes.Decimal,
		fptypes.Date, fptypes.DateTime, fptypes.Time:
		return true
	}
	return false
}

// stringElem reads a Tuple element as a plain string.
//
// A collection is not a string and must not be rendered as one: a repeated FHIR
// element feeding a Code selector would otherwise produce a code literally
// spelled "{a, b}", which no terminology server will ever match — a silently
// false membership check rather than a visible mistake. A one-element
// collection is its element, since that is what a singleton repeat means.
func stringElem(elements map[string]fptypes.Value, name string) *string {
	v, ok := elements[name]
	if !ok || v == nil {
		return nil
	}
	if list, ok := v.(cqltypes.List); ok {
		if list.Values.Count() != 1 {
			return nil
		}
		v = list.Values[0]
		if v == nil {
			return nil
		}
	}
	if s, ok := v.(fptypes.String); ok {
		return cqltypes.Str(s.Value())
	}
	if _, isList := v.(cqltypes.List); isList {
		return nil
	}
	return cqltypes.Str(v.String())
}

// buildCode materializes a System.Code instance selector.
func buildCode(elements map[string]fptypes.Value) cqltypes.Code {
	return cqltypes.Code{
		Code:    stringElem(elements, "code"),
		System:  stringElem(elements, "system"),
		Display: stringElem(elements, "display"),
		Version: stringElem(elements, "version"),
	}
}

// buildConcept materializes a System.Concept instance selector, taking the codes
// it was given however they arrived: a list, a single code, or nothing.
func buildConcept(elements map[string]fptypes.Value) cqltypes.Concept {
	var codes []cqltypes.Code
	switch v := elements["codes"].(type) {
	case cqltypes.List:
		for _, item := range v.Values {
			if c, ok := item.(cqltypes.Code); ok {
				codes = append(codes, c)
			}
		}
	case cqltypes.Code:
		codes = append(codes, v)
	}
	return cqltypes.NewConcept(codes, stringElem(elements, "display"))
}

func (e *Evaluator) evalInstanceExpr(n *ast.InstanceExpression) (fptypes.Value, error) {
	elements := make(map[string]fptypes.Value)
	for _, elem := range n.Elements {
		val, err := e.Eval(elem.Expression)
		if err != nil {
			return nil, err
		}
		elements[elem.Name] = val
	}

	// The clinical types have to be materialized, not labeled. A Tuple carrying
	// a TypeOverride answers "Code" to Type() but is still a Tuple underneath, so
	// extractCodeComponents does not recognize it and `x in "ValueSet"` answers
	// false for a Code that FHIRHelpers.ToCode just built.
	if n.Type != nil {
		switch {
		case strings.EqualFold(n.Type.Name, "Quantity"):
			valElem := elements["value"]
			unitElem := elements["unit"]
			if valElem != nil && unitElem != nil {
				numVal := toDecimal(valElem)
				unitStr := ""
				if us, ok := unitElem.(fptypes.String); ok {
					unitStr = us.Value()
				}
				return fptypes.NewQuantityFromDecimal(numVal, unitStr), nil
			}
		case strings.EqualFold(n.Type.Name, "Code"):
			return buildCode(elements), nil
		case strings.EqualFold(n.Type.Name, "Concept"):
			return buildConcept(elements), nil
		}
	}

	t := cqltypes.NewTuple(elements)
	// Preserve the instance type name (e.g., "ValueSet", "CodeSystem")
	if n.Type != nil && n.Type.Name != "" {
		t.TypeOverride = n.Type.Name
	}
	return t, nil
}

func (e *Evaluator) evalListExpr(n *ast.ListExpression) (fptypes.Value, error) {
	values := make(fptypes.Collection, 0, len(n.Elements))
	for _, elem := range n.Elements {
		val, err := e.Eval(elem)
		if err != nil {
			return nil, err
		}
		// CQL lists preserve null elements
		values = append(values, val)
	}
	return cqltypes.NewList(values), nil
}

func (e *Evaluator) evalCodeExpr(n *ast.CodeExpression) (fptypes.Value, error) {
	// Resolve system name to URL if it's a codesystem reference
	system, version := e.ctx.codeSystemOf(n.System)
	if system == nil && n.System != "" {
		system = cqltypes.Str(n.System)
	}
	return cqltypes.NewCode(system, cqltypes.Str(n.Code), n.Display, version), nil
}

func (e *Evaluator) evalConceptExpr(n *ast.ConceptExpression) (fptypes.Value, error) {
	codes := make([]cqltypes.Code, 0, len(n.Codes))
	for _, c := range n.Codes {
		val, err := e.evalCodeExpr(c)
		if err != nil {
			return nil, err
		}
		if code, ok := val.(cqltypes.Code); ok {
			codes = append(codes, code)
		}
	}
	return cqltypes.NewConcept(codes, n.Display), nil
}

func (e *Evaluator) evalExternalConstant(n *ast.ExternalConstant) (fptypes.Value, error) {
	if val, ok := e.ctx.Parameters[n.Name]; ok {
		return val, nil
	}
	return nil, nil
}

// ---------------------------------------------------------------------------
// Membership / Between
// ---------------------------------------------------------------------------

func (e *Evaluator) evalMembership(n *ast.MembershipExpression) (fptypes.Value, error) {
	left, err := e.Eval(n.Left)
	if err != nil {
		return nil, err
	}
	// Asked before the conversion below, for the reason the comparison operators
	// ask before theirs: a value on another branch of a choice element is not
	// being asked about, and coerceToSystem is what loses the branch's name.
	if e.onAnotherBranch(n.Left, left) {
		return nil, nil
	}
	// `code in "Diabetes"` names a value set, not a list to search. The
	// terminology path existed but nothing routed to it from here, so the
	// membership was evaluated against the name as a plain string and answered
	// false for every code.
	// The same conversion the timing operators need: `encounter.period in MP`
	// is the more common spelling of `during`, and was failing where `during`
	// worked.
	if n.Operator == "in" {
		left, err = e.coerceToSystem(left)
	} else {
		left, err = e.coerceContainer(n.Left, left)
	}
	if err != nil {
		return nil, err
	}
	if n.Operator == "in" {
		if ref, ok := n.Right.(*ast.IdentifierRef); ok {
			if _, found := e.ctx.ResolveValueSetURL(ref.Name); found {
				return e.evalInValueSet(left, ref)
			}
			if e.ctx.Library != nil {
				for _, cs := range e.ctx.Library.CodeSystems {
					if cs.Name == ref.Name {
						return e.evalInCodeSystem(left, ref)
					}
				}
			}
		}
		// `x in H."Diabetes"`, where the value set belongs to an included library.
		if ma, ok := n.Right.(*ast.MemberAccess); ok {
			if idRef, ok := ma.Source.(*ast.IdentifierRef); ok {
				if url, ok := e.includedValueSetURL(idRef.Name, ma.Member); ok {
					return e.inValueSetURL(left, url)
				}
			}
		}
	}
	right, err := e.Eval(n.Right)
	if err != nil {
		return nil, err
	}
	if e.onAnotherBranch(n.Right, right) {
		return nil, nil
	}
	// A list is a membership question, not a conversion one — only convert the
	// operand that is not the collection being searched.
	if _, isList := right.(cqltypes.List); !isList {
		if n.Operator == "in" {
			right, err = e.coerceContainer(n.Right, right)
		} else {
			right, err = e.coerceToSystem(right)
		}
		if err != nil {
			return nil, err
		}
	}
	container, element, expr := right, left, n.Right
	if n.Operator != "in" {
		container, element, expr = left, right, n.Left
	}
	if e.notAContainerOf(expr, container, element, n.Precision) {
		return nil, nil
	}
	// `x in day of I` is the membership spelling of `x during day of I`, and the
	// precision has to reach the comparison for either of them to answer.
	if n.Precision != "" {
		iv, point := right, left
		if n.Operator != "in" {
			iv, point = left, right
		}
		if res, handled := membershipAtPrecision(e.evaluationFrame(), iv, point, n.Precision); handled {
			return res, nil
		}
	}

	// Pass through to evalInContains which handles null properly
	if n.Operator == "in" {
		return e.evalInContains(ast.OpIn, left, right)
	}
	return e.evalInContains(ast.OpContains, left, right)
}

// membershipAtPrecision answers `in` and `contains` where the phrase names a
// precision, which is the same question the timing operators answer.
//
// The parser reads the precision off `x in day of I` and evalMembership dropped
// it, so the two spellings of one question disagreed wherever the precision was
// what made it answerable:
//
//	DateTime(2020,1,1,12) during day of Interval[DateTime(2020,1,1), …]   true
//	DateTime(2020,1,1,12) in day of     Interval[DateTime(2020,1,1), …]   null
//
// A stated precision says how far to look, so agreeing that far settles the
// question — the rule temporalCompareSet already applies, and the reason
// `during` could answer. Without one both spellings decline together, which they
// already did.
//
// A point operand is asked as `during` asks it (pointInIntervalAtPrecision), so
// the two cannot drift apart again. An interval operand —
// `I in day of J`, the spelling the measures use for one period inside another —
// is already the shape the question wants.
func membershipAtPrecision(frame *time.Location, outer, inner fptypes.Value, precision string) (fptypes.Value, bool) {
	iv, isInterval := outer.(cqltypes.Interval)
	if !isInterval || inner == nil {
		return nil, false
	}
	innerIv, innerIsInterval := inner.(cqltypes.Interval)
	if !innerIsInterval {
		if !isTemporalType(inner) {
			return nil, false
		}
		res, err := pointInIntervalAtPrecision(frame, iv, inner, precision)
		if err != nil {
			return nil, false
		}
		return res, true
	}
	res, err := intervalIncludesAtPrecision(frame, iv, innerIv, precision, false)
	if err != nil {
		return nil, false
	}
	return res, true
}

func (e *Evaluator) evalBetween(n *ast.BetweenExpression) (fptypes.Value, error) {
	operand, err := e.Eval(n.Operand)
	if err != nil {
		return nil, err
	}
	low, err := e.Eval(n.Low)
	if err != nil {
		return nil, err
	}
	high, err := e.Eval(n.High)
	if err != nil {
		return nil, err
	}
	if operand == nil || low == nil || high == nil {
		return nil, nil
	}
	// The same two steps `in` takes, in the same order and for the same reasons:
	// a value on a branch these bounds are not about is not being asked about,
	// and the branch's name is what the conversion erases.
	if e.onAnotherBranch(n.Operand, operand) {
		return nil, nil
	}
	if operand, err = e.coerceToSystem(operand); err != nil {
		return nil, err
	}
	// An uncertainty is asked about each bound, not read as an interval of its
	// own (plan 016). `between` is `>= and <=`, and `properly between` `> and <`.
	if isUncertainty(operand) || isUncertainty(low) || isUncertainty(high) {
		return uncertainWithin(operand, cqltypes.NewInterval(low, high, true, true), n.Properly)
	}
	interval := cqltypes.NewInterval(low, high, !n.Properly, !n.Properly)
	result, err := interval.Contains(operand)
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return fptypes.NewBoolean(result), nil
}

func (e *Evaluator) evalDurationBetween(n *ast.DurationBetween) (fptypes.Value, error) {
	low, err := e.Eval(n.Low)
	if err != nil {
		return nil, err
	}
	high, err := e.Eval(n.High)
	if err != nil {
		return nil, err
	}
	return funcs.DurationBetweenAt(low, high, n.Precision, e.evaluationFrame())
}

func (e *Evaluator) evalDifferenceBetween(n *ast.DifferenceBetween) (fptypes.Value, error) {
	low, err := e.Eval(n.Low)
	if err != nil {
		return nil, err
	}
	high, err := e.Eval(n.High)
	if err != nil {
		return nil, err
	}
	return funcs.DifferenceBetweenAt(low, high, n.Precision, e.evaluationFrame())
}

func (e *Evaluator) evalDateTimeComponentFrom(n *ast.DateTimeComponentFrom) (fptypes.Value, error) {
	operand, err := e.Eval(n.Operand)
	if err != nil {
		return nil, err
	}
	// CQL (Author's Guide, Date and Time Operators): where no offset was
	// supplied, "the result of extracting the timezone offset component will be
	// the timezone offset of the evaluation request, not null". A DateTime with
	// a written or effective offset keeps it. One with neither answers the
	// request's, at every precision, which the comparison placing of
	// cqltypes.WithDefaultOffset does not cover below the hour.
	if dt, ok := operand.(fptypes.DateTime); ok && (n.Component == "timezone" || n.Component == "timezoneoffset") {
		if _, placed := dt.EffectiveOffset(); !placed {
			_, seconds := e.ctx.EvaluationTimestamp.Zone()
			return fptypes.NewDecimalFromFloat(float64(seconds) / 3600.0), nil
		}
	}
	return funcs.DateTimeComponentFrom(operand, n.Component)
}

// offsetBound is the distance a timing phrase allows between its two points,
// read from the quantity it states.
type offsetBound struct {
	value     int64
	precision string
	// comparator is "less", "more", or "" where the phrase gives an exact offset.
	comparator string
}

// parseTimingOffset reads `10 years` as written in a timing phrase.
//
// CQL writes these units bare — `3 days`, `1 hour` — and also allows the UCUM
// spelling, `10 'd'`. The point arithmetic names the singular, so `years` becomes
// "year".
//
// An offset it cannot read is reported as such rather than ignored. Ignoring one
// answers the phrase from its direction alone, which is the defect this whole path
// exists to remove: `10 'd' or less before` would have gone back to accepting a
// value five months away.
func parseTimingOffset(offset, comparator string) (bound offsetBound, temporal, ok bool) {
	// The parse tree hands back the phrase's text with the tokens run together,
	// so `10 years` arrives as "10years". Split where the digits stop rather than
	// on whitespace, which also accepts the spaced form.
	text := strings.ToLower(strings.TrimSpace(offset))
	cut := 0
	for cut < len(text) && (text[cut] >= '0' && text[cut] <= '9' || text[cut] == '.') {
		cut++
	}
	if cut == 0 || cut == len(text) {
		// No unit at all: `3 or less before` over integers is not a temporal
		// phrase, and this path has nothing to say about it.
		return offsetBound{}, false, false
	}
	// `10.0 days` is the same bound as `10 days` and is read as one. A genuinely
	// fractional offset cannot be applied to a point by whole units, so it is left
	// unread rather than rounded to one that can.
	num, err := strconv.ParseFloat(text[:cut], 64)
	if err != nil || num < 0 || num != math.Trunc(num) {
		return offsetBound{}, true, false
	}
	n := int64(num)
	unit := strings.Trim(strings.TrimSpace(text[cut:]), "'\"")
	if u, ok := timingUnits[unit]; ok {
		unit = u
	} else {
		unit = strings.TrimSuffix(unit, "s")
	}
	switch unit {
	case "year", "month", "week", "day", "hour", "minute", "second", "millisecond":
	default:
		// No temporal unit at all: the offset is a plain number, and the phrase is
		// not one this path answers.
		return offsetBound{}, false, false
	}
	return offsetBound{value: n, precision: unit, comparator: comparator}, true, true
}

// timingUnits maps the UCUM spellings CQL allows for a duration onto the names the
// point arithmetic uses. The calendar units are the ones a timing phrase can
// state; `10 'd'` and `10 days` are the same phrase written two ways.
var timingUnits = map[string]string{
	"a": "year", "mo": "month", "wk": "week", "d": "day",
	"h": "hour", "min": "minute", "s": "second", "ms": "millisecond",
}

// timingOffsetPoint picks the point of an operand that a phrase with an offset
// compares from: a point is itself, and an interval is read at the end that
// faces the other operand, `A before B` being A's end against B's start. A
// boundary word makes the operand a point before it gets here. A step past the
// calendar is no point, and nil.
func timingOffsetPoint(v fptypes.Value, facingEnd bool) (fptypes.Value, error) {
	iv, isInterval := v.(cqltypes.Interval)
	if !isInterval {
		return v, nil
	}
	point, err := iv.Start()
	if facingEnd {
		point, err = iv.End()
	}
	if errors.Is(err, cqltypes.ErrPastRange) {
		return nil, nil
	}
	return point, err
}

// unitFitsPrecision reports whether a duration unit is coarse enough to be
// applied to a value, which is to say the value states that component at all.
func unitFitsPrecision(v fptypes.Value, unit string) bool {
	depth := map[string]int{
		"year": 0, "month": 1, "week": 2, "day": 2,
		"hour": 3, "minute": 4, "second": 5, "millisecond": 6,
	}
	want, known := depth[unit]
	if !known {
		return false
	}
	switch t := v.(type) {
	case fptypes.DateTime:
		return want <= int(t.Precision())
	case fptypes.Date:
		return want <= int(t.Precision())
	case fptypes.Time:
		// Time precision counts from the hour, and a unit coarser than a day has
		// no meaning against a time of day.
		if want < 3 {
			return false
		}
		return want-3 <= int(t.Precision())
	}
	return false
}

// shiftTemporal moves a point by the offset a timing phrase states, which is how
// the phrase's bound is expressed: a point, not a length of time.
//
// The move has to actually land where it says. Two ways it does not, and both
// produced confident wrong answers rather than nulls:
//
//   - A unit finer than the value can hold moves it nowhere. `@2019-01-01 1 second
//     or less before @2019-01-02` put the bound on the value itself, which both
//     `or less` and `or more` then satisfied — the same pair answering true to two
//     opposite questions.
//   - A Time has no date to carry into, so `@T02:00:00` shifted back three hours
//     wraps to 23:00 and reads as later rather than earlier.
//
// Either way the phrase states a bound that cannot be placed, and it declines.
func shiftTemporal(v fptypes.Value, n int64, unit string, back bool, capComparator string) (fptypes.Value, bool) {
	amount := int(n)
	if back {
		amount = -amount
	}
	// A unit finer than the value's own precision cannot be applied to it: asking
	// fhirpath to take a second off a Date takes a whole day instead, because it
	// promotes the unit to the precision it has. That put the bound on the value
	// itself, where `or less` and `or more` both held — one pair answering true to
	// two opposite questions.
	if !unitFitsPrecision(v, unit) {
		return nil, false
	}
	var moved fptypes.Value
	switch t := v.(type) {
	case fptypes.DateTime:
		out, err := t.AddDuration(amount, unit)
		if err != nil {
			return nil, false // out of range: the phrase cannot be bounded
		}
		moved = carryDefaultOffsetTo(t, out)
	case fptypes.Date:
		out, err := t.AddDuration(amount, unit)
		if err != nil {
			return nil, false
		}
		moved = out
	case fptypes.Time:
		out, err := t.AddDuration(amount, unit)
		if err != nil {
			return nil, false
		}
		// A Time has no date to carry into, so a shift that runs off either end of
		// the day wraps around and reads as the opposite direction.
		if cmp, cerr := cqltypes.CompareTemporal(out, t); cerr == nil {
			if (back && cmp > 0) || (!back && cmp < 0) {
				// The day's edge stands in for the bound only when the question is
				// whether the value is *within* it: nothing precedes midnight, so
				// everything in the day is nearer than a bound that ran past it.
				// `or more` and an exact offset ask about the far side, and there
				// the edge is not the bound — it is a different point that happens
				// to be reachable, and answering from it said a two-hour gap was
				// three hours or more.
				if capComparator != "less" && capComparator != "lessThan" {
					return nil, false
				}
				edge := "00:00:00.000"
				if !back {
					edge = "23:59:59.999"
				}
				if capped, cerr2 := fptypes.NewTime(edge); cerr2 == nil {
					return capped, true
				}
			}
		}
		moved = out
	default:
		return nil, false
	}
	if n == 0 {
		return moved, true
	}
	cmp, err := cqltypes.CompareTemporal(moved, v)
	if err != nil {
		return nil, false
	}
	if (back && cmp >= 0) || (!back && cmp <= 0) {
		return nil, false
	}
	return moved, true
}

// carryDefaultOffsetTo keeps a shifted point in the frame its source sat in, so
// the comparison that follows is not between a placed value and an unplaced one.
func carryDefaultOffsetTo(from, to fptypes.DateTime) fptypes.Value {
	if to.HasTZ() {
		return to
	}
	minutes, ok := from.EffectiveOffset()
	if !ok {
		return to
	}
	return cqltypes.WithDefaultOffset(to, time.Duration(minutes)*time.Minute)
}

// timingCompare orders two points at the precision a phrase states, falling back
// to the whole value where it states none. It gives every order the pair can be
// in (see comparisons), which the phrase applies its predicates to.
func (e *Evaluator) timingCompare(a, b fptypes.Value, precision string) comparisons {
	if precision != "" {
		return temporalCompareSet(e.evaluationFrame(), a, b, precision)
	}
	cmp, err := cqltypes.CompareTemporal(a, b)
	return comparisonOf(cmp, err == nil)
}

// evalOffsetTiming answers a timing phrase that states a quantity offset, which
// was read as its direction alone before this.
//
// `X ends 10 years or less on or before end of "Measurement Period"` asks two
// things: that X's end is at or before that point, and that it is no more than
// ten years earlier. Only the first was being asked, so a colonoscopy from
// twenty years ago satisfied a phrase written to find one from the last ten —
// and that is how ColorectalCancerScreeningsFHIR decides its numerator.
// evalWithinTiming answers `A within 3 days of B`, which states a symmetric range
// rather than a direction.
//
//	"This expression returns true if the start of X is in the interval beginning
//	 three days before the start of Y and ending 3 days after the start of Y."
//
// So the phrase is membership in [B - Q, B + Q], both ends included, and the
// quantity is the whole of what it says. It was never read: the builder marked
// the phrase and dropped the Quantity, and evaluation answered plain `during`.
// The result was a phrase that meant nothing it stated —
//
//	@2019-06-01 within 2 months of @2019-07-01                    null, is true
//	@2019-01-01 within 2 months of @2019-07-01                    null, is false
//	Interval[@2019-06-01, …] starts within 2 months of @2019-07-01 false, is true
//
// — the last of which is a wrong answer rather than a decline. This is the same
// defect as the quantityOffset one phrase over, and it reuses that phrase's
// machinery rather than a second reading of a duration.
//
// A right operand that is itself an interval widens on both sides: the range is
// measured from the near end in each direction, so `A within 3 days of B` asks
// whether A falls between three days before B starts and three days after it
// ends.
func (e *Evaluator) evalWithinTiming(left, right fptypes.Value, op ast.TimingOp) (fptypes.Value, bool, error) {
	if op.Kind != ast.TimingWithin || op.Offset == "" || left == nil || right == nil {
		return nil, false, nil
	}
	bound, temporal, ok := parseTimingOffset(op.Offset, "")
	if !temporal {
		// `within 3 of X` over integers is not a temporal phrase, and this path
		// has nothing to say about it.
		return nil, false, nil
	}
	if !ok {
		// A range this cannot place. Answering as though none were stated would
		// claim more than the expression says — which is what it used to do.
		return nil, true, nil
	}

	// The range is measured from both ends of an interval — `A within 3 days of B`
	// asks whether A falls between three days before B starts and three days
	// after it ends — and `of start B`, which makes B a point, three days either
	// side of it.
	low, err := timingOffsetPoint(right, false)
	if err != nil {
		return nil, true, err
	}
	high, err := timingOffsetPoint(right, true)
	if err != nil {
		return nil, true, err
	}
	if low == nil || high == nil {
		return nil, true, nil
	}
	from, okLow := shiftTemporal(low, bound.value, bound.precision, true, "")
	to, okHigh := shiftTemporal(high, bound.value, bound.precision, false, "")
	if !okLow || !okHigh {
		return nil, true, nil
	}
	// `properly` is strict everywhere else in CQL, and it is strict here: the
	// range excludes its own ends, so a value sitting exactly on one is not
	// properly within it.
	closed := !op.Properly
	window := cqltypes.NewInterval(from, to, closed, closed)

	// An interval on the left is asked as a whole, and a point, such as the start
	// or the end a boundary word names, as a point.
	if iv, isInterval := left.(cqltypes.Interval); isInterval {
		res, ierr := window.Includes(iv)
		if ierr != nil {
			if cqltypes.UndecidableComparison(ierr) {
				return nil, true, nil
			}
			return nil, true, ierr
		}
		return fptypes.NewBoolean(res), true, nil
	}
	res, cerr := window.Contains(left)
	if cerr != nil {
		if cqltypes.UndecidableComparison(cerr) {
			return nil, true, nil
		}
		return nil, true, cerr
	}
	return fptypes.NewBoolean(res), true, nil
}

func (e *Evaluator) evalOffsetTiming(left, right fptypes.Value, op ast.TimingOp) (fptypes.Value, bool, error) {
	if (!op.Before && !op.After) || left == nil || right == nil {
		return nil, false, nil
	}
	bound, temporal, ok := parseTimingOffset(op.Offset, op.Comparator)
	if !temporal {
		// Not a temporal offset at all — `3 or less before` over integers — so this
		// path has nothing to say and the ordinary comparison answers.
		return nil, false, nil
	}
	if !ok {
		// The phrase states a temporal bound this cannot apply. Answering it as
		// though it stated none would claim more than the expression says.
		return nil, true, nil
	}

	// For `before`, the left point faces forward to the right operand's start;
	// for `after` it is the other way round.
	leftPoint, err := timingOffsetPoint(left, op.Before)
	if err != nil {
		return nil, true, err
	}
	rightPoint, err := timingOffsetPoint(right, !op.Before)
	if err != nil {
		return nil, true, err
	}
	if leftPoint == nil || rightPoint == nil {
		return nil, true, nil
	}

	// The bound is a point, not a duration. `10 years or less before X` means the
	// value sits in [X - 10 years, X], and measuring the gap instead reads it as a
	// truncated count: a colonoscopy from 2009-12-30 against a period ending
	// 2019-12-31 is ten years and a day away, which `years between` reports as 10
	// and would let through. The measure's own test case is built on that day.
	shifted, ok := shiftTemporal(rightPoint, bound.value, bound.precision, op.Before, bound.comparator)
	if !ok {
		// The bound cannot be placed on this value, so the phrase declines rather
		// than falling back to its direction alone.
		return nil, true, nil
	}

	// Order first, at the precision the phrase states if it states one:
	// `starts 1 day or less on or after day of X` puts two instants half an hour
	// apart on the same day, so the direction holds there even though the instants
	// run the other way.
	near, far := rightPoint, shifted
	sameAllowed := op.Kind == ast.TimingSameAs
	outOfOrder := func(inOrder int) bool {
		beyondNear := inOrder > 0
		if op.After {
			beyondNear = inOrder < 0
		}
		return beyondNear || (inOrder == 0 && !sameAllowed)
	}
	// Each predicate is asked of every order the pair can be in, and answers where
	// they all agree (plan 025): a point that is somewhere in an hour the offset
	// cuts in two is not on one side of the bound or the other.
	inOrder := e.timingCompare(leftPoint, near, op.Precision)
	if inOrder.uncertain {
		return nil, true, nil
	}
	orderOK := inOrder.holds(func(c int) bool { return !outOfOrder(c) })
	if v, isBool := orderOK.(fptypes.Boolean); isBool && !v.Bool() {
		return fptypes.NewBoolean(false), true, nil
	}

	atFar := e.timingCompare(leftPoint, far, op.Precision)
	// Past the far end is outside for `or less`, and is exactly what `or more`
	// asks for.
	within := atFar.holds(func(atFar int) bool {
		beyondFar := atFar < 0
		if op.After {
			beyondFar = atFar > 0
		}
		switch bound.comparator {
		case "lessThan":
			// Strict: the bound itself is outside.
			return !beyondFar && atFar != 0
		case "more":
			return beyondFar || atFar == 0
		case "moreThan":
			return beyondFar
		case "":
			return atFar == 0
		}
		return !beyondFar
	})
	return ThreeValuedAnd(orderOK, within), true, nil
}

func (e *Evaluator) evalTimingExpr(n *ast.TimingExpression) (fptypes.Value, error) {
	left, err := e.Eval(n.Left)
	if err != nil {
		return nil, err
	}
	right, err := e.Eval(n.Right)
	if err != nil {
		return nil, err
	}
	// `during` is a synonym of `included in`, and `includes` is the same question
	// from the other side, so a choice element on one side of one of these is
	// asked about a branch exactly as it is under `in`. Before the conversion, for
	// the same reason.
	if e.onAnotherBranch(n.Left, left) || e.onAnotherBranch(n.Right, right) {
		return nil, nil
	}
	// A timing operator works on points and intervals, so a FHIR type reaching
	// one has to be converted first: `encounter.period during "MP"` hands it a
	// FHIR.Period where it needs an Interval<DateTime>, and the model says which
	// function makes that.
	if left, err = e.coerceToSystem(left); err != nil {
		return nil, err
	}
	if right, err = e.coerceToSystem(right); err != nil {
		return nil, err
	}
	if res, ok, merr := e.nullMembership(n, left, right); ok {
		return res, merr
	}
	// A phrase that states a quantity offset is answered on its own terms: the
	// direction alone is not what it asked.
	if op := n.Operator; op.Offset != "" {
		if res, handled, oerr := e.evalWithinTiming(left, right, op); handled {
			return res, oerr
		}
		if res, handled, oerr := e.evalOffsetTiming(left, right, op); handled {
			return res, oerr
		}
	}
	// For includes/includedIn/contains/in with lists, don't short-circuit on nil
	// Handle list-based operations first (before null propagation)
	leftList, leftIsList := left.(cqltypes.List)
	rightList, rightIsList := right.(cqltypes.List)
	// A FHIR value the model cannot convert is not something the point and
	// interval operators can answer about, and answering null is what CQL does
	// with a value it cannot interpret — `Interval[null, null] during MP` is
	// null too. Letting it through produced "cannot compare Object", which is
	// how an Encounter carrying an empty `period: {}` failed a whole measure.
	//
	// Membership in a list is a different question, and one a FHIR resource is
	// a perfectly good subject for: `encounter included in [Encounter]` asks
	// whether the list contains it, not how it converts.
	if !leftIsList && !rightIsList && (isUnconvertedFHIR(left) || isUnconvertedFHIR(right)) {
		return nil, nil
	}
	// An uncertainty is a point of unknown value, and the phrases that ask about
	// a point ask it about each value it could be (plan 016). Before the list
	// branch: `U in { 1, 2 }` is a question about U.
	if res, handled, uerr := uncertainTiming(n.Operator, left, right); handled {
		return res, uerr
	}
	if leftIsList || rightIsList {
		// For includes/includedIn: null scalar with list needs special handling
		switch n.Operator.Kind {
		case ast.TimingIncludes:
			if leftIsList && !rightIsList {
				// list includes null-scalar: check if null is in the list
				return e.evalListTimingOp(leftList, rightList, leftIsList, rightIsList, left, right, n.Operator)
			}
			if !leftIsList && left == nil {
				// null includes list → null
				return nil, nil
			}
		case ast.TimingIncludedIn, ast.TimingDuring:
			if rightIsList && !leftIsList {
				// null-scalar included in list: check if null is in the list
				return e.evalListTimingOp(leftList, rightList, leftIsList, rightIsList, left, right, n.Operator)
			}
			if !rightIsList && right == nil {
				// list included in null → null
				return nil, nil
			}
		}
		return e.evalListTimingOp(leftList, rightList, leftIsList, rightIsList, left, right, n.Operator)
	}

	// Special handling for properly includes/included in with null intervals
	// CQL: null interval in properly includes/included in is treated as unbounded (universal)
	if left == nil || right == nil {
		switch n.Operator.Kind {
		case ast.TimingIncludes:
			if n.Operator.Properly && left == nil && right != nil {
				// null properly includes X → X is a proper subset of the universal interval → true
				if _, rightIsIv := right.(cqltypes.Interval); rightIsIv {
					return fptypes.NewBoolean(true), nil
				}
				// A null collection holds nothing, so it properly includes nothing. That
				// is a different question from the unbounded interval above, and it has a
				// definite answer rather than an unknown one.
				return fptypes.NewBoolean(false), nil
			}
		case ast.TimingIncludedIn, ast.TimingDuring:
			if n.Operator.Properly && right == nil && left != nil {
				// X properly included in null → X is a proper subset of the universal interval → true
				if _, leftIsIv := left.(cqltypes.Interval); leftIsIv {
					return fptypes.NewBoolean(true), nil
				}
				return fptypes.NewBoolean(false), nil
			}
		}
		// Default null propagation for non-list operations
		return nil, nil
	}

	// Handle scalar temporal types (DateTime, Date, Time) with precision-aware comparison
	if isTemporalType(left) && isTemporalType(right) {
		return e.evalTemporalComparison(left, right, n.Operator)
	}

	// asRange, not a type assertion: an uncertainty is a range of possibilities,
	// and `U overlaps Interval[10, 30]` is a question about that range. Missing it
	// here made the uncertainty look like a single point, so the timing operators
	// asked the interval to compare against it and reported "cannot compare
	// Interval" — the Type() an uncertainty reports, which is what made it read as
	// a point in the first place.
	leftIv, leftOk := asRange(left)
	rightIv, rightOk := asRange(right)

	// The point type of a closed null is that of the expression where the value has
	// none, and a Long on either side makes both sides Long.
	leftIv, rightIv = e.typed(n.Left, leftIv), e.typed(n.Right, rightIv)
	leftScalar, rightScalar := !leftOk, !rightOk
	if e.longPoint(n.Left) || e.longPoint(n.Right) {
		leftIv.Point, rightIv.Point = cqltypes.PointLong, cqltypes.PointLong
	}

	if orders(n.Operator) {
		// `before` reads the end of the left interval and the start of the
		// right one, and `after` the other way round.
		if leftOk && e.stepsPastInteger(n.Left, leftIv, !n.Operator.After) ||
			rightOk && e.stepsPastInteger(n.Right, rightIv, n.Operator.After) {
			return nil, nil
		}
	}

	// Handle Interval vs scalar DateTime for timing operations
	if leftOk && !rightOk && isTemporalType(right) {
		// The end of the interval that faces the point, by End and Start: an open
		// bound excludes its own value, so `end of Interval[…, @2020-01-01)` is
		// the instant before it. A closed null bound is the extreme it stands for
		// (see startOf): `Interval[null, X] before @2020-01-01` is decided, as
		// both reference engines answer.
		point, perr := endOf(leftIv)
		if n.Operator.After {
			point, perr = startOf(leftIv)
		}
		if errors.Is(perr, cqltypes.ErrPastRange) {
			return nil, nil
		}
		if perr != nil {
			return nil, perr
		}
		if orders(n.Operator) {
			return e.evalTemporalComparison(point, right, n.Operator)
		}
	}
	if !leftOk && rightOk && isTemporalType(left) && orders(n.Operator) {
		// The point is compared with the start or the end of the interval (CQL
		// 1.5.3, Appendix B, Before and After).
		point, perr := startOf(rightIv)
		if n.Operator.After {
			point, perr = endOf(rightIv)
		}
		if errors.Is(perr, cqltypes.ErrPastRange) {
			return nil, nil
		}
		if perr != nil {
			return nil, perr
		}
		return e.evalTemporalComparison(left, point, n.Operator)
	}

	// "interval properly includes point" and "point properly included in interval".
	if leftOk && !rightOk && n.Operator.Kind == ast.TimingIncludes && n.Operator.Properly {
		return evalIntervalProperlyContainsPoint(e.evaluationFrame(), leftIv, right, n.Operator.Precision)
	}
	if !leftOk && rightOk && (n.Operator.Kind == ast.TimingIncludedIn || n.Operator.Kind == ast.TimingDuring) && n.Operator.Properly {
		return evalIntervalProperlyContainsPoint(e.evaluationFrame(), rightIv, left, n.Operator.Precision)
	}

	// An interval that includes a point at a precision, and a point during or
	// included in one, ask what `in` asks: the point against the bounds, with an
	// open bound compared exclusively. Promoted to the unit interval [p, p], the
	// point would be read as an interval, against the start and end of the other
	// — the successor of an open bound — and `includes hour of` would answer
	// otherwise than `in hour of` (plan 025, code review round 1, finding 1).
	if n.Operator.Precision != "" && !n.Operator.Properly {
		if leftOk && !rightOk && n.Operator.Kind == ast.TimingIncludes {
			if res, handled := membershipAtPrecision(e.evaluationFrame(), leftIv, right, n.Operator.Precision); handled {
				return res, nil
			}
		}
		if !leftOk && rightOk && (n.Operator.Kind == ast.TimingIncludedIn || n.Operator.Kind == ast.TimingDuring) {
			if res, handled := membershipAtPrecision(e.evaluationFrame(), rightIv, left, n.Operator.Precision); handled {
				return res, nil
			}
		}
	}

	// Two numeric points are ordered as the intervals [x, x] (plan 037, decision
	// D3): a word of the phrase leaves a point where the interval was.
	if !leftOk && !rightOk && orders(n.Operator) && n.Operator.Precision == "" && n.Operator.Offset == "" && isAmount(left) && isAmount(right) {
		leftIv, leftOk = cqltypes.NewInterval(left, left, true, true).OfPoint(e.scalarType(n.Left)), true
	}

	// Handle scalar vs interval for non-temporal types (e.g., 9 before Interval[11, 20])
	if !leftOk && rightOk {
		// Promote scalar to point interval [x, x]
		leftIv = cqltypes.NewInterval(left, left, true, true).OfPoint(e.scalarType(n.Left))
		leftOk = true
	}
	if leftOk && !rightOk {
		// Promote scalar to point interval [x, x]
		rightIv = cqltypes.NewInterval(right, right, true, true).OfPoint(e.scalarType(n.Right))
		rightOk = true
	}
	if !leftOk || !rightOk {
		return nil, nil
	}
	if res, handled, err := e.intervalPhraseAtPrecision(leftIv, rightIv, n.Operator); handled {
		return res, err
	}

	switch n.Operator.Kind {
	case ast.TimingSameAs:
		if n.Operator.Before {
			return funcs.SameOrBefore(leftIv, rightIv)
		}
		if n.Operator.After {
			return funcs.SameOrAfter(leftIv, rightIv)
		}
		if n.Operator.Precision != "" && (leftScalar || rightScalar) {
			return e.sameAsWritten(leftIv, rightIv, n.Operator.Precision)
		}
		return e.intervalSameAs(leftIv, rightIv, n.Operator.Precision)
	case ast.TimingIncludes:
		// A stated precision is the precision the operation compares at, not a
		// second attempt for when comparing at full precision fails. See
		// intervalIncludesAtPrecision.
		if n.Operator.Precision != "" {
			return intervalIncludesAtPrecision(e.evaluationFrame(), leftIv, rightIv, n.Operator.Precision, n.Operator.Properly)
		}
		if n.Operator.Properly {
			return funcs.IntervalProperlyIncludes(leftIv, rightIv)
		}
		result, err := leftIv.Includes(rightIv)
		if err != nil {
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			return nil, err
		}
		return fptypes.NewBoolean(result), nil
	case ast.TimingIncludedIn, ast.TimingDuring:
		if n.Operator.Precision != "" {
			return intervalIncludesAtPrecision(e.evaluationFrame(), rightIv, leftIv, n.Operator.Precision, n.Operator.Properly)
		}
		if n.Operator.Properly {
			return funcs.IntervalProperlyIncludedIn(leftIv, rightIv)
		}
		result, err := rightIv.Includes(leftIv)
		if err != nil {
			if cqltypes.UndecidableComparison(err) {
				return nil, nil
			}
			return nil, err
		}
		return fptypes.NewBoolean(result), nil
	case ast.TimingBeforeOrAfter:
		if n.Operator.Before {
			return funcs.IntervalBefore(leftIv, rightIv)
		}
		return funcs.IntervalAfter(leftIv, rightIv)
	case ast.TimingMeets:
		if n.Operator.Before {
			return funcs.IntervalMeetsBefore(leftIv, rightIv)
		}
		if n.Operator.After {
			return funcs.IntervalMeetsAfter(leftIv, rightIv)
		}
		return funcs.IntervalMeets(leftIv, rightIv)
	case ast.TimingOverlaps:
		if n.Operator.Before {
			return funcs.OverlapsBefore(leftIv, rightIv)
		}
		if n.Operator.After {
			return funcs.OverlapsAfter(leftIv, rightIv)
		}
		return funcs.IntervalOverlaps(leftIv, rightIv)
	case ast.TimingStarts:
		return funcs.Starts(leftIv, rightIv)
	case ast.TimingEnds:
		return funcs.Ends(leftIv, rightIv)
	case ast.TimingWithin:
		return funcs.During(leftIv, rightIv)
	default:
		return nil, nil
	}
}

// orders reports whether a phrase puts one operand on a side of the other:
// `before`, `after`, `same or before` and `same or after`, the on or before and
// on or after of a phrase being the last two.
func orders(op ast.TimingOp) bool {
	return op.Kind == ast.TimingBeforeOrAfter || op.Kind == ast.TimingSameAs && (op.Before || op.After)
}

// listContainsValue checks if a collection contains a value (including nil/null).
func listContainsValue(c fptypes.Collection, val fptypes.Value) bool {
	return nullSafeContains(c, val)
}

// intervalIncludesAtPrecision checks if outer includes inner at the given precision.
//
// CQL 1.5.3, Appendix B, Includes (https://cql.hl7.org/N1A/09-b-cqlreference.html):
// "If precision is specified and the point type is a Date, DateTime, or Time
// type, comparisons used in the operation are performed at the specified
// precision". They are the comparisons of Same Or Before, so it is those, and a
// part of the answer is not known only if the part that is not decides nothing:
// where one bound is out, the other being unknown does not matter (plan 025, D2).
// The start of the outer interval is the same or before the start of the inner,
// and the end of the inner is the same or before the end of the outer, with the
// start and end the intervals have — the successor of an open bound — as the
// interval phrases read them.
func intervalIncludesAtPrecision(frame *time.Location, outer, inner cqltypes.Interval, precision string, properly bool) (fptypes.Value, error) {
	pIdx := precisionIndex(precision)
	if pIdx < 0 {
		return nil, nil
	}

	outerStart, outerEnd := startRange(outer), endRange(outer)
	innerStart, innerEnd := startRange(inner), endRange(inner)
	low, err := rangeCompare(temporalSameOrBefore, frame, outerStart, innerStart, precision)
	if err != nil {
		return nil, err
	}
	high, err := rangeCompare(temporalSameOrBefore, frame, innerEnd, outerEnd, precision)
	if err != nil {
		return nil, err
	}
	included := ThreeValuedAnd(low, high)
	if !properly {
		return included, nil
	}
	if isFalse(included) {
		return included, nil
	}
	// Properly: the outer interval is also strictly larger, at the precision, on
	// the same effective bounds the inclusion read — a start strictly before the
	// inner's or an end strictly after it. Comparing the written bounds took
	// (2019-12-31, 2020-01-03] as larger than [2020-01-01, 2020-01-03] at the day,
	// and gave up on a precision finer than the bounds (plan 025, code review
	// round 2, finding 1). The two parts combine as `and` does: an inclusion
	// that is unknown next to a size that is not larger is false (round 3,
	// finding 1).
	earlier, err := rangeCompare(temporalBefore, frame, outerStart, innerStart, precision)
	if err != nil {
		return nil, err
	}
	later, err := rangeCompare(temporalBefore, frame, innerEnd, outerEnd, precision)
	if err != nil {
		return nil, err
	}
	return ThreeValuedAnd(included, ThreeValuedOr(earlier, later)), nil
}

// boundsCompare compares two bounds, where a bound that is not known — an open
// null — leaves the comparison unknown (plan 025, code review round 3,
// finding 2; both reference engines answer so).
func boundsCompare(compare func(*time.Location, fptypes.Value, fptypes.Value, string) (fptypes.Value, error), frame *time.Location, a, b fptypes.Value, precision string) (fptypes.Value, error) {
	if a == nil || b == nil {
		return nil, nil
	}
	return compare(frame, a, b, precision)
}

// limit is one end of what is known of a point. side is -1 where it is the
// minimum of the point type and +1 where it is the maximum. The limit of an
// unknown point has a side and no value: the extreme of the type is not a date
// written at an offset. A closed null has both.
type limit struct {
	value fptypes.Value
	side  int
}

// boundRange is what is known of a starting or ending point: it is one from min
// to max. A known point is both.
type boundRange struct{ min, max limit }

func exactly(value fptypes.Value, side int) boundRange {
	return boundRange{min: limit{value, side}, max: limit{value, side}}
}

// unknownLow and unknownHigh report an open null bound, which is unknown (CQL
// 1.5.3, Author's Guide, Interval Values).
func unknownLow(iv cqltypes.Interval) bool  { return iv.Low == nil && !iv.LowClosed }
func unknownHigh(iv cqltypes.Interval) bool { return iv.High == nil && !iv.HighClosed }

// startRange is the starting point of an interval. An unknown one is between the
// minimum of the point type and the end of the interval (CQL 1.5.3, ELM,
// Interval).
func startRange(iv cqltypes.Interval) boundRange {
	switch {
	case unknownLow(iv):
		return boundRange{min: limit{side: -1}, max: endRange(iv).max}
	case iv.Low == nil:
		return exactly(effectiveStart(iv), -1)
	}
	return exactly(effectiveStart(iv), 0)
}

// endRange is startRange for the ending point.
func endRange(iv cqltypes.Interval) boundRange {
	switch {
	case unknownHigh(iv) && unknownLow(iv):
		return boundRange{min: limit{side: -1}, max: limit{side: 1}}
	case unknownHigh(iv):
		return boundRange{min: startRange(iv).min, max: limit{side: 1}}
	case iv.High == nil:
		return exactly(effectiveEnd(iv), 1)
	}
	return exactly(effectiveEnd(iv), 0)
}

// limitCompare compares two limits. The limit of an unknown point against a
// closed null of the same side is the same point, the extreme of the type;
// against any other point it decides nothing.
func limitCompare(compare func(*time.Location, fptypes.Value, fptypes.Value, string) (fptypes.Value, error), frame *time.Location, a, b limit, precision string) (fptypes.Value, error) {
	if a.side != 0 && a.side == b.side {
		if a.value == nil {
			a.value = b.value
		}
		if b.value == nil {
			b.value = a.value
		}
	}
	return boundsCompare(compare, frame, a.value, b.value, precision)
}

// rangeCompare is a comparison of two points that may not be known: true if it
// holds for every point the two could be, false if for none, and null otherwise.
func rangeCompare(compare func(*time.Location, fptypes.Value, fptypes.Value, string) (fptypes.Value, error), frame *time.Location, x, y boundRange, precision string) (fptypes.Value, error) {
	always, err := limitCompare(compare, frame, x.max, y.min, precision)
	if err != nil || isTrue(always) {
		return always, err
	}
	ever, err := limitCompare(compare, frame, x.min, y.max, precision)
	if err != nil || !isFalse(ever) {
		return nil, err
	}
	return ever, nil
}

// effectiveStart and effectiveEnd are the first and last point an interval
// includes: the successor or predecessor of an open bound, and the minimum or
// maximum of the point type for a closed null (see startOf). An open null is
// unknown, and nil. A bound whose neighbor is out of the calendar is the bound
// itself.
func effectiveStart(iv cqltypes.Interval) fptypes.Value {
	if start, err := startOf(iv); err == nil {
		return start
	}
	return iv.Low
}

func effectiveEnd(iv cqltypes.Interval) fptypes.Value {
	if end, err := endOf(iv); err == nil {
		return end
	}
	return iv.High
}

// pointInIntervalAtPrecision is intervalIncludesAtPrecision for a point: its
// comparison with an open bound is exclusive, the point being after the start
// of the interval and before its end at the precision, and with a closed one the
// same or after, and the same or before.
func pointInIntervalAtPrecision(frame *time.Location, iv cqltypes.Interval, point fptypes.Value, precision string) (fptypes.Value, error) {
	if precisionIndex(precision) < 0 {
		return nil, nil
	}
	// A closed null is the minimum or the maximum of the point type, and an open
	// one is unknown (plan 025, code review round 3, finding 2).
	lowBound, highBound := iv.Low, iv.High
	if lowBound == nil && iv.LowClosed {
		lowBound = iv.Extreme(false)
	}
	if highBound == nil && iv.HighClosed {
		highBound = iv.Extreme(true)
	}
	compare := temporalBefore
	if iv.LowClosed {
		compare = temporalSameOrBefore
	}
	low, err := boundsCompare(compare, frame, lowBound, point, precision)
	if err != nil {
		return nil, err
	}
	compare = temporalBefore
	if iv.HighClosed {
		compare = temporalSameOrBefore
	}
	high, err := boundsCompare(compare, frame, point, highBound, precision)
	if err != nil {
		return nil, err
	}
	// An unknown bound holds the point where the other bound of the interval
	// does, and otherwise it is not known.
	at := exactly(point, 0)
	if unknownLow(iv) {
		if low, err = rangeCompare(temporalSameOrBefore, frame, startRange(iv), at, precision); err != nil {
			return nil, err
		}
	}
	if unknownHigh(iv) {
		if high, err = rangeCompare(temporalSameOrBefore, frame, at, endRange(iv), precision); err != nil {
			return nil, err
		}
	}
	return ThreeValuedAnd(low, high), nil
}

// evalIntervalProperlyContainsPoint answers `properly includes` of a point: the
// interval contains it, and is not the unit interval of that point (CQL 1.5.3,
// Appendix B, Properly Includes), the two joined by the three-valued and. A
// precision is read by both, where the point type has it.
func evalIntervalProperlyContainsPoint(frame *time.Location, iv cqltypes.Interval, point fptypes.Value, precision string) (fptypes.Value, error) {
	if point == nil {
		return nil, nil
	}
	if precisionIndex(precision) < 0 || !samePointKind(iv, cqltypes.NewInterval(point, point, true, true), precision) {
		precision = ""
	}
	// Containment is what `contains` answers, so that the two phrases cannot
	// contradict each other.
	var contained fptypes.Value
	if precision != "" {
		contained, _ = membershipAtPrecision(frame, iv, point, precision)
	} else {
		in, err := iv.Contains(point)
		if err != nil && !cqltypes.UndecidableComparison(err) {
			return nil, err
		}
		if err == nil {
			contained = fptypes.NewBoolean(in)
		}
	}
	larger, err := holdsMoreThanOnePoint(frame, iv, point, precision)
	if err != nil {
		return nil, err
	}
	return ThreeValuedAnd(contained, larger), nil
}

// holdsMoreThanOnePoint reports whether an interval starts before it ends, so
// that it is not the unit interval of a point it contains. An uncertain bound is
// asked one value at a time, and so are Integer and Long where it is not known
// which of the two a closed null is of: the answer is null where they do not agree.
// point gives the type the bounds are read in.
func holdsMoreThanOnePoint(frame *time.Location, iv cqltypes.Interval, point fptypes.Value, precision string) (fptypes.Value, error) {
	types := []cqltypes.PointType{iv.Point}
	// A point past the 32 bits of an Integer says they are Longs.
	if cqltypes.EitherPoint(iv, iv) && cqltypes.EitherPoint(iv, cqltypes.NewInterval(point, point, true, true)) {
		types = []cqltypes.PointType{cqltypes.PointInteger, cqltypes.PointLong}
	}
	var answers []fptypes.Value
	for _, t := range types {
		for _, low := range possibleValues(iv.Low) {
			for _, high := range possibleValues(iv.High) {
				one := iv.WithBounds(low, high).OfPoint(t)
				answer, err := startsBeforeItsEnd(frame, one, possibleValues(point)[0], precision)
				if err != nil {
					return nil, err
				}
				answers = append(answers, answer)
			}
		}
	}
	for _, answer := range answers[1:] {
		if answer == nil || answers[0] == nil || isTrue(answer) != isTrue(answers[0]) {
			return nil, nil
		}
	}
	return answers[0], nil
}

// possibleValues are the two ends of an uncertainty, and any other value itself.
func possibleValues(v fptypes.Value) []fptypes.Value {
	if u, ok := v.(cqltypes.Uncertainty); ok {
		return []fptypes.Value{u.Low, u.High}
	}
	return []fptypes.Value{v}
}

// startsBeforeItsEnd is holdsMoreThanOnePoint for bounds that are known or null.
func startsBeforeItsEnd(frame *time.Location, iv cqltypes.Interval, point fptypes.Value, precision string) (fptypes.Value, error) {
	unknown := unknownLow(iv) || unknownHigh(iv)
	// The step of an open bound depends on the type, so it is taken after the
	// bounds are in the type of the point: Interval(0, 2) holds 0.5 and 1.
	iv = funcs.PromotedWithPoint(iv, point)
	// A null is read at the end of the type, of the other bound before the point:
	// a closed one is that value, and an open one can give no more points than it.
	sample := iv
	if iv.Low == nil && iv.High == nil {
		sample.Low = point
	}
	if iv.Low == nil && !sample.InOtherUnit() {
		iv.Low, iv.LowClosed = sample.Extreme(false), true
	}
	if iv.High == nil && !sample.InOtherUnit() {
		iv.High, iv.HighClosed = sample.Extreme(true), true
	}
	// A null is left where its end of the type is not told, or is of unit 1 and the
	// bounds are not.
	if iv.Low == nil || iv.High == nil {
		if unknown {
			return nil, nil
		}
		return fptypes.NewBoolean(true), nil
	}
	start, end := effectiveStart(iv), effectiveEnd(iv)
	if start == nil || end == nil {
		return nil, nil
	}
	var larger fptypes.Value
	if precision != "" {
		var err error
		if larger, err = temporalBefore(frame, start, end, precision); err != nil {
			return nil, err
		}
	} else if cmp, err := cqltypes.CompareTemporal(start, end); err == nil {
		// The comparison `<` makes. Two bounds it cannot order leave it unknown.
		larger = fptypes.NewBoolean(cmp < 0)
	}
	if unknown && !isFalse(larger) {
		return nil, nil
	}
	return larger, nil
}

// listContainsValueTriState checks membership with tri-state logic:
// returns (true, false) if found, (false, false) if not found, (false, true) if ambiguous.
func listContainsValueTriState(c fptypes.Collection, val fptypes.Value) (found, ambiguous bool) {
	if val == nil {
		for _, item := range c {
			if item == nil {
				return true, false
			}
		}
		return false, false
	}
	for _, item := range c {
		if item == nil {
			continue
		}
		// sameValue, so the timing phrases over a list — includes, included in,
		// during, properly includes — agree with `in` and `contains` about
		// whether a Date and a DateTime name the same day. Routing those two and
		// not these left them contradicting each other.
		if sameValue(item, val) {
			return true, false
		}
		// Check for ambiguous comparison (different precisions in temporal types)
		if _, err := cqltypes.CompareTemporal(item, val); cqltypes.AmbiguousTemporalComparison(err) {
			ambiguous = true
		}
	}
	return false, ambiguous
}

// evalListTimingOp handles timing operations when one or both operands are lists.
// allContained reports whether every item is in list, stopped by a
// cancellation of the evaluation: it compares each item with the list, which
// over twenty thousand intervals each way ran for seconds past a deadline.
func (e *Evaluator) allContained(items, list fptypes.Collection) (fptypes.Value, error) {
	stop := e.ctx.newCanceler()
	for _, item := range items {
		if !stop.step() {
			return nil, stop.err
		}
		if !listContainsValue(list, item) {
			return fptypes.NewBoolean(false), nil
		}
	}
	return fptypes.NewBoolean(true), nil
}

func (e *Evaluator) evalListTimingOp(_, _ cqltypes.List, leftIsList, rightIsList bool, left, right fptypes.Value, op ast.TimingOp) (fptypes.Value, error) {
	lc := toCollection(left)
	rc := toCollection(right)

	switch op.Kind {
	case ast.TimingIncludes:
		if leftIsList && !rightIsList {
			// list includes scalar (properly contains / contains)
			if right == nil {
				hasNull := false
				for _, item := range lc {
					if item == nil {
						hasNull = true
						break
					}
				}
				if hasNull {
					if op.Properly {
						return fptypes.NewBoolean(lc.Count() > 1), nil
					}
					return fptypes.NewBoolean(true), nil
				}
				// CQL: for "properly includes null" when null not in list → false
				// For regular "includes null" when null not in list → null
				if op.Properly {
					return fptypes.NewBoolean(false), nil
				}
				return nil, nil
			}
			found, ambig := listContainsValueTriState(lc, right)
			if op.Properly {
				// Proper containment asks for a member, and a value that only might match
				// is not one. @T15:59:59 is not a member of a list of millisecond-precision
				// times, so the answer is false rather than unknown.
				return fptypes.NewBoolean(found && lc.Count() > 1), nil
			}
			if ambig && !found {
				return nil, nil // ambiguous membership → null
			}
			return fptypes.NewBoolean(found), nil
		}
		if op.Properly {
			if rc.Count() >= lc.Count() {
				return fptypes.NewBoolean(false), nil
			}
			return e.allContained(rc, lc)
		}
		return e.allContained(rc, lc)

	case ast.TimingIncludedIn, ast.TimingDuring:
		if rightIsList && !leftIsList {
			// scalar included in list (properly in / in)
			if left == nil {
				hasNull := false
				for _, item := range rc {
					if item == nil {
						hasNull = true
						break
					}
				}
				if hasNull {
					if op.Properly {
						return fptypes.NewBoolean(rc.Count() > 1), nil
					}
					return fptypes.NewBoolean(true), nil
				}
				// CQL: for "null properly included in list" when null not in list → false
				// For regular "null included in list" when null not in list → null
				if op.Properly {
					return fptypes.NewBoolean(false), nil
				}
				return nil, nil
			}
			found, ambig := listContainsValueTriState(rc, left)
			if op.Properly {
				// See the mirror of this in the includes branch above.
				return fptypes.NewBoolean(found && rc.Count() > 1), nil
			}
			if ambig && !found {
				return nil, nil // ambiguous membership → null
			}
			return fptypes.NewBoolean(found), nil
		}
		if op.Properly {
			if lc.Count() >= rc.Count() {
				return fptypes.NewBoolean(false), nil
			}
			return e.allContained(lc, rc)
		}
		return e.allContained(lc, rc)

	case ast.TimingBeforeOrAfter:
		return nil, nil

	case ast.TimingSameAs:
		if lc.Count() != rc.Count() {
			return fptypes.NewBoolean(false), nil
		}
		return e.allContained(lc, rc)

	case ast.TimingOverlaps:
		stop := e.ctx.newCanceler()
		inter := nullSafeIntersect(lc, rc, stop)
		if stop.err != nil {
			return nil, stop.err
		}
		return fptypes.NewBoolean(len(inter) > 0), nil

	default:
		return nil, nil
	}
}

// evalTemporalComparison handles precision-aware comparison of scalar temporal values.
// onAnotherBranch reports that a value is not on the branch of a choice element
// the surrounding comparison asks about.
//
// FHIR stores Observation.value as one of eleven types, and a comparison names
// which one it means by what it compares against. The reference translator writes
// that down as `as Quantity`, and `as` is null for a value on another branch — so
// a row whose value is a CodeableConcept drops out of a query about quantities
// rather than failing it or being counted as unequal:
//
//	not (O.value >= 190 'mg/dL')   1   the coded row was unanswerable already
//	not (O.value  = 190 'mg/dL')   2   and here it counted as "not equal"
//
// This cannot be decided at evaluation, which is why a first attempt only reached
// two of the eleven branches. It asked whether the value was still raw FHIR JSON,
// and only Quantity and CodeableConcept are — `valueString`, `valueInteger`,
// `valueBoolean` and `valueDateTime` come out of the JSON as ordinary system
// values, indistinguishable from a literal, and their comparisons raised errors
// instead of declining. The phase that typed the operand is the only one that
// knows, and it now says so. See sema.Result.Narrowings.
//
// The test is the type name, which is what `as` compares: a branch is
// FHIR.Quantity or FHIR.integer, and the value says "Quantity" or "Integer". It
// runs before coerceToSystem, because that is what turns a CodeableConcept into a
// Concept and loses the branch's own name.
func (e *Evaluator) onAnotherBranch(node ast.Expression, v fptypes.Value) bool {
	if v == nil || e.ctx.Plan == nil {
		return false
	}
	branch, narrowed := e.ctx.Plan.NarrowingFor(node)
	if !narrowed {
		return false
	}
	named, isNamed := branch.(*sema.Named)
	if !isNamed {
		// A branch that is a list or an interval is not a type name to match, and
		// guessing would drop rows the expression never excluded.
		return false
	}
	if strings.EqualFold(v.Type(), named.Name) {
		return false
	}
	// A subtype of the branch is on the branch: FHIR.id is a FHIR.string.
	return !e.modelSaysSubtype(v.Type(), named.Name)
}

// quantityAggregate is quantitySum for an aggregate over a list.
//
// Every aggregate that folds quantities together is built on the same addition,
// so leaving them raising an error while `+` answers null would be one rule read
// two ways one call deep: `1 'cm2' + 1 'cm'` null and `Sum({1 'cm2', 1 'cm'})` a
// failure.
//
// It is generic over what the aggregate returns because sumQuantities gives a
// Quantity and the rest give a Value, and both have to become nil on the way out.
func quantityAggregate[T fptypes.Value](v T, err error) (fptypes.Value, error) {
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return v, nil
}

// quantitySum reports the result of adding or subtracting two quantities, with
// the one failure that is an answer rather than a failure.
//
// CQL says it in the same paragraph that defines the operation: "units of 'cm2'
// and 'cm' cannot be added… Attempting to operate on quantities with invalid or
// special units will result in a null." The comparison operators were taught this
// first; arithmetic raised an error and took the whole define with it, which is
// the same rule read two ways one operator apart.
func quantitySum(q fptypes.Quantity, err error) (fptypes.Value, error) {
	if err != nil {
		if cqltypes.UndecidableComparison(err) {
			return nil, nil
		}
		return nil, err
	}
	return q, nil
}

// isNumeric reports a value arithmetic can read as a number, which is what may
// stand in for a quantity with the default unit.
//
// It asks for the interface rather than listing the types, because the thing it
// guards — toDecimal — reads that interface, and a predicate that names Integer
// and Decimal while the conversion accepts any Numeric would disagree with it the
// day a third one appears. Today they are the only two.
//
// A Quantity is not Numeric here, and the callers exclude one first anyway: the
// point is to recognize what may *become* a quantity, not what already is.
func isNumeric(v fptypes.Value) bool {
	_, ok := v.(fptypes.Numeric)
	return ok
}

// intervalSameAs answers `A same [precision] as B` for two intervals.
//
// CQL defines it as the two intervals starting and ending at the same value,
// "using the semantics described in the Start and End operators to determine
// interval boundaries, and for Date, DateTime, or Time value, performing the
// comparisons at the specified precision", and it says what that costs:
//
//	"For comparisons involving date or time values with imprecision, note that
//	 the result of the comparison may be null, depending on whether the values
//	 involved are specified to the level of precision used for the comparison."
//
// The operator read `leftIv.Equal(rightIv)` instead — a bool with nowhere to say
// it could not decide — and so did two things wrong at once:
//
//	Interval[@2020-01, @2020-05] same as Interval[@2020-01-01T10:00:00, @2020-05]
//	   false, where `=` on the same pair is null
//	Interval[@2020-01, @2020-05] same year as Interval[@2020-01-01T10:00:00, @2020-05]
//	   false, where both intervals begin in 2020 and end at the same value
//
// The second is a wrong answer rather than a fold: the stated precision was not
// consulted at all, which is the shape v1.20.2 removed from `in day of` — a
// precision is the precision of the operation, not a second attempt.
//
// The two operators agreeing is not a coincidence to arrange. CQL gives interval
// equality the same definition, "as determined by the Start and End operators",
// so with no precision named `same as` *is* `=`, and asking the same function is
// how they stay that way.
func (e *Evaluator) intervalSameAs(a, b cqltypes.Interval, precision string) (fptypes.Value, error) {
	if precision == "" {
		if v, handled := containerEquality(a, b); handled {
			return v, nil
		}
		// Boundaries whose closures differ: Interval(1, 5) and Interval[2, 4] are
		// one interval over integers, and Interval.Equal is where that is decided.
		return fptypes.NewBoolean(a.Equal(b)), nil
	}

	return e.sameEnds(a, b, precision, startOf, endOf)
}

// sameAsWritten is `same as` at a precision where a side is a point written as
// [p, p]. Same As takes two intervals or two points (CQL 1.5.3, Appendix B, Same
// As), so this form keeps reading the bounds as they are written, and a null
// stays unknown.
func (e *Evaluator) sameAsWritten(a, b cqltypes.Interval, precision string) (fptypes.Value, error) {
	return e.sameEnds(a, b, precision, cqltypes.Interval.Start, cqltypes.Interval.End)
}

// sameEnds compares, at a precision, the starting and the ending points that
// start and end read.
func (e *Evaluator) sameEnds(a, b cqltypes.Interval, precision string, start, end func(cqltypes.Interval) (fptypes.Value, error)) (fptypes.Value, error) {
	aStart, err := start(a)
	if err != nil {
		return nil, err
	}
	bStart, err := start(b)
	if err != nil {
		return nil, err
	}
	aEnd, err := end(a)
	if err != nil {
		return nil, err
	}
	bEnd, err := end(b)
	if err != nil {
		return nil, err
	}

	// A boundary that differs settles the answer even when the other cannot be
	// decided, which is the rule tuple and container equality already follow:
	// `false and null` is false.
	unknown := false
	for _, pair := range [2][2]fptypes.Value{{aStart, bStart}, {aEnd, bEnd}} {
		same, serr := e.boundarySameAs(pair[0], pair[1], precision)
		if serr != nil {
			return nil, serr
		}
		if same == nil {
			unknown = true
			continue
		}
		if !isTrue(same) {
			return fptypes.NewBoolean(false), nil
		}
	}
	if unknown {
		return nil, nil
	}
	return fptypes.NewBoolean(true), nil
}

// boundarySameAs compares one pair of interval boundaries at a precision.
//
// An unbounded end is not a value to compare: two of them are the same boundary,
// and one against a value cannot be decided, which is what elementEquality
// already says about a nil held in a container.
//
// A precision is only meaningful for a temporal, so a non-temporal boundary is
// answered the way `=` answers it. That keeps `Interval[1 'cm', 2 'cm'] same
// year as …` from inventing a reading of "year" for a quantity, and keeps it
// agreeing with the same pair under `=`.
func (e *Evaluator) boundarySameAs(a, b fptypes.Value, precision string) (fptypes.Value, error) {
	if a == nil && b == nil {
		return fptypes.NewBoolean(true), nil
	}
	if a == nil || b == nil {
		return nil, nil
	}
	if !fptypes.IsTemporal(a) || !fptypes.IsTemporal(b) {
		switch elementEquality(a, b) {
		case elementsEqual:
			return fptypes.NewBoolean(true), nil
		case elementsUnequal:
			return fptypes.NewBoolean(false), nil
		default:
			return nil, nil
		}
	}
	return temporalSameAs(e.evaluationFrame(), a, b, precision)
}

func (e *Evaluator) evalTemporalComparison(left, right fptypes.Value, op ast.TimingOp) (fptypes.Value, error) {
	precision := op.Precision
	frame := e.evaluationFrame()

	switch op.Kind {
	case ast.TimingSameAs:
		if op.Before {
			// same [precision] or before
			return temporalSameOrBefore(frame, left, right, precision)
		}
		if op.After {
			// same [precision] or after
			return temporalSameOrAfter(frame, left, right, precision)
		}
		// same [precision] as
		return temporalSameAs(frame, left, right, precision)
	case ast.TimingBeforeOrAfter:
		if op.Before {
			return temporalBefore(frame, left, right, precision)
		}
		return temporalAfter(frame, left, right, precision)
	default:
		return nil, nil
	}
}

// framelessTemporal reports whether a value names something with no timezone
// frame — a Date, which is a day, or a Time, which is a time of day.
//
// A DateTime specified no finer than the day is the same animal. It names a day
// and not an instant, so there is no hour for an offset to move, and placing it at
// UTC only invents one: `DateTime(2014, 12, 20)` read at UTC-11 becomes the 20th
// at 11:00 while `DateTime(2014, 12, 20, 15)` becomes the 21st, and a comparison
// that should have declined for want of precision was settled by a day the offset
// had shifted. fhirpath says the same thing in its own terms — a DateTime coarser
// than the hour reports no effective offset at all, however it was placed.
func framelessTemporal(v fptypes.Value) bool {
	switch t := v.(type) {
	case fptypes.Date, fptypes.Time:
		return true
	case fptypes.DateTime:
		return t.Precision() < fptypes.DTHourPrecision
	}
	return false
}

// readAsWritten reports whether two temporals compared at a precision are read
// in the digits they were written in, rather than both moved to one offset.
//
// They are when either names no instant (see framelessTemporal), and when the
// precision is coarser than the hour. Same As says so — "implementations should
// normalize to the timezone offset of the evaluation request timestamp, but only
// when the comparison precision is hours, minutes, seconds, or milliseconds" —
// and the other precision-based comparisons are defined in its terms. Moving
// `@2020-01-01T23:00:00Z` to UTC and `@2020-01-01T21:00:00-03:00` with it put
// the second on the 2nd, and `same day as` answered false where the Java engine
// and cql-execution both answer true.
//
// An empty precision is a comparison that states none, which only the frameless
// clause can settle.
func readAsWritten(a, b fptypes.Value, precision string) bool {
	if framelessTemporal(a) || framelessTemporal(b) {
		return true
	}
	return coarserThanHour(precision)
}

// coarserThanHour reports whether a stated precision is year, month or day.
func coarserThanHour(precision string) bool {
	p := precisionIndex(precision)
	return p >= 0 && p < precisionIndex("hour")
}

// componentsAtPrecision reads two temporals for a comparison at a precision,
// both in their written digits or both in one frame, as readingFrameOf
// decides. It is the one place that decision is made: every
// comparison that lines up components reads them through here, so no two
// operators can disagree about which frame a pair is compared in.
//
// frame is the offset of the evaluation request, which a DateTime that writes
// no offset has. A comparison that states no precision is the one
// types.CompareTemporal makes, and reads instants at UTC.
func componentsAtPrecision(a, b fptypes.Value, precision string, frame *time.Location) (aComps []int, aMax int, bComps []int, bMax int) {
	in := readingFrameOf(a, b, precision, frame)
	aComps, aMax = temporalComponentsAgainst(a, in)
	bComps, bMax = temporalComponentsAgainst(b, in)
	return aComps, aMax, bComps, bMax
}

// readingFrameOf is the offset componentsAtPrecision reads a pair in, nil
// for the digits as written.
func readingFrameOf(a, b fptypes.Value, precision string, frame *time.Location) *time.Location {
	switch {
	case readAsWritten(a, b, precision):
		return nil
	case precision == "":
		return time.UTC
	case unplaced(a) || unplaced(b):
		// A DateTime with no offset at all, which only a caller can pass, could
		// be at any offset (eval/timing_offset.go). The comparisons and the
		// timing phrases resolve it over that window before reading components
		// (temporalCompareSet); a reader that does not reads it as before plan 024.
		return time.UTC
	case differentOffsets(a, b, frame):
		return frame
	}
	return nil
}

// unplaced reports whether v is a DateTime with no offset, written or assumed.
func unplaced(v fptypes.Value) bool {
	dt, ok := v.(fptypes.DateTime)
	if !ok {
		return false
	}
	_, known := dt.EffectiveOffset()
	return !known
}

// differentOffsets reports whether two DateTimes are not at the same effective
// offset, a DateTime that writes none having the evaluation's.
//
// CQL 1.5.3, Appendix B, Same As (https://cql.hl7.org/N1A/09-b-cqlreference.html):
// "When comparing DateTime values with different timezone offsets,
// implementations should normalize to the timezone offset of the evaluation
// request timestamp, but only when the comparison precision is hours, minutes,
// seconds, or milliseconds." With one offset on both sides there is nothing to
// normalize, and the digits written are the components to compare: moving
// `@T00:50+01:00` and `@T01:10+01:00` to an offset of +05:30 would put them in
// the same hour.
func differentOffsets(a, b fptypes.Value, frame *time.Location) bool {
	return effectiveOffsetMinutes(a, frame) != effectiveOffsetMinutes(b, frame)
}

func effectiveOffsetMinutes(v fptypes.Value, frame *time.Location) int {
	if dt, ok := v.(fptypes.DateTime); ok {
		if minutes, known := dt.EffectiveOffset(); known {
			return minutes
		}
	}
	_, seconds := time.Date(2000, 1, 1, 0, 0, 0, 0, frame).Zone()
	return seconds / 60
}

// temporalComponentsAgainst breaks a temporal into year, month, day, hour,
// minute, second and millisecond — indices 0 to 6 — and the index of the finest
// one it carries. A DateTime whose offset is known is moved to the offset of in
// unless in is nil, which keeps it in the digits it was written in. Use
// componentsAtPrecision to read a pair, so the two are read in one frame.
func temporalComponentsAgainst(v fptypes.Value, in *time.Location) (components []int, maxPrec int) {
	switch t := v.(type) {
	case fptypes.DateTime:
		maxPrec := int(t.Precision())
		if maxPrec > 6 {
			maxPrec = 6
		}
		// Moved to in whenever the value's offset is known — stated, or
		// assumed from the evaluation request — and the caller has not asked for
		// it as written (see readAsWritten). Asking HasTZ alone meant the timing
		// operators read the local digits of a value whose offset had been
		// supplied, so `before` declined where `<` answered.
		//
		// Not normalized against a Date, though. A Date names a day and not an
		// instant, so it has no frame to be moved into, and placing only one side
		// at UTC compares two frames — `@2020-01-01 same as @2020-01-01T10:00:00`
		// turned false at UTC+14 because the DateTime landed on the 31st while the
		// Date stayed on the 1st. Where one side is frameless, both are read as
		// written — and so they are at a precision coarser than the hour. See
		// readAsWritten.
		if at, ok := instantOf(t); ok && in != nil {
			return componentsOf(at.In(in)), maxPrec
		}
		comps := []int{t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Millisecond()}
		return comps, maxPrec
	case fptypes.Date:
		comps := []int{t.Year(), t.Month(), t.Day(), 0, 0, 0, 0}
		maxPrec := int(t.Precision()) // YearPrecision=0, MonthPrecision=1, DayPrecision=2
		return comps, maxPrec
	case fptypes.Time:
		comps := []int{0, 0, 0, t.Hour(), t.Minute(), t.Second(), t.Millisecond()}
		maxPrec := int(t.Precision()) + 3 // HourPrecision=0->3, MinutePrecision=1->4, etc.
		if maxPrec > 6 {
			maxPrec = 6
		}
		return comps, maxPrec
	default:
		return nil, -1
	}
}

// precisionIndex maps a precision string to a component index.
func precisionIndex(precision string) int {
	switch strings.ToLower(precision) {
	case "year":
		return 0
	case "month":
		return 1
	case "day":
		return 2
	case "hour":
		return 3
	case "minute":
		return 4
	case "second":
		return 5
	case "millisecond":
		return 6
	default:
		return -1
	}
}

// compareComponentsIn lines up the components of two temporals read in in,
// nil for as written, up to precision.
func compareComponentsIn(left, right fptypes.Value, precision string, in *time.Location) (int, bool) {
	lComps, lMaxPrec := temporalComponentsAgainst(left, in)
	rComps, rMaxPrec := temporalComponentsAgainst(right, in)
	if lComps == nil || rComps == nil {
		return 0, false
	}

	targetPrec := precisionIndex(precision)
	explicitPrecision := targetPrec >= 0
	// Seconds and milliseconds are one precision, a Decimal, and an absent
	// millisecond is .0 (CQL 1.5.3, Author's Guide, "Comparing Dates and Times",
	// https://cql.hl7.org/N1A/02-authorsguide.html): without a precision stated,
	// two values that write the second or the millisecond are read through the
	// millisecond, and neither lacks it. A precision stated stops where it says,
	// and `millisecond of` still finds a millisecond a value does not write.
	secondOrFiner := !explicitPrecision && lMaxPrec >= precisionIndex("second") && rMaxPrec >= precisionIndex("second")
	if secondOrFiner {
		lMaxPrec, rMaxPrec = precisionIndex("millisecond"), precisionIndex("millisecond")
	}
	if !explicitPrecision {
		// No precision specified: use minimum of both precisions
		targetPrec = lMaxPrec
		if rMaxPrec < targetPrec {
			targetPrec = rMaxPrec
		}
	}

	// For Date types, start comparison at the appropriate index
	startIdx := 0
	if _, ok := left.(fptypes.Time); ok {
		startIdx = 3
	}

	for i := startIdx; i <= targetPrec; i++ {
		// If either operand doesn't have this component, the result is uncertain
		if i > lMaxPrec || i > rMaxPrec {
			return 0, false
		}
		if lComps[i] < rComps[i] {
			return -1, true
		}
		if lComps[i] > rComps[i] {
			return 1, true
		}
	}
	if !explicitPrecision && lMaxPrec != rMaxPrec {
		return 0, false // equal as far as both are specified, but not equally specified
	}
	return 0, true // equal at this precision
}

// The five predicates answer over every result the pair can come to (see
// comparisons): a comparison at a precision is true or false only where it is
// for all of them.
func temporalSameAs(frame *time.Location, left, right fptypes.Value, precision string) (fptypes.Value, error) {
	return temporalCompareSet(frame, left, right, precision).holds(func(cmp int) bool { return cmp == 0 }), nil
}

func temporalBefore(frame *time.Location, left, right fptypes.Value, precision string) (fptypes.Value, error) {
	return temporalCompareSet(frame, left, right, precision).holds(func(cmp int) bool { return cmp < 0 }), nil
}

func temporalAfter(frame *time.Location, left, right fptypes.Value, precision string) (fptypes.Value, error) {
	return temporalCompareSet(frame, left, right, precision).holds(func(cmp int) bool { return cmp > 0 }), nil
}

func temporalSameOrBefore(frame *time.Location, left, right fptypes.Value, precision string) (fptypes.Value, error) {
	return temporalCompareSet(frame, left, right, precision).holds(func(cmp int) bool { return cmp <= 0 }), nil
}

func temporalSameOrAfter(frame *time.Location, left, right fptypes.Value, precision string) (fptypes.Value, error) {
	return temporalCompareSet(frame, left, right, precision).holds(func(cmp int) bool { return cmp >= 0 }), nil
}

func (e *Evaluator) evalSetAggregate(n *ast.SetAggregateExpression) (fptypes.Value, error) {
	operand, err := e.Eval(n.Operand)
	if err != nil {
		return nil, err
	}
	if operand == nil {
		return nil, nil
	}

	// Evaluate per quantity if present
	var perVal fptypes.Value
	if n.Per != nil {
		perVal, err = e.Eval(n.Per)
		if err != nil {
			return nil, err
		}
	}

	switch n.Kind {
	case "expand":
		// Two overloads:
		// 1. expand Interval[a, b] → returns list of point values
		// 2. expand { Interval[a, b] } → returns list of unit intervals
		if iv, ok := asRange(operand); ok {
			// Single interval overload — returns point values
			points, err := funcs.IntervalExpandPointsUpTo(iv, perVal, e.ctx.MaxExpandSize)
			if err != nil {
				return nil, err
			}
			return cqltypes.NewList(points), nil
		}
		// List-of-intervals overload — returns unit intervals. The limit is on
		// the whole expand, and the whole list is expanded together: the
		// partitions are counted from the first interval.
		var intervals []cqltypes.Interval
		for _, item := range toCollection(operand) {
			if iv, ok := item.(cqltypes.Interval); ok {
				intervals = append(intervals, iv)
			}
		}
		result, err := funcs.ExpandIntervalsUpTo(intervals, perVal, e.ctx.MaxExpandSize)
		if err != nil {
			return nil, err
		}
		return cqltypes.NewList(result), nil
	case "collapse":
		// Collapse overlapping intervals
		c := toCollection(operand)
		var intervals []cqltypes.Interval
		for _, item := range c {
			if iv, ok := item.(cqltypes.Interval); ok {
				// CQL: Interval(null, null) is excluded from collapse
				if iv.Low == nil && iv.High == nil {
					continue
				}
				intervals = append(intervals, iv)
			}
		}
		if len(intervals) == 0 {
			return cqltypes.NewList(nil), nil
		}
		collapsed, err := funcs.IntervalCollapse(intervals, perVal)
		if err != nil {
			return nil, err
		}
		var result fptypes.Collection
		for _, iv := range collapsed {
			result = append(result, iv)
		}
		return cqltypes.NewList(result), nil
	default:
		return nil, nil
	}
}

// ---------------------------------------------------------------------------
// Collection-level functions
// ---------------------------------------------------------------------------

func (e *Evaluator) evalWhere(source fptypes.Value, operands []ast.Expression) (fptypes.Value, error) {
	if len(operands) == 0 {
		return source, nil
	}
	c := toCollection(source)
	var results fptypes.Collection
	for i, item := range c {
		child := e.ctx.ChildScope()
		child.This = item
		child.Index = i
		childEval := NewEvaluator(child)
		cond, err := childEval.Eval(operands[0])
		if err != nil {
			return nil, err
		}
		if isTrue(cond) {
			results = append(results, item)
		}
	}
	return cqltypes.NewList(results), nil
}

func (e *Evaluator) evalSelect(source fptypes.Value, operands []ast.Expression) (fptypes.Value, error) {
	if len(operands) == 0 {
		return source, nil
	}
	c := toCollection(source)
	var results fptypes.Collection
	for i, item := range c {
		child := e.ctx.ChildScope()
		child.This = item
		child.Index = i
		childEval := NewEvaluator(child)
		val, err := childEval.Eval(operands[0])
		if err != nil {
			return nil, err
		}
		if val != nil {
			results = append(results, val)
		}
	}
	return cqltypes.NewList(results), nil
}

// ---------------------------------------------------------------------------
// Aggregate functions
// ---------------------------------------------------------------------------

func (e *Evaluator) evalAggregateSum(source fptypes.Value) (fptypes.Value, error) {
	c, err := e.systemItems(toCollection(source))
	if err != nil {
		return nil, err
	}
	if c.Empty() {
		return nil, nil
	}
	// Quantities are added through Quantity.Add, so a mixture of mg and g is
	// converted rather than added as bare numbers — this used to make
	// Sum({ 1 'mg', 1 'g' }) come out as 2 'mg'.
	if quantities, found, err := quantityOperands(c); found {
		if err != nil {
			return nil, err
		}
		return quantityAggregate(sumQuantities(quantities))
	}
	// Same defect, same fix: toDecimal answers zero for an uncertainty, so a
	// total of durations between imprecise dates came out as 0 months.
	if values, found := uncertainOperands(c); found {
		return e.sumUncertainties(values)
	}
	sum := decimal.Zero
	allInt := true
	// A sum of nothing is null, not zero: "if the source contains no non-null
	// elements, null is returned", and Sum({null as Integer}) answered 0.
	present := 0
	for _, item := range c {
		if item == nil {
			continue
		}
		present++
		if !isNumeric(item) {
			return nil, notANumber(item)
		}
		value := toDecimal(item)
		if _, isInt := item.(fptypes.Integer); !isInt {
			allInt = false
		}
		// Each addition is scaled, as + is; the first value is the start, not
		// an addition to zero, so Sum({x}) is x as the reference engine has it.
		if present == 1 {
			sum = value
		} else {
			sum = funcs.ScaleDecimal(sum.Add(value))
		}
	}
	if present == 0 {
		return nil, nil
	}
	if allInt {
		return integerOfExact(sum), nil
	}
	return newDecimalFromD(sum), nil
}

func (e *Evaluator) evalAggregateAvg(source fptypes.Value) (fptypes.Value, error) {
	c, err := e.systemItems(toCollection(source))
	if err != nil {
		return nil, err
	}
	if c.Empty() {
		return nil, nil
	}
	// toDecimal answers zero for a Quantity, so averaging doses produced 0 —
	// a plausible number, in an operation a measure runs on every patient.
	if quantities, found, err := quantityOperands(c); found {
		if err != nil {
			return nil, err
		}
		return quantityAggregate(avgQuantities(quantities))
	}
	if values, found := uncertainOperands(c); found {
		return e.avgUncertainties(values)
	}
	// The numeric mean is funcs.Avg's, the one Variance takes its mean from, so
	// the two scale it alike. It reads what is no number as zero.
	for _, item := range c {
		if item != nil && !isNumeric(item) {
			return nil, notANumber(item)
		}
	}
	return funcs.Avg(c), nil
}

// minMaxName names the operator in an error, since the two share an implementation.
func minMaxName(isMin bool) string {
	if isMin {
		return "Min"
	}
	return "Max"
}

func (e *Evaluator) evalAggregateMinMax(source fptypes.Value, isMin bool) (fptypes.Value, error) {
	c := toCollection(source)
	if c.Empty() {
		return nil, nil
	}
	var result fptypes.Value
	for _, item := range c {
		if item == nil {
			continue
		}
		if result == nil {
			result = item
			continue
		}
		// compareValues, which is the total order sort already uses. These three
		// were named together as needing one: "Min, Max and sort need a total
		// order; answering unknown there would drop values from a result rather
		// than describe them, so they keep ordering at the shared precision."
		//
		// Min and Max were not keeping it. They asked fptypes directly and skipped
		// the error with a bare continue, which is not ordering at the shared
		// precision — it is not ordering at all, and it left whichever element came
		// first standing as the answer:
		//
		//	Min({A, B, C}) was A   Max({A, B, C}) was A   Min({C, B, A}) was C
		//
		// sort had the fallback all along; now there is one implementation of the
		// policy instead of two readings of it.
		//
		// A value the fallback cannot place either is an error rather than a guess.
		// The specification lists the types Min and Max are defined over — Integer,
		// Long, Decimal, Quantity, Date, DateTime, Time, String — and neither an
		// interval nor an uncertainty is among them.
		cmp, err := compareValues(result, item)
		if err != nil {
			// Two quantities of different dimensions are the one case with no
			// fallback to fall back to: the paragraph above is about ordering at
			// the precision both temporals state, and there is no unit both of
			// these can be stated in. A list with no minimum has none to return,
			// and `<` over the same pair has answered null since the comparison
			// operators were taught this — so does Median over the same list,
			// which folds through the same addition.
			//
			// Sorting keeps the failure, and the difference is not arbitrary: Min
			// and Max return a value and so have a null to return, while a sort has
			// to produce an ordering and there is no null ordering.
			if cqltypes.IncompatibleUnits(err) {
				return nil, nil
			}
			return nil, fmt.Errorf("%s: %w", minMaxName(isMin), err)
		}
		if (isMin && cmp > 0) || (!isMin && cmp < 0) {
			result = item
		}
	}
	return result, nil
}

func (e *Evaluator) evalAggregateProduct(source fptypes.Value) (fptypes.Value, error) {
	c, err := e.systemItems(toCollection(source))
	if err != nil {
		return nil, err
	}
	if c.Empty() {
		return nil, nil
	}
	// Multiplying quantities compounds their units, the way `2 'mg' * 3 'mg'`
	// already gives 6 'mg2'. This reduced them all to zero instead, so the
	// product of any list of doses was 0.
	if quantities, found, err := quantityOperands(c); found {
		if err != nil {
			return nil, err
		}
		return productOfQuantities(quantities), nil
	}
	if _, found := uncertainOperands(c); found {
		return nil, undefinedOverUncertainty("Product")
	}
	allInt := true
	product := decimal.NewFromInt(1)
	// As for Sum: a product of no values is null, where it answered 1.
	present := 0
	for _, item := range c {
		if item == nil {
			continue
		}
		present++
		if !isNumeric(item) {
			return nil, notANumber(item)
		}
		value := toDecimal(item)
		if _, isInt := item.(fptypes.Integer); !isInt {
			allInt = false
		}
		// Each multiplication is scaled, as * is, from the first value.
		if present == 1 {
			product = value
		} else {
			product = funcs.ScaleDecimal(product.Mul(value))
		}
	}
	if present == 0 {
		return nil, nil
	}
	if allInt {
		return integerOfExact(product), nil
	}
	return newDecimalFromD(product), nil
}

func (e *Evaluator) evalAbs(source fptypes.Value) (fptypes.Value, error) {
	if source == nil {
		return nil, nil
	}
	// A FHIR Quantity is the System one it holds: a FHIR Quantity from the
	// data reads as a number only once converted.
	source, err := e.coerceToSystem(source)
	if err != nil {
		return nil, err
	}
	if i, ok := source.(fptypes.Integer); ok {
		if i.Value() < 0 {
			return exactInteger(i.NegateExact())
		}
		return i, nil
	}
	if q, ok := source.(fptypes.Quantity); ok {
		v := q.Value()
		if v.IsNegative() {
			v = v.Neg()
		}
		return fptypes.NewQuantityFromDecimal(v, q.Unit()), nil
	}
	// An uncertainty is the absolute value of its bounds: itself above zero,
	// negated below, and from zero to the larger magnitude across it. It was
	// read as zero, as negation read it.
	if u, ok := source.(cqltypes.Uncertainty); ok && u.Low != nil && u.High != nil {
		switch {
		case !toDecimal(u.Low).IsNegative():
			return u, nil
		case !toDecimal(u.High).IsPositive():
			return negateUncertainty(u)
		}
		top, err := negate(u.Low)
		if err != nil {
			return nil, err
		}
		if toDecimal(u.High).GreaterThan(toDecimal(top)) {
			top = u.High
		}
		return cqltypes.NewUncertainty(fptypes.NewInteger(0), top), nil
	}
	if !isNumeric(source) {
		return nil, notANumber(source)
	}
	d := toDecimal(source)
	return newDecimalFromD(d.Abs()), nil
}

// getPatientBirthDate extracts the birthDate from the context Patient resource.
func (e *Evaluator) getPatientBirthDate() fptypes.Value {
	if len(e.ctx.ContextValue) == 0 {
		return nil
	}
	// Use cached ObjectValue to avoid repeated JSON parsing
	obj := e.ctx.GetContextObject()
	c := obj.GetCollection("birthDate")
	if c.Count() > 0 {
		return c[0]
	}
	return nil
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// validateCQLDecimal checks that a decimal literal is within what cql-tests
// reads: at most 28 integer digits and 8 places of value. DecimalTenthStep
// (0.000000001) is invalid for "more precision than the Decimal step size",
// and Decimal10Pow28 for "a greater magnitude than a Decimal supports"; CQL
// itself "may support more precise values", and both references read them
// (plan 011). A zero to the left of the integer or to the right of the places
// adds neither, and does not count (plan 011, decision D).
func validateCQLDecimal(s string) error {
	whole, places, _ := strings.Cut(strings.TrimLeft(s, "+-"), ".")
	if len(strings.TrimLeft(whole, "0")) > 28 {
		return fmt.Errorf("decimal overflow: too many integer digits in %s", s)
	}
	if len(strings.TrimRight(places, "0")) > 8 {
		return fmt.Errorf("decimal overflow: too many fractional digits in %s", s)
	}
	return nil
}

func isTrue(v fptypes.Value) bool {
	if v == nil {
		return false
	}
	b, ok := v.(fptypes.Boolean)
	return ok && b.Bool()
}

func isFalse(v fptypes.Value) bool {
	if v == nil {
		return false
	}
	b, ok := v.(fptypes.Boolean)
	return ok && !b.Bool()
}

func toCollection(v fptypes.Value) fptypes.Collection {
	if v == nil {
		return fptypes.Collection{}
	}
	if list, ok := v.(cqltypes.List); ok {
		return list.Values
	}
	return fptypes.Collection{v}
}

func toDecimal(v fptypes.Value) decimal.Decimal {
	d, _ := funcs.NumberOf(v)
	return d
}

// multiplyUnits computes the UCUM product of two units (simplified).
// e.g., "cm" * "cm" → "cm2", "m" * "s" → "m.s"
func multiplyUnits(a, b string) string {
	if a == b {
		return a + "2"
	}
	if a == "1" || a == "" {
		return b
	}
	if b == "1" || b == "" {
		return a
	}
	return a + "." + b
}

// divideUnits computes the UCUM quotient of two units (simplified).
// e.g., "g/cm3" / "g/cm3" → "1"
func divideUnits(a, b string) string {
	if a == b {
		return "1"
	}
	if b == "1" || b == "" {
		return a
	}
	if a == "1" || a == "" {
		return "/" + b
	}
	return a + "/" + b
}

func isTemporalType(v fptypes.Value) bool {
	if v == nil {
		return false
	}
	switch v.Type() {
	case "DateTime", "Date", "Time":
		return true
	}
	return false
}

// intervalArithmetic applies a binary arithmetic op to an uncertainty interval and a value.
// If scalarIsLeft is true, the scalar is the left operand (e.g., scalar + Interval).
// When the other operand is also an interval, computes all combinations and returns min/max.
func intervalArithmetic(
	e *Evaluator, iv cqltypes.Interval, other fptypes.Value,
	op ast.BinaryOp, scalarIsLeft, uncertain bool,
) (fptypes.Value, error) {
	// Collect the bounds of both operands
	leftBounds := []fptypes.Value{iv.Low, iv.High}
	var rightBounds []fptypes.Value
	if iv2, ok := asRange(other); ok {
		rightBounds = []fptypes.Value{iv2.Low, iv2.High}
	} else {
		rightBounds = []fptypes.Value{other}
	}

	// Compute all combinations
	var results []fptypes.Value
	for _, lb := range leftBounds {
		for _, rb := range rightBounds {
			var r fptypes.Value
			var err error
			if scalarIsLeft {
				r, err = e.evalArithmetic(op, rb, lb)
			} else {
				r, err = e.evalArithmetic(op, lb, rb)
			}
			if err != nil {
				return nil, err
			}
			// A combination of two present bounds with no answer — a division
			// by a bound that is zero, a power with none — leaves the whole
			// uncertain result unknown. Dropping it made the bounds that
			// remained a definite answer: (months between @2020 and @2021) ^ -1
			// was 0.04347826, as if the zero months it could be were not there.
			if r == nil && lb != nil && rb != nil {
				return nil, nil
			}
			if r != nil {
				results = append(results, r)
			}
		}
	}
	if len(results) == 0 {
		return nil, nil
	}

	// Find min and max
	minVal := results[0]
	maxVal := results[0]
	for _, r := range results[1:] {
		if rc, ok := r.(fptypes.Comparable); ok {
			if cmp, err := rc.Compare(minVal); err == nil && cmp < 0 {
				minVal = r
			}
			if cmp, err := rc.Compare(maxVal); err == nil && cmp > 0 {
				maxVal = r
			}
		}
	}

	if minVal.Equal(maxVal) {
		// The combinations agreed, so there is nothing uncertain left to carry.
		return minVal, nil
	}
	if uncertain {
		return cqltypes.NewUncertainty(minVal, maxVal), nil
	}
	return cqltypes.NewInterval(minVal, maxVal, true, true), nil
}

// isUncertainty reports whether a value is one the engine could not pin down, as
// opposed to an interval an author wrote.
func isUncertainty(v fptypes.Value) bool {
	_, ok := v.(cqltypes.Uncertainty)
	return ok
}

// asRange reads a value as a range of possibilities, whichever of the two
// spellings it uses: an uncertainty, or the interval the specification writes one
// as.
func asRange(v fptypes.Value) (cqltypes.Interval, bool) {
	switch r := v.(type) {
	case cqltypes.Uncertainty:
		return r.AsInterval(), true
	case cqltypes.Interval:
		return r, true
	}
	return cqltypes.Interval{}, false
}

// compareIntervalWithScalar compares an uncertainty interval with a scalar value.
// Returns true if the entire range satisfies the comparison, false if no value
// in the range satisfies it, and null (nil) if uncertain.
//
// The scalar may itself be an uncertainty, and then the answer is about every
// pair of what each could be: `[1, 2] >= [0, 1]` is true, because the least of
// the first is not below the greatest of the second. The bounds that decide are
// the first's least against the second's greatest, and the first's greatest
// against the second's least; for a single value they are the same comparison.
func compareIntervalWithScalar(iv cqltypes.Interval, scalar fptypes.Value, op ast.BinaryOp) (fptypes.Value, error) {
	lowC, lowOk := iv.Low.(fptypes.Comparable)
	highC, highOk := iv.High.(fptypes.Comparable)
	if !lowOk || !highOk {
		return nil, nil
	}
	scalarLow, scalarHigh := scalar, scalar
	if u, isUncertain := scalar.(cqltypes.Uncertainty); isUncertain {
		scalarLow, scalarHigh = u.Low, u.High
	}
	if scalarLow == nil || scalarHigh == nil {
		return nil, nil
	}

	// lowCmp is the first's least against the second's greatest, highCmp its
	// greatest against the second's least.
	lowCmp, lowErr := lowC.Compare(scalarHigh)
	highCmp, highErr := highC.Compare(scalarLow)
	if lowErr != nil || highErr != nil {
		return nil, nil
	}

	switch op {
	case ast.OpGreater:
		// true if low > scalar, false if high <= scalar, null otherwise
		if lowCmp > 0 {
			return fptypes.NewBoolean(true), nil
		}
		if highCmp <= 0 {
			return fptypes.NewBoolean(false), nil
		}
		return nil, nil
	case ast.OpGreaterOrEqual:
		if lowCmp >= 0 {
			return fptypes.NewBoolean(true), nil
		}
		if highCmp < 0 {
			return fptypes.NewBoolean(false), nil
		}
		return nil, nil
	case ast.OpLess:
		if highCmp < 0 {
			return fptypes.NewBoolean(true), nil
		}
		if lowCmp >= 0 {
			return fptypes.NewBoolean(false), nil
		}
		return nil, nil
	case ast.OpLessOrEqual:
		if highCmp <= 0 {
			return fptypes.NewBoolean(true), nil
		}
		if lowCmp > 0 {
			return fptypes.NewBoolean(false), nil
		}
		return nil, nil
	}
	return nil, nil
}

// newDecimalFromD creates a fptypes.Value from a decimal.Decimal.
func newDecimalFromD(d decimal.Decimal) fptypes.Value {
	v, err := fptypes.NewDecimal(d.String())
	if err != nil {
		return nil
	}
	return v
}

func convertToType(v fptypes.Value, typeName string) (fptypes.Value, error) {
	if v == nil {
		return nil, nil
	}
	switch strings.ToLower(typeName) {
	case "string":
		return fptypes.NewString(v.String()), nil
	case "integer":
		switch val := v.(type) {
		case fptypes.Integer:
			return val, nil
		case fptypes.String:
			i, err := strconv.ParseInt(val.Value(), 10, 32)
			if err != nil {
				return nil, nil // CQL: invalid string to integer conversion returns null
			}
			return fptypes.NewInteger(i), nil
		case fptypes.Boolean:
			if val.Bool() {
				return fptypes.NewInteger(1), nil
			}
			return fptypes.NewInteger(0), nil
		}
	case "decimal":
		switch val := v.(type) {
		case fptypes.Decimal:
			return val, nil
		case fptypes.Integer:
			return fptypes.NewDecimalFromInt(val.Value()), nil
		case fptypes.String:
			return funcs.DecimalFromString(val.Value())
		}
	case "boolean":
		switch val := v.(type) {
		case fptypes.Boolean:
			return val, nil
		case fptypes.String:
			s := strings.ToLower(val.Value())
			if s == "true" || s == "1" {
				return fptypes.NewBoolean(true), nil
			}
			if s == "false" || s == "0" {
				return fptypes.NewBoolean(false), nil
			}
		case fptypes.Integer:
			return fptypes.NewBoolean(val.Value() != 0), nil
		}
	case "quantity":
		if q, ok := v.(fptypes.Quantity); ok {
			return q, nil
		}
	case "datetime":
		if dt, ok := v.(fptypes.DateTime); ok {
			return dt, nil
		}
		if s, ok := v.(fptypes.String); ok {
			dt, err := cqltypes.NewDateTime(s.Value())
			if err != nil {
				return nil, nil // CQL: failed string-to-datetime conversion returns null
			}
			return dt, nil
		}
	case "date":
		if d, ok := v.(fptypes.Date); ok {
			return d, nil
		}
		if s, ok := v.(fptypes.String); ok {
			return fptypes.NewDate(s.Value())
		}
	case "time":
		if t, ok := v.(fptypes.Time); ok {
			return t, nil
		}
		if s, ok := v.(fptypes.String); ok {
			str := strings.TrimPrefix(s.Value(), "T")
			// Strip timezone offset for parsing
			if idx := strings.LastIndexAny(str, "+-"); idx > 0 && strings.Contains(str[idx:], ":") {
				str = str[:idx]
			}
			return cqltypes.NewTime(str)
		}
	}
	return nil, fmt.Errorf("cannot convert %s to %s", v.Type(), typeName)
}

// uncertainEquality answers `=` where one side is a value the engine could not
// pin down. It reports handled=false when neither side is an uncertainty, leaving
// the ordinary comparison to run.
//
// The question an uncertainty makes answerable is narrower than equality usually
// is. `U = 24` where U is somewhere in [7, 18] has an answer — no, 24 is not one
// of the possibilities — and the conformance corpus states it
// (DateTimeDurationBetweenMonthUncertain5 expects false). `U = 10` does not,
// because it might be 10, and answering false there is how
// `where duration in days of E.period = 1` came to silently match nothing.
//
// So: knowable where the possibilities cannot coincide, unknown where they can.
//
// This is the CQL operator, not the Go Equal method. An uncertainty's Equal
// reports true against an interval with the same bounds, because that is one
// value spelled two ways and the conformance harness compares the corpus's
// `Interval[7, 18]` that way. The operator declines, which is what the corpus
// records the reference implementation doing: "currently Equivalent() results in
// null from comparing with an Interval".
func uncertainEquality(left, right fptypes.Value) (fptypes.Value, bool) {
	if !isUncertainty(left) && !isUncertainty(right) {
		return nil, false
	}
	uncertain, other := left, right
	if !isUncertainty(left) {
		uncertain, other = right, left
	}
	lo, hi, ok := rangeOf(uncertain)
	if !ok {
		return nil, false
	}

	// Against another range, including a second uncertainty: they can coincide
	// wherever they overlap.
	if otherLo, otherHi, isRange := rangeOf(other); isRange {
		if rangesOverlap(lo, hi, otherLo, otherHi) {
			return nil, true
		}
		return fptypes.NewBoolean(false), true
	}

	// Against a single value: it is a possibility iff it falls within the bounds,
	// which are themselves possibilities.
	within, ok := valueWithin(other, lo, hi)
	if !ok {
		return nil, true
	}
	if within {
		return nil, true
	}
	return fptypes.NewBoolean(false), true
}

// rangeOf reads the bounds of a value that stands for a range of possibilities.
func rangeOf(v fptypes.Value) (low, high fptypes.Value, ok bool) {
	r, isRange := asRange(v)
	if !isRange || r.Low == nil || r.High == nil {
		return nil, nil, false
	}
	return r.Low, r.High, true
}

// valueWithin reports whether a value falls inside a closed range. It reports
// ok=false when the comparison cannot be made, which is itself unknown rather
// than outside.
func valueWithin(v, low, high fptypes.Value) (within, ok bool) {
	lowC, lowOk := low.(fptypes.Comparable)
	highC, highOk := high.(fptypes.Comparable)
	if !lowOk || !highOk {
		return false, false
	}
	lowCmp, lowErr := lowC.Compare(v)
	highCmp, highErr := highC.Compare(v)
	if lowErr != nil || highErr != nil {
		return false, false
	}
	return lowCmp <= 0 && highCmp >= 0, true
}

// rangesOverlap reports whether two closed ranges share at least one value. An
// uncomparable bound is treated as overlapping: not knowing they are apart is
// not knowing they are equal either.
func rangesOverlap(lowA, highA, lowB, highB fptypes.Value) bool {
	// They are apart when one ends before the other begins.
	if before, ok := strictlyBefore(highA, lowB); ok && before {
		return false
	}
	if before, ok := strictlyBefore(highB, lowA); ok && before {
		return false
	}
	return true
}

// strictlyBefore reports whether a sorts before b, and whether the comparison
// could be made at all.
func strictlyBefore(a, b fptypes.Value) (before, ok bool) {
	ac, ok := a.(fptypes.Comparable)
	if !ok {
		return false, false
	}
	cmp, err := ac.Compare(b)
	if err != nil {
		return false, false
	}
	return cmp < 0, true
}

// evaluationFrame is the offset of the evaluation request, which CQL gives a
// DateTime that states none: the one the literals are given, as a location.
func (e *Evaluator) evaluationFrame() *time.Location {
	_, seconds := e.ctx.EvaluationTimestamp.Zone()
	return time.FixedZone("", seconds)
}

// evalAge evaluates AgeIn<Unit>(), AgeIn<Unit>At(asOf), CalculateAgeIn<Unit>(birthDate)
// and CalculateAgeIn<Unit>At(birthDate, asOf), in the seven units. The age is
// the duration in the unit from the birth date to the reference (funcs.CalculateAgeIn).
//
// With no asOf the reference is the evaluation's own Today() or Now(), never the
// machine's clock, and which of the two is the overload the Java translator
// picks (plan 017). AgeIn…() reads the Patient's birthDate as a Date against
// Today() for years and months, and as ToDateTime(birthDate) against Now() for
// every finer unit. CalculateAgeIn…(x) is a Date against Today() where the Date
// overload of the unit exists, and a DateTime against Now() otherwise.
func (e *Evaluator) evalAge(name string, operands []ast.Expression) (fptypes.Value, error) {
	calculate := strings.HasPrefix(name, "calculate")
	// The unit is the word the operator's name ends in, as the duration spells it.
	unit := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(name, "calculate"), "agein"), "at")

	var birthDate fptypes.Value
	rest := operands
	if calculate {
		if len(operands) == 0 {
			return nil, nil
		}
		var err error
		if birthDate, err = e.Eval(operands[0]); err != nil {
			return nil, err
		}
		rest = operands[1:]
	} else {
		birthDate = e.getPatientBirthDate()
	}

	var asOf fptypes.Value
	switch {
	case len(rest) > 0:
		var err error
		if asOf, err = e.Eval(rest[0]); err != nil {
			return nil, err
		}
	case birthDate == nil:
		return nil, nil
	default:
		_, isDate := birthDate.(fptypes.Date)
		if isDate && (unit == "years" || unit == "months" || calculate && !funcs.AgeNeedsDateTime(unit)) {
			var err error
			if asOf, err = funcs.TodayAt(e.ctx.EvaluationTimestamp); err != nil {
				return nil, err
			}
		} else {
			asOf = e.evaluationNow()
		}
	}
	return funcs.CalculateAgeIn(unit, birthDate, asOf, e.evaluationFrame())
}

// openNull reports a bound that is null and open, which is unknown.
func openNull(i cqltypes.Interval) bool {
	return i.Low == nil && !i.LowClosed || i.High == nil && !i.HighClosed
}
