package cql

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	fptypes "github.com/gofhir/fhirpath/types"

	"github.com/gofhir/cql/compiler"
	"github.com/gofhir/cql/elm"
	"github.com/gofhir/cql/eval"
	"github.com/gofhir/cql/types"
)

// Plan 039 (docs/plans/039-numeric-null-end-of-type.md): a closed null bound is
// the minimum or the maximum of its point type.
//
// CQL 1.5.3, https://cql.hl7.org/N1A/:
//   - Appendix B, Start (09-b-cqlreference.html#start): "If the low boundary of
//     the interval is closed and the low value of the interval is not null, this
//     operator returns the low value of the interval. Otherwise, the result is
//     the minimum value of the point type of the interval." End is symmetric.
//   - ELM, Interval (04-logicalspecification.html#interval): "If the low bound
//     of the interval is null and closed, the interval is interpreted to start at
//     the minimum value of the point type, and computations involving the low
//     boundary will be performed with that value." An open null is unknown.
//   - Appendix B, Maximum: Integer 2^31-1, Long 2^63-1, Decimal
//     99999999999999999999.99999999; Quantity, "the maximum representable
//     decimal value with a default unit (1)".

// closedNullRow is an expression and the answer the text gives it: the text of
// the result, "null", or "error" for any evaluation error.
type closedNullRow struct{ expr, want string }

// closedNullAnswers evaluates each expression as a definition of one library,
// after preamble, so that one that fails does not stop the others. The library
// goes through the semantic phase, which types the nulls.
func closedNullAnswers(t *testing.T, engine *Engine, preamble string, exprs []string) []string {
	t.Helper()
	answers := make([]string, 0, len(exprs))
	for part := range slices.Chunk(exprs, 400) { // a library has a maximum length
		var src strings.Builder
		src.WriteString("library P version '1.0'\n" + preamble)
		for i, expr := range part {
			src.WriteString("define X" + strconv.Itoa(i) + ": " + expr + "\n")
		}
		parsed, err := engine.Parse(src.String())
		var evalCtx *eval.Context
		if err == nil {
			evalCtx, err = engine.newEvalContext(context.Background(), 0, parsed.lib, parsed.plan, nil, nil, nil)
		}
		if err != nil {
			// One definition the library does not compile with: ask them one by one.
			if len(part) == 1 {
				answers = append(answers, "error")
				continue
			}
			for _, expr := range part {
				answers = append(answers, closedNullAnswers(t, engine, preamble, []string{expr})...)
			}
			continue
		}
		evaluator := eval.NewEvaluator(evalCtx)
		for i := range part {
			v, err := evaluator.EvaluateExpression("X" + strconv.Itoa(i))
			if err != nil {
				answers = append(answers, "error")
				continue
			}
			answers = append(answers, answerText(v))
		}
	}
	return answers
}

func expectClosedNull(t *testing.T, preamble string, rows []closedNullRow) {
	t.Helper()
	exprs := make([]string, len(rows))
	for i, r := range rows {
		exprs[i] = r.expr
	}
	for i, got := range closedNullAnswers(t, NewEngine(), preamble, exprs) {
		if got != rows[i].want {
			t.Errorf("%s = %s, want %s", rows[i].expr, got, rows[i].want)
		}
	}
}

// closedNullType is a point type: two values a < b, the predecessor of a, the
// successor of b, the minimum, the maximum, and for a numeric type its step.
type closedNullType struct{ name, a, b, pred, succ, min, max, step string }

var closedNullTypes = []closedNullType{
	{"Integer", "1", "5", "0", "6", "-2147483648", "2147483647", "1"},
	{"Long", "1L", "5L", "0L", "6L", "minimum Long", "9223372036854775807L", "1L"},
	{
		"Decimal", "1.0", "5.0", "0.99999999", "5.00000001",
		"-99999999999999999999.99999999", "99999999999999999999.99999999", "0.00000001",
	},
	{
		"Quantity", "1 '1'", "5 '1'", "0.99999999 '1'", "5.00000001 '1'",
		"-99999999999999999999.99999999 '1'", "99999999999999999999.99999999 '1'", "0.00000001 '1'",
	},
	{"Date", "@2020-01-01", "@2020-01-05", "@2019-12-31", "@2020-01-06", "@0001-01-01", "@9999-12-31", ""},
	// The extremes of a DateTime are stated at UTC.
	{
		"DateTime", "@2020-01-01T00:00:00.000Z", "@2020-01-05T00:00:00.000Z", "@2019-12-31T23:59:59.999Z",
		"@2020-01-05T00:00:00.001Z", "@0001-01-01T00:00:00.000Z", "@9999-12-31T23:59:59.999Z", "",
	},
	{"Time", "@T01:00:00.000", "@T05:00:00.000", "@T00:59:59.999", "@T05:00:00.001", "@T00:00:00.000", "@T23:59:59.999", ""},
}

// closedNullOperators are asked of K = [a, b], H = [a, null] and L = [null, b],
// and of H and L written with the maximum and the minimum: the answer is one.
// {a}, {b}, {p} (the predecessor of a), {s} (the successor of b), {min} and
// {max} are the values of the type.
var closedNullOperators = []closedNullRow{
	{"start of {L} = {min}", "true"},
	{"end of {H} = {max}", "true"},
	{"start of {H} = {a}", "true"},
	{"end of {L} = {b}", "true"},
	{"point from Interval[{max}, {null}] = {max}", "true"},
	{"point from Interval[{nullLow}, {min}] = {min}", "true"},
	// Before, After and Meets read Start and End.
	{"{K} before {H}", "false"},
	{"{H} before {K}", "false"},
	{"{H} after Interval[{min}, {p}]", "true"},
	{"{L} before Interval[{s}, {max}]", "true"},
	{"{L} same or before Interval[{b}, {max}]", "true"},
	{"{H} same or after Interval[{min}, {a}]", "true"},
	{"{H} same as Interval[{a}, {max}]", "true"},
	{"{L} meets before Interval[{s}, {max}]", "true"},
	{"Interval[{s}, {max}] meets after {L}", "true"},
	{"Interval[{min}, {p}] meets {H}", "true"},
	{"{H} meets {K}", "false"},
	// Starts and Ends: the same point at one end, and the other end within.
	{"{K} starts {H}", "true"},
	{"{H} starts {K}", "false"},
	{"Interval[{b}, {b}] starts {H}", "false"},
	{"Interval[{a}, {a}] ends {L}", "false"},
	{"{K} ends {L}", "true"},
	{"{L} ends {K}", "false"},
	// Includes and Properly Includes.
	{"{H} includes {K}", "true"},
	{"{K} includes {H}", "false"},
	{"{L} includes {K}", "true"},
	{"{K} during {L}", "true"},
	{"{H} properly includes {K}", "true"},
	{"{H} properly includes Interval[{a}, {max}]", "false"},
	{"{H} properly includes {max}", "true"},
	{"{H} contains {max}", "true"},
	{"{L} contains {min}", "true"},
	{"Interval[{max}, {null}] properly includes {max}", "false"},
	// Equal and Equivalent.
	{"{H} = Interval[{a}, {max}]", "true"},
	{"{H} ~ Interval[{a}, {max}]", "true"},
	{"{H} != Interval[{a}, {max}]", "false"},
	{"{H} = {K}", "false"},
	// Overlaps.
	{"{H} overlaps {K}", "true"},
	{"{H} overlaps after {K}", "true"},
	{"{H} overlaps before {K}", "false"},
	{"{L} overlaps before {K}", "true"},
	{"{L} overlaps after {K}", "false"},
	// The set operators.
	{"({H} union {K}) = Interval[{a}, {max}]", "true"},
	{"({H} intersect {K}) = {K}", "true"},
	{"({H} except Interval[{b}, {max}]) = Interval[{a}, {b})", "true"},
	{"({K} except {H}) is null", "true"},
	// Timing phrases with a word of the boundary.
	{"{K} starts before start {H}", "false"},
	{"{H} ends after end {K}", "true"},
	{"{K} ends during {H}", "true"},
	{"{H} ends during {K}", "false"},
}

// closedNullNumericOperators: Width is the ending point minus the starting one,
// and Size is that plus the step of the type (Appendix B, Width, Size).
var closedNullNumericOperators = []closedNullRow{
	{"width of {H} = {max} - {a}", "true"},
	{"Width({H}) = {max} - {a}", "true"},
	{"Size({H}) = ({max} - {a}) + {step}", "true"},
}

