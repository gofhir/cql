#!/bin/sh
# Mutations of what plan 037 holds (docs/plans/037-timing-boundary-words.md): the words
# starts, ends, start and end of a timing phrase are start of and end of, `before` and
# `after` read the starting and ending points, and the ELM and the date filter follow
# (CQL 1.5.3, Timing Phrases; Appendix B, Before and After). Each mutation is applied to
# a copy of the repository; the commands it names have to fail, and their output has to
# say why. A command is run from the cheapest.
# Usage: sh scripts/mutations/037-timing-words.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-037.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()

BU = "compiler/builder.go"
CV = "eval/conversion.go"
PD = "compiler/pushdown.go"
EV = "eval/evaluator.go"
IR = "eval/integer_range.go"
IP = "eval/interval_precision.go"
FI = "funcs/interval.go"
TA = "funcs/timing_advanced.go"
SI = "sema/infer.go"
TR = "elm/translator.go"
IM = "elm/importer.go"


def test(name):
    return ["go", "test", "-count=1", "-failfast", "-run", "^" + name + "$", "."]


HAND = test("TestTimingWordsAreTheirEquivalence")
BOUNDS = test("TestBeforeAndAfterReadStartAndEnd")
STEP = test("TestAStepOffTheTypeIsUnknown")
BITS = test("TestThe32BitStepIsDecidedByTheStaticType")
POINT = test("TestAWordOnAPointIsRefused")
CHOICE = test("TestAWordOnAFHIRChoice")
NUMBERS = test("TestBeforeAndAfterBetweenTwoNumbers")
AGREE = test("TestTimingWordsAgreeWithStartOfAndEndOf")
NAMES = test("TestTimingWordsWriteTheirELMNames")
JAVA = test("TestTimingWordsFromTheReferenceELM")
FILTER = test("TestTimingWordsKeepTheDateFilter")
STARTOF = test("TestStartOfStaysWithinAnIntegerInterval")
PROPER = test("TestAWordPointAtAnOpenBoundIsProperlyIncluded")
ENDPOINT = test("TestAnEndpointPastTheTypeIsAnUnknownPoint")
ONE = test("TestStartOfAChoiceOfOneInterval")
MEMBER = test("TestMembershipInAChoiceWithAnIntervalBranch")
VALUE = test("TestAChoiceContainerIsReadByItsValue")
IMPORTED = test("TestImportedMembershipReadsAFHIRPeriod")
DECLARED = test("TestTheDeclaredTypeHoldsAStartToTheIntegers")
MIXED = test("TestMembershipInAChoiceOfAnIntervalAndAPoint")
SCALAR = test("TestAChoiceValueThatIsNoContainerIsNotConverted")
UNCERTAIN = test("TestAnUncertainPointOrBoundIsAskedByItsType")
PLAIN = test("TestAContainerOfOneTypeIsNotAskedForItsValue")
OVERLOAD = test("TestAnOverloadedStartKeepsALong")
AREA = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheSnapshots$/^timingwords$", "."]
CHECK = ["python3", "-I", "scripts/timingwords-area.py", "--check", "testdata/snapshots/timingwords.answers.tsv"]
BY_HAND, BY_BOUNDS, BY_STEP, MOVED = (HAND, "want"), (BOUNDS, "want"), (STEP, "want"), (AREA, "moved")

