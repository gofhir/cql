#!/bin/sh
# Mutations of what plan 031 holds (docs/plans/031-open-bounds-by-start-and-end.md):
# includes, included in, during and their properly forms, starts, ends and except
# compare the starting and the ending points of the intervals (CQL 1.5.3,
# Appendix B), the successor of an open low bound and the predecessor of an open
# high one, with the two comparisons as the arguments of And; except builds what
# is left from the bound of the subtrahend. The hand cases and the area
# `openbounds` hold the engine to the specification and to an oracle that knows
# nothing of it. Each mutation is applied to a copy of the repository; the
# command it names has to fail, and its output has to say why.
# Usage: sh scripts/mutations/031-open-bounds.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-031.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()

I = "types/interval.go"
TA = "funcs/timing_advanced.go"
FI = "funcs/interval.go"
SC = "types/successor.go"
PYS = "scripts/openbounds-area.py"
HAND = ["go", "test", "-count=1", "-failfast", "-run", "^TestOpenBounds", "."]
ORACLE = ["go", "test", "-count=1", "-failfast", "-run", "^TestTheOpenBoundsAreTheirOracle$", "."]
AREA = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheSnapshots$/^openbounds", "."]
# The oracle files are written by the script that holds the oracle: a mutation of
# the script has to be written out before the test reads them.
# The verdicts of the divergences are written by the same script: a mutation of its
# classifier has to leave a divergence unexplained or move a verdict.
# Only a difference cmp finds says the verdicts moved: a step that fails on its own,
# which ends the command with its status, detects nothing.
VERDICTS = ["sh", "-c", "for a in openbounds openboundsoffset; do f=testdata/snapshots/$a.divergences.tsv; "
            "cp $f $f.orig && python3 -I scripts/openbounds-area.py --area $a --verdicts $f || exit; "
            "cmp $f $f.orig; r=$?; [ $r -ne 1 ] || echo 'verdicts moved: unexplained'; [ $r -eq 0 ] || exit $r; done"]
FROM_SCRIPT = ["sh", "-c", "python3 -I scripts/openbounds-area.py --oracle > testdata/openbounds/oracle.tsv && "
               "python3 -I scripts/openbounds-area.py --area openboundsoffset --oracle > testdata/openbounds/oracle-offset.tsv && "
               "go test -count=1 -failfast -run '^TestTheOpenBoundsAreTheirOracle$' ."]

