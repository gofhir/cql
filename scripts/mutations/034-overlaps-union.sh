#!/bin/sh
# Mutations of what plan 034 holds (docs/plans/034-overlaps-and-union-by-start-and-end.md):
# `overlaps`, `overlaps before/after`, `union`, `intersect`, `except` and `collapse` read the
# starting and the ending points of the intervals (CQL 1.5.3, Interval Operators; Start and
# End), with the and of three values, the witness only where the crossing is unknown, the
# bounds as written of the winner in a union or an intersection (D1), an open null kept (D2),
# meets tried in both orders (D3), and the direction of `meets before/after` and
# `overlaps before/after` kept in the ELM. Each mutation is applied to a copy of the
# repository; the commands it names have to fail, and their output has to say why.
# Usage: sh scripts/mutations/034-overlaps-union.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-034.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()

OV = "funcs/interval_overlaps.go"
IV = "funcs/interval.go"
CO = "funcs/interval_collapse.go"
TR = "elm/translator.go"
HAND = ["go", "test", "-count=1", "-failfast", "-run", "^(TestOverlapsAndUnionByHand|TestOverlapsAndUnionThroughImportedELM|TestOverlapsAndUnionAtTheOffsets)$", "."]
ROWS = ["go", "test", "-count=1", "-failfast", "-run", "^TestOverlapsAndUnionRowsAreInTheArea$", "."]
FIXTURE = ["go", "test", "-count=1", "-failfast", "-run", "^TestOverlapsAndUnionFromTheReferenceELM$", "."]
AREA = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheSnapshots$/^overlapsunion$", "."]
REFS = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheReferences$/^overlapsunion$", "."]
VERDICTS = ["go", "test", "-count=1", "-failfast", "-run", "^TestTheDivergencesAreConsistent$", "."]
PENDING = ["go", "test", "-count=1", "-failfast", "-run", "^TestThePendingVerdictsDoNotGrow$", "."]
MILLIS = ["go", "test", "-count=1", "-failfast", "-run", "^TestMillis", "."]
TIMING = ["go", "test", "-count=1", "-failfast", "-run", "^TestIntervalPrecision", "."]
TYPES = ["go", "test", "-count=1", "-failfast", "-run", "^TestIntervalOverlapsMethod$", "./types"]
PERM = ["go", "test", "-count=1", "-failfast", "-run", "^TestCollapseGroupsDoNotDependOnTheOrder$", "."]
CHECK = ["python3", "scripts/overlapsunion-area.py", "--check", "testdata/snapshots/overlapsunion.answers.tsv"]
ELMT = ["go", "test", "-count=1", "-failfast", "-run", "^TestOverlapsAndUnionThroughImportedELM$", "."]