# name, (path, old, new), commands with the text each failure has to hold
mutations = [
    # the words.
    ("the leading word is ignored",
     (BU, "left, right = boundaryOf(leading, left), boundaryOf(trailing, right)",
      "left, right = boundaryOf(\"\", left), boundaryOf(trailing, right)"), [BY_HAND, MOVED]),
    ("the trailing word is ignored",
     (BU, "left, right = boundaryOf(leading, left), boundaryOf(trailing, right)",
      "left, right = boundaryOf(leading, left), boundaryOf(\"\", right)"), [BY_HAND, MOVED]),
    ("start and end are swapped",
     (BU, "Operator: ast.OpEndOf, Operand: x", "Operator: ast.OpStartOf, Operand: x"), [BY_HAND, MOVED]),
    ("occurs is read as starts",
     (BU, "case \"starts\", \"start\":", "case \"starts\", \"start\", \"occurs\":"), [BY_HAND]),
    ("the words are applied to the other operand",
     (BU, "left, right = boundaryOf(leading, left), boundaryOf(trailing, right)",
      "left, right = boundaryOf(trailing, left), boundaryOf(leading, right)"), [BY_HAND, MOVED]),
    ("the operator of a starts or ends phrase is read as a word",
     (BU, "word == \"start\" || word == \"end\" {", "word != \"\" {"), [BY_HAND]),
    ("starts during stays a timing phrase",
     (BU, "case op.Kind == ast.TimingIncludedIn && (leading", "case false && (leading"), [(NAMES, "written")]),
    ("includes start stays a timing phrase",
     (BU, "case op.Kind == ast.TimingIncludes && (trailing", "case false && (trailing"), [(NAMES, "written")]),
    # before and after by Start and End.
    ("intervals are compared by the bound as written",
     (FI, "\tpoint, err := pointOrUnknown(step())\n", "\tpoint, err := bound, error(nil)\n\t_ = step\n"),
     [BY_BOUNDS, MOVED]),
    ("a point is compared with the bound as written",
     (EV, "\t\tpoint, perr := startOf(rightIv)\n\t\tif n.Operator.After {\n\t\t\tpoint, perr = endOf(rightIv)\n\t\t}\n\t\tif errors",
      "\t\tpoint, perr := rightIv.Low, error(nil)\n\t\tif n.Operator.After {\n\t\t\tpoint = rightIv.High\n\t\t}\n\t\tif errors"),
     [BY_BOUNDS, MOVED]),
    ("an interval is compared with a point by the bound as written",
     (EV, "\t\tpoint, perr := endOf(leftIv)\n\t\tif n.Operator.After {\n\t\t\tpoint, perr = startOf(leftIv)\n\t\t}\n\t\tif errors",
      "\t\tpoint, perr := leftIv.High, error(nil)\n\t\tif n.Operator.After {\n\t\t\tpoint = leftIv.Low\n\t\t}\n\t\tif errors"),
     [BY_BOUNDS, MOVED]),
    ("a point reads the end of the interval for before",
     (EV, "\t\tpoint, perr := startOf(rightIv)\n\t\tif n.Operator.After {\n\t\t\tpoint, perr = endOf(rightIv)",
      "\t\tpoint, perr := startOf(rightIv)\n\t\tif n.Operator.Before {\n\t\t\tpoint, perr = endOf(rightIv)"),
     [BY_BOUNDS, MOVED]),
    ("an interval reads its start for before a point",
     (EV, "\t\tpoint, perr := endOf(leftIv)\n\t\tif n.Operator.After {", "\t\tpoint, perr := endOf(leftIv)\n\t\tif n.Operator.Before {"),
     [BY_BOUNDS, MOVED]),
    ("same or before is strict",
     (TA, "return c <= 0 })", "return c < 0 })"), [BY_BOUNDS, MOVED]),
    ("same or after reads the other ends",
     (TA, "compareFacing(a, b, true, func(c int) bool { return c >= 0 })",
      "compareFacing(a, b, false, func(c int) bool { return c >= 0 })"), [BY_BOUNDS, MOVED]),
    ("after reads the other ends",
     (FI, "compareFacing(a, b, true, func(c int) bool { return c > 0 })",
      "compareFacing(a, b, false, func(c int) bool { return c > 0 })"), [BY_BOUNDS, MOVED]),
    ("a closed null is the other end of its type to before and after",
     (FI, "return iv.Extreme(end), nil", "return iv.Extreme(!end), nil"), [BY_BOUNDS, MOVED]),
    # the steps off the type.
    ("a Decimal step past the maximum is compared",
     (FI, "\tcase fptypes.Decimal:\n\t\tif !WithinDecimal", "\tcase fptypes.Decimal:\n\t\tif false && !WithinDecimal"), [BY_STEP]),
    ("a Quantity step past the maximum is compared",
     (FI, "\tcase fptypes.Quantity:\n\t\tif !WithinDecimal", "\tcase fptypes.Quantity:\n\t\tif false && !WithinDecimal"), [BY_STEP]),
    ("the successor error reaches the comparison of intervals",
     (FI, "\tpoint, err := pointOrUnknown(step())\n", "\tpoint, err := step()\n"), [BY_STEP]),
    ("the successor error reaches a point before an interval",
     (EV, "\t\t\tpoint, perr = endOf(rightIv)\n\t\t}\n\t\tif errors.Is(perr, cqltypes.ErrPastRange) {",
      "\t\t\tpoint, perr = endOf(rightIv)\n\t\t}\n\t\tif false && errors.Is(perr, cqltypes.ErrPastRange) {"), [BY_STEP]),
    ("the successor error reaches an interval before a point",
     (EV, "\t\t\tpoint, perr = startOf(leftIv)\n\t\t}\n\t\tif errors.Is(perr, cqltypes.ErrPastRange) {",
      "\t\t\tpoint, perr = startOf(leftIv)\n\t\t}\n\t\tif false && errors.Is(perr, cqltypes.ErrPastRange) {"), [BY_STEP]),
    ("the successor error reaches a phrase with a quantity",
     (EV, "\tif errors.Is(err, cqltypes.ErrPastRange) {\n\t\treturn nil, nil\n\t}\n\treturn point, err\n}",
      "\tif false && errors.Is(err, cqltypes.ErrPastRange) {\n\t\treturn nil, nil\n\t}\n\treturn point, err\n}"), [BY_STEP]),
    ("a step past the 32 bits is compared",
     (EV, "return nil, nil\n\t\t}\n\t}\n\n\t// Handle Interval vs scalar DateTime",
      "_ = 0\n\t\t}\n\t}\n\n\t// Handle Interval vs scalar DateTime"), [(BITS, "want null")]),
    ("the 32 bits ignore a Long interval",
     (IR, "return !ok || !isNamedType(t.Point, sema.Long)", "return !ok || !isNamedType(t.Point, sema.Long) || true"), [(BITS, "want true")]),
    ("the 32 bits are accepted with no static type",
     (IR, "if e.ctx.Plan == nil {\n\t\treturn true\n\t}\n\tt, ok", "if e.ctx.Plan == nil {\n\t\treturn false\n\t}\n\tt, ok"),
     [(BITS, "through ELM")]),
    # two numeric points (decision D3).
    ("two numeric points are not ordered",
     (EV, "if !leftOk && !rightOk && orders(n.Operator)", "if false && !leftOk && !rightOk && orders(n.Operator)"),
     [(NUMBERS, "want true"), MOVED]),
    ("only the left point is asked to be a number",
     (EV, "isAmount(left) && isAmount(right) {", "isAmount(left) {"), [(NUMBERS, "want null")]),
    ("only the right point is asked to be a number",
     (EV, "isAmount(left) && isAmount(right) {", "isAmount(right) {"), [(NUMBERS, "want null")]),
    ("two numeric points are ordered by a phrase that does not order",
     (EV, "if !leftOk && !rightOk && orders(n.Operator) &&", "if !leftOk && !rightOk &&"), [(NUMBERS, "want null")]),
    ("two numeric points are ordered at a precision",
     (EV, "n.Operator.Precision == \"\" && n.Operator.Offset == \"\" && isAmount(left)", "isAmount(left)"), [(NUMBERS, "want null")]),
    ("two quantities are not ordered",
     (EV, "if _, ok := v.(fptypes.Quantity); ok {\n\t\treturn true\n\t}\n\treturn isNumber(v)", "return isNumber(v)"),
     [(NUMBERS, "want")]),
    # sema, the ELM and the date filter.
    ("start of refuses a choice with a point branch",
     (SI, "\t\tif !ok {\n\t\t\tcontinue\n\t\t}\n\t\tpoints = append(points, iv.Point)",
      "\t\tif !ok {\n\t\t\treturn nil, false\n\t\t}\n\t\tpoints = append(points, iv.Point)"), [(CHOICE, "expected an interval")]),
    ("ProperContains is written as ProperIncludes",
     (TR, "name = \"ProperContains\"", "name = \"ProperIncludes\""), [(NAMES, "written")]),
    ("ProperIn is written as ProperIncludedIn",
     (TR, "name = \"ProperIn\"", "name = \"ProperIncludedIn\""), [(NAMES, "written")]),
    ("the importer reads ProperContains as null",
     (IM, "node.Type == \"ProperContains\" && !isBoundary(right)", "node.Type == \"ProperContains\""), [(JAVA, "want")]),
    ("the importer reads ProperIn as null",
     (IM, "node.Type == \"ProperIn\" && !isBoundary(left)", "node.Type == \"ProperIn\""), [(JAVA, "want")]),
    ("the filter of start of is lost",
     (PD, "if t.Operator != \"in\" || !isBoundary && !isTemporalMembership(t) {",
      "if t.Operator != \"in\" || !isTemporalMembership(t) || isBoundary && false {"), [(FILTER, "want filtered: true")]),
    ("the filter does not look through start of",
     (PD, "left, right = element, t.Right", "_ = element\n\t\tleft, right = t.Left, t.Right"), [(FILTER, "want filtered: true")]),
    ("starts before is pushed down",
     (PD, "case ast.TimingDuring, ast.TimingIncludedIn, ast.TimingOverlaps:\n",
      "case ast.TimingDuring, ast.TimingIncludedIn, ast.TimingOverlaps, ast.TimingBeforeOrAfter:\n"
      "\t\t\tt = &ast.TimingExpression{Left: t.Left, Right: t.Right}\n"), [(FILTER, "want filtered: false")]),
    ("a list travels as a date range",
     (EV, "if _, isInterval := val.(cqltypes.Interval); isInterval {\n\t\t\tdateRange",
      "if _, isInterval := val.(cqltypes.Interval); isInterval || true {\n\t\t\tdateRange"), [(FILTER, "want filtered: false")]),
    # the area and its oracle.
    ("the check of the area does not see an answer that changes",
     ("testdata/snapshots/timingwords.answers.tsv", "D1\tBoolean false", "D1\tBoolean true"), [(CHECK, "D1:")]),
    ("the oracle reads the start for the end",
     ("scripts/timingwords-area.py", "bound, closed = (hi, hc) if high else (lo, lc)\n    if bound is None:\n        return extreme",
      "bound, closed = (lo, lc) if high else (hi, hc)\n    if bound is None:\n        return extreme"), [(CHECK, "disagreements")]),
    ("a row a closed null decides that answers the opposite is accepted",
     ("testdata/snapshots/timingwords.answers.tsv", "\nD14\tBoolean false\n", "\nD14\tBoolean true\n"), [(CHECK, "D14:")]),
    ("a row of 1c87 that answers the opposite is accepted",
     ("testdata/snapshots/timingwords.answers.tsv", "\nD2273\tnull\n", "\nD2273\tBoolean true\n"), [(CHECK, "D2273:")]),
    # code review 1.
    ("a range that names a let is pushed down",
     (PD, "if !ok || namesLet(rng, query.Let) {", "if !ok {"), [(FILTER, "want")]),
    ("D3 takes a phrase with a quantity",
     (EV, "n.Operator.Offset == \"\" && isAmount", "isAmount"), [(NUMBERS, "want")]),
    ("start of an Integer interval leaves the 32 bits",
     (IR, "ok && isIntegerType(t.Point) {\n\t\treturn nil, nil",
      "ok && isIntegerType(t.Point) {\n\t\treturn v, nil"), [(STARTOF, "want")]),
    ("properly asks a point to be strictly after the start",
     (EV, "\treturn ThreeValuedAnd(contained, larger), nil\n",
      "\tif s, err := startOf(iv); err == nil && s != nil && point.Equal(s) {\n\t\treturn fptypes.NewBoolean(false), nil\n\t}\n"
      "\treturn ThreeValuedAnd(contained, larger), nil\n"),
     [(PROPER, "want true")]),
    ("an endpoint past the type fails the phrase",
     (IP, "if errors.Is(perr, cqltypes.ErrPastRange) {", "if false && errors.Is(perr, cqltypes.ErrPastRange) {"),
     [(ENDPOINT, "want")]),
    ("a choice collapsed to one interval is not read",
     (SI, "return iv.Point\n\t\t}\n\t}\n", "_ = iv\n\t\t}\n\t}\n"), [(ONE, "expected an interval")]),
    ("width of takes a temporal choice",
     (SI, "!onlyIntervals && temporalBranches(branches) {", "!onlyIntervals && false && temporalBranches(branches) {"),
     [(ONE, "want expected an interval")]),
    ("a choice is no container",
     (SI, "if choice, ok := right.(*Choice); ok {", "if choice, ok := right.(*Choice); ok && false {"),
     [(MEMBER, "not something a value can be in")]),
    ("a Long step below the 32 bits is refused",
     (IR, "if e.ctx.Plan == nil {\n\t\treturn true",
      "if x, ok := point.(fptypes.Integer); e.ctx.Plan == nil || ok && x.Value() < math.MinInt32 {\n\t\treturn true"),
     [(STEP, "want")]),
    # code review 2.
    ("a list branch counts at a precision",
     (SI, "c.containerBranches(choice, e.Precision == \"\")", "c.containerBranches(choice, true)"),
     [(VALUE, "want the error")]),
    ("one of several containers is chosen at compile time",
     (SI, "len(forms) > 1 {\n\t\t\tright = Unknown", "len(forms) > 1 {\n\t\t\tright = forms[0]"), [(VALUE, "want")]),
    ("a choice value is not asked whether it is a container",
     (EV, "if e.notAContainerOf(expr, container, element, n.Precision) {",
      "if e.notAContainerOf(expr, container, element, n.Precision) && false {"), [(VALUE, "want")]),
    ("a list of a choice is read at a precision",
     (EV, "return precision != \"\"", "return false"), [(VALUE, "want")]),
    ("a choice value of another kind is a container",
     (EV, "return !ordersAgainst(element, c)\n\t}\n\treturn true", "return !ordersAgainst(element, c)\n\t}\n\treturn false"),
     [(VALUE, "want")]),
    ("an interval of other points is compared",
     (EV, "return !ordersAgainst(element, c)", "return !ordersAgainst(element, c) && false"), [(VALUE, "want")]),
    ("an imported Period is not converted",
     (EV, "if _, ok := converted.(cqltypes.Interval); ok {", "if _, ok := converted.(cqltypes.Interval); ok && false {"),
     [(IMPORTED, "want")]),
    ("a locally bound operand is not held to the 32 bits",
     (IR, "if t, ok := e.ctx.Plan.TypeOf(node.Operand)",
      "if ref, ok := node.Operand.(*ast.IdentifierRef); ok && e.ctx.boundLocally(ref.Name) {\n\t\treturn v, nil\n\t}\n\tif t, ok := e.ctx.Plan.TypeOf(node.Operand)"),
     [(DECLARED, "want")]),
    ("only the first let keeps a range from the retrieve",
     (PD, "for _, let := range lets {", "for _, let := range lets[:min(1, len(lets))] {"), [(FILTER, "want")]),
    # code review 3.
    ("a scalar of a choice is converted for start of",
     (EV, "n.Operator == ast.OpEndOf) && e.convertsToScalar(operand)",
      "n.Operator == ast.OpEndOf) && false && e.convertsToScalar(operand)"), [(SCALAR, "want {null}")]),
    ("a scalar of a choice is converted to be a container",
     (CV, "if e.convertsToScalar(v) && (", "if false && e.convertsToScalar(v) && ("), [(SCALAR, "want {null}")]),
    ("an imported scalar is converted at a precision",
     (CV, "(e.ctx.Plan == nil || e.isChoice(expr))", "e.isChoice(expr)"), [(SCALAR, "through ELM")]),
    ("an imported scalar is converted to be a container",
     (EV, "if e.convertsToScalar(*outer) {", "if false && e.convertsToScalar(*outer) {"), [(SCALAR, "through ELM")]),
    ("a Range is read as a scalar",
     (CV, "if strings.HasPrefix(c.To, \"Interval<\") {", "if false && strings.HasPrefix(c.To, \"Interval<\") {"),
     [(SCALAR, "over a Range")]),
    ("an uncertain bound has no type",
     (EV, "point, bound = valueOf(point), valueOf(bound)", "point = valueOf(point)"), [(UNCERTAIN, "want")]),
    ("an uncertain element has no type",
     (EV, "point, bound = valueOf(point), valueOf(bound)", "bound = valueOf(bound)"), [(UNCERTAIN, "want true")]),
    ("only the low bound of a choice container is asked",
     (EV, "for _, bound := range []fptypes.Value{iv.Low, iv.High} {", "for _, bound := range []fptypes.Value{iv.Low} {"),
     [(UNCERTAIN, "Interval[null, 5]")]),
    ("a container of one type is asked for its value",
     (EV, "if container == nil || !e.isChoice(expr) {", "if container == nil || e.ctx.Plan == nil {"), [(PLAIN, "want")]),
    ("an imported element is not converted",
     (EV, "if *inner, err = e.coerceToSystem(*inner); err != nil {", "if _, err = e.coerceToSystem(*inner); err != nil {"),
     [(IMPORTED, "want {true}")]),
    ("the importer drops the precision of a membership",
     (IM, "if node.Precision != \"\" && (op == ast.OpIn", "if false && node.Precision != \"\" && (op == ast.OpIn"),
     [(IMPORTED, "want {true}")]),
    ("a bound past the 32 bits is held to them",
     (IR, "err != nil || pastInteger32(bound) ||", "err != nil ||"), [(OVERLOAD, "want 3000000000")]),
    ("an open step off the 32 bits is kept",
     (IR, "ok && isIntegerType(t.Point) {\n\t\treturn nil, nil",
      "ok && isIntegerType(t.Point) && false {\n\t\treturn nil, nil"), [(OVERLOAD, "want null")]),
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
