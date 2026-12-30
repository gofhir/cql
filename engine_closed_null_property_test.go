package cql

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The property of plan 039 (docs/plans/039-numeric-null-end-of-type.md, test 2):
// writing the minimum or the maximum where a closed null is changes no answer.
// "If the low bound of the interval is null and closed, the interval is
// interpreted to start at the minimum value of the point type" (CQL 1.5.3, ELM,
// Interval, https://cql.hl7.org/N1A/04-logicalspecification.html#interval).
// The two spellings are asked of the engine and compared with each other, so no
// reference engine and no expected value takes part.

type nullPropertyType struct {
	name, min, max string
	start          string // what `start of` answers where it is the minimum
	points         []string
	full           [2]string // the bounds of the interval with no null
}

// The types are in the order of conversion: of two, the later is the one the
// written extreme takes (Implicit Conversions).
const (
	propertyInteger = iota
	propertyLong
	propertyDecimal
	propertyDate
	propertyDateTime
	propertyTime
	propertyPercent // a Quantity of unit 1, which every number converts to
)

// temporalKind is a type that pairs only with itself.
func temporalKind(kind int) bool { return kind >= propertyDate && kind <= propertyTime }

var nullPropertyTypes = []nullPropertyType{
	propertyInteger: {
		"Integer", "-2147483648", "2147483647", "-2147483648",
		[]string{"1", "5", "-2147483648", "2147483647"},
		[2]string{"1", "5"},
	},
	propertyLong: {
		"Long", "minimum Long", "9223372036854775807L", "-9223372036854775808",
		[]string{"1L", "2147483647L", "9223372036854775807L"},
		[2]string{"1L", "2147483647L"},
	},
	propertyDecimal: {
		"Decimal", "-99999999999999999999.99999999", "99999999999999999999.99999999",
		"-99999999999999999999.99999999",
		[]string{"1.0", "2147483647.0", "99999999999999999999.99999999"},
		[2]string{"1.0", "2147483647.0"},
	},
	propertyDate: {
		"Date", "@0001-01-01", "@9999-12-31", "0001-01-01",
		[]string{"@2020-01-01", "@9999-12-31", "@0001-01-01"},
		[2]string{"@2020-01-01", "@2020-01-05"},
	},
	propertyDateTime: {
		"DateTime", "@0001-01-01T00:00:00.000Z", "@9999-12-31T23:59:59.999Z", "0001-01-01T00:00:00.000Z",
		[]string{"@2020-01-01T00:00:00.000Z", "@9999-12-31T23:59:59.999Z", "@0001-01-01T00:00:00.000Z"},
		[2]string{"@2020-01-01T00:00:00.000Z", "@2020-01-05T00:00:00.000Z"},
	},
	propertyTime: {
		"Time", "@T00:00:00.000", "@T23:59:59.999", "00:00:00.000",
		[]string{"@T01:00:00.000", "@T23:59:59.999", "@T00:00:00.000"},
		[2]string{"@T01:00:00.000", "@T05:00:00.000"},
	},
	propertyPercent: {
		"Quantity", "-99999999999999999999.99999999 '1'", "99999999999999999999.99999999 '1'",
		"-99999999999999999999.99999999 '1'",
		[]string{"1 '1'", "5 '1'"},
		[2]string{"1 '1'", "5 '1'"},
	},
}

// nullPropertyInterval is an interval of one type; an empty bound is a null,
// which is always closed here.
type nullPropertyInterval struct {
	kind                int
	low, high           string
	lowOpen, highClosed bool
}

// text writes the interval with its nulls left null, or, where extremes is not
// nil, written as the minimum and the maximum of that type.
func (i nullPropertyInterval) text(extremes *nullPropertyType) string {
	low, high := i.low, i.high
	if low == "" {
		low = "null"
		if extremes != nil {
			low = extremes.min
		}
	}
	if high == "" {
		high = "null"
		if extremes != nil {
			high = extremes.max
		}
	}
	opening, closing := "[", ")"
	if i.lowOpen {
		opening = "("
	}
	if i.highClosed {
		closing = "]"
	}
	return "Interval" + opening + low + ", " + high + closing
}