// closedNullOpenRows: an open null stays unknown.
var closedNullOpenRows = []closedNullRow{
	{"end of Interval[{a}, null)", "null"},
	{"start of Interval(null, {b}]", "null"},
	{"Interval[{a}, null) starts {K}", "null"},
	{"Interval(null, {b}] = Interval[{nullLow}, {b}]", "null"},
}

// spell writes a template for a type, with the closed nulls of H and L left as
// null or written as the maximum and the minimum.
func (p closedNullType) spell(template string, written bool) string {
	high, low := "null", "null"
	if written {
		high, low = p.max, p.min
	}
	return strings.NewReplacer(
		"{K}", "Interval["+p.a+", "+p.b+"]",
		"{H}", "Interval["+p.a+", "+high+"]",
		"{L}", "Interval["+low+", "+p.b+"]",
		"{null}", high, "{nullLow}", low,
		"{a}", p.a, "{b}", p.b, "{p}", p.pred, "{s}", p.succ,
		"{min}", p.min, "{max}", p.max, "{step}", p.step,
	).Replace(template)
}

// TestAClosedNullIsTheEndOfItsTypeByHand holds every operator of every point
// type, at both ends, to the same answer with the null and with the extreme.
func TestAClosedNullIsTheEndOfItsTypeByHand(t *testing.T) {
	for _, p := range closedNullTypes {
		t.Run(p.name, func(t *testing.T) {
			operators := closedNullOperators
			if p.step != "" {
				operators = append(slices.Clone(operators), closedNullNumericOperators...)
			}
			rows := make([]closedNullRow, 0, 2*len(operators)+len(closedNullOpenRows))
			for _, written := range []bool{false, true} {
				for _, r := range operators {
					rows = append(rows, closedNullRow{p.spell(r.expr, written), r.want})
				}
			}
			for _, r := range closedNullOpenRows {
				rows = append(rows, closedNullRow{p.spell(r.expr, false), r.want})
			}
			expectClosedNull(t, "", rows)
		})
	}
}

// TestAClosedNullAnswersOfTheProblem are the rows the plan opens with, which
// were wrong answers and not only missing ones.
func TestAClosedNullAnswersOfTheProblem(t *testing.T) {
	expectClosedNull(t, "", []closedNullRow{
		{"Interval[1, null] starts Interval[1, 5]", "false"},
		{"Interval[1L, null] starts Interval[1L, 5L]", "false"},
		{"Interval[1.0, null] starts Interval[1.0, 5.0]", "false"},
		{"Interval[@2020-01-01, null] starts Interval[@2020-01-01, @2020-01-05]", "false"},
		{"Interval[null, 5] ends Interval[1, 5]", "false"},
		{"Interval[-2147483648, 9] includes Interval[null, 9]", "true"},
		{"Interval[1, null] properly includes Interval[1, 2147483647]", "false"},
		{"Interval[2147483647, null] properly includes 2147483647", "false"},
		{"Interval[1, null] ~ Interval[1, 2147483647]", "true"},
		{"end of Interval[1, null] in {null as Integer}", "false"},
		{"Interval(null, 5] = Interval[null, 5]", "null"},
		{"Interval[1, null) starts Interval[1, 5]", "null"},
	})
}

// TestAClosedNullBetweenNumericTypes: a Long next to an Integer is a Long, a
// Decimal next to either a Decimal, and a number next to a Quantity a Quantity
// of unit 1, in both orders (CQL 1.5.3, Implicit Conversions,
// https://cql.hl7.org/N1A/03-developersguide.html#implicit-conversions).
func TestAClosedNullBetweenNumericTypes(t *testing.T) {
	const (
		longMax = "9223372036854775807L"
		decMax  = "99999999999999999999.99999999"
	)
	expectClosedNull(t, "", []closedNullRow{
		{"Interval[1, null] ends Interval[0L, " + longMax + "]", "true"},
		{"Interval[1, null] ends Interval[0L, 2147483647L]", "false"},
		{"Interval[1L, " + longMax + "] ends Interval[1, null]", "true"},
		{"Interval[1L, 2147483647L] ends Interval[1, null]", "false"},
		{"Interval[1, null] = Interval[1L, " + longMax + "]", "true"},
		{"Interval[1L, " + longMax + "] = Interval[1, null]", "true"},
		{"Interval[1, null] = Interval[1.0, " + decMax + "]", "true"},
		{"Interval[1.0, " + decMax + "] = Interval[1, null]", "true"},
		{"Interval[1, null] includes Interval[2.0, 3000000000.0]", "true"},
		{"Interval[2.0, 3000000000.0] includes Interval[1, null]", "false"},
		{"Interval[1L, null] ~ Interval[1, null]", "true"},
		{"Interval[1, null] ~ Interval[1L, null]", "true"},
		{"Interval[1L, null] = Interval[1, " + longMax + "]", "true"},
		{"Interval[1, 5] before Interval[6L, null]", "true"},
		{"Interval[6L, null] after Interval[1, 5]", "true"},
		{"Interval[2, null] includes Interval[2 '1', " + decMax + " '1']", "true"},
		{"Interval[2 '1', " + decMax + " '1'] = Interval[2, null]", "true"},
		{"Interval[2, null] = Interval[2 '1', " + decMax + " '1']", "true"},
		// The union leaves two nulls of Decimals, whose start is not told (1c63),
		// and never the minimum of Long.
		{"start of (Interval[1.0, null] union Interval[null, 1L))", "null"},
		{"start of (Interval[null, 1L) union Interval[1.0, null])", "null"},
	})
}

// TestAClosedNullKeepsItsTypeWithTheValue: the type of the null is that of the
// bounds (ELM, Interval: "The static type of the low bound determines the type
// of the interval"), wherever the value goes.
func TestAClosedNullKeepsItsTypeWithTheValue(t *testing.T) {
	const preamble = `define function EndOfInteger(x Interval<Integer>): end of x
define function EndOfLong(x Interval<Long>): end of x
define function WidthOfLong(x Interval<Long>): Width(x)
define function WidthOfWord(x Interval<Long>): width of x
define function SizeOfLong(x Interval<Long>): Size(x)
define function LastOfFirst(x List<Interval<Long>>): end of First(x)
`
	const (
		intMax  = "2147483647"
		longMax = "9223372036854775807"
	)
	expectClosedNull(t, preamble, []closedNullRow{
		{"end of First({Interval[1, null]})", intMax},
		{"end of First({Interval[1L, null]})", longMax},
		{"{Interval[1, null]} contains Interval[1, 2147483647]", "true"},
		{"First({Interval[1, null]}) before Interval[5, 9]", "false"},
		{"end of (if true then Interval[1, null] else Interval[2, 3])", intMax},
		{"end of Coalesce(null as Interval<Integer>, Interval[1, null])", intMax},
		{"end of (Interval[1, null] as Interval<Integer>)", intMax},
		{"end of (Tuple { i: Interval[1, null] }).i", intMax},
		{"end of First(flatten {{Interval[1, null]}})", intMax},
		// A list, a conditional and Coalesce of both types are Longs.
		{"First({Interval[2, null], Interval[2L, 4L]}) = Interval[2, " + longMax + "L]", "true"},
		{"First({Interval[2, null], Interval[2L, 4L]}) = Interval[2, " + intMax + "]", "false"},
		{"(if true then Interval[2, null] else Interval[2L, 4L]) = Interval[2, " + longMax + "L]", "true"},
		{"Coalesce(Interval[2, null], Interval[2L, 4L]) = Interval[2, " + longMax + "L]", "true"},
		// Functions, as operators and as calls.
		{"EndOfInteger(Interval[1, null])", intMax},
		{"EndOfLong(Interval[1, null])", longMax},
		{"EndOfLong(Interval[1L, null])", longMax},
		{"LastOfFirst({Interval[1, null]})", longMax},
		{"WidthOfLong(Interval[1, null])", "9223372036854775806"},
		{"WidthOfWord(Interval[1, null])", "9223372036854775806"},
		{"SizeOfLong(Interval[1, null])", longMax},
		// A union keeps what it knows, whatever the order.
		{"end of (Interval[null, 3] union Interval[1, null])", intMax},
		{"start of (Interval[null, 3] union Interval[1, null])", "-2147483648"},
		{"(Interval[null, 3] union Interval[1, null]) contains 0", "true"},
		{"end of ((Interval[1, 4] union Interval[3L, 6L]) as Interval<Long>)", "6"},
		{"end of ((Interval[3L, 6L] union Interval[1, 4]) as Interval<Long>)", "6"},
		{"end of ((Interval[1, 4] intersect Interval[3L, 6L]) as Interval<Long>)", "4"},
		// An interval of one point at the end of its type.
		{"point from Interval[2147483647, null]", intMax},
	})
}

