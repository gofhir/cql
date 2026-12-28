// Package eval implements the CQL expression evaluator.
package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	fptypes "github.com/gofhir/fhirpath/types"

	"github.com/gofhir/cql/ast"
	"github.com/gofhir/cql/funcs"
	"github.com/gofhir/cql/model"
	"github.com/gofhir/cql/sema"
	cqltypes "github.com/gofhir/cql/types"
)

// RetrieveRequest describes what a CQL retrieve is asking for.
//
// It is a struct rather than a parameter list so that what a retrieve knows can
// grow without breaking every implementation again: Subject and Limit are both
// things the engine had and could not pass on.
type RetrieveRequest struct {
	// ResourceType is the type named in the retrieve, e.g. "Condition".
	ResourceType string

	// CodePath is the element the codes filter against. When the retrieve does
	// not name one, it comes from the model's primary code path — "code" for
	// Condition, "type" for Encounter, "vaccineCode" for Immunization.
	CodePath string

	// CodeComparator is the operator the retrieve used, e.g. "in".
	CodeComparator string

	// Codes is the value set URL, or the code values, to filter by. Nil when
	// the retrieve is unfiltered.
	Codes interface{}

	// DatePath is the element DateRange applies to — "period" for an Encounter,
	// "onset" for a Condition. A provider maps it to whatever its store
	// searches by; the engine does not navigate it.
	//
	// DateRange without it is an interval with nothing to compare against, and
	// that is what a provider used to receive: the AST carried the path and the
	// request had no field to put it in.
	DatePath string

	// DateRange narrows the retrieve to a period, when the query pushed one
	// down. It is the interval the query named, already evaluated — widened, when
	// the query compared at a precision: at the day a row is in the interval when
	// its day is, which can be up to a unit and the span of the offsets before
	// the interval's first instant, so each bound is moved out by at least that.
	// How far exactly depends on the precision and on how finely the bound is
	// written. Treat it as the least a search must cover, not as an exact filter
	// or a key; DatePrecision says when it was widened.
	//
	// A pushed-down range is a request, not a promise about what comes back.
	// A row counts if its element overlaps the range: `during` and `overlaps`
	// ask for no more, and `start of E.period during X` asks only that the
	// period start in it. A search by containment would drop rows.
	//
	// The query's where clause is still applied to whatever the provider
	// returns, so ignoring this costs work and nothing else — and returning
	// more than it asks for, which a FHIR date search does when it answers with
	// an overlap, is equally safe.
	DateRange interface{}

	// DatePrecision is the precision the query compared DateRange at — "day"
	// for `during day of` — or empty when it compared the instants. A provider
	// that can search at a precision itself may use it instead of the widened
	// range; one that cannot needs nothing from it.
	DatePrecision string

	// IDs restricts the retrieve to specific resource ids, as the FHIR _id
	// search parameter does. It is set when the engine is resolving a
	// reference rather than evaluating a retrieve expression, and is nil
	// otherwise. Unlike the context fields, a provider that ignores this one
	// costs nothing but work: the engine checks the ids of what comes back.
	IDs []string

	// Context names the CQL context in force, e.g. "Patient", and ContextID the
	// subject's identifier. ContextSearchParam is the model's search parameter
	// relating this resource type to that context — "subject" for Observation,
	// "patient" for Condition.
	//
	// Honoring these is the provider's job, and it is not optional: CQL scopes
	// a retrieve to the context in force, so a provider that ignores them
	// returns other patients' data and every measure built on it is wrong. The
	// engine cannot do it instead — the model names a search parameter, and
	// Condition has no element called patient.
	//
	// ContextRelation says which of four situations produced these fields, so
	// that the three without a search parameter stay distinguishable. An empty
	// ContextSearchParam used to mean all three at once, and a provider reading
	// only that field returned every patient's data in two of them:
	//
	//	self         the retrieve asks for the context type itself. Scope by
	//	             resource id; ContextSearchParam is "_id" so that a provider
	//	             reading only that field does the right thing anyway.
	//	searchParam  ContextSearchParam names the parameter to filter on.
	//	expression   the model relates this type by a FHIRPath fragment, in
	//	             ContextExpression, not by a search parameter. It still must
	//	             be scoped — by a compartment definition, or however the
	//	             provider can — but the engine has no query to describe.
	//	none         no relation is declared. Do not scope: Medication and
	//	             ValueSet belong to no patient.
	//
	// ContextRelation is empty when no context is in force, which is the
	// population-level run.
	Context            string
	ContextID          string
	ContextSearchParam string
	ContextRelation    model.ContextRelationKind
	ContextExpression  string

	// Limit is the most resources the caller will accept, from
	// WithMaxRetrieveSize. Zero means unbounded. A provider that can bound the
	// query should; the engine refuses the result if more come back, which
	// costs the provider the work of producing them.
	Limit int
}