// noStart and noEnd are an open bound at the end of the type that it steps past,
// so that the interval holds no point and has no such point (backlog 1c66).
func (i nullPropertyInterval) noStart() bool {
	return i.high == "" && i.lowOpen && i.low == nullPropertyTypes[i.kind].max
}

func (i nullPropertyInterval) noEnd() bool {
	return i.low == "" && !i.highClosed && i.high == nullPropertyTypes[i.kind].min
}

func nullPropertyIntervals(kind int) []nullPropertyInterval {
	t := nullPropertyTypes[kind]
	var out []nullPropertyInterval
	for _, p := range t.points {
		for _, open := range []bool{false, true} {
			out = append(out, nullPropertyInterval{kind: kind, low: p, lowOpen: open, highClosed: true})
		}
		for _, closed := range []bool{true, false} {
			out = append(out, nullPropertyInterval{kind: kind, high: p, highClosed: closed})
		}
	}
	return append(out,
		nullPropertyInterval{kind: kind, low: t.full[0], high: t.full[1], highClosed: true},
		nullPropertyInterval{kind: kind, low: t.min, high: t.max, highClosed: true})
}

var nullPropertyUnary = []string{
	"start of %A", "end of %A", "width of %A", "Size(%A)", "Width(%A)", "(end of %A) + (end of %A)",
	"successor of (end of %A)", "First({end of %A}) + (end of %A)", "Size(First({%A}))",
	"end of First({%A})", "predecessor of (start of %A)",
}

var nullPropertyBinary = []string{
	"%A before %B", "%A after %B", "%A same or before %B", "%A same or after %B", "%A same as %B",
	"%A starts %B", "%A ends %B", "%A includes %B", "%A during %B", "%A properly includes %B",
	"%A properly included in %B", "%A = %B", "%A ~ %B", "%A != %B", "%A overlaps %B",
	"%A overlaps before %B", "%A overlaps after %B", "%A meets %B", "%A meets before %B",
	"%A meets after %B", "{%A} contains %B", "IndexOf({%A}, %B)", "Count(distinct {%A, %B})",
	"%A starts before start %B", "%A ends after end %B", "%A ends during %B",
	"end of (%A intersect %B)", "start of (%A union %B)", "(%A except %B) is null",
	"%A before start of %B", "end of %A in %B", "Count(collapse {%A, %B})", "Count({%A} union {%B})",
	"(%A intersect %B) ~ (%B intersect %A)", "First(collapse {%A, %B}) ~ %A", "(%A intersect %B) = %A",
	"First({%A, %B}) same as %B", "(if true then %A else %B) ends %B", "end of Coalesce(%A, %B)",
	"First(collapse {%A, %B}) ends %B", "First(collapse {%B, %A}) starts %B",
}

// The phrases that read one comparand by itself, whose extreme is that of its
// own type and not of the type the two have in common.
var nullPropertyOwnType = map[string]struct{ a, b bool }{
	"%A starts before start %B": {true, true},
	"%A ends after end %B":      {true, true},
	"%A ends during %B":         {a: true},
	"end of %A in %B":           {a: true},
	"%A before start of %B":     {b: true},
}

// nullPropertyCase is one question in its two spellings.
type nullPropertyCase struct {
	operator      string
	a, b          nullPropertyInterval // b is the zero value for a unary operator
	unary         bool
	nulls, filled string
	// joins asks whether a union or a collapse makes one interval of the two,
	// written; empty where they cannot leave two nulls.
	joins string
}

func (c nullPropertyCase) commonType() int { return max(c.a.kind, c.b.kind) }

// bothOfIntegers is a pair whose two nulls a union still knows the type of.
func (c nullPropertyCase) bothOfIntegers() bool { return c.commonType() <= propertyLong }

