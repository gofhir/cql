#!/bin/sh
# Mutations of what plan 039 holds (docs/plans/039-numeric-null-end-of-type.md): a
# closed null bound is the minimum or the maximum of its point type (CQL 1.5.3,
# ELM, Interval), and unknown where the type is not. Each mutation is applied to a
# copy of the repository; the commands it names have to fail, and their output has
# to say why.
# Usage: sh scripts/mutations/039-closed-null.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-039.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()

TY = "types/closed_null.go"
IV = "types/interval.go"
FI = "funcs/interval.go"
OV = "funcs/interval_overlaps.go"
CO = "funcs/interval_collapse.go"
TA = "funcs/timing_advanced.go"
EITHER = "funcs/closed_null.go"
EV = "eval/evaluator.go"
IR = "eval/integer_range.go"
SEMA = "sema/convert.go"
WI = "funcs/interval_set.go"


def test(name, package=".", text="want"):
    return (["go", "test", "-count=1", "-failfast", "-run", "^" + name + "$", package], text)


BY_HAND = test("TestAClosedNullIsTheEndOfItsTypeByHand")
NUMERIC = test("TestAClosedNullBetweenNumericTypes")
VALUE = test("TestAClosedNullKeepsItsTypeWithTheValue")
SECOND = test("TestAClosedNullOfTheSecondReview")
THIRD = test("TestAClosedNullOfTheThirdReview")
INTEGER = test("TestLimitAnIntegerWithoutCertainty")
QUANTITY = test("TestLimitAQuantityExtremeHasUnitOne")
EXTREME = test("TestExtreme", "./types")
COMMON = test("TestCommonPoint", "./types")
CLOSED = test("TestClosedPair", "./types", "open null")
PAIRED = test("TestClosedPair", "./types", "Long next to Integer")
LIST = test("TestCollapseReadsTheTypeOfTheWholeList", "./funcs")
FUNCTION = test("TestAClosedNullOfAFunctionWithoutTheSemanticPhase", ".", "without a plan")

LONG_MAX = "\t\t\tif maximum {\n\t\t\t\treturn fptypes.NewInteger(math.MaxInt64)\n\t\t\t}\n"
INT_MAX = "\t\t\tif maximum {\n\t\t\t\treturn fptypes.NewInteger(math.MaxInt32)\n\t\t\t}\n"
ONE_UNIT = 'return fptypes.NewQuantityFromDecimal(extremeDecimal(maximum), "1")'
AND = "\treturn threeValuedAnd(same, in), nil\n"

NEGATED = test("TestAClosedNullFromTheReferenceELM", text="-2147483648")
OVERFLOWS = test("TestAClosedNullOverflows")
IMPORTED = test("TestAClosedNullFromTheReferenceELM", text="width of")
APART = test("TestEqualOverOpenNullsThatCannotMeet")