// DataProvider retrieves FHIR resources for CQL retrieve expressions.
type DataProvider interface {
	Retrieve(ctx context.Context, req RetrieveRequest) ([]json.RawMessage, error)
}

// LibraryLoader resolves included libraries by name and version on demand.
type LibraryLoader interface {
	LoadLibrary(ctx context.Context, name, version string) (*ast.Library, error)
}

// TerminologyProvider checks code membership in value sets.
type TerminologyProvider interface {
	InValueSet(ctx context.Context, code, system, valueSetURL string) (bool, error)
}

// Sentinel errors for the bounds an evaluation is held to. They are values so a
// caller can tell a resource limit from an ordinary evaluation error with
// errors.Is; the engine maps both to ErrTooCostly.
var (
	// ErrMaxDepthExceeded reports that an expression nested past MaxDepth.
	ErrMaxDepthExceeded = errors.New("maximum expression depth exceeded")
	// ErrMaxRetrieveSizeExceeded reports that a retrieve returned more
	// resources than MaxRetrieveSize allows.
	ErrMaxRetrieveSizeExceeded = errors.New("maximum retrieve size exceeded")
	// ErrMaxExpandSizeExceeded reports that an expand would produce more
	// elements than MaxExpandSize allows. It is funcs.ErrExpandTooLarge, so
	// the error the expansion returns is this one.
	ErrMaxExpandSizeExceeded = funcs.ErrExpandTooLarge
	// ErrContextSubjectUnusable reports that a context resource was supplied
	// but no subject id could be read from it. Evaluating on regardless would
	// send an unscoped retrieve, which is indistinguishable from a deliberate
	// population-level run and returns every subject's data.
	ErrContextSubjectUnusable = errors.New("context resource has no usable subject id")
)

// Context holds the evaluation state for a CQL evaluation.
// conversionKey names one resolved conversion: which function of which library,
// applied to which type of value.
//
// The library is the library itself and not the name it was reached by. Two
// libraries in one evaluation can each include a different library under the
// same alias — FHIRHelpers is the one everybody aliases — and keying on the
// name let whichever converted first decide the function body the other ran.
type conversionKey struct {
	library  *ast.Library
	function string
	argType  string
}