// leavesBothNull is a pair whose union has both bounds null as written: at each
// end one of the two is null, and the other does not write the extreme of the
// type, which would stay in its place (plan 039, design 9).
func (c nullPropertyCase) leavesBothNull() bool {
	t := nullPropertyTypes[c.commonType()]
	// The extreme Decimal is that of a Quantity too, once converted.
	same := []nullPropertyType{t}
	if c.commonType() == propertyPercent {
		same = append(same, nullPropertyTypes[propertyDecimal])
	}
	writesMin := func(i nullPropertyInterval) bool {
		return !i.lowOpen && slices.ContainsFunc(same, func(t nullPropertyType) bool { return i.low == t.min })
	}
	writesMax := func(i nullPropertyInterval) bool {
		return i.highClosed && slices.ContainsFunc(same, func(t nullPropertyType) bool { return i.high == t.max })
	}
	return (c.a.low == "" || c.b.low == "") && !writesMin(c.a) && !writesMin(c.b) &&
		(c.a.high == "" || c.b.high == "") && !writesMax(c.a) && !writesMax(c.b)
}

// leavesTwoNulls is a pair a union or a collapse may join into
// Interval[null, null].
func (c nullPropertyCase) leavesTwoNulls() bool {
	return c.a.low == "" && c.b.high == "" || c.a.high == "" && c.b.low == ""
}

func nullPropertyUnaryCases() []nullPropertyCase {
	var cases []nullPropertyCase
	for kind := range nullPropertyTypes {
		for _, a := range nullPropertyIntervals(kind) {
			for _, op := range nullPropertyUnary {
				if temporalKind(kind) && (strings.Contains(op, "+") || strings.Contains(op, "idth") || strings.Contains(op, "Size")) {
					continue
				}
				cases = append(cases, nullPropertyCase{
					operator: op, a: a, unary: true,
					nulls:  strings.ReplaceAll(op, "%A", a.text(nil)),
					filled: strings.ReplaceAll(op, "%A", a.text(&nullPropertyTypes[kind])),
				})
			}
		}
	}
	return cases
}

// nullPropertyBinaryCases asks every operator of a sample of the pairs, which
// keeps every type, operator and extreme: every fourth operator of a pair of one
// type, and every second one of every third pair of two types. All the pairs take
// twice as long to parse.
func nullPropertyBinaryCases() []nullPropertyCase {
	var cases []nullPropertyCase
	for first := range nullPropertyTypes {
		for second := range nullPropertyTypes {
			if first != second && (temporalKind(first) || temporalKind(second)) {
				continue
			}
			for i, a := range nullPropertyIntervals(first) {
				for j, b := range nullPropertyIntervals(second) {
					if first != second && (i+j)%3 != 0 {
						continue
					}
					for k, op := range nullPropertyBinary {
						if first == second && (i+j+k)%4 != 0 || first != second && (i+k)%2 != 0 {
							continue
						}
						cases = append(cases, nullPropertyPair(op, a, b))
					}
				}
			}
		}
	}
	return cases
}

func nullPropertyPair(op string, a, b nullPropertyInterval) nullPropertyCase {
	common := &nullPropertyTypes[max(a.kind, b.kind)]
	extremesOfA, extremesOfB := common, common
	if own := nullPropertyOwnType[op]; own.a || own.b {
		if own.a {
			extremesOfA = &nullPropertyTypes[a.kind]
		}
		if own.b {
			extremesOfB = &nullPropertyTypes[b.kind]
		}
	}
	spell := func(x, y string) string { return strings.NewReplacer("%A", x, "%B", y).Replace(op) }
	c := nullPropertyCase{
		operator: op, a: a, b: b,
		nulls:  spell(a.text(nil), b.text(nil)),
		filled: spell(a.text(extremesOfA), b.text(extremesOfB)),
	}
	if c.leavesTwoNulls() {
		c.joins = "Count(collapse {" + a.text(common) + ", " + b.text(common) + "}) = 1"
	}
	return c
}

// nullPropertyLimit is a class of differences the plan writes down. joined is
// the answer of the case to its joins.
type nullPropertyLimit struct {
	reason string
	holds  func(c nullPropertyCase, nulls, filled string, joined bool) bool
}