# name, (path, old, new), commands with the text each failure has to hold
mutations = [
    ("a negated literal of imported ELM tells no type",
     (IR, "neg.Operator == ast.OpNegate {", "neg.Operator == ast.OpNegate && false {"), [NEGATED]),
    ("a width or a size of Integers goes past their 32 bits",
     (WI, "if interval.OfIntegers() && (", "if interval.Low == nil && ("), [IMPORTED, OVERFLOWS]),
    ("an open null that the other side cannot be leaves `=` unknown",
     (EV, "a.PointsApart(b) {", "a.PointsApart(b) && false {"), [APART]),
    ("an Integer interval takes the extreme of Long",
     (TY, INT_MAX, INT_MAX.replace("MaxInt32", "MaxInt64")), [EXTREME, BY_HAND]),
    ("a Long interval takes the extreme of Integer",
     (TY, LONG_MAX, LONG_MAX.replace("MaxInt64", "MaxInt32")), [EXTREME, BY_HAND]),
    ("a type that is not known is taken for Integer",
     (TY, "switch i.pointType() {", "switch max(i.pointType(), PointInteger) {"), [EXTREME]),
    ("the extreme of a Quantity takes the unit of the other bound",
     (TY, ONE_UNIT, ONE_UNIT.replace('"1"', "sample.(fptypes.Quantity).Unit()")), [EXTREME, QUANTITY]),
    ("two intervals are not paired in one type",
     (TY, "\ta.Point, b.Point = t, t\n", "\t_ = t\n"), [PAIRED, NUMERIC]),
    ("an interval with nothing to tell its type is taken for the other's",
     (TY, "case a.untyped() || b.untyped():", "case false:"), [COMMON]),
    ("an open null is read as closed",
     (TY, "if low == nil && i.LowClosed {", "if low == nil {"), [CLOSED]),
    ("an Integer that is not certain is taken as one",
     (IR, "case ok && isIntegerType(t.Point) && e.certainWidth(n, certainty{}):",
      "case ok && isIntegerType(t.Point):"), [INTEGER]),
    ("a promotion to Long loses the type",
     (EV, "if long := ofLongs(iv); long.Point != iv.Point {\n\t\t\t\treturn long, true\n\t\t\t}\n", ""), [VALUE]),
    ("sema does not record the promotion of an interval of Integers to Long",
     (SEMA, " || Equal(f.Point, Integer) && Equal(t.Point, Long)", ""), [VALUE]),
    ("a promotion to Decimal keeps the type of Long",
     (EV, "return iv.WithBounds(low, high).OfPoint(cqltypes.PointUnknown), true",
      "return iv.WithBounds(low, high), true"), [SECOND]),
    ("one extreme answers where the type is one of two",
     (EITHER, "\t\treturn nil, err\n\t}\n\treturn short, nil\n", "\t\treturn short, err\n\t}\n\treturn short, nil\n"), [SECOND]),
    ("a list takes the type of its first two intervals",
     (OV, "range ivs[1:] {", "range ivs[1:2] {"), [LIST]),
    ("a tie of intersect keeps the null",
     (OV, "\t\tcase x.value == nil:\n\t\t\treturn y, true, nil // the extreme as written, which a wider type keeps\n", ""), [SECOND]),
    ("a tie at the low of collapse keeps the null",
     (CO, "g.iv.Low = h.iv.Low // the same point, written out", "_ = h // the same point, written out"), [THIRD]),
    ("a tie at the high of collapse keeps the null",
     (CO, "|| b.HighClosed && isExtremeOf(o.typed(b), a.High, a.HighClosed, true)", ""), [THIRD]),
    ("the argument of a function is not converted",
     (EV, "val, _ = e.asDeclared(val, fd.Operands[i].Type, child.Library, false)", "_ = i"), [FUNCTION]),
    ("contains reads a closed null as its extreme",
     (IV, "\t\tif i.HighClosed {\n\t\t\treturn true, nil\n\t\t}\n",
      "\t\tif i.HighClosed {\n\t\t\tcmp, err := CompareTemporal(point, i.Extreme(true))\n\t\t\treturn cmp <= 0, err\n\t\t}\n"), [QUANTITY]),
    ("starts and ends ask only for the same point",
     (TA, AND, "\t_ = in\n\treturn same, nil\n"), [BY_HAND]),
    ("starts and ends ask only for the other end within",
     (TA, AND, "\t_ = same\n\treturn in, nil\n"), [BY_HAND]),
]

# The findings of the code review.
WIDER = test("TestContainsAPointOfAWiderType", "./funcs", "want null")
CALLER = test("TestCollapseLeavesTheListOfTheCaller", "./funcs", ", was ")
DEFAULT = test("TestAParameterDefaultTakesTheDeclaredType")
UNRECORDED = test("TestADeclaredTypeWhereThePhaseRecordsNothing")
MARKED = test("TestAnIntervalOfDecimalsIsNotMarkedLong", text="want unknown")
OUR_ELM = test("TestAClosedNullFromOurELM", text="from our ELM")
CAST = test("TestCastBetweenIntervalsOfIntegerAndLong", text="want error")
NO_MAXIMUM = test("TestEqualOverAClosedNullNoMaximumReaches")
CLASSES = test("TestTheLimitsOfTheNullProperty", text="disjoint intervals")