// TestAClosedNullOfAParameter: a default is typed by the parameter.
func TestAClosedNullOfAParameter(t *testing.T) {
	const preamble = `parameter I Interval<Integer> default Interval[1, null]
parameter Q Interval<Long> default Interval[1, null]
`
	expectClosedNull(t, preamble, []closedNullRow{
		{"end of I", "2147483647"},
		{"end of Q", "9223372036854775807"},
		{"width of Q", "9223372036854775806"},
	})
}

// TestAClosedNullOfAnIncludedLibrary: a definition and a function of an
// included library type their nulls as the evaluated one does.
func TestAClosedNullOfAnIncludedLibrary(t *testing.T) {
	libs := map[string]string{"H": `library H version '1.0'
define Open: Interval[1, null]
define function LastPoint(x Interval<Long>): end of x
`}
	engine := NewEngine(WithLibraryResolver(resolverOf(libs, nil)))
	const preamble = "include H version '1.0' called H\n"
	got := closedNullAnswers(t, engine, preamble, []string{
		"end of H.Open", "H.LastPoint(Interval[1, null])", "H.LastPoint(H.Open)",
	})
	want := []string{"2147483647", "9223372036854775807", "9223372036854775807"}
	if !slices.Equal(got, want) {
		t.Errorf("included library: %v, want %v", got, want)
	}
}

// TestAsBetweenIntervalsOfIntegerAndLong: "If the argument is not of the
// specified type at run-time the result is null" (Appendix B, As); convert
// does convert.
func TestAsBetweenIntervalsOfIntegerAndLong(t *testing.T) {
	const decMax = "99999999999999999999.99999999"
	expectClosedNull(t, "", []closedNullRow{
		{"Interval[1, 5] as Interval<Long>", "null"},
		{"end of (Interval[1, null] as Interval<Long>)", "null"},
		{"Interval[1L, null] as Interval<Integer>", "null"},
		{"Interval[1, 5] is Interval<Long>", "false"},
		{"Interval[1, 5] is Interval<Integer>", "true"},
		{"end of (Interval[1L, null] as Interval<Long>)", "9223372036854775807"},
		{"end of (convert Interval[1, null] to Interval<Long>)", "9223372036854775807"},
		{"start of ((convert Interval[1, 3] to Interval<Long>) as Interval<Long>)", "1"},
		{"end of (convert Interval[2, null] to Interval<Decimal>)", decMax},
		{"end of (convert Interval[2, null] to Interval<Quantity>) = " + decMax + " '1'", "true"},
	})
}

// TestAClosedNullOfTheFirstReview are the findings of the first adversarial
// round of the plan that are not asked above.
func TestAClosedNullOfTheFirstReview(t *testing.T) {
	const preamble = "define J: First(({1}) X return Interval[X, null])\n"
	expectClosedNull(t, preamble, []closedNullRow{
		// Finding 4: the units are comparable, not the same.
		{"Interval[1 '%', 5 '%'] starts Interval[1 '%', null]", "true"},
		// Finding 7: Integer or Long is not known, and they differ here.
		{"J properly includes Interval[1, 2147483647]", "null"},
		{"J except Interval[1, 2147483647]", "null"},
	})
}

// TestAClosedNullOfTheSecondReview: intersect and collapse do not depend on the
// order, and a list takes the type of all of its intervals.
func TestAClosedNullOfTheSecondReview(t *testing.T) {
	const preamble = "define J: First(({1}) X return Interval[X, null])\n"
	const longMax = "9223372036854775807L"
	expectClosedNull(t, preamble, []closedNullRow{
		// Finding 2: the written extreme is kept over the null in a tie.
		{"(Interval[1, null] intersect Interval[0, 2147483647]) ~ Interval[1L, 2147483647L]", "true"},
		{"(Interval[0, 2147483647] intersect Interval[1, null]) ~ Interval[1L, 2147483647L]", "true"},
		// Finding 3.
		{"First(collapse {Interval[1, null], Interval[2, 5], Interval[3L, 6L]}) ~ Interval[1, " + longMax + "]", "true"},
		{"First(collapse {Interval[1, null], Interval[2, 5], Interval[3L, 6L]}) ~ Interval[1, 2147483647]", "false"},
		// A list promoted to Decimal forgets that its intervals were of Longs.
		{"start of First({Interval[null, 3L] union Interval[1L, null], Interval[1.0, 2.0]})", "null"},
		// Finding 4: a null typed as a Decimal is a Decimal.
		{"end of Interval[1, null as Decimal]", "99999999999999999999.99999999"},
		// Finding 6: an open null is any point from the other bound on.
		{"Interval[1, 1] starts Interval[1, null)", "true"},
		{"Interval[@2020-01-01, @2020-01-01] starts Interval[@2020-01-01, null)", "true"},
		{"Interval[5, 5] ends Interval(null, 5]", "true"},
		{"Interval[1, 5] starts Interval[1, null)", "null"},
		{"Interval[5, 9] starts Interval[1, null)", "false"},
		// Finding 7: without the type, an answer only where both give it.
		{"J overlaps after Interval[1, 2147483647]", "null"},
		{"J overlaps Interval[1, 2147483647]", "true"},
		{"J overlaps after Interval[1, 5]", "true"},
		{"J overlaps before Interval[2, 5]", "true"},
		{"J before Interval[5, 9]", "false"},
		{"J meets before Interval[2147483648L, 2147483650L]", "false"},
		{"J starts Interval[1, 2147483647]", "null"},
		{"J starts Interval[1, 5]", "false"},
		{"Interval[1, 5] starts J", "true"},
		{"J includes Interval[1, 2147483647]", "true"},
		{"J includes Interval[1, 5]", "true"},
		{"Interval[1, 5] includes J", "false"},
		// Two closed nulls at one end are the same point, whatever the type.
		{"J starts J", "true"},
		{"J includes J", "true"},
		{"J = J", "true"},
	})
}

// TestAClosedNullOfTheThirdReview: a tie in collapse keeps the written extreme,
// in either order.
func TestAClosedNullOfTheThirdReview(t *testing.T) {
	expectClosedNull(t, "", []closedNullRow{
		{"First(collapse {Interval[1, null], Interval[2, 2147483647]}) ends Interval[0L, 2147483647L]", "true"},
		{"First(collapse {Interval[2, 2147483647], Interval[1, null]}) ends Interval[0L, 2147483647L]", "true"},
		{"First(collapse {Interval[null, 9], Interval[-2147483648, 5]}) starts Interval[-2147483648L, 20L]", "true"},
		{"First(collapse {Interval[-2147483648, 5], Interval[null, 9]}) starts Interval[-2147483648L, 20L]", "true"},
		{"(Interval[1, null] intersect Interval[0, 2147483647]) = Interval[1, 2147483647]", "true"},
		{"(Interval[0, 2147483647] intersect Interval[1, null]) = Interval[1, 2147483647]", "true"},
	})
}

// TestAClosedNullOverflows: "overflow and underflow will result in null"
// (Appendix B, Arithmetic Operators).
func TestAClosedNullOverflows(t *testing.T) {
	expectClosedNull(t, "", []closedNullRow{
		{"width of Interval[null, -1]", "2147483647"},
		{"width of Interval[null, 5]", "null"},
		{"Width(Interval[null, 5])", "null"},
		{"Size(Interval[0, null])", "null"},
		// An interval keeps its type past First, and so does the range of its size.
		{"Size(First({Interval[0, null]}))", "null"},
		{"Size(First({Interval[0, 2147483647]}))", "null"},
		{"width of First({Interval[-1, null]})", "null"},
		{"width of First({Interval[-1L, 2147483647L]})", "2147483648"},
		{"Size(Interval[1, null])", "2147483647"},
		{"width of Interval[null, 5L]", "null"},
		{"Size(Interval[0L, null])", "null"},
		{"(end of Interval[1, null]) + 1", "null"},
		{"(end of Interval[1L, null]) + 1L", "null"},
		{"(end of Interval[1, null]) + (end of Interval[1, null])", "null"},
		{"successor of (end of Interval[1, null])", "null"},
		{"predecessor of (start of Interval[null, 5])", "null"},
	})
}