var nullPropertyLimits = []nullPropertyLimit{
	{
		"a union or an intersection of a Decimal and a Quantity gives a Decimal without unit, as with no null",
		func(c nullPropertyCase, nulls, filled string, _ bool) bool {
			mixed := c.a.kind == propertyDecimal && c.b.kind == propertyPercent ||
				c.a.kind == propertyPercent && c.b.kind == propertyDecimal
			return mixed && (c.operator == "start of (%A union %B)" || c.operator == "end of (%A intersect %B)") &&
				nulls+" '1'" == filled
		},
	},
	{
		"1c63: a union or a collapse left Interval[null, null], of a type other than Integer and Long",
		func(c nullPropertyCase, nulls, filled string, joined bool) bool {
			if nulls != "null" || !joined || c.bothOfIntegers() || !c.leavesBothNull() {
				return false
			}
			// Written, the result runs from the minimum to the maximum.
			switch c.operator {
			case "start of (%A union %B)":
				return filled == nullPropertyTypes[c.commonType()].start
			// To end or start the other it would have to run to both too.
			case "First(collapse {%A, %B}) ends %B", "First(collapse {%B, %A}) starts %B":
				return filled == "false"
			}
			return false
		},
	},
	{
		"1c66: an interval open at the end of its type holds no point, and its Start or End is null",
		func(c nullPropertyCase, nulls, filled string, _ bool) bool {
			if nulls != "null" || filled != "true" && filled != "false" {
				return false
			}
			// The point of each interval that the operator reads is missing.
			switch c.operator {
			case "%A before %B", "%A same or before %B", "%A before start of %B":
				return c.a.noEnd() || c.b.noStart()
			case "%A after %B", "%A same or after %B":
				return c.a.noStart() || c.b.noEnd()
			}
			return false
		},
	},
}

// nullPropertyLimitOf is the index of the limit a difference falls in, or -1.
func nullPropertyLimitOf(c nullPropertyCase, nulls, filled string, joined bool) int {
	return slices.IndexFunc(nullPropertyLimits, func(l nullPropertyLimit) bool {
		return l.holds(c, nulls, filled, joined)
	})
}

// TestTheLimitsOfTheNullProperty holds each class to its reason: a difference
// next to one, that the reason does not give, is in none.
func TestTheLimitsOfTheNullProperty(t *testing.T) {
	high := func(kind int, low string, open bool) nullPropertyInterval {
		return nullPropertyInterval{kind: kind, low: low, lowOpen: open, highClosed: true}
	}
	low := func(kind int, high string, closed bool) nullPropertyInterval {
		return nullPropertyInterval{kind: kind, high: high, highClosed: closed}
	}
	// (2147483647.0, null] and [null, 1.0) do not overlap or meet.
	apart := nullPropertyPair("First(collapse {%B, %A}) starts %B",
		low(propertyDecimal, "1.0", false), high(propertyDecimal, "2147483647.0", true))
	const maxDate = "@9999-12-31"
	for _, r := range []struct {
		name          string
		c             nullPropertyCase
		nulls, filled string
		joined        bool
		want          int
	}{
		{
			"a union that leaves two nulls",
			nullPropertyPair("start of (%A union %B)", low(propertyDate, "@2020-01-01", true), high(propertyDate, "@2020-01-01", false)),
			"null", "0001-01-01", true, 1,
		},
		{
			"a union where a written minimum stays",
			nullPropertyPair("start of (%A union %B)", low(propertyDate, "@2020-01-01", true), high(propertyDate, "@0001-01-01", false)),
			"null", "0001-01-01", true, -1,
		},
		{"a collapse that joins", apart, "null", "false", true, 1},
		{"disjoint intervals", apart, "null", "false", false, -1},
		{
			"a ~ of intervals that are not Dates",
			nullPropertyPair("First(collapse {%A, %B}) ~ %A", high(propertyDecimal, "1.0", false), low(propertyDecimal, "5.0", true)),
			"false", "true", true, -1,
		},
		{
			"before reads the start of the right interval",
			nullPropertyPair("%A before %B", low(propertyDate, "@2020-01-01", true), high(propertyDate, maxDate, true)),
			"null", "false", false, 2,
		},
		{
			"before does not read the start of the left interval",
			nullPropertyPair("%A before %B", high(propertyDate, maxDate, true), low(propertyDate, "@2020-01-01", true)),
			"null", "false", false, -1,
		},
		{
			"after does not read the start of the right interval",
			nullPropertyPair("%A after %B", low(propertyDate, "@2020-01-01", true), high(propertyDate, maxDate, true)),
			"null", "false", false, -1,
		},
	} {
		if got := nullPropertyLimitOf(r.c, r.nulls, r.filled, r.joined); got != r.want {
			t.Errorf("%s: limit %d, want %d", r.name, got, r.want)
		}
	}
}