mutations += [
    ("contains reads an open end at the maximum of a narrower type than the point's",
     (IV, "i, comp = i.sharedWith(comp)", "i, comp = i, comp"), [WIDER]),
    ("collapse writes in the list of its caller",
     (CO, "promoteIntervals(slices.Clone(intervals)...)", "promoteIntervals(slices.Clip(intervals)...)"), [CALLER]),
    ("a tuple does not take the types it declares",
     (IR, "out[el.Name] = declared", "out[el.Name], _ = tuple.Elements[el.Name], declared"), [UNRECORDED]),
    ("a parameter default does not take the declared type",
     (EV, "result, _ = e.asDeclared(result, p.Type, e.ctx.Library, false)", "_ = p"), [UNRECORDED]),
    ("an interval of Decimals is marked Long",
     (IR, "case fptypes.Decimal, fptypes.Quantity:\n\t\t\treturn iv\n",
      "case fptypes.Decimal, fptypes.Quantity:\n\t\t\treturn iv.OfPoint(cqltypes.PointLong)\n"), [MARKED]),
    ("a convert to Decimal needs the semantic phase",
     (IR, "return promoteNumbersIn(iv, &sema.Interval{Point: sema.Decimal})", "return v, false"), [OUR_ELM]),
    ("a cast between intervals of Integers and of Longs gives a value",
     (EV, "ok && otherPoint(iv, t) {\n\t\t\treturn nil, errors", "ok && otherPoint(iv, t) && false {\n\t\t\treturn nil, errors"), [CAST]),
    ("a closed null of an Integer or a Long is not told apart from another value",
     (EV, "|| openNull(r) || cqltypes.EitherPoint(l, r) {", "|| openNull(r) {"), [NO_MAXIMUM]),
    ("a class of the property takes intervals that do not join",
     ("engine_closed_null_property_test.go", "|| !joined ||", "||"), [CLASSES]),
]

# The oracle of the area closednull (scripts/closednull-area.py).
AREA = "scripts/closednull-area.py"
AREA_CHECK = ["python3", "-I", AREA, "--check", "testdata/snapshots/closednull.answers.tsv"]


def refusal(name, old, new, row):
    return ("the oracle " + name, (AREA, old, new), [(AREA_CHECK, "not modeled and not refused: " + row)])


def oracle(name, old, new, text="disagreements"):
    return ("the oracle " + name, (AREA, old, new), [(AREA_CHECK, text)])


mutations += [
    ("the check of the closednull area does not see an answer that changes",
     ("testdata/snapshots/closednull.answers.tsv", "\nD1\tInteger 2147483647", "\nD1\tInteger 1"),
     [(AREA_CHECK, "D1:")]),
    oracle("reads a closed null low bound at the maximum",
           "    elif iv.lc:\n        start = extreme(kind, 0)", "    elif iv.lc:\n        start = extreme(kind, 1)"),
    oracle("gives Long the extremes of Integer", '"Long": (Decimal(-2**63), Decimal(2**63 - 1)),',
           '"Long": (Decimal(-2**31), Decimal(2**31 - 1)),'),
    oracle("does not pair the types of two operands", "return max(got, key=NUMERIC.index)",
           "return min(got, key=NUMERIC.index)"),
    oracle("gives the maximum Quantity no unit", 'unit="1" if kind == "Quantity" else None,', "unit=None,"),
    oracle("reads an open null low bound as closed", "    elif iv.lc:\n        start = extreme(kind, 0)",
           "    else:\n        start = extreme(kind, 0)"),
    oracle("compares at a closed null in contains", "above = True if low is None and iv.lc else le(start, p)",
           "above = le(start, p)"),
    oracle("keeps the null on a tie with the written extreme", "return mine if mine[0] is not None else other",
           "return mine if mine[0] is None else other"),
    oracle("does not null a result past its type",
           "    if lo < EXTREMES[kind][0] or hi > EXTREMES[kind][1]:\n        return None\n", ""),
    ("the check of the closednull area does not see the type of a point",
     ("testdata/snapshots/closednull.answers.tsv", "\nD1\tInteger 2147483647", "\nD1\tDecimal 2147483647"),
     [(AREA_CHECK, "D1:")]),
    ("the check of the closednull area does not see the type of a bound",
     ("testdata/snapshots/closednull.answers.tsv", "\nD103\tInterval[Integer 1, null]",
      "\nD103\tInterval[Decimal 1, null]"),
     [(AREA_CHECK, "D103:")]),
    oracle("counts the nulls of a list", "len([x for x in elements(args[0]) if not absent(x)])", "len(args[0])",
           "the oracle answers"),
    refusal("answers for an interval written with two nulls",
            '                raise Refused("an interval written with two nulls (backlog 1c63)")\n',
            '                kinds = kinds or ["Integer"]\n', "Interval[null, null] is null"),
    refusal("answers for an open bound with no successor",
            '        raise Refused("an open bound with no successor or predecessor (backlog 1c66)")',
            "        pass", "start of Interval(2147483647, null]"),
    refusal("answers for an interval that ends before it starts",
            '        raise Refused("an interval that ends before it starts (backlog 1c66)")',
            "        pass", "Interval[5, 1] contains 3"),
    refusal("answers ~ with an unknown bound", '            raise Refused("~ with an unknown bound")',
            "            pass", "Interval[1, null) ~ Interval[1, 5]"),
    refusal("answers a set operator over an open null", '        raise Refused(f"{op} with an open null")',
            "        pass", "Interval[1, null] union Interval[5, null)"),
]