type Context struct {
	// Go context for cancellation/timeout
	GoCtx context.Context

	// The CQL library being evaluated
	Library *ast.Library

	// Current context (e.g. "Patient") — the focus resource
	ContextValue json.RawMessage

	// Resolved expression definitions (name → result)
	Definitions map[string]fptypes.Value

	// Parameters passed to the evaluation
	Parameters map[string]fptypes.Value

	// Resolved code systems and value sets
	CodeSystems map[string]*cqltypes.Code
	ValueSets   map[string]string // name → URL

	// Aliases from query sources
	Aliases map[string]fptypes.Value

	// Let bindings from queries
	LetBindings map[string]fptypes.Value

	// $this, $index, $total for iteration
	This  fptypes.Value
	Index int
	Total fptypes.Value

	// StatementContext is the CQL context the statement being evaluated declared.
	// A library may switch context part-way — `context Patient` for some
	// definitions and `context Unfiltered` for others — so this follows the
	// statement rather than the library's first declaration.
	StatementContext string

	// InSortKey marks a scope in which a sort key is being evaluated against a
	// result element, which is This. An unqualified identifier then names a
	// column of that element, and one that names no column is null rather than
	// an error — an optional FHIR element is absent from some resources and
	// present on others, and a sort must not fail on the ones that lack it.
	// Whether the key is a typo is decided once against the whole result set,
	// by sortKeyIsTypo, rather than per element.
	//
	// It is a flag rather than the element itself because the element can
	// legitimately be null, and it is deliberately not carried over by
	// ChildScope: it governs the key expression, not a nested query inside one.
	InSortKey bool

	// EvaluationTimestamp is the instant the evaluation request was made, and is
	// what Now, TimeOfDay and Today answer with.
	//
	// CQL requires them to be consistent throughout one evaluation — they name
	// the request's timestamp, not the clock's current reading — so reading the
	// clock per call is a conformance bug, not just a reproducibility one:
	// `Now() = Now()` came out false about once in every 1,700 evaluations.
	// Freezing it also makes a measure repeatable, which is what lets the same
	// data be re-run and give the same answer.
	EvaluationTimestamp time.Time

	// MaxDepth bounds how deeply Eval may nest before giving up, and
	// MaxRetrieveSize how many resources a single retrieve may return. Zero
	// means unbounded for either.
	MaxDepth        int
	MaxRetrieveSize int
	// MaxExpandSize bounds how many elements an expand may produce, all the
	// intervals of one expand together. Zero means unbounded.
	MaxExpandSize int

	// depth counts the Eval calls currently on the stack. It is a pointer so
	// that every scope of one evaluation shares the same counter: ChildScope
	// hands out new contexts, but the recursion they measure is the same.
	depth *int

	// evalTicks counts Eval calls since the last cancellation check.
	evalTicks *int

	// funcRegistries memoizes each library's name → overloads map, keyed by the
	// library itself. Rebuilding it is what NewEvaluator used to do on every
	// user function call.
	funcRegistries map[*ast.Library]map[string][]*ast.FunctionDef

	// includedRegistries memoizes the alias → name → overloads map for the
	// includes of each library. Keyed by library because a library's aliases are
	// fixed by its own include list, so every scope of one library shares them.
	includedRegistries map[*ast.Library]map[string]map[string][]*ast.FunctionDef

	// libraryScopes memoizes the scope built for each included library, keyed by
	// the library itself. It serves two purposes: a definition of an included
	// library is evaluated once per evaluation rather than once per reference —
	// three mentions of H.Obs must not issue three retrieves — and the six maps
	// a library scope carries are built once rather than on every call into it.
	libraryScopes map[*ast.Library]*Context

	// External providers
	DataProvider        DataProvider
	TerminologyProvider TerminologyProvider
	QuantityConverter   QuantityConverter

	// TraceListener receives events during evaluation (optional, nil = no tracing).
	TraceListener TraceListener

	// ModelInfo provides FHIR type metadata for choice type resolution.
	ModelInfo model.ModelInfo

	// conversionOverloads remembers which overload of a conversion function
	// takes which argument type, for the length of one evaluation. See
	// conversionOverload.
	conversionOverloads map[conversionKey]*ast.FunctionDef

	// Plan is what the semantic phase decided about the library being
	// evaluated: which expressions have to be converted before the context
	// around them can use them.
	//
	// It is consulted per node, so a plan belonging to a different library
	// simply never matches and the evaluator falls back to deciding for itself
	// — which is what happens inside an included library, whose AST the phase
	// is not given.
	Plan *sema.Result

	// Context type and resource type for multi-context support
	contextType         ContextType
	contextResourceType string

	// Cached parsed context value (avoids repeated JSON unmarshal)
	cachedSubjectID  string
	cachedSubjectOK  bool  // true once cachedSubjectID has been computed
	cachedSubjectErr error // why there is no id, when there is none
	cachedObject     *fptypes.ObjectValue

	// IncludedLibraries maps alias → compiled included library. Aliases are
	// local to the library that wrote them, so this map is rebuilt per library
	// scope rather than inherited.
	IncludedLibraries map[string]*ast.Library

	// LoadedLibraries indexes every library compiled for this evaluation by
	// name and by name/version. Unlike aliases these are global and unambiguous,
	// which is what lets a library's own include list be resolved against the
	// set already loaded.
	LoadedLibraries map[string]*ast.Library

	// Plans is what the semantic phase decided about each library, keyed by the
	// library, so that code running inside an included library is judged by its
	// own plan rather than by the caller's.
	//
	// A plan is keyed by AST node, and an included library's nodes are not in the
	// caller's plan — so every decision the phase makes was reaching only the
	// library being evaluated. Conversions survived that because coerceToSystem
	// asks the model at evaluation and needs no plan; a narrowing has no such
	// fallback, and a comparison over a choice element inside an included library
	// failed where the same expression in the evaluated library answered.
	//
	// resolveIncludesInto already compiled each library and had its plan in hand.
	//
	// It covers the libraries the engine compiles: those a LibraryResolver hands
	// over as source, and the built-in FHIRHelpers. A LibraryLoader hands over an
	// *ast.Library instead — the path for input that has already been through a
	// front end, ELM among them — so there is no source to check and no plan to
	// register, and code inside such a library keeps the behavior described
	// above. That is a property of the interface rather than an omission here.
	Plans map[*ast.Library]*sema.Result

	// LibraryLoader resolves included libraries lazily on demand (optional).
	LibraryLoader LibraryLoader
	// loadingLibs tracks libraries currently being loaded to detect circular deps.
	loadingLibs map[string]bool

	// Parent context (for nested scopes)
	parent *Context

	// definitionOnly marks a scope definitionScope made: nothing but the top
	// of the chain is above it, so a definition read from it evaluates in it.
	definitionOnly bool
}