// TestLimitAClosedNullPastFirstAndIf documents a limit (decision D4, backlog
// 1c67), not the text, which says null: past First, a conditional, a function
// or a union the engine no longer knows the value is an Integer, and adds past
// its range, as it does with 2147483647 written.
func TestLimitAClosedNullPastFirstAndIf(t *testing.T) {
	const preamble = "define function AddOne(x Integer): x + 1\n"
	rows := make([]closedNullRow, 0, 10)
	for _, max := range []string{"end of Interval[1, null]", "2147483647"} {
		rows = append(rows,
			closedNullRow{"First({" + max + "}) + 1", "2147483648"},
			closedNullRow{"(if true then " + max + " else 1) + 1", "2147483648"},
		)
	}
	for _, high := range []string{"null", "2147483647"} {
		rows = append(rows,
			closedNullRow{"(end of First({Interval[1, " + high + "]})) + 1", "2147483648"},
			closedNullRow{"(end of (Interval[1, 2] union Interval[3, " + high + "])) + 1", "2147483648"},
		)
	}
	expectClosedNull(t, preamble, rows)
}

// TestLimitADecimalSumPastTheMaximum documents a defect the engine has with the
// maximum written too: the text says null (Appendix B, Arithmetic Operators),
// and the sum of Decimals does not check the range.
func TestLimitADecimalSumPastTheMaximum(t *testing.T) {
	const past = "100000000000000000000.99999999"
	expectClosedNull(t, "", []closedNullRow{
		{"(end of Interval[1.0, null]) + 1.0", past},
		{"99999999999999999999.99999999 + 1.0", past},
	})
}

// TestLimitAnIntegerWithoutCertainty documents a limit (decision D3, backlog
// 1c67): what the semantic phase calls an Integer may hold a Long, and then the
// end of the type is not known.
func TestLimitAnIntegerWithoutCertainty(t *testing.T) {
	const preamble = "define function Fluent(x Integer): Interval[x, null]\n"
	expectClosedNull(t, preamble, []closedNullRow{
		{"end of Interval[First({1}), null]", "null"},
		{"end of Interval[if true then 1 else 2, null]", "null"},
		{"({1, 2}) X return end of Interval[X, null]", "{null}"},
		{"end of Interval[Count({1}), null]", "2147483647"},
		{"end of Interval[1 + 1, null]", "2147483647"},
		// An operand of a function may be given a Long.
		{"end of Fluent(1)", "null"},
	})
}

// TestLimitAQuantityExtremeHasUnitOne documents decision D2: the maximum of a
// Quantity has "a default unit (1)" (Appendix B, Maximum), which does not
// compare with centimeters. The Java engine takes the unit of the other bound.
func TestLimitAQuantityExtremeHasUnitOne(t *testing.T) {
	expectClosedNull(t, "", []closedNullRow{
		{"end of Interval[1 'cm', null] = 99999999999999999999.99999999 '1'", "true"},
		{"Interval[1 'cm', null] before Interval[5 'cm', 9 'cm']", "null"},
		{"Interval[1 'cm', null] includes Interval[1 'cm', 5 'cm']", "true"},
		// Contains keeps reading a closed null as past every point (ELM, Contains).
		{"Interval[1 'cm', null] contains 5 'cm'", "true"},
		{"end of Interval[1 '%', null] = 99999999999999999999.99999999 '1'", "true"},
	})
}

// TestLimitsOfAClosedNull documents the other limits the plan writes down.
func TestLimitsOfAClosedNull(t *testing.T) {
	const (
		longMax = "9223372036854775807"
		intMax  = "2147483647"
	)
	expectClosedNull(t, "", []closedNullRow{
		// Whatever the unknown bound is; both references answer null.
		{"Interval[" + intMax + ", null) properly includes " + intMax, "false"},
		// 1c63: a union may leave two null bounds, known only for Integer and Long.
		{"start of (Interval[null, 3.0] union Interval[1.0, null])", "null"},
		{"end of (Interval[null, 3.0] union Interval[1.0, null])", "null"},
		{"First(collapse {Interval[1.0, null], Interval[null, 5L]}) ends Interval[null, " + longMax + "L]", "null"},
		{"First(collapse {Interval[@2020-01-01, null], Interval[null, @2020-01-01]}) ~ Interval[@2020-01-01, null]", "false"},
		// 1c66: an interval that holds no point.
		{"start of Interval(" + intMax + ", null]", "null"},
		// A conversion main accepts without checking it takes the type asked.
		{"end of (Interval[First({1}), null] as Interval<Long>)", longMax},
		{"end of First({Interval[1, null]} as List<Interval<Long>>)", longMax},
		// A Decimal with a Quantity gives a bound without unit, with or without null.
		{"(start of (Interval[1.0, 3.0] union Interval[1 '1', 5 '1'])) is Decimal", "true"},
	})
}

// TestAClosedNullFromOurELM: the ELM this compiler writes leaves the null
// untyped, so the type is read from the other bound where it is a literal or a
// cast, and imported ELM has no certainty of an Integer.
func TestAClosedNullFromOurELM(t *testing.T) {
	rows := []closedNullRow{
		{"end of Interval[1, null]", "2147483647"},
		{"start of Interval[null, 5]", "-2147483648"},
		{"end of Interval[1L, null]", "9223372036854775807"},
		{"end of Interval[1, null as Long]", "9223372036854775807"},
		{"end of Interval[1.0, null]", "99999999999999999999.99999999"},
		{"end of Interval[@2020-01-01, null]", "9999-12-31"},
		{"width of Interval[1, null]", "2147483646"},
		{"Interval[1, null] starts Interval[1, 5]", "false"},
		{"Interval[null, 5] ends Interval[1, 5]", "false"},
		{"Interval[1, null] properly includes Interval[1, 2147483647]", "false"},
		{"Interval[1, null] ~ Interval[1, 2147483647]", "true"},
		// Limits of imported ELM.
		{"end of Interval[1 + 1, null]", "null"},
		{"Interval[2, null] before start Interval[5, 20]", "false"},
		{"end of Interval[1, null as Decimal]", "null"},
		{"(end of Interval[1, null]) + 1", "2147483648"},
		// `convert` names the type, and needs no semantic phase.
		{"end of (convert Interval[1, null] to Interval<Decimal>)", "99999999999999999999.99999999"},
		{"end of (convert Interval[1, null] to Interval<Quantity>) = 99999999999999999999.99999999 '1'", "true"},
		{"end of First(convert {Interval[1, null]} to List<Interval<Decimal>>)", "99999999999999999999.99999999"},
		// Our ELM does not write implicit conversions (backlog 4).
		{"end of First({Interval[1, null], Interval[1L, 2L]})", "2147483647"},
	}
	exprs := make([]string, len(rows))
	for i, r := range rows {
		exprs[i] = r.expr
	}
	for i, got := range timingWordAnswers(t, exprs, true) {
		if got != rows[i].want {
			t.Errorf("%s from our ELM = %s, want %s", rows[i].expr, got, rows[i].want)
		}
	}
}