# The findings of the second review.
CONVERT = "sema/convert.go"
CHECK = "sema/check.go"
PROPERTY = "engine_closed_null_property_test.go"
MODEL = test("TestTheModelsQuantityIsNotConverted")
WALK = test("TestAWalkOnlyWhereAConversionIsRecorded", text="allocations for")
TIES = test("TestCollapseKeepsTheWrittenExtremeAtBothEnds")
EITHER_PHRASE = test("TestAnUnknownIntegerOrLongAnswersWhatBothGive")
WRITTEN = test("TestTheLimitsOfTheNullProperty", text="written minimum stays")
LOOSE = test("TestAClosedNullWrittenAsTheExtremeChangesNoAnswer", text="also allows")
mutations += [
    ("a default does not record its numeric promotion",
     (CHECK, "!IsUnknown(got) && marksPoints(want) {", "!IsUnknown(got) && false {"),
     [DEFAULT]),
    ("a promotion does not enter a tuple", (EV, "promoted, changed := promoteNumbersIn(tuple.Elements[el.Name], el.Type)",
                                        "promoted, changed := tuple.Elements[el.Name], false"), [DEFAULT]),
    ("the model's Quantity is converted", (IR, ' && (n.Namespace != "" || !usesModel(lib)):', ":"), [MODEL]),
    ("an unchanged interval is boxed again", (IR, "return v, false\n\tcase declared == cqltypes.PointInteger", "return ofLongs(iv), false\n\tcase declared == cqltypes.PointInteger"), [WALK]),
    ("an included library's argument is not converted", (EV, "unrecorded := owner != nil || ", "unrecorded := "), [UNRECORDED]),
    ("closures that differ answer without both types",
     (EV, " && !cqltypes.EitherPoint(l, r) {", " {"), [EITHER_PHRASE]),
    ("a point is held more than by one of the two types",
     (EV, "types = []cqltypes.PointType{cqltypes.PointInteger, cqltypes.PointLong}",
      "types = []cqltypes.PointType{cqltypes.PointInteger}"), [EITHER_PHRASE]),
    ("a known type is read as either of the two", (EV, "cqltypes.EitherPoint(iv, iv) && ", ""), [BY_HAND]),
    ("a class takes a union where a written minimum stays", (PROPERTY, " || !c.leavesBothNull()", ""), [WRITTEN]),
    ("a class takes any written answer",
     (PROPERTY, "return filled == nullPropertyTypes[c.commonType()].start", "return true"), [LOOSE]),
    oracle("reads an engine answer with no type", "if pinned and head[0]", "if head[0]", "answered matches"),
    oracle("walks a null list", "    if absent(v):\n        return []\n", "", "Refused"),
]

# The findings of the third review.
CHECK_TEST = test("TestADeclaredTypeWithoutAnIntervalIsReadAsBefore")
UNTOLD = test("TestEqualOverTwoClosedNullsOfAnUntoldType")
ORDERS = test("TestCollapseKeepsTheWrittenExtremeInEveryOrder")
EVERY = test("TestEveryElementTakesTheDeclaredType")
INTEGERS = test("TestConvertToAnIntervalOfIntegers")
DATETIMES = test("TestADateIntervalTakesTheDeclaredDateTime")
PROPERTY_TEST = test("TestAClosedNullWrittenAsTheExtremeChangesNoAnswer", text="written:")

