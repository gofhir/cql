#!/bin/sh
# Mutations of what plan 033 holds (docs/plans/033-quantity-step-and-width.md): a
# Quantity steps by 1e-8 whatever its number looks like (CQL 1.5.3, Appendix B,
# Successor; PredecessorOf1QCM), `width of` is "(end of argument – start of
# argument)" with an open boundary moved in by the step of its type (Decimal and
# Quantity too), and Size adds the point size (1, or 1e-8 in the unit of the width),
# with a result past the range of its type null. The type of Width and Size in sema
# is the point type of the interval. Each mutation is applied to a copy of the
# repository; the commands it names have to fail, and their output has to say why.
# Usage: sh scripts/mutations/033-quantity-step.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-033.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()

FS = "funcs/interval_set.go"
SU = "types/successor.go"
EV = "eval/evaluator.go"
IR = "eval/integer_range.go"
SF = "sema/systemfuncs.go"
HAND = ["go", "test", "-count=1", "-failfast", "-run", "^(TestQuantityStepByHand|TestQuantityStepThroughImportedELM)$", "."]
SEMA = ["go", "test", "-count=1", "-run", "^TestWidthAndSizeTypesInSema$", "."]
AREA = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheSnapshots$/^quantitysteps$", "."]
REFS = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheReferences$/^quantitysteps$", "."]
VERDICTS = ["go", "test", "-count=1", "-failfast", "-run", "^TestTheDivergencesAreConsistent$", "."]
PENDING = ["go", "test", "-count=1", "-failfast", "-run", "^TestThePendingVerdictsDoNotGrow$", "."]
UNITS = ["go", "test", "-count=1", "-failfast", "-run", "^(TestMixedBoundIntervalsWork|TestWidthIsTheSubtractionItIsDefinedAs|TestSizeFollowsWidth)$", "."]

SIZE_HEAD = "\tswitch x := w.(type) {\n\tcase fptypes.Integer:\n"
STEP_HEAD = "\tswitch low.(type) {\n\tcase fptypes.Integer, fptypes.Decimal, fptypes.Quantity:\n"
WIDTH_OP = "\tcase ast.OpWidthOf:\n\t\tif iv, ok := operand.(cqltypes.Interval); ok {\n\t\t\tv, err := funcs.IntervalWidth(iv)\n\t\t\treturn e.stepWithinItsType(n, v, err)"
WIDTH_FN = "\t\tif iv, ok := src.(cqltypes.Interval); ok {\n\t\t\tv, err := funcs.IntervalWidth(iv)\n\t\t\treturn e.stepWithinItsType(n, v, err)"
SIZE_FN = "\t\tif iv, ok := src.(cqltypes.Interval); ok {\n\t\t\tv, err := funcs.IntervalSize(iv)\n\t\t\treturn e.stepWithinItsType(n, v, err)"