var intervalSelector = regexp.MustCompile(`Interval[\[(][^\])]*[\])]`)

// nullPropertyAnswers asks the expressions with each interval written once, in a
// definition they name. Nearly all the time goes to parsing, and an interval is
// in hundreds of expressions: written in each, the test took over two minutes in
// CI, with the race detector. An expression of one interval has it written in it.
func nullPropertyAnswers(t *testing.T, exprs []string) []string {
	t.Helper()
	engine := NewEngine()
	answers := make([]string, 0, len(exprs))
	for part := range slices.Chunk(exprs, 400) {
		names := map[string]string{}
		var preamble strings.Builder
		named := make([]string, len(part))
		for i, expr := range part {
			if len(intervalSelector.FindAllString(expr, 2)) < 2 {
				named[i] = expr
				continue
			}
			named[i] = intervalSelector.ReplaceAllStringFunc(expr, func(selector string) string {
				if names[selector] == "" {
					names[selector] = "I" + strconv.Itoa(len(names))
					preamble.WriteString("define " + names[selector] + ": " + selector + "\n")
				}
				return names[selector]
			})
		}
		answers = append(answers, closedNullAnswers(t, engine, preamble.String(), named)...)
	}
	return answers
}

// The floor of the comparisons whose written spelling is not an error, so that a
// change that breaks the written side does not pass by comparing nothing.
const nullPropertyFloor = 27000

// TestAClosedNullWrittenAsTheExtremeChangesNoAnswer fails on any difference
// outside the written limits, and on a limit no difference is left for.
func TestAClosedNullWrittenAsTheExtremeChangesNoAnswer(t *testing.T) {
	parallelUnlessRewriting(t)
	cases := slices.Concat(nullPropertyUnaryCases(), nullPropertyBinaryCases())
	// Each expression is asked once: an interval with no null is spelled one way.
	index := map[string]int{}
	var exprs []string
	for _, c := range cases {
		for _, expr := range []string{c.nulls, c.filled, c.joins} {
			if _, seen := index[expr]; !seen && expr != "" {
				index[expr] = len(exprs)
				exprs = append(exprs, expr)
			}
		}
	}
	answers := nullPropertyAnswers(t, exprs)

	used := make([]int, len(nullPropertyLimits))
	compared, failures := 0, 0
	for _, c := range cases {
		nulls, filled := answers[index[c.nulls]], answers[index[c.filled]]
		if filled == "error" { // not an interval once written
			continue
		}
		compared++
		if nulls == filled {
			continue
		}
		joined := c.joins != "" && answers[index[c.joins]] == "true"
		limit := nullPropertyLimitOf(c, nulls, filled, joined)
		if limit >= 0 {
			used[limit]++
			// An allowed difference stays allowed for these two answers only.
			for _, other := range [][2]string{{"null", filled}, {"7", filled}, {nulls, "null"}, {nulls, "7"}} {
				if other != [2]string{nulls, filled} && other[0] != other[1] &&
					nullPropertyLimitOf(c, other[0], other[1], joined) >= 0 {
					t.Errorf("%s: a limit, as %d does, also allows %s next to %s", c.nulls, limit, other[0], other[1])
				}
			}
			continue
		}
		failures++
		if failures <= 20 {
			t.Errorf("%s = %s\n\twritten: %s = %s", c.nulls, nulls, c.filled, filled)
		}
	}
	summary := make([]string, len(nullPropertyLimits))
	for i, n := range used {
		summary[i] = fmt.Sprintf("%d: %s", n, nullPropertyLimits[i].reason)
		if n == 0 {
			t.Errorf("no difference is left for the limit %q", nullPropertyLimits[i].reason)
		}
	}
	t.Logf("%d comparisons, limits:\n%s", compared, strings.Join(summary, "\n"))
	if failures > 0 {
		t.Errorf("%d differences outside the written limits", failures)
	}
	if compared < nullPropertyFloor {
		t.Errorf("only %d comparisons, want at least %d", compared, nullPropertyFloor)
	}
}