mutations += [
    ("a tuple element with no interval takes the declared type",
     (EV, "if !sema.HoldsInterval(el.Type) {\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\tpromoted, changed := promoteNumbersIn",
      "if false {\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\tpromoted, changed := promoteNumbersIn"), [CHECK_TEST]),
    ("a group of every point joins nothing where only what meets is joined",
     (CO, "case !openNullLow && g.unbounded && g.iv.Low == nil && g.iv.LowClosed:", "case false:"), [ORDERS]),
    ("two closed nulls of an untold type leave `=` unknown",
     (EV, "sameHigh := l.High == nil && r.High == nil &&", "sameHigh := false &&"), [UNTOLD]),
    ("a group of two null bounds has no type",
     (CO, "iv.Low = o.sample\n", "iv.Low = nil\n"), [ORDERS]),
    ("a value already inferred to be of the declared type is not converted",
     (CHECK, "!DatePromotion(got, conv.Target) && marksPoints(conv.Target) {",
      "!DatePromotion(got, conv.Target) && false {"),
     [EVERY]),
    ("a convert to Integer does not say so",
     (IR, "case declared == cqltypes.PointInteger && converted:", "case declared == cqltypes.PointInteger && converted && false:"),
     [INTEGERS]),
    ("a Date interval in a tuple stays one of Dates",
     (EV, "promoted, changed, err := e.promoteDatesIn(tuple.Elements[el.Name], el.Type)",
      "promoted, changed, err := tuple.Elements[el.Name], false, error(nil)"), [DATETIMES]),
    ("a declared DateTime needs the semantic phase",
     (IR, "return out, changed\n", "_, _ = out, changed\n\t\treturn v, false\n"), [DATETIMES]),
    ("a closed null of a DateTime or a Time has no extreme",
     (TY, "return ExtremeLike(sample, maximum)",
      "if _, ok := sample.(fptypes.Date); !ok {\n\t\treturn nil\n\t}\n\treturn ExtremeLike(sample, maximum)"),
     [PROPERTY_TEST]),
]

# A preserved null or a written offset that changes is another answer.
ANSWERS = "testdata/snapshots/closednull.answers.tsv"
D530 = "\nD530\tDateTime 9999-12-31T23:59:59.999"


def altered(name, old, new, row):
    return ("the check of the closednull area does not see " + name, (ANSWERS, old, new), [(AREA_CHECK, row + ":")])


mutations += [
    altered("a preserved null written as the maximum", "\nD103\tInterval[Integer 1, null]",
            "\nD103\tInterval[Integer 1, Integer 2147483647]", "D103"),
    altered("a preserved null that opens", "\nD103\tInterval[Integer 1, null]", "\nD103\tInterval[Integer 1, null)", "D103"),
    altered("an extreme that loses its offset", D530 + "Z", D530, "D530"),
    altered("bounds that take an offset",
            "\nD553\tInterval[DateTime 2020-01-01T10:00:00.000, DateTime 2020-01-05T10:00:00.000]",
            "\nD553\tInterval[DateTime 2020-01-01T10:00:00.000-08:00, DateTime 2020-01-05T10:00:00.000+08:00]", "D553"),
]

CLEAN_ENV = {k: v for k, v in os.environ.items() if not k.startswith("GITHUB_")}



def fresh_copy():
    copy = os.path.join(work, "copy")
    shutil.rmtree(copy, ignore_errors=True)
    for f in files:
        src = os.path.join(repo, f)
        if os.path.isfile(src):
            os.makedirs(os.path.dirname(os.path.join(copy, f)), exist_ok=True)
            shutil.copy2(src, os.path.join(copy, f))
    return copy


# Every command passes on an unmutated copy, or the mutations prove nothing.
baseline = fresh_copy()
for command in {tuple(c) for m in mutations for c, _ in m[2]}:
    r = subprocess.run(list(command), cwd=baseline, capture_output=True, text=True, env=CLEAN_ENV)
    if r.returncode != 0:
        print(f"BASELINE FAILS: {' '.join(command)}\n{r.stdout[-2000:]}{r.stderr[-2000:]}")
        sys.exit(2)
print("baseline  passes")

survived = 0
for name, (path, old, new), expectations in mutations:
    copy = fresh_copy()
    target = os.path.join(copy, path)
    source = "\n" + open(target).read()
    if source.count(old) != 1:
        print(f"NOT APPLIED  {name}: {path}: found {source.count(old)} times")
        survived += 1
        continue
    open(target, "w").write(source.replace(old, new)[1:])
    caught = True
    for command, text in expectations:
        r = subprocess.run(command, cwd=copy, capture_output=True, text=True, env=CLEAN_ENV)
        output = r.stdout + r.stderr
        if "build failed" in output or "[setup failed]" in output:
            print(f"BUILD FAILED {name}: a mutation that does not compile proves nothing\n{output[-1500:]}")
            caught = False
        elif r.returncode == 0 or text not in output:
            print(f"SURVIVED     {name}: {' '.join(command[-3:])} expected a failure saying {text!r}\n{output[-1500:]}")
            caught = False
    if caught:
        print(f"caught       {name}")
    else:
        survived += 1
sys.exit(1 if survived else 0)
PY