// NewContext creates a root evaluation context.
func NewContext(goCtx context.Context, lib *ast.Library) *Context {
	if goCtx == nil {
		goCtx = context.Background()
	}
	c := &Context{
		GoCtx:               goCtx,
		Library:             lib,
		EvaluationTimestamp: time.Now(),
		// The expansion limit starts on, unlike the other two: expand had a
		// guard of its own before the limit existed, and a Context built
		// without the Engine should not lose it. The Engine sets its own.
		MaxExpandSize:       funcs.DefaultMaxExpandSize,
		depth:               new(int),
		evalTicks:           new(int),
		libraryScopes:       make(map[*ast.Library]*Context),
		funcRegistries:      make(map[*ast.Library]map[string][]*ast.FunctionDef),
		includedRegistries:  make(map[*ast.Library]map[string]map[string][]*ast.FunctionDef),
		Definitions:         make(map[string]fptypes.Value),
		Parameters:          make(map[string]fptypes.Value),
		CodeSystems:         make(map[string]*cqltypes.Code),
		ValueSets:           make(map[string]string),
		Aliases:             make(map[string]fptypes.Value),
		LetBindings:         make(map[string]fptypes.Value),
		IncludedLibraries:   make(map[string]*ast.Library),
		LoadedLibraries:     make(map[string]*ast.Library),
		Plans:               make(map[*ast.Library]*sema.Result),
		conversionOverloads: make(map[conversionKey]*ast.FunctionDef),
	}
	c.loadDeclarations(lib)
	return c
}

// codeSystemOf is the URL and the version of a declared code system, which a
// code declared from it carries, as the Java engine 3.26.0 and 5.4.0 answer it (plan
// 004: `"A".version` is the code system's); nil for a name no code system
// declares.
func (c *Context) codeSystemOf(name string) (system, version *string) {
	if cs, ok := c.CodeSystems[name]; ok {
		return cs.System, cs.Version
	}
	return nil, nil
}

// loadDeclarations populates the terminology a library declares. It is separate
// from NewContext because an included library's own code has to run against its
// own declarations, not the including library's.
func (c *Context) loadDeclarations(lib *ast.Library) {
	if lib == nil {
		return
	}
	for _, cs := range lib.CodeSystems {
		c.CodeSystems[cs.Name] = &cqltypes.Code{System: cqltypes.Str(cs.ID), Version: cs.Version}
	}
	for _, vs := range lib.ValueSets {
		c.ValueSets[vs.Name] = vs.ID
	}
	// Declared codes and concepts are values, so they belong with the other
	// definitions: `code "SBP": '8480-6' from "LOINC"` makes "SBP" a Code.
	// Without this they resolved to nothing, and the identifier fallback
	// answered with the name as a String — so `O.code ~ "SBP"` compared a
	// Code against the text "SBP" and was quietly always false.
	for _, cd := range lib.Codes {
		system, version := c.codeSystemOf(cd.System)
		if system == nil && cd.System != "" {
			system = cqltypes.Str(cd.System)
		}
		c.Definitions[cd.Name] = cqltypes.NewCode(system, cqltypes.Str(cd.ID), cd.Display, version)
	}
	for _, cd := range lib.Concepts {
		codes := make([]cqltypes.Code, 0, len(cd.Codes))
		for _, name := range cd.Codes {
			if v, ok := c.Definitions[name].(cqltypes.Code); ok {
				codes = append(codes, v)
			}
		}
		c.Definitions[cd.Name] = cqltypes.NewConcept(codes, cd.Display)
	}
}