// TestAClosedNullOfAFunctionWithoutTheSemanticPhase: an evaluator given a
// compiled library and no plan still knows that an interval given to an
// Interval<Long> operand, alone or in a list, is one of Longs.
func TestAClosedNullOfAFunctionWithoutTheSemanticPhase(t *testing.T) {
	lib, err := compiler.Compile(`library P version '1.0'
define function LastPoint(x Interval<Long>): end of x
define function LastOfFirst(x List<Interval<Long>>): end of First(x)
define D0: LastPoint(Interval[1, null])
define D1: LastOfFirst({Interval[1, null]})
`)
	if err != nil {
		t.Fatal(err)
	}
	evaluator := eval.NewEvaluator(eval.NewContext(context.Background(), lib))
	for _, name := range []string{"D0", "D1"} {
		v, err := evaluator.EvaluateExpression(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := answerText(v); got != "9223372036854775807" {
			t.Errorf("%s without a plan = %s, want 9223372036854775807", name, got)
		}
	}
}

// closedNullELMCases are the definitions of testdata/closednull/cases.cql. The
// Java translator writes the null of an interval as a cast to the point type,
// so it says what our own ELM does not.
var closedNullELMCases = []closedNullRow{
	{"end of Interval[1, null]", "2147483647"},
	{"start of Interval[null, 5]", "-2147483648"},
	{"end of Interval[1L, null]", "9223372036854775807"},
	{"end of Interval[1, null as Long]", "9223372036854775807"},
	{"end of Interval[1.0, null]", "99999999999999999999.99999999"},
	{"end of Interval[1 + 1, null]", "2147483647"},
	{"end of Interval[@2020-01-01, null]", "9999-12-31"},
	{"width of Interval[1, null]", "2147483646"},
	{"width of Interval[null, 5]", "null"},
	{"Interval[1, null] starts Interval[1, 5]", "false"},
	{"Interval[null, 5] ends Interval[1, 5]", "false"},
	{"Interval[-2147483648, 9] includes Interval[null, 9]", "true"},
	{"Interval[1, null] properly includes Interval[1, 2147483647]", "false"},
	{"Interval[2147483647, null] properly includes 2147483647", "false"},
	{"Interval[1, null] ~ Interval[1, 2147483647]", "true"},
	{"Interval(null, 5] = Interval[null, 5]", "null"},
	{"Interval[1, null] ends Interval[0L, 9223372036854775807L]", "true"},
	{"Interval[1, null] ends Interval[0L, 2147483647L]", "false"},
	{"Interval[2, null] before start Interval[5, 20]", "false"},
}

// closedNullELMGaps are the cases the engine answers otherwise from the ELM of
// the reference translator, by what the importer does not read, or cannot tell
// without the semantic phase. They document today's answer; the text's is the
// one of closedNullELMCases.
var closedNullELMGaps = map[string]struct{ got, why string }{
	"end of Interval[1, null as Long]":   {"null", "ToLong is not imported: both bounds are null"},
	"end of Interval[1 + 1, null]":       {"null", "the type of a bound that is no literal and no As is not told (plan 039, design 2)"},
	"end of Interval[@2020-01-01, null]": {"null", "the Date selector is not imported: both bounds are null"},
	"Interval[2147483647, null] properly includes 2147483647": {
		"null", "properly includes of a point that is no Start or End is not imported (backlog 1c75)",
	},
	"Interval[1, null] ends Interval[0L, 9223372036854775807L]": {"null", "ToLong is not imported"},
	"Interval[1, null] ends Interval[0L, 2147483647L]":          {"null", "ToLong is not imported"},
}

// TestAClosedNullFromTheReferenceELM imports the ELM the Java translator 5.8.0
// writes for testdata/closednull/cases.cql, where the type of a null is the
// asType of an As.
func TestAClosedNullFromTheReferenceELM(t *testing.T) {
	src, err := os.ReadFile("testdata/closednull/cases.cql")
	if err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	want.WriteString("library ClosedNull version '1.0'\n\n")
	for i, tt := range closedNullELMCases {
		want.WriteString("define D" + strconv.Itoa(i) + ": " + tt.expr + "\n")
	}
	if string(src) != want.String() {
		t.Fatalf("testdata/closednull/cases.cql is not closedNullELMCases; rewrite it and its ELM:\n%s", want.String())
	}
	raw, err := os.ReadFile("testdata/closednull/cases.elm.json")
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		Library map[string]json.RawMessage `json:"library"`
	}
	if err = json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	library, err := json.Marshal(maps.Clone(envelope.Library))
	if err != nil {
		t.Fatal(err)
	}
	read, err := elm.UnmarshalLibrary(library)
	if err != nil {
		t.Fatal(err)
	}
	imported, err := elm.Import(read)
	if err != nil {
		t.Fatal(err)
	}
	evaluator := eval.NewEvaluator(eval.NewContext(context.Background(), imported))
	for i, tt := range closedNullELMCases {
		v, err := evaluator.EvaluateExpression("D" + strconv.Itoa(i))
		if err != nil {
			t.Errorf("%s: %v", tt.expr, err)
			continue
		}
		want := tt.want
		if gap, ok := closedNullELMGaps[tt.expr]; ok {
			want = gap.got
		}
		if got := answerText(v); got != want {
			t.Errorf("%s from Java's ELM = %s, want %s", tt.expr, got, want)
		}
	}
}

// TestEqualOverOpenNullsThatCannotMeet: `=` is that of the starting and the
// ending points (Appendix B, Equal, 09-b-cqlreference.html#equal), and an open
// null is some point from the other bound of its interval to the end of the type
// (Author's Guide, Interval Values,
// 02-authorsguide.html#interval-values). Where the points one side can be and
// those the other can be have none in common the intervals are not equal
// (plan 039, design 7): the ending point of [5, null) is 5 or more and that of
// (null, 5) is 4.
func TestEqualOverOpenNullsThatCannotMeet(t *testing.T) {
	rows := make([]closedNullRow, 0, 84)
	for _, p := range []struct{ a, later string }{
		{"5", "10"},
		{"5.0", "10.0"},
		{"@2020-01-05", "@2020-01-10"},
	} {
		for _, c := range []struct{ left, right, equal string }{
			// The ending points cannot meet, nor the starting ones.
			{"Interval[{a}, null)", "Interval(null, {a})", "false"},
			// The same two, with the closures of the bounds alike.
			{"Interval(null, {a})", "Interval({later}, null)", "false"},
			// Both ends can meet.
			{"Interval[{a}, null)", "Interval(null, {a}]", "null"},
			{"Interval[{a}, null)", "Interval(null, {later})", "null"},
			// The starting points can, the ending ones cannot.
			{"Interval[{a}, null)", "Interval[{a}, {a}]", "null"},
			{"Interval[{later}, null)", "Interval(null, {later}]", "null"},
			// The ending points can, the starting ones cannot.
			{"Interval(null, {a}]", "Interval[{later}, {later}]", "false"},
		} {
			spell := strings.NewReplacer("{a}", p.a, "{later}", p.later)
			left, right := spell.Replace(c.left), spell.Replace(c.right)
			not := map[string]string{"true": "false", "false": "true", "null": "null"}[c.equal]
			rows = append(rows,
				closedNullRow{left + " = " + right, c.equal},
				closedNullRow{right + " = " + left, c.equal},
				closedNullRow{left + " != " + right, not},
				closedNullRow{right + " != " + left, not},
			)
		}
	}
	expectClosedNull(t, "", rows)
}

// The findings of the code review of plan 039.

// TestContainsAPointOfAWiderType: the interval is taken to the type it shares
// with the point before its unknown end is read (CQL 1.5.3, Developer's Guide,
// Implicit Conversions), so the end of an Interval<Integer> next to a Long, a
// Decimal or a Quantity is up to the maximum of that type, and Contains of a
// point past the Integer maximum is unknown (ELM, Interval: an open null is
// unknown).
func TestContainsAPointOfAWiderType(t *testing.T) {
	rows := make([]closedNullRow, 0, 40)
	for _, c := range []struct{ interval, point, want string }{
		{"Interval[1, null)", "2147483648L", "null"},
		{"Interval[1, null)", "2147483648.0", "null"},
		{"Interval[1, null)", "2147483648.0 '1'", "null"},
		{"Interval(null, 5]", "-2147483649L", "null"},
		{"Interval(null, 5]", "-2147483649.0", "null"},
		{"Interval(null, 5]", "-2147483649.0 '1'", "null"},
		{"Interval[1, null)", "0L", "false"},
		{"Interval[1, null)", "0.5", "false"},
		{"Interval[1, null)", "1L", "true"},
		{"Interval(null, 5]", "6.0", "false"},
	} {
		rows = append(rows,
			closedNullRow{c.interval + " contains " + c.point, c.want},
			closedNullRow{c.point + " in " + c.interval, c.want},
			closedNullRow{c.interval + " includes " + c.point, c.want},
			closedNullRow{c.point + " during " + c.interval, c.want})
	}
	expectClosedNull(t, "", rows)
}