# name, (path, old, new), command, text the failure has to hold
mutations = [
    # Includes: back to the bounds as written.
    ("includes compares the written low bounds",
     (I, "sa, errA := i.Start()\n\tsb, errB := other.Start()", "sa, errA := i.Low, error(nil)\n\tsb, errB := other.Low, error(nil)"), HAND, "want"),
    ("includes compares the written high bounds",
     (I, "ea, errA := i.End()\n\teb, errB := other.End()", "ea, errA := i.High, error(nil)\n\teb, errB := other.High, error(nil)"), HAND, "want"),
    ("includes does not normalize the outer interval at the low end",
     (I, "sa, errA := i.Start()\n\tsb, errB := other.Start()", "sa, errA := i.Low, error(nil)\n\tsb, errB := other.Start()"), HAND, "want"),
    ("includes does not normalize the outer interval at the high end",
     (I, "ea, errA := i.End()\n\teb, errB := other.End()", "ea, errA := i.High, error(nil)\n\teb, errB := other.End()"), HAND, "want"),
    ("includes does not normalize the inner interval at the low end",
     (I, "sa, errA := i.Start()\n\tsb, errB := other.Start()", "sa, errA := i.Start()\n\tsb, errB := other.Low, error(nil)"), HAND, "want"),
    ("includes has no fallback at the limit of the type",
     (I, "if errA != nil || errB != nil {\n\t\treturn i.containsBound(other.Low, other.LowClosed, true)\n\t}",
      "if errA != nil {\n\t\treturn false, errA\n\t}\n\tif errB != nil {\n\t\treturn false, errB\n\t}"), HAND, "want"),
    ("includes has no fallback at the high limit of the type",
     (I, "if errA != nil || errB != nil {\n\t\treturn i.containsBound(other.High, other.HighClosed, false)\n\t}",
      "if errA != nil {\n\t\treturn false, errA\n\t}\n\tif errB != nil {\n\t\treturn false, errB\n\t}"), HAND, "want"),
    ("an undecidable comparison is false",
     (I, "\tif firstErr != nil {\n\t\treturn false, firstErr\n\t}", "\tif firstErr != nil {\n\t\treturn false, nil\n\t}"), HAND, "want"),
    ("includes stops at the first undecidable comparison",
     (I, "if lowErr != nil && !UndecidableComparison(lowErr) {", "if lowErr != nil {"), HAND, "want"),
    # Starts and ends.
    ("starts compares the written bounds",
     (TA, "pa, pb := cqltypes.StartPoints(a, b)\n\tcmpLow, lowErr := compareVals(pa, pb)\n\tlowOk := lowErr == nil && cmpLow == 0",
      "cmpLow, lowErr := compareVals(a.Low, b.Low)\n\tlowOk := lowErr == nil && cmpLow == 0"), HAND, "want"),
    ("ends compares the written bounds",
     (TA, "ea, eb := cqltypes.EndPoints(a, b)\n\tcmpHigh, highErr := compareVals(ea, eb)\n\thighOk := highErr == nil && cmpHigh == 0",
      "cmpHigh, highErr := compareVals(a.High, b.High)\n\thighOk := highErr == nil && cmpHigh == 0"), HAND, "want"),
    ("starts compares its ending points as written",
     (TA, "ea, eb := cqltypes.EndPoints(a, b)\n\t\tvar cmpHigh int\n\t\tcmpHigh, highErr = compareVals(ea, eb)",
      "var cmpHigh int\n\t\tcmpHigh, highErr = compareVals(a.High, b.High)"), HAND, "want"),
    ("ends compares its starting points as written",
     (TA, "pa, pb := cqltypes.StartPoints(a, b)\n\t\tvar cmpLow int\n\t\tcmpLow, lowErr = compareVals(pa, pb)",
      "var cmpLow int\n\t\tcmpLow, lowErr = compareVals(a.Low, b.Low)"), HAND, "want"),
    ("starts and ends stop at the first undecidable comparison",
     (TA, "\tok, err := cqltypes.AndOfComparisons(first, firstErr, second, secondErr)", "\tif firstErr != nil {\n\t\treturn nil, nil\n\t}\n\tok, err := cqltypes.AndOfComparisons(first, firstErr, second, secondErr)"), HAND, "want"),
    ("starts and ends have no fallback at the limit of the type",
     (I, "if errA != nil || errB != nil {\n\t\treturn a.Low, b.Low\n\t}", "if errA != nil || errB != nil {\n\t\treturn sa, sb\n\t}"), HAND, "want"),
    # Except.
    ("except compares its low ends as written",
     (FI, "cmpLow, err := compareVals(pts.startA, pts.startB)", "cmpLow, err := compareVals(b.Low, a.Low)"), HAND, "want"),
    ("except compares its high ends as written",
     (FI, "cmpHigh, err := compareVals(pts.endA, pts.endB)", "cmpHigh, err := compareVals(b.High, a.High)"), HAND, "want"),
    ("except steps an open end of the subtrahend that already excludes it (low)",
     (FI, "\tif !b.HighClosed {\n\t\treturn b.High, true\n\t}", "\tif false {\n\t\treturn b.High, true\n\t}"), HAND, "want"),
    ("except steps an open end of the subtrahend that already excludes it (high)",
     (FI, "\tif !b.LowClosed {\n\t\treturn b.Low, true\n\t}", "\tif false {\n\t\treturn b.Low, true\n\t}"), HAND, "want"),
    ("except keeps a closed end of the subtrahend",
     (FI, "if next, ok := intervalSuccessor(b.High); ok {\n\t\treturn next, true\n\t}", "if _, ok := intervalSuccessor(b.High); ok {\n\t\treturn b.High, true\n\t}"), HAND, "want"),
    # The step of a type.
    ("the step of an Integer or a Long is two",
     (SC, "return fptypes.NewInteger(t.Value() + int64(delta)), nil", "return fptypes.NewInteger(t.Value() + 2*int64(delta)), nil"), HAND, "want"),
    ("the step of a Decimal is twice the smallest",
     (SC, "return newDecimal(t.Value().Add(decimalStep))", "return newDecimal(t.Value().Add(decimalStep).Add(decimalStep))"), HAND, "want"),
    # The oracle and the area.
    ("the oracle reads a DateTime that writes no offset as UTC",
     (PYS, "return ms - EVAL_OFFSET * 60000", "return ms"), FROM_SCRIPT, "the oracle gives"),
    ("the oracle orders spans that overlap by their start",
     (PYS, "    if y.e is not None and y.e <= x.s:\n        return 1\n    return None", "    if y.e is not None and y.e <= x.s:\n        return 1\n    return -1 if x.s < y.s else 1 if x.s > y.s else None"), FROM_SCRIPT, "the oracle gives"),
    ("the oracle's Decimal step is ten times the smallest",
     (PYS, '"Decimal": Fraction(1, 10 ** 8)}', '"Decimal": Fraction(1, 10 ** 7)}'), FROM_SCRIPT, "the oracle gives"),
    ("the oracle's Long step is two",
     (PYS, '"Long": Fraction(1), "Decimal"', '"Long": Fraction(2), "Decimal"'), FROM_SCRIPT, "the oracle gives"),
    ("the oracle does not combine the two comparisons with And",
     (PYS, "    if a is False or b is False:\n        return False\n    if a is None or b is None:\n        return None\n    return True",
      "    if a is None or b is None:\n        return None\n    return a and b"), FROM_SCRIPT, "the oracle gives"),
    ("the oracle gives a row another answer",
     ("testdata/openbounds/oracle.tsv", "\nD100\tBoolean true", "\nD100\tBoolean false"), ORACLE, "the oracle gives"),
    ("the oracle gives a row of the interval kind another interval",
     ("testdata/openbounds/oracle.tsv", "\nD35\tcql:Interval[20, 22]", "\nD35\tcql:Interval[20, 23]"), ORACLE, "the oracle gives"),
    ("the classifier tells two intervals equal by their written bounds",
     (PYS, "return cmp(sa, sb) == 0 and cmp(ea, eb) == 0", "return a.cql() == b.cql()"), VERDICTS, "selftest: the equality of the classifier is wrong: Interval(0, 5] and Interval[1, 5]: False, want True"),
    ("the classifier tells any two intervals equal",
     (PYS, "return cmp(sa, sb) == 0 and cmp(ea, eb) == 0", "return True"), VERDICTS, "selftest: the equality of the classifier is wrong: Interval[1, 5] and Interval[1, 6]: True, want False"),
    ("the classifier explains a Long error of cql-execution by any error",
     (PYS, 'refans.startswith("error: Encountered unexpected error during execution") \\\n', "True \\\n"), VERDICTS, "selftest: D293 js is explained with an answer that is an unrelated error"),
    ("the classifier explains the hour cut by an offset without looking at the reference's answer",
     (PYS, 'and model_agrees(op, a, b, {"instants"}, refans):', ":"), VERDICTS, "selftest: D1331 java is explained with an answer that is an unrelated error"),
    ("the classifier explains the hour cut by an offset where no offset cuts it",
     (PYS, "overlapping(a, b) and cut_by_offset(a, b) \\\n", "overlapping(a, b) \\\n"), VERDICTS, "verdicts moved"),
    ("the classifier explains an except of mixed precisions by any error of Java",
     (PYS, 'if refans.startswith(UNDEFINED) and eng == "null"', 'if refans.startswith("error:") and eng == "null"'), VERDICTS, "selftest: D1585 java is explained with an answer that is an unrelated error"),
    # Finding 1 of round 2: a quirk measured on cql-execution explains no answer of Java.
    ("the classifier explains Java by a quirk of cql-execution",
     (PYS, 'if ref != "js" and JS_ONLY.intersection(feats):', 'if False:'), VERDICTS, "verdicts moved"),
    # Finding 1 of round 3: the bounds as written, measured on cql-execution, explain no answer of Java.
    ("the classifier explains Java by the bounds as written",
     (PYS, '"jsint", "long", "cut", "written"}', '"jsint", "long", "cut"}'), VERDICTS, "verdicts moved"),
    # Finding 1 of round 1: a comparison that is not decided is null in except, never an error.
    ("except fails on an undecided starting point",
     (FI, "\t\tcmpLow, err := compareVals(pts.startA, pts.startB)\n\t\tif err != nil {\n\t\t\tif cqltypes.UndecidableComparison(err) {",
      "\t\tcmpLow, err := compareVals(pts.startA, pts.startB)\n\t\tif err != nil {\n\t\t\tif false {"), HAND, "want"),
    ("except fails on an undecided ending point",
     (FI, "\t\tcmpHigh, err := compareVals(pts.endA, pts.endB)\n\t\tif err != nil {\n\t\t\tif cqltypes.UndecidableComparison(err) {",
      "\t\tcmpHigh, err := compareVals(pts.endA, pts.endB)\n\t\tif err != nil {\n\t\t\tif false {"), HAND, "want"),
    ("except fails on an undecided inclusion",
     (FI, "\tincluded, err := b.Includes(a)\n\tif err != nil {\n\t\tif cqltypes.UndecidableComparison(err) {",
      "\tincluded, err := b.Includes(a)\n\tif err != nil {\n\t\tif false {"), HAND, "want"),
    # Finding 3 of round 1.
    ("the fallback of the ending points has its operands reversed",
     (I, "if errA != nil || errB != nil {\n\t\treturn a.High, b.High\n\t}", "if errA != nil || errB != nil {\n\t\treturn b.High, a.High\n\t}"), HAND, "want"),
    ("the oracle gives February 28 days in every year",
     (PYS, "        return 29 if (y % 4 == 0 and y % 100 != 0) or y % 400 == 0 else 28", "        return 28"), FROM_SCRIPT, "the oracle gives"),
    ("the oracle answers an except it cannot decide with the first interval",
     (PYS, '    if overlaps is None:\n        return "null"', "    if overlaps is None:\n        return a"), FROM_SCRIPT, "the oracle gives"),
    ("the area moves when includes compares the written bounds",
     (I, "sa, errA := i.Start()\n\tsb, errB := other.Start()", "sa, errA := i.Low, error(nil)\n\tsb, errB := other.Low, error(nil)"), AREA, "moved"),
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
for command in {tuple(m[2]) for m in mutations}:
    r = subprocess.run(list(command), cwd=baseline, capture_output=True, text=True, env=CLEAN_ENV)
    if r.returncode != 0:
        print(f"BASELINE FAILS: {' '.join(command)}\n{r.stdout[-2000:]}{r.stderr[-2000:]}")
        sys.exit(2)
print("baseline  passes")

survived = 0
for name, (path, old, new), command, text in mutations:
    copy = fresh_copy()
    target = os.path.join(copy, path)
    source = "\n" + open(target).read()
    if source.count(old) != 1:
        print(f"NOT APPLIED  {name}: {path}: found {source.count(old)} times")
        survived += 1
        continue
    open(target, "w").write(source.replace(old, new)[1:])
    r = subprocess.run(command, cwd=copy, capture_output=True, text=True, env=CLEAN_ENV)
    output = r.stdout + r.stderr
    if "build failed" in output or "[setup failed]" in output:
        print(f"BUILD FAILED {name}: a mutation that does not compile proves nothing\n{output[-1500:]}")
        survived += 1
    elif r.returncode == 0 or text not in output:
        print(f"SURVIVED     {name}: expected a failure saying {text!r}\n{output[-1500:]}")
        survived += 1
    else:
        print(f"caught       {name}")
sys.exit(1 if survived else 0)
PY