// functionRegistry returns a library's name → overloads map, building it once.
func (c *Context) functionRegistry(lib *ast.Library) map[string][]*ast.FunctionDef {
	if lib == nil {
		return map[string][]*ast.FunctionDef{}
	}
	if c.funcRegistries != nil {
		if reg, ok := c.funcRegistries[lib]; ok {
			return reg
		}
	}
	reg := make(map[string][]*ast.FunctionDef, len(lib.Functions))
	for _, f := range lib.Functions {
		reg[f.Name] = append(reg[f.Name], f)
	}
	if c.funcRegistries != nil {
		c.funcRegistries[lib] = reg
	}
	return reg
}

// includedFunctionRegistry returns the alias → name → overloads map for this
// scope's includes, building it once per library.
//
// The result is mutable on purpose: ensureLibraryLoaded adds an alias to it when
// a library is resolved on demand, and every scope of that library should see
// the library it just loaded.
func (c *Context) includedFunctionRegistry() map[string]map[string][]*ast.FunctionDef {
	if c.includedRegistries != nil && c.Library != nil {
		if reg, ok := c.includedRegistries[c.Library]; ok {
			return reg
		}
	}
	reg := make(map[string]map[string][]*ast.FunctionDef, len(c.IncludedLibraries))
	for alias, lib := range c.IncludedLibraries {
		if lib == nil {
			continue
		}
		reg[alias] = c.functionRegistry(lib)
	}
	if c.includedRegistries != nil && c.Library != nil {
		c.includedRegistries[c.Library] = reg
	}
	return reg
}

// hasInclude reports whether the library declares an include under this alias.
func (c *Context) hasInclude(alias string) bool {
	if c.Library == nil {
		return false
	}
	for _, inc := range c.Library.Includes {
		name := inc.Alias
		if name == "" {
			name = inc.Name
		}
		if name == alias {
			return true
		}
	}
	return false
}

// includesOf builds the alias→library map for a library's own includes,
// resolving each against the libraries already loaded in this evaluation.
//
// An alias means whatever the library that wrote it says it means, so this
// cannot be inherited from the caller: two libraries commonly pick the same
// short alias for different targets.
func (c *Context) includesOf(lib *ast.Library) map[string]*ast.Library {
	if lib == nil {
		return make(map[string]*ast.Library)
	}
	out := make(map[string]*ast.Library, len(lib.Includes))
	known := c.loadedByName()
	for _, inc := range lib.Includes {
		alias := inc.Alias
		if alias == "" {
			alias = inc.Name
		}
		if target, ok := known[inc.Name+"/"+inc.Version]; ok {
			out[alias] = target
		} else if target, ok := known[inc.Name]; ok {
			out[alias] = target
		}
	}
	return out
}

// loadedByName indexes every library loaded in this evaluation under its own
// declared name, and under name/version when it declares one. Aliases are local
// to whoever wrote them; the library's name is not.
func (c *Context) loadedByName() map[string]*ast.Library {
	if c.LoadedLibraries != nil {
		return c.LoadedLibraries
	}
	return make(map[string]*ast.Library)
}

// RegisterLoadedLibrary indexes a compiled library under its declared name, so
// that any library including it can find it whatever alias it chose.
func (c *Context) RegisterLoadedLibrary(name, version string, lib *ast.Library) {
	if lib == nil || c.LoadedLibraries == nil {
		return
	}
	if _, seen := c.LoadedLibraries[name]; !seen {
		c.LoadedLibraries[name] = lib
	}
	if version != "" {
		c.LoadedLibraries[name+"/"+version] = lib
	}
}