// TestAParameterDefaultTakesTheDeclaredType: "The type of the parameter" is the
// declared one (CQL 1.5.3, Author's Guide, Parameters), so the default is
// converted to it (Developer's Guide, Implicit Conversions) before its closed
// null is read at the maximum of the point type (ELM, Interval).
func TestAParameterDefaultTakesTheDeclaredType(t *testing.T) {
	const preamble = `parameter P Interval<Long> default Interval[1, null]
parameter PT Tuple { X Interval<Decimal>, L List<Interval<Quantity>> } default Tuple { X: Interval[1, null], L: { Interval[1, null] } }
parameter PD Interval<Decimal> default Interval[1, null]
parameter PQ Interval<Quantity> default Interval[1, null]
parameter PL List<Interval<Long>> default {Interval[1, null]}
parameter PLD List<Interval<Decimal>> default {Interval[1, null]}
`
	const (
		longMax = "9223372036854775807"
		decMax  = "99999999999999999999.99999999"
	)
	expectClosedNull(t, preamble, []closedNullRow{
		{"end of PT.X", "99999999999999999999.99999999"},
		{"end of First(PT.L) = 99999999999999999999.99999999 '1'", "true"},
		{"(P as Interval<Long>) is null", "false"},
		{"P = Interval[1, 2147483647]", "false"},
		{"P = Interval[1, " + longMax + "L]", "true"},
		{"end of PD", decMax},
		{"end of PQ = " + decMax + " '1'", "true"},
		{"(start of PD) is Decimal", "true"},
		{"(start of PQ) is Quantity", "true"},
		{"First(PL) = Interval[1, " + longMax + "L]", "true"},
		{"end of First(PLD)", decMax},
	})
}

// TestConvertToLongOfADecimalInterval documents a defect main has with written
// bounds too: the text converts (Appendix B, Convert), and `convert` to an
// interval type gives its operand back.
func TestLimitConvertToLongOfADecimalInterval(t *testing.T) {
	expectClosedNull(t, "", []closedNullRow{
		{"start of (convert Interval[1.5, 2.5] to Interval<Long>)", "1.5"},
		{"start of (convert Interval[1.5, null] to Interval<Long>)", "1.5"},
		{"end of (convert Interval[1.5, null] to Interval<Long>)", "99999999999999999999.99999999"},
	})
}