# name, (path, old, new), commands with the text each failure has to hold
mutations = [
    ("Overlaps reads the bounds as written again (no step, no point of the type)",
     (IV, "\t\tpoint, err = iv.End()\n\t} else {\n\t\tpoint, err = iv.Start()\n\t}\n\treturn pointOrUnknown(point, err)",
      "\t\tpoint, err = iv.High, nil\n\t} else {\n\t\tpoint, err = iv.Low, nil\n\t}\n\treturn pointOrUnknown(point, err)"),
     [(HAND, "want"), (AREA, "moved")]),
    ("the witness decides before the crossing",
     (OV, "\tif crossing != nil {\n\t\treturn crossing, nil\n\t}\n", "\t_ = crossing\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("the witness never enters",
     (OV, "\t\tin, err := pointIn(w.point, w.first, w.last)\n", "\t\t_ = w\n\t\tin, err := fptypes.Value(nil), error(nil)\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("an unknown crossing half is false",
     (OV, "\tcase !ok:\n\t\t\tunknown = true\n", "\tcase !ok:\n\t\t\treturn fptypes.NewBoolean(false)\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("`false and unknown` is read as unknown",
     (OV, "\t\tcase !t.Bool():\n\t\t\treturn fptypes.NewBoolean(false)\n", "\t\tcase !t.Bool():\n\t\t\tunknown = true\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("overlaps after compares the starts",
     (OV, "direction, err = pointCompare(p.endA, p.endB, above)", "direction, err = pointCompare(p.startA, p.startB, above)"),
     [(HAND, "want"), (AREA, "moved")]),
    ("overlaps after swaps the operands",
     (OV, "direction, err = pointCompare(p.endA, p.endB, above)", "direction, err = pointCompare(p.endB, p.endA, above)"),
     [(HAND, "want"), (AREA, "moved")]),
    ("overlaps before is not strict",
     (OV, "direction, err = pointCompare(p.startA, p.startB, below)", "direction, err = pointCompare(p.startA, p.startB, atMost)"),
     [(HAND, "want"), (AREA, "moved")]),
    ("overlaps after is not strict",
     (OV, "direction, err = pointCompare(p.endA, p.endB, above)", "direction, err = pointCompare(p.endA, p.endB, atLeast)"),
     [(HAND, "want"), (AREA, "moved")]),
    ("overlaps does not and the direction",
     (OV, "\treturn threeValuedAnd(overlap, direction), nil\n}\n\n// edge", "\t_ = overlap\n\treturn direction, nil\n}\n\n// edge"),
     [(HAND, "want"), (AREA, "moved")]),
    ("union tries meets in one order only (D3)",
     (IV, "\tmeetsBA, err := IntervalMeets(b, a)\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\tif !isTrue(threeValuedOr(threeValuedOr(overlaps, meetsAB), meetsBA)) {",
      "\tif !isTrue(threeValuedOr(overlaps, meetsAB)) {"),
     [(HAND, "want"), (AREA, "moved")]),
    ("union joins by overlapping only",
     (IV, "\tif !isTrue(threeValuedOr(threeValuedOr(overlaps, meetsAB), meetsBA)) {", "\t_, _ = meetsAB, meetsBA\n\tif !isTrue(overlaps) {"),
     [(HAND, "want"), (AREA, "moved")]),
    ("union joins an unknown answer",
     (IV, "\tif !isTrue(threeValuedOr(threeValuedOr(overlaps, meetsAB), meetsBA)) {", "\tif threeValuedOr(threeValuedOr(overlaps, meetsAB), meetsBA) == fptypes.NewBoolean(false) {"),
     [(HAND, "want"), (AREA, "moved")]),
    ("a union tie goes to the open bound",
     (OV, "\t\tcase x.closed != y.closed:\n\t\t\tif y.closed {", "\t\tcase x.closed != y.closed:\n\t\t\tif !y.closed {"),
     [(HAND, "want"), (AREA, "moved")]),
    ("a union tie ignores the finer precision",
     (OV, "\t\tcase finer(y, x):\n\t\t\treturn y, true, nil\n", ""),
     [(HAND, "want"), (AREA, "moved")]),
    ("the finer quantity unit is not the winner of a tie",
     (OV, "\treturn ok1 && ok0 && one.Value().Sub(zero.Value()).Abs().LessThan(oneDecimal)", "\treturn false && ok1 && ok0 && one.Value().Sub(zero.Value()).Abs().LessThan(oneDecimal)"),
     [(HAND, "want"), (AREA, "moved")]),
    ("a closed null bound does not beat an open null",
     (OV, "\t\tif known.extreme && greater == high {", "\t\tif false && known.extreme && greater == high {"),
     [(HAND, "want"), (AREA, "moved")]),
    ("an open null is read as the extreme of the type in a union",
     (OV, "\t\treturn unknown, true, nil\n\t}\n\tcmp, err := compareVals", "\t\t_ = unknown\n\t\treturn known, true, nil\n\t}\n\tcmp, err := compareVals"),
     [(HAND, "want"), (AREA, "moved")]),
    ("two points that cannot be ordered give the first",
     (OV, "\t\t\treturn edge{}, false, nil\n", "\t\t\treturn x, true, nil\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("the low of a union takes the greater",
     (OV, "}{{false, !union, &low}, {true, union, &high}}", "}{{false, union, &low}, {true, union, &high}}"),
     [(HAND, "want"), (AREA, "moved")]),
    ("the high of a union takes the lesser",
     (OV, "}{{false, !union, &low}, {true, union, &high}}", "}{{false, !union, &low}, {true, !union, &high}}"),
     [(HAND, "want"), (AREA, "moved")]),
    ("intersect without the overlap check",
     (IV, "\tif !isTrue(overlaps) {\n\t\treturn nil, nil\n\t}\n\tlow, high, ok, err := pickBounds(a, b, false)", "\t_ = overlaps\n\tlow, high, ok, err := pickBounds(a, b, false)"),
     [(HAND, "want"), (AREA, "moved")]),
    ("intersect answers where the overlap is unknown",
     (IV, "\tif !isTrue(overlaps) {\n\t\treturn nil, nil\n\t}\n\tlow, high, ok, err := pickBounds(a, b, false)", "\tif overlaps != nil && !isTrue(overlaps) {\n\t\treturn nil, nil\n\t}\n\tlow, high, ok, err := pickBounds(a, b, false)"),
     [(HAND, "want"), (AREA, "moved")]),
    ("collapse tests a merge with the old test again",
     (CO, "\tcase (openNullLow || s.mode == collapseMeets) && (g.unbounded || known != nil):\n", "\tcase false:\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("collapse reads an open null high as unbounded",
     (CO, "\tcase h.reach == nil:\n\t\t// An open null high: unknown, the known reach stays.\n", "\tcase h.reach == nil:\n\t\tg.unbounded = true\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("collapse reads a closed null high as unknown",
     (CO, "return s.end(iv), iv.High == nil && iv.HighClosed", "return s.end(iv), false"),
     [(HAND, "want"), (AREA, "moved")]),
    ("collapse does not try meets of the span before the interval",
     (CO, "\n\t\t\tisTrueAnswer(IntervalMeets(span, iv)) || isTrueAnswer(IntervalMeets(iv, span))", "\n\t\t\tisTrueAnswer(IntervalMeets(iv, span))"),
     [(HAND, "want"), (AREA, "moved")]),
    ("collapse does not try meets of the interval before the span",
     (CO, "\n\t\t\tisTrueAnswer(IntervalMeets(span, iv)) || isTrueAnswer(IntervalMeets(iv, span))", "\n\t\t\tisTrueAnswer(IntervalMeets(span, iv))"),
     [(HAND, "want"), (AREA, "moved")]),
    ("collapse does not try the overlap of the span",
     (CO, "return isTrueAnswer(intervalOverlapsAt(span, iv)) ||\n", "return false ||\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("the intervals are not promoted to the common point type before the points are read",
     (OV, "\tpr := promoteIntervals(a, b)\n\ta, b = pr[0], pr[1]\n\tif p.startA, err", "\tif p.startA, err"),
     [(HAND, "want"), (AREA, "moved")]),
    ("an explicit extreme of the type is not a closed null",
     (OV, "\t\te.extreme = isTypeExtreme(e.value, end)\n", "\t\t_ = isTypeExtreme\n"),
     [(HAND, "is not"), (AREA, "moved")]),
    ("the finer unit is the one whose absolute 1 is the smaller",
     (OV, "one.Value().Sub(zero.Value()).Abs().LessThan(oneDecimal)", "one.Value().Abs().LessThan(oneDecimal) && zero.Value().IsZero()"),
     [(HAND, "want"), (AREA, "moved")]),
    ("collapse sorts an open null low before a closed one",
     (CO, "\t\t\tif a.LowClosed != b.LowClosed {\n\t\t\t\treturn a.LowClosed\n\t\t\t}\n\t\t\treturn o.highLess(a, b)", "\t\t\tif a.LowClosed != b.LowClosed {\n\t\t\t\treturn !a.LowClosed\n\t\t\t}\n\t\t\treturn o.highLess(a, b)"),
     [(HAND, "want"), (AREA, "moved")]),
    ("the Overlaps method reads the extreme of an open null as known",
     ("types/interval.go", "\tcase bound == nil:\n\t\treturn endpoint{unknown: true, null: true}\n", "\tcase bound == nil:\n\t\treturn endpoint{inf: -1}\n"),
     [(TYPES, "")]),
    ("collapse does not break a tie of the reach by the finer unit",
     (CO, "(cmp > 0 || cmp == 0 && finerUnit(h.reach, g.reach))", "(cmp > 0)"),
     [(HAND, "want"), (AREA, "moved")]),
    ("collapse chooses the high by the written bound",
     (CO, "\tea, eb := endOfHigh(a), endOfHigh(b)\n", "\tea, eb := a.High, b.High\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("collapse keeps the open high on a tie of the ends",
     (CO, "\treturn cmp > 0 || cmp == 0 && a.HighClosed && !b.HighClosed\n", "\treturn cmp > 0\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("except returns the first where the overlap is unknown",
     (IV, "\tif overlap == nil {\n\t\treturn nil, nil\n\t}\n\tif !isTrue(overlap) {", "\tif !isTrue(overlap) {"),
     [(HAND, "want"), (AREA, "moved")]),
    ("the translator writes the direction of meets and overlaps as a plain operator",
     (TR, "\t\tif t.Operator.Before {\n\t\t\tname += \"Before\"\n\t\t} else if t.Operator.After {\n\t\t\tname += \"After\"\n\t\t}\n", ""),
     [(ELMT, "want")]),
    ("the area moves when an answer of the engine changes",
     ("testdata/snapshots/overlapsunion.answers.tsv", "D1\t", "D1\tx"),
     [(AREA, "moved")]),
    ("an answer of the Java engine changes",
     ("testdata/snapshots/overlapsunion.java.json", "\"D1\" : {\n      \"type\" : \"Boolean\"", "\"D1\" : {\n      \"type\" : \"Integer\""),
     [(REFS, "not the ones recorded")]),
    ("a verdict becomes unclassified",
     ("testdata/snapshots/overlapsunion.divergences.tsv", "D10\tjava\tdeliberate", "D10\tjava\tunclassified"),
     [(PENDING, "has no verdict")]),
    ("a deliberate verdict cites a plan that does not decide it",
     ("docs/plans/034-overlaps-and-union-rows.md", " D10 ", " D10x "),
     [(VERDICTS, "which does not name D10")]),
    ("a definition of the hand tests is missing from the corpus",
     ("testdata/snapshots/overlapsunion.cql", ": Interval[1, 5] overlaps Interval[5, 10]\n", ": Interval[1, 5] overlaps Interval[5, 11]\n"),
     [(ROWS, "is a row of the hand tests")]),
    ("the Java ELM of a union is read otherwise",
     ("testdata/overlapsunion/cases.elm.json", "\"name\":\"U1\"", "\"name\":\"U1x\""),
     [(FIXTURE, "from the Java ELM")]),
    # Round 2 of the code review.
    ("the exported Overlaps does not promote an Integer next to a Decimal",
     ("types/interval.go", "\ti, other = promoteIntegers(i, other)\n", ""),
     [(TYPES, "want true")]),
    ("collapse takes an open null low as contact",
     (CO, "\tcase !openNullLow && (low == nil || g.unbounded) && s.mode != collapseMeets:", "\tcase (low == nil || g.unbounded) && s.mode != collapseMeets:"),
     [(HAND, "want"), (AREA, "moved")]),
    ("collapse lets an open null high win a written maximum",
     (CO, "\t\treturn a.HighClosed || !isClosedHighExtreme(b)", "\t\treturn true"),
     [(HAND, "is not"), (PERM, "want the set")]),
    ("collapse lets a written maximum lose to an open null high",
     (CO, "\t\treturn !b.HighClosed && isClosedHighExtreme(a)", "\t\treturn false"),
     [(HAND, "is not"), (PERM, "want the set")]),
    ("a maximum written in a Quantity of any unit counts as the extreme of the type",
     (OV, "\tif q, isQuantity := v.(fptypes.Quantity); isQuantity && q.Unit() != \"1\" {\n\t\treturn false\n\t}\n",
      "\tif q, isQuantity := v.(fptypes.Quantity); isQuantity {\n\t\teq, ok := closedNullPoint(v, maximum).(fptypes.Quantity)\n\t\treturn ok && q.Value().Equal(eq.Value())\n\t}\n"),
     [(HAND, "want"), (AREA, "moved")]),
    ("the maximum of a Quantity of the unit 1 is not the extreme of the type",
     (OV, "isQuantity && q.Unit() != \"1\" {", "isQuantity {\n\t\t_ = q"),
     [(HAND, "is not"), (AREA, "moved")]),
    ("meets before does not promote an Integer next to a Decimal",
     ("funcs/interval_set.go", "\tpr := promoteIntervals(a, b) // as meets: one numeric type before any point is stepped\n\treturn intervalMeetsPoints(pr[0], pr[1], false)", "\treturn intervalMeetsPoints(a, b, false)"),
     [(HAND, "want")]),
    ("meets after does not promote an Integer next to a Decimal",
     ("funcs/interval_set.go", "\tpr := promoteIntervals(a, b)\n\treturn intervalMeetsPoints(pr[1], pr[0], true)", "\treturn intervalMeetsPoints(b, a, true)"),
     [(HAND, "want")]),
    ("a bound of an answer changes its type and the check does not see it",
     ("testdata/snapshots/overlapsunion.answers.tsv", "D1008\tInterval[Decimal 99999999999999999999.99999998, Decimal 99999999999999999999.99999998]", "D1008\tInterval[Integer 99999999999999999999.99999998, Integer 99999999999999999999.99999998]"),
     [(CHECK, "disagreements")]),
    # The final pass of the code review (round 3).
    ("overlaps takes an open null low as no witness even for the known closed end of the interval",
     (OV, "\tif first == nil && last != nil {", "\tif false {"),
     [(HAND, "want"), (AREA, "moved")]),
    ("the exported Overlaps takes an open null low as no witness even for the known closed end of the interval",
     ("types/interval.go", "\tcase first.null || last.null:\n", "\tcase false:\n"),
     [(TYPES, "want true")]),
    ("collapse does not take a written minimum over an open null low",
     (CO, "h.iv.LowClosed && isTypeExtreme(h.iv.Low, false) {", "h.iv.LowClosed && false {"),
     [(HAND, "is not"), (AREA, "moved")]),
    ("a changed answer of a collapse of convertible units is not held by the check",
     ("testdata/snapshots/overlapsunion.answers.tsv", "D1864\tList[Interval[Quantity 1 'g', Quantity 3000 'mg'], Interval[Quantity 5 'g', Quantity 6 'g']]", "D1864\tnull"),
     [(CHECK, "disagreements")]),
    ("a changed answer of a collapse of one unit is not held by the check",
     ("testdata/snapshots/overlapsunion.answers.tsv", "D1322\tList[Interval[Quantity 1.00000002 'mg', Quantity 2.0 'mg']]", "D1322\tnull"),
     [(CHECK, "disagreements")]),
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