// RegisterPlan records what the semantic phase decided about one library, so
// that code running inside it is judged by its own plan.
func (c *Context) RegisterPlan(lib *ast.Library, plan *sema.Result) {
	if lib == nil || plan == nil || c.Plans == nil {
		return
	}
	if _, already := c.Plans[lib]; !already {
		c.Plans[lib] = plan
	}
}

// LibraryScope builds the scope an included library's own code runs in: its
// functions, its definitions and its terminology rather than the including
// library's. The definition cache and terminology tables are fresh, because two
// libraries may name a define alike and those maps are otherwise shared by every
// scope of one evaluation.
func (c *Context) LibraryScope(lib *ast.Library) *Context {
	scope := c.ChildScope()
	scope.Library = lib
	// The callee is judged by its own plan. Where none was registered — a Context
	// built by hand, or a library reached some other way — the caller's is left
	// in place: it will simply not recognize the callee's nodes, which is the
	// behavior this replaces rather than a new failure.
	if plan, ok := c.Plans[lib]; ok {
		scope.Plan = plan
	}
	scope.Definitions = make(map[string]fptypes.Value)
	scope.CodeSystems = make(map[string]*cqltypes.Code)
	scope.ValueSets = make(map[string]string)
	// Parameters are per-library in CQL, so the callee must not read a value the
	// caller was given — nor write its own defaults back into the caller's map.
	scope.Parameters = make(map[string]fptypes.Value)
	// Includes are per-library too, and this is the one that bites: aliases are
	// short and collide. With the caller's map in place, a callee's `C.Answer`
	// resolved against whatever the *caller* had called C.
	scope.IncludedLibraries = c.includesOf(lib)
	// No parent: the callee must not see the caller's aliases or definitions.
	// Crossing that line is what would let an included library resolve a name it
	// never declared, which is worse than failing to find one.
	scope.parent = nil
	scope.loadDeclarations(lib)
	return scope
}

// ChildScope creates a nested scope inheriting parent lookups.
func (c *Context) ChildScope() *Context {
	return &Context{
		GoCtx:               c.GoCtx,
		Library:             c.Library,
		ContextValue:        c.ContextValue,
		Definitions:         c.Definitions,
		Parameters:          c.Parameters,
		CodeSystems:         c.CodeSystems,
		ValueSets:           c.ValueSets,
		Aliases:             make(map[string]fptypes.Value),
		LetBindings:         make(map[string]fptypes.Value),
		MaxDepth:            c.MaxDepth,
		MaxRetrieveSize:     c.MaxRetrieveSize,
		MaxExpandSize:       c.MaxExpandSize,
		EvaluationTimestamp: c.EvaluationTimestamp,
		StatementContext:    c.StatementContext,
		depth:               c.depth,
		evalTicks:           c.evalTicks,
		libraryScopes:       c.libraryScopes,
		funcRegistries:      c.funcRegistries,
		includedRegistries:  c.includedRegistries,
		DataProvider:        c.DataProvider,
		TerminologyProvider: c.TerminologyProvider,
		QuantityConverter:   c.QuantityConverter,
		TraceListener:       c.TraceListener,
		ModelInfo:           c.ModelInfo,
		Plan:                c.Plan,
		Plans:               c.Plans,
		conversionOverloads: c.conversionOverloads,
		contextType:         c.contextType,
		contextResourceType: c.contextResourceType,
		cachedSubjectID:     c.cachedSubjectID,
		cachedSubjectOK:     c.cachedSubjectOK,
		cachedSubjectErr:    c.cachedSubjectErr,
		cachedObject:        c.cachedObject,
		IncludedLibraries:   c.IncludedLibraries,
		LoadedLibraries:     c.LoadedLibraries,
		LibraryLoader:       c.LibraryLoader,
		loadingLibs:         c.loadingLibs,
		parent:              c,
	}
}