// TestAnIntervalOfDecimalsIsNotMarkedLong: the point type of an interval with a
// Decimal or a Quantity bound is not Long, whatever it was asked as (ELM,
// Interval: "The static type of the low bound determines the type of the
// interval").
func TestAnIntervalOfDecimalsIsNotMarkedLong(t *testing.T) {
	engine := NewEngine()
	const src = `library P version '1.0'
define function Same(x Interval<Long>): x
define D0: convert Interval[1.5, null] to Interval<Long>
define D1: convert Interval[1 '1', null] to Interval<Long>
define D2: {convert Interval[null, 1.5] to Interval<Long>}
`
	parsed, err := engine.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	evalCtx, err := engine.newEvalContext(context.Background(), 0, parsed.lib, parsed.plan, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	evaluator := eval.NewEvaluator(evalCtx)
	for _, name := range []string{"D0", "D1", "D2"} {
		v, err := evaluator.EvaluateExpression(name)
		if err != nil {
			t.Fatal(err)
		}
		if list, ok := v.(types.List); ok {
			v = list.Values[0]
		}
		iv, ok := v.(types.Interval)
		if !ok || iv.Point != types.PointUnknown {
			t.Errorf("%s: %v has point type %d, want unknown", name, v, iv.Point)
		}
	}
}

// TestCastBetweenIntervalsOfIntegerAndLong: "The cast prefix indicates that if
// the argument is not of the specified type at run-time then an exception is
// thrown" (Appendix B, As).
func TestCastBetweenIntervalsOfIntegerAndLong(t *testing.T) {
	expectClosedNull(t, "", []closedNullRow{
		{"cast Interval[1, null] as Interval<Long>", "error"},
		{"cast Interval[1, 5] as Interval<Long>", "error"},
		{"cast Interval[1L, 5L] as Interval<Integer>", "error"},
		{"end of (cast Interval[1, null] as Interval<Integer>)", "2147483647"},
		{"end of (cast Interval[1L, null] as Interval<Long>)", "9223372036854775807"},
		// Where the type is not known nothing is refused, as with `as`.
		{"end of (cast Interval[First({1}), null] as Interval<Long>)", "9223372036854775807"},
	})
}

// TestEqualOverAClosedNullNoMaximumReaches: a closed null is the minimum or the
// maximum of the point type (ELM, Interval), of an Integer or of a Long where it
// is not known which, and neither is 2 (Appendix B, Equal, over Start and End).
func TestEqualOverAClosedNullNoMaximumReaches(t *testing.T) {
	rows := make([]closedNullRow, 0, 24)
	for _, c := range []struct{ left, right, equal string }{
		{"Interval[First({1}), null]", "Interval[1, 2]", "false"},
		{"Interval[null, First({5})]", "Interval[1, 5]", "false"},
		{"Interval[First({1}), null]", "Interval[1, 2147483647]", "null"},
		// Next to a Long it is an interval of Longs.
		{"Interval[First({1}), null]", "Interval[1, 9223372036854775807L]", "true"},
		{"Interval[null, First({5})]", "Interval[-2147483648, 5]", "null"},
		// The extreme of a Quantity does not compare with centimeters (decision D2).
		{"Interval[1 'cm', null]", "Interval[1 'cm', 5 'cm']", "null"},
	} {
		not := map[string]string{"true": "false", "false": "true", "null": "null"}[c.equal]
		rows = append(rows,
			closedNullRow{c.left + " = " + c.right, c.equal},
			closedNullRow{c.right + " = " + c.left, c.equal},
			closedNullRow{c.left + " != " + c.right, not},
			closedNullRow{c.right + " != " + c.left, not})
	}
	expectClosedNull(t, "", rows)
}

// The second review of plan 039.

// TestTheModelsQuantityIsNotConverted: under `using FHIR` an unqualified
// Quantity is FHIR.Quantity (CQL 1.5.3, Developer's Guide, Models), which an
// Integer does not convert to, with the semantic phase and without it.
func TestTheModelsQuantityIsNotConverted(t *testing.T) {
	const decls = `using FHIR version '4.0.1'
parameter P Interval<Quantity> default Interval[1, 5]
parameter S Interval<System.Quantity> default Interval[1, 5]
parameter D Interval<Decimal> default Interval[1, 5]
define function F(x Interval<Quantity>): (start of x) is System.Quantity
`
	rows := make([]closedNullRow, 0, 32)
	rows = append(rows,
		closedNullRow{"(start of P) is System.Quantity", "false"},
		closedNullRow{"(start of S) is System.Quantity", "true"},
		closedNullRow{"(start of D) is Decimal", "true"},
	)
	expectClosedNull(t, decls, rows)
	expectWithoutAPlan(t, decls, append(rows,
		closedNullRow{"F(Interval[1, 5])", "false"},
		closedNullRow{"(start of (convert Interval[1, 5] to Interval<Quantity>)) is System.Quantity", "false"}))
	expectWithoutAPlan(t, "parameter P Interval<Quantity> default Interval[1, 5]\n",
		[]closedNullRow{{"(start of P) is System.Quantity", "true"}})
}

// expectWithoutAPlan is expectClosedNull for a compiled library evaluated with
// no semantic phase.
func expectWithoutAPlan(t *testing.T, preamble string, rows []closedNullRow) {
	t.Helper()
	var src strings.Builder
	src.WriteString("library P version '1.0'\n" + preamble)
	for i, r := range rows {
		src.WriteString("define X" + strconv.Itoa(i) + ": " + r.expr + "\n")
	}
	lib, err := compiler.Compile(src.String())
	if err != nil {
		t.Fatal(err)
	}
	evaluator := eval.NewEvaluator(eval.NewContext(context.Background(), lib))
	for i, r := range rows {
		v, err := evaluator.EvaluateExpression("X" + strconv.Itoa(i))
		if err != nil {
			t.Errorf("%s without a plan: %v", r.expr, err)
			continue
		}
		if got := answerText(v); got != r.want {
			t.Errorf("%s without a plan = %s, want %s", r.expr, got, r.want)
		}
	}
}

// TestConvertConvertsTheElementsOfTuples: `convert` gives the type asked
// (Appendix B, Convert), in a tuple too, before its closed null is read at the
// maximum of the point type (ELM, Interval).
func TestConvertConvertsTheElementsOfTuples(t *testing.T) {
	const (
		decMax = "99999999999999999999.99999999"
		one    = "Tuple { x: Interval[1, null] }"
		tuple  = "Tuple { x Interval<Decimal> }"
	)
	expectClosedNull(t, "", []closedNullRow{
		{"end of ((convert " + one + " to " + tuple + ").x)", decMax},
		{"end of (First(convert {" + one + "} to List<" + tuple + ">)).x", decMax},
		{"end of First((convert Tuple { l: {Interval[1, null]} } to Tuple { l List<Interval<Decimal>> }).l)", decMax},
	})
}

// TestAWalkOnlyWhereAConversionIsRecorded: an argument already of the declared
// type costs no allocation per element.
func TestAWalkOnlyWhereAConversionIsRecorded(t *testing.T) {
	const decls = `library P version '1.0'
parameter P List<Interval<Long>>
define function F(x List<Interval<Long>>): 1
define D: F(P)
`
	allocations := func(planned bool, n int) float64 {
		list := make(fptypes.Collection, n)
		for i := range list {
			list[i] = types.NewInterval(fptypes.NewInteger(1), nil, true, true).OfPoint(types.PointLong)
		}
		lib, err := compiler.Compile(decls)
		if err != nil {
			t.Fatal(err)
		}
		evalCtx := eval.NewContext(context.Background(), lib)
		if planned {
			engine := NewEngine()
			parsed, err := engine.Parse(decls)
			if err != nil {
				t.Fatal(err)
			}
			if evalCtx, err = engine.newEvalContext(context.Background(), 0, parsed.lib, parsed.plan, nil, nil, nil); err != nil {
				t.Fatal(err)
			}
		}
		evalCtx.Parameters["P"] = types.NewList(list)
		evaluator := eval.NewEvaluator(evalCtx)
		return testing.AllocsPerRun(10, func() {
			delete(evalCtx.Definitions, "D")
			if _, err := evaluator.EvaluateExpression("D"); err != nil {
				t.Error(err)
			}
		})
	}
	for _, planned := range []bool{true, false} {
		if few, many := allocations(planned, 1), allocations(planned, 1000); many != few {
			t.Errorf("with a plan %t: %v allocations for 1000 intervals, %v for one", planned, many, few)
		}
	}
}

// TestCollapseKeepsTheWrittenExtremeAtBothEnds: in a tie with a closed null the
// written extreme stays (plan 039, design 9), at each end, in either order.
func TestCollapseKeepsTheWrittenExtremeAtBothEnds(t *testing.T) {
	var rows []closedNullRow
	for _, p := range []struct{ min, max, one, two string }{
		{"-99999999999999999999.99999999", "99999999999999999999.99999999", "1.0", "2.0"},
		{"@0001-01-01", "@9999-12-31", "@2020-01-01", "@2020-01-02"},
	} {
		spell := strings.NewReplacer("{min}", p.min, "{max}", p.max, "{1}", p.one, "{2}", p.two)
		for _, list := range [][]string{
			{"Interval[null, {1}]", "Interval[{min}, null]"},
			{"Interval[{1}, null]", "Interval[null, {max}]"},
			{"Interval[null, {1}]", "Interval[{min}, null]", "Interval[{1}, {2}]"},
			{"Interval[{1}, null]", "Interval[null, {max}]", "Interval[{1}, {2}]"},
		} {
			reversed := slices.Clone(list)
			slices.Reverse(reversed)
			for _, order := range [][]string{list, reversed} {
				collapsed := "First(collapse {" + spell.Replace(strings.Join(order, ", ")) + "})"
				end, want := "start of ", p.min
				if list[1] == "Interval[null, {max}]" {
					end, want = "end of ", p.max
				}
				rows = append(rows, closedNullRow{
					end + collapsed + " = " + want, "true",
				})
			}
		}
	}
	expectClosedNull(t, "", rows)
}

// TestAnUnknownIntegerOrLongAnswersWhatBothGive: a closed null is the minimum or
// the maximum of the point type (ELM, Interval), of an Integer or of a Long
// where it is not known which, so a phrase answers what both give, and null
// where they differ (plan 039, D3).
func TestAnUnknownIntegerOrLongAnswersWhatBothGive(t *testing.T) {
	const (
		high = "Interval[First({1}), null]"
		low  = "Interval[null, First({5})]"
		top  = "Interval[First({2147483647}), null]"
		base = "Interval[null, First({-2147483648})]"
	)
	rows := make([]closedNullRow, 0, 32)
	rows = append(rows,
		// Start and End of an open bound step inwards, whatever the closures.
		closedNullRow{high + " = Interval(0, 2147483647]", "null"},
		closedNullRow{high + " != Interval(0, 2147483647]", "null"},
		closedNullRow{"Interval(0, 2147483647] = " + high, "null"},
		closedNullRow{low + " = Interval[-2147483648, 6)", "null"},
		closedNullRow{high + " = Interval(0, 2]", "false"},
		closedNullRow{high + " != Interval(0, 2]", "true"},
		closedNullRow{"{" + high + "} = {Interval(0, 2147483647]}", "null"},
	)
	for _, c := range []struct{ iv, point string }{{top, "2147483647"}, {base, "-2147483648"}} {
		rows = append(rows,
			closedNullRow{c.iv + " properly includes " + c.point, "null"},
			closedNullRow{c.point + " properly included in " + c.iv, "null"},
			closedNullRow{c.point + " properly during " + c.iv, "null"},
			closedNullRow{c.iv + " properly includes Interval[" + c.point + ", " + c.point + "]", "null"},
			closedNullRow{c.iv + " starts Interval[" + c.point + ", " + c.point + "]", "null"},
			closedNullRow{c.iv + " ends Interval[" + c.point + ", " + c.point + "]", "null"})
	}
	expectClosedNull(t, "", append(rows,
		// Both give one answer.
		closedNullRow{high + " properly includes 2", "true"},
		// A Long point makes it an interval of Longs.
		closedNullRow{top + " properly includes 2147483647L", "true"}))
}

// TestADeclaredTypeWhereThePhaseRecordsNothing: "The type of the parameter" and
// of an operand is the declared one (CQL 1.5.3, Author's Guide, Parameters,
// Functions) for a compiled library with no semantic phase, and for a call into
// an included library, whose operands the phase is not given.
func TestADeclaredTypeWhereThePhaseRecordsNothing(t *testing.T) {
	const (
		longMax = "9223372036854775807L"
		decls   = `parameter P Interval<Long> default Interval[1, null]
parameter PT Tuple { X Interval<Decimal> } default Tuple { X: Interval[1, null] }
define function F(x Interval<Long>): x = Interval[1, 2147483647]
define function T(x Tuple { X Interval<Decimal> }): end of x.X
`
	)
	expectWithoutAPlan(t, decls, []closedNullRow{
		{"P = Interval[1, " + longMax + "]", "true"},
		{"end of PT.X", "99999999999999999999.99999999"},
		{"F(Interval[1, null])", "false"},
		{"T(Tuple { X: Interval[1, null] })", "99999999999999999999.99999999"},
	})

	engine := NewEngine(WithLibraryResolver(func(context.Context, string, string) (string, error) {
		return "library L version '1.0'\n" + decls, nil
	}))
	got := closedNullAnswers(t, engine, "include L version '1.0' called L\n", []string{"L.F(Interval[1, null])"})
	if got[0] != "false" {
		t.Errorf("L.F(Interval[1, null]) = %s, want false", got[0])
	}
}

// TestADeclaredTypeWithoutAnIntervalIsReadAsBefore: the conversions to a
// declared type that plan 039 records are those of intervals. A System.Quantity
// given an Integer through a parameter default or a tuple keeps answering what
// it did, as division by a Quantity is not defined here (backlog).
func TestADeclaredTypeWithoutAnIntervalIsReadAsBefore(t *testing.T) {
	const decls = `parameter Q System.Quantity default 2
parameter PT Tuple { q System.Quantity, x Interval<Long> } default Tuple { q: 2, x: Interval[1, null] }
define function T(t Tuple { q System.Quantity }): 2.0 / t.q
define function U(t Tuple { q System.Quantity, x Interval<Long> }): 2.0 / t.q
`
	expectClosedNull(t, decls, []closedNullRow{
		{"2.0 / Q", "1"},
		{"Q div 2", "1"},
		{"T(Tuple { q: 2 })", "1"},
		{"2.0 / PT.q", "1"},
		{"U(Tuple { q: 2, x: Interval[1, 2] })", "1"},
		{"end of PT.x", "9223372036854775807"},
		{"(convert Tuple { q: 2 } to Tuple { q System.Quantity }).q div 2", "1"},
		{"(convert {2} to List<System.Quantity>) = {2}", "true"},
	})
}

// TestEqualOverTwoClosedNullsOfAnUntoldType: "If the high bound of the interval
// is null and closed, the interval is interpreted to end at the maximum value of
// the point type" (ELM, Interval): two such bounds are the same point whichever
// type it is, so the other bound decides. Against a written maximum both types
// have to agree.
func TestEqualOverTwoClosedNullsOfAnUntoldType(t *testing.T) {
	const (
		high = "Interval[First({1}), null]"
		low  = "Interval[null, First({5})]"
	)
	expectClosedNull(t, "", []closedNullRow{
		{high + " = Interval(0, null]", "true"},
		{"Interval(0, null] = " + high, "true"},
		{high + " != Interval(0, null]", "false"},
		{high + " ~ Interval(0, null]", "true"},
		{"Interval(0, null] ~ " + high, "true"},
		{low + " = Interval[null, 6)", "true"},
		{"Interval[null, 6) = " + low, "true"},
		{low + " != Interval[null, 6)", "false"},
		{low + " ~ Interval[null, 6)", "true"},
		{high + " = Interval(1, null]", "false"},
		{"{" + high + "} = {Interval(0, null]}", "true"},
		{high + " = Interval(0, 2147483647]", "null"},
	})
}

// TestCollapseKeepsTheWrittenExtremeInEveryOrder: a closed null and the written
// extreme are one point (ELM, Interval), and collapse answers the written one in
// every order, also after a group whose two bounds are null.
func TestCollapseKeepsTheWrittenExtremeInEveryOrder(t *testing.T) {
	rows := []closedNullRow{}
	for _, c := range []struct{ a, b, min, max string }{
		{"1", "5", "-2147483648", "2147483647"},
		{"1L", "5L", "minimum Long", "9223372036854775807L"},
		{"1.0", "5.0", "-99999999999999999999.99999999", "99999999999999999999.99999999"},
		{"1 '1'", "5 '1'", "-99999999999999999999.99999999 '1'", "99999999999999999999.99999999 '1'"},
		{"@2020-01-01", "@2020-01-05", "@0001-01-01", "@9999-12-31"},
		{
			"@2020-01-01T00:00:00.000Z", "@2020-01-05T00:00:00.000Z",
			"@0001-01-01T00:00:00.000Z", "@9999-12-31T23:59:59.999Z",
		},
		{"@T01:00:00.000", "@T05:00:00.000", "@T00:00:00.000", "@T23:59:59.999"},
	} {
		for _, end := range []struct{ of, written, extreme string }{
			{"end of", "Interval[" + c.b + ", " + c.max + "]", c.max},
			{"start of", "Interval[" + c.min + ", " + c.a + "]", c.min},
		} {
			ivs := [3]string{"Interval[null, " + c.a + "]", "Interval[" + c.a + ", null]", end.written}
			for _, o := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
				list := "collapse {" + ivs[o[0]] + ", " + ivs[o[1]] + ", " + ivs[o[2]] + "}"
				rows = append(rows, closedNullRow{end.of + " First(" + list + ") = " + end.extreme, "true"})
			}
		}
	}
	expectClosedNull(t, "", rows)
}