# name, (path, old, new), commands with the text each failure has to hold
mutations = [
    ("width of a Decimal interval subtracts the bounds as written again",
     (FS, STEP_HEAD, "\tswitch low.(type) {\n\tcase fptypes.Integer, fptypes.Quantity:\n"),
     [(HAND, "is not"), (AREA, "moved"), (UNITS, "want")]),
    ("width of a Quantity interval subtracts the bounds as written again",
     (FS, STEP_HEAD, "\tswitch low.(type) {\n\tcase fptypes.Integer, fptypes.Decimal:\n"),
     [(HAND, "is not"), (AREA, "moved"), (UNITS, "want")]),
    ("an open low boundary moves out instead of in",
     (FS, "low, err = cqltypes.Successor(low)", "low, err = cqltypes.Predecessor(low)"),
     [(HAND, "is not"), (AREA, "moved")]),
    ("an open high boundary moves out instead of in",
     (FS, "high, err = cqltypes.Predecessor(high)", "high, err = cqltypes.Successor(high)"),
     [(HAND, "is not"), (AREA, "moved")]),
    ("the Quantity step adds 1 when the value is a whole number",
     (SU, "\t\tif delta > 0 {\n\t\t\treturn fptypes.NewQuantityFromDecimal(t.Value().Add(decimalStep), t.Unit()), nil\n\t\t}\n\t\treturn fptypes.NewQuantityFromDecimal(t.Value().Sub(decimalStep), t.Unit()), nil",
      "\t\tqs := decimalStep\n\t\tif t.Value().IsInteger() {\n\t\t\tqs = decimal.NewFromInt(1)\n\t\t}\n\t\tif delta > 0 {\n\t\t\treturn fptypes.NewQuantityFromDecimal(t.Value().Add(qs), t.Unit()), nil\n\t\t}\n\t\treturn fptypes.NewQuantityFromDecimal(t.Value().Sub(qs), t.Unit()), nil"),
     [(HAND, "is not"), (AREA, "moved")]),
    ("an Integer width past the 32 bits is not null",
     (IR, "\treturn e.certainBoundary(interval, true, seen) && e.certainBoundary(interval, false, seen)", "\treturn false"),
     [(HAND, "want null"), (AREA, "moved")]),
    ("an Integer width past the 32 bits is not null (the function form)",
     (EV, WIDTH_FN, "\t\tif iv, ok := src.(cqltypes.Interval); ok {\n\t\t\treturn funcs.IntervalWidth(iv)"),
     [(HAND, "want null"), (AREA, "moved")]),
    ("an Integer width past the 32 bits is not null (width of)",
     (EV, WIDTH_OP, "\tcase ast.OpWidthOf:\n\t\tif iv, ok := operand.(cqltypes.Interval); ok {\n\t\t\treturn funcs.IntervalWidth(iv)"),
     [(HAND, "want null"), (AREA, "moved")]),
    ("a Long width past the 64 bits wraps",
     (FS, "if lo < 0 && hi > math.MaxInt64+lo || lo > 0 && hi < math.MinInt64+lo {", "if false {"),
     [(HAND, "want null"), (AREA, "moved")]),
    ("Size adds 1 to an Integer only, as before",
     (FS, "\tcase fptypes.Decimal:\n\t\treturn decimalToValue(x.Value().Add(sizePoint)), nil\n\tcase fptypes.Quantity:\n\t\treturn fptypes.NewQuantityFromDecimal(x.Value().Add(sizePoint), x.Unit()), nil\n", ""),
     [(HAND, "is not"), (AREA, "moved"), (UNITS, "want")]),
    ("Size does not add the point size",
     (FS, SIZE_HEAD, "\tif w != nil {\n\t\treturn w, nil\n\t}\n" + SIZE_HEAD),
     [(HAND, "is not"), (AREA, "moved")]),
    ("the point size of a Quantity is in another unit than the width's",
     (FS, "fptypes.NewQuantityFromDecimal(x.Value().Add(sizePoint), x.Unit())", "fptypes.NewQuantityFromDecimal(x.Value().Add(sizePoint), \"1\")"),
     [(HAND, "is not"), (AREA, "moved")]),
    ("the sum of the point size of a Long Size is not checked for the range",
     (FS, "\t\tif x.Value() == math.MaxInt64 {\n\t\t\treturn nil, nil\n\t\t}\n", ""),
     [(HAND, "want null"), (AREA, "moved")]),
    ("the sum of the point size of an Integer Size is not checked for the 32 bits",
     (EV, SIZE_FN, "\t\tif iv, ok := src.(cqltypes.Interval); ok {\n\t\t\treturn funcs.IntervalSize(iv)"),
     [(HAND, "want null"), (AREA, "moved")]),
    ("an Integer promotes to the Decimal of the other bound after the step, not before (Size and width)",
     (FS, "\t\t\tlow = decimalToValue(l.ToDecimal().Value())\n", "\t\t\t_ = l\n"),
     [(HAND, "is not")]),
    ("sema types Width as Quantity again",
     (SF, "\t\"width\":        intervalPoint,", "\t\"width\":        fixed(Quantity),"),
     [(SEMA, "sema types it")]),
    ("sema types Size as Integer again",
     (SF, "\t\"size\":           intervalPoint,", "\t\"size\":           fixed(Integer),"),
     [(SEMA, "sema types it")]),
    ("the area moves when an answer of the engine changes",
     ("testdata/snapshots/quantitysteps.answers.tsv", "D1\t", "D1\tx"),
     [(AREA, "moved")]),
    ("an answer of the Java engine changes",
     ("testdata/snapshots/quantitysteps.java.json", "\"D1\" : {\n      \"type\" : \"Quantity\"", "\"D1\" : {\n      \"type\" : \"Boolean\""),
     [(REFS, "not the ones recorded")]),
    ("an answer of cql-execution changes",
     ("testdata/snapshots/quantitysteps.js.json", "\"D1\": {\n      \"type\": \"Quantity\"", "\"D1\": {\n      \"type\": \"Boolean\""),
     [(REFS, "not the ones recorded")]),
    ("a verdict of a reference defect becomes an own defect",
     ("testdata/snapshots/quantitysteps.divergences.tsv", "D18\tjs\treference defect", "D18\tjs\town defect"),
     [(VERDICTS, "an own defect expects an answer other than this engine's")]),
    ("a deliberate verdict cites a plan that does not decide it",
     ("testdata/snapshots/units.divergences.tsv", "docs/plans/033-quantity-step-and-width.md (D3)", "docs/plans/032-seconds-against-milliseconds.md (D3)"),
     [(VERDICTS, "which does not name D25")]),
    ("a verdict becomes unclassified",
     ("testdata/snapshots/quantitysteps.divergences.tsv", "D18\tjs\treference defect", "D18\tjs\tunclassified"),
     [(PENDING, "has no verdict")]),
    ("a boundary stepped past maximum Decimal is kept (width and Size)",
     (FS, "func withinItsType(v fptypes.Value) bool {\n", "func withinItsType(v fptypes.Value) bool {\n\treturn true\n"),
     [(HAND, "want null"), (AREA, "moved")]),
    ("a boundary stepped past maximum Decimal is kept (Quantity only)",
     (FS, "\tcase fptypes.Quantity:\n\t\treturn WithinDecimal(x.Value())\n", "\tcase fptypes.Quantity:\n\t\treturn true\n"),
     [(HAND, "want null"), (AREA, "moved")]),
    ("the Java ELM of a width is read otherwise",
     ("testdata/quantitysteps/cases.elm.json", "\"highClosed\":false,\"annotation\":[],\"resultTypeSpecifier\":{\"type\":\"IntervalTypeSpecifier\",\"localId\":\"213\"", "\"highClosed\":true,\"annotation\":[],\"resultTypeSpecifier\":{\"type\":\"IntervalTypeSpecifier\",\"localId\":\"213\""),
     [(["go", "test", "-count=1", "-failfast", "-run", "^TestQuantityStepFromTheReferenceELM$", "."], "from the Java ELM")]),
    ("a definition of the hand tests is missing from the corpus",
     ("testdata/snapshots/quantitysteps.cql", "define D1: successor of 4 'mg'", "define D1: successor of 4 'mgg'"),
     [(["go", "test", "-count=1", "-failfast", "-run", "^TestQuantityStepRowsAreInTheArea$", "."], "is a row of the hand tests")]),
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