// definitionScope is where a definition of this library and a parameter's
// default evaluate: this scope as it stands — its subject, its providers, its
// limits — with none of the aliases, lets, rows or sort keys of the queries
// and calls it is inside. The top of the chain is one already, and so is a
// scope this made: a definition read from another evaluates where that one
// did, at no cost. Any other gives callScope's fresh scope.
func (c *Context) definitionScope() *Context {
	if c.definitionOnly || (c.parent == nil && !c.InSortKey && c.This == nil) {
		return c
	}
	scope := c.callScope()
	scope.definitionOnly = true
	return scope
}

// callScope is a fresh scope for what is evaluated apart from the queries and
// calls c is inside — a definition, a parameter's default, a function's body:
// a child of c, so that it keeps c's subject and providers, hung from the top
// of c's chain, so that what the top binds still reaches it and nothing bound
// between them does. A child does not take the row or the sort key of the
// scope it is made from, so a child of the top needs nothing more.
func (c *Context) callScope() *Context {
	scope := c.ChildScope()
	if top := c.top(); top != c {
		scope.parent = top
	}
	return scope
}

// top is the scope at the top of the chain c is in.
func (c *Context) top() *Context {
	for c.parent != nil {
		c = c.parent
	}
	return c
}

// resolveLocal looks a name up among the aliases and lets in scope, the
// innermost first.
func (c *Context) resolveLocal(name string) (fptypes.Value, bool) {
	for s := c; s != nil; s = s.parent {
		if v, ok := s.Aliases[name]; ok {
			return v, true
		}
		if v, ok := s.LetBindings[name]; ok {
			return v, true
		}
	}
	return nil, false
}

// boundLocally reports whether name is an alias or a let in scope, which a
// definition of the same name stands behind.
func (c *Context) boundLocally(name string) bool {
	_, ok := c.resolveLocal(name)
	return ok
}

// ResolveIdentifier looks up a name in order: aliases, let bindings, definitions, parameters.
//
// The order holds across the whole chain of scopes: every alias and let in
// scope comes before any definition. The definitions are one map that every
// scope of a library shares, so checking them at each level found a memoized
// definition before the alias of an enclosing query: with B a definition, in
// `(DQuery) B return Sum(({ 3, 4 }) C return B)` the inner B was the
// definition as soon as DQuery had read it, and the outer B never.
//
// Every scope of a chain shares one map of definitions and one of parameters
// — ChildScope hands them down, and LibraryScope starts a chain of its own —
// so the innermost scope's are the chain's.
func (c *Context) ResolveIdentifier(name string) (fptypes.Value, bool) {
	if v, ok := c.resolveLocal(name); ok {
		return v, true
	}
	if v, ok := c.Definitions[name]; ok {
		return v, true
	}
	if v, ok := c.Parameters[name]; ok {
		return v, true
	}
	return nil, false
}

// checkCanceled reports the Go context's error, if any, so that a canceled or
// timed-out evaluation stops where it is rather than running to completion and
// having the caller notice afterwards.
// canceler stops a loop that runs long within one node — a distinct or a set
// operation over a list of intervals compares each with every other, and a
// hundred thousand took more than a minute — by checking the evaluation's
// context every cancelStepInterval steps, where Eval checks it only between
// nodes. A nil canceler never stops: the loops are also run outside an
// evaluation, by tests.
type canceler struct {
	ctx   *Context
	steps int
	err   error
}

// cancelStepInterval is how many steps of such a loop pass between two checks:
// each step can cost a comparison with every value kept, so fewer than Eval's.
const cancelStepInterval = 64

func (c *Context) newCanceler() *canceler { return &canceler{ctx: c} }

// step reports whether the loop may go on, recording why it may not.
func (s *canceler) step() bool {
	if s == nil {
		return true
	}
	if s.err != nil {
		return false
	}
	s.steps++
	if s.steps < cancelStepInterval {
		return true
	}
	s.steps = 0
	s.err = s.ctx.checkCanceled()
	return s.err == nil
}

func (c *Context) checkCanceled() error {
	if c.GoCtx == nil {
		return nil
	}
	select {
	case <-c.GoCtx.Done():
		return fmt.Errorf("evaluation stopped: %w", c.GoCtx.Err())
	default:
		return nil
	}
}

// ResolveValueSetURL looks up a value set name and returns its URL.
func (c *Context) ResolveValueSetURL(name string) (string, bool) {
	if url, ok := c.ValueSets[name]; ok {
		return url, true
	}
	if c.parent != nil {
		return c.parent.ResolveValueSetURL(name)
	}
	return "", false
}