// TestEveryElementTakesTheDeclaredType: a value given to a declared type is of
// that type in every element, also where the elements together were already
// inferred to be of it (CQL 1.5.3, Developer's Guide, Implicit Conversions).
func TestEveryElementTakesTheDeclaredType(t *testing.T) {
	const (
		longMax = "9223372036854775807L"
		tuples  = "{ Tuple { x: Interval[1, null] }, Tuple { x: Interval[1L, 3L] } }"
		list    = "{ Interval[1, null], Interval[1L, 3L] }"
		decls   = `parameter P List<Tuple { x Interval<Long> }> default { Tuple { x: Interval[1, 2] }, Tuple { x: Interval[1L, 3L] } }
parameter PN List<Tuple { x Interval<Long> }> default ` + tuples + `
parameter PL List<Interval<Long>> default ` + list + `
define function F(x List<Tuple { x Interval<Long> }>): First(x).x
define function G(x List<Interval<Long>>): First(x)
`
	)
	rows := make([]closedNullRow, 0, 9)
	rows = append(rows, closedNullRow{"((First(P)).x as Interval<Long>) is null", "false"})
	for _, iv := range []string{"First(PN).x", "First(PL)", "F(" + tuples + ")", "G(" + list + ")"} {
		rows = append(rows,
			closedNullRow{"end of " + iv, "9223372036854775807"},
			closedNullRow{iv + " = Interval[1, " + longMax + "]", "true"})
	}
	expectClosedNull(t, decls, rows)
}

// TestConvertToAnIntervalOfIntegers: convert "converts a value to a specific
// type" (CQL 1.5.3, Appendix B, Convert), so what it gives is an interval of
// Integers, which a cast to one takes and whose closed null is an Integer's.
func TestConvertToAnIntervalOfIntegers(t *testing.T) {
	const (
		ints  = "convert Interval[1L, 3L] to Interval<Integer>"
		open  = "(convert Interval[1L, null] to Interval<Integer>)"
		lists = "First(convert { Interval[1L, null] } to List<Interval<Integer>>)"
		tuple = "(convert Tuple { x: Interval[1L, null] } to Tuple { x Interval<Integer> }).x"
	)
	rows := make([]closedNullRow, 0, 8)
	rows = append(rows,
		closedNullRow{"end of (cast (" + ints + ") as Interval<Integer>)", "3"},
		closedNullRow{"(" + ints + ") is Interval<Long>", "false"})
	for _, iv := range []string{open, lists, tuple} {
		rows = append(rows,
			closedNullRow{iv + " = Interval[1, 2147483647]", "true"},
			closedNullRow{"end of " + iv, "2147483647"})
	}
	expectClosedNull(t, "", rows)
	expectWithoutAPlan(t, "", rows)
}

// TestADateIntervalTakesTheDeclaredDateTime: an interval of Dates given to a
// declared Interval<DateTime> is one of DateTimes wherever it is given, as
// ToDateTime converts it (CQL 1.5.3, Developer's Guide, Implicit Conversions),
// so its closed null is the maximum DateTime. A Date that is not in an interval
// is left as written inside a tuple.
func TestADateIntervalTakesTheDeclaredDateTime(t *testing.T) {
	const (
		open  = "Interval[@2020-01-01, null]"
		whole = "Interval[ToDateTime(@2020-01-01), maximum DateTime]"
		decls = `parameter P Tuple { x Interval<System.DateTime>, y System.Integer } default Tuple { x: ` + open + `, y: 1 }
parameter PL List<Tuple { x Interval<System.DateTime> }> default { Tuple { x: ` + open + ` } }
parameter PN Tuple { x List<Interval<System.DateTime>> } default Tuple { x: { ` + open + ` } }
parameter PD Tuple { x Interval<System.DateTime>, d System.DateTime } default Tuple { x: ` + open + `, d: @2020-01-01 }
define function F(a Tuple { x Interval<System.DateTime>, y System.Integer }): a.x
`
	)
	rows := make([]closedNullRow, 0, 25)
	rows = append(rows, closedNullRow{"PD.d is System.Date", "true"})
	unplanned := make([]closedNullRow, 0, 24)
	for _, iv := range []string{
		"P.x",
		"F(Tuple { x: " + open + ", y: 1 })",
		"First(PL).x",
		"First(PN.x)",
		"(convert " + open + " to Interval<System.DateTime>)",
		"(cast (convert " + open + " to Interval<System.DateTime>) as Interval<System.DateTime>)",
		"First(convert { " + open + " } to List<Interval<System.DateTime>>)",
		"(convert Tuple { x: " + open + " } to Tuple { x Interval<System.DateTime> }).x",
	} {
		rows = append(rows,
			closedNullRow{iv + " includes " + whole, "true"},
			closedNullRow{iv + " starts " + whole, "true"},
			closedNullRow{"(start of " + iv + ") is System.DateTime", "true"})
		unplanned = append(unplanned, rows[len(rows)-3:]...)
	}
	expectClosedNull(t, decls, rows)
	// With no semantic phase, and into an included library, the declared type
	// converts too.
	expectWithoutAPlan(t, decls, unplanned)

	engine := NewEngine(WithLibraryResolver(func(context.Context, string, string) (string, error) {
		return "library L version '1.0'\n" + decls, nil
	}))
	call := "L.F(Tuple { x: " + open + ", y: 1 }) includes " + whole
	if got := closedNullAnswers(t, engine, "include L version '1.0' called L\n", []string{call}); got[0] != "true" {
		t.Errorf("%s = %s, want true", call, got[0])
	}
}