// GetContextObject returns a cached ObjectValue for the context resource.
// This avoids repeated JSON parsing when accessing multiple fields.
func (c *Context) GetContextObject() *fptypes.ObjectValue {
	if c.cachedObject != nil {
		return c.cachedObject
	}
	if len(c.ContextValue) == 0 {
		return nil
	}
	c.cachedObject = fptypes.NewObjectValue([]byte(c.ContextValue))
	return c.cachedObject
}

// contextScoper is the part of a model that knows how a resource type relates
// to a context. It is asked for optionally so a hand-built model still works.
type contextScoper interface {
	ContextRelation(resourceType, contextName string) model.ContextRelation
}

// legacyContextScoper is the narrower question this used to ask. A model that
// answers only this one still gets its search parameters through; it just
// cannot distinguish the three cases that have none.
type legacyContextScoper interface {
	ContextSearchParam(resourceType, contextName string) (string, bool)
}

// applyRetrieveContext fills in the context a retrieve is scoped to.
//
// CQL evaluates a retrieve within the context in force, so `[Condition]` under
// `context Patient` means that patient's conditions and no one else's. The
// engine cannot enforce it: the model relates a type to a context by search
// parameter, and Condition has no element called patient. What it can do is say
// which patient it means, clearly enough that a provider cannot mistake it.
func (c *Context) applyRetrieveContext(req *RetrieveRequest) error {
	contextName := c.StatementContext
	if contextName == "" {
		return nil
	}
	// `context Unfiltered` asks for every subject by definition, so there is no
	// subject to demand and nothing to scope by. Reporting the context anyway
	// would hand a provider a name and an id that it must not filter on, and
	// requiring an id would fail the one run that is meant not to have one.
	if strings.EqualFold(contextName, string(ContextUnfiltered)) {
		return nil
	}
	// No context resource is a population-level run: the caller asked for every
	// subject, and an unscoped retrieve is the right query. A context resource
	// that yields no id produces the same unscoped retrieve without anyone
	// having asked for it, so it stops here instead.
	subject, err := c.subjectID()
	if err != nil {
		return fmt.Errorf("retrieve [%s] in %s context: %w", req.ResourceType, contextName, err)
	}
	if subject == "" {
		return nil
	}
	req.Context = contextName
	req.ContextID = subject

	rel := c.contextRelation(req.ResourceType, contextName)
	req.ContextRelation = rel.Kind
	switch rel.Kind {
	case model.ContextSelf:
		// The retrieve asks for the context type itself, so the scoping element
		// is the resource id. "_id" is a real search parameter, which means a
		// provider that reads nothing but ContextSearchParam still scopes this
		// correctly instead of returning every patient.
		req.ContextSearchParam = "_id"
	case model.ContextBySearchParam:
		req.ContextSearchParam = rel.SearchParam
	case model.ContextByExpression:
		// Not a query the engine can describe. Passing the fragment on is worth
		// more than passing nothing: the provider can recognize it, or fall
		// back to a compartment definition, and at least knows that scoping is
		// required here.
		req.ContextExpression = rel.Expression
	case model.ContextUnrelated, model.ContextRelationUnknown:
	}
	return nil
}

// contextRelation asks the model how a type reaches the context, accepting
// either the full answer or the search-parameter-only one.
//
// A model that answers neither leaves the question open, and the answer is
// "unknown" rather than "unrelated": those two lead a provider to opposite
// decisions, and only one of them is a guess this can make.
func (c *Context) contextRelation(resourceType, contextName string) model.ContextRelation {
	if scoper, ok := c.ModelInfo.(contextScoper); ok {
		return scoper.ContextRelation(resourceType, contextName)
	}
	if scoper, ok := c.ModelInfo.(legacyContextScoper); ok {
		if param, found := scoper.ContextSearchParam(resourceType, contextName); found {
			return model.ContextRelation{Kind: model.ContextBySearchParam, SearchParam: param}
		}
		// The narrower question cannot separate self, expression and none: all
		// three answer false here.
	}
	return model.ContextRelation{Kind: model.ContextRelationUnknown}
}
