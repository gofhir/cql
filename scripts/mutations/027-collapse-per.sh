#!/bin/sh
# Mutations of what plan 027 holds (docs/plans/027-collapse-per-precision.md):
# collapse … per reads each bound as start of / end of, cuts a temporal one to
# per's precision (a less precise one is left as written), merges when
# low' <= high' + per, infers per over the whole list, and writes the union with
# the bounds as written; and the area `collapses` holds it to its oracle.
# Each is applied to a copy of the repository; the command it names has to fail,
# and its output has to say why.
# Usage: sh scripts/mutations/027-collapse-per.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-027.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, re, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()


def run(*names, package="."):
    return ["go", "test", "-count=1", "-failfast", "-run", "^(" + "|".join(names) + ")$", package]


X = "funcs/interval_collapse.go"
def t(name):
    return run(name)
ONE = t("TestCollapsePerOfOneUnitIsItsAbsence")
INFER = t("TestCollapsePerIsInferredFromTheList")
CUT = t("TestCollapseReadsBoundsAtThePrecisionOfPer")
WITHIN = t("TestCollapseMergesWithinPer")
UNION = t("TestCollapseIsTheUnionOfWhatItMerges")
COARSE = t("TestCollapseLeavesALessPreciseBoundAsWritten")
ENDS = t("TestCollapsePerAtTheEnds")
ORACLE = t("TestTheCollapsesAreTheirOracle")
ZERO = t("TestCollapsePerOfZero")
ORDER = t("TestCollapseDoesNotDependOnTheOrderOfTheList")
AREA = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheSnapshots$/^collapses$", "."]
MOVED = "moved in collapses"

# One mutant is equivalent and left out: an omitted per over Integers read as
# meets (per 1 is its absence, D2).
# name, (path, old, new), command, text the failure has to hold
mutations = [
    # The rule low' <= high' + per.
    ("numbers reach strictly",
     (X, "return ln.ToDecimal().Value().LessThanOrEqual(hn.ToDecimal().Value().Add(s.amount))",
      "return ln.ToDecimal().Value().LessThan(hn.ToDecimal().Value().Add(s.amount))"), WITHIN, "want"),
    ("numbers reach without per",
     (X, "return ln.ToDecimal().Value().LessThanOrEqual(hn.ToDecimal().Value().Add(s.amount))",
      "return ln.ToDecimal().Value().LessThanOrEqual(hn.ToDecimal().Value())"), AREA, MOVED),
    ("numbers reach one step further",
     (X, "return ln.ToDecimal().Value().LessThanOrEqual(hn.ToDecimal().Value().Add(s.amount))",
      "return ln.ToDecimal().Value().LessThanOrEqual(hn.ToDecimal().Value().Add(s.amount).Add(decimal.NewFromInt(1)))"), ONE, "want"),
    ("a Quantity per is not converted to the unit of the bounds",
     (X, "\t\t\tstep = converted.Value()\n", "\t\t\t_ = converted\n"), AREA, MOVED),
    ("temporals reach strictly",
     (X, "\tcmp, err := compareVals(advanced, low)\n\treturn err == nil && cmp >= 0\n}\n\n// timeReaches",
      "\tcmp, err := compareVals(advanced, low)\n\treturn err == nil && cmp > 0\n}\n\n// timeReaches"), WITHIN, "want"),
    ("a Time reaches strictly",
     (X, "\tcmp, err := compareVals(advanced, low)\n\treturn err == nil && cmp >= 0\n}\n\n// IntervalCollapse",
      "\tcmp, err := compareVals(advanced, low)\n\treturn err == nil && cmp > 0\n}\n\n// IntervalCollapse"), AREA, MOVED),
    ("an undecided comparison merges",
     (X, "\tapart, err := compareVals(low, high)\n\tif err != nil {\n\t\treturn false\n\t}",
      "\tapart, err := compareVals(low, high)\n\tif err != nil {\n\t\treturn true\n\t}"), COARSE, "want"),
    ("a week is a day",
     (X, "\t\t\tn *= 7\n", "\n"), AREA, MOVED),
    # Bounds read as start of / end of, cut to per.
    ("an open low is read as closed",
     (X, "\tif !iv.LowClosed {\n\t\tif succ, err := cqltypes.Successor(low)", "\tif false {\n\t\tif succ, err := cqltypes.Successor(low)"), AREA, MOVED),
    ("an open low sorts by its value, not by its start",
     (X, "\tif !iv.LowClosed {\n\t\tif succ, err := cqltypes.Successor(iv.Low)", "\tif false {\n\t\tif succ, err := cqltypes.Successor(iv.Low)"), ORDER, "want"),
    ("an open high is read as closed",
     (X, "\tif !iv.HighClosed {\n\t\tif pred, err := cqltypes.Predecessor(high)", "\tif false {\n\t\tif pred, err := cqltypes.Predecessor(high)"), AREA, MOVED),
    ("a temporal bound is not cut to per",
     (X, "\tif t, ok := truncateTemporal(v, s.unit); ok {\n\t\treturn t\n\t}", "\tif t, ok := truncateTemporal(v, s.unit); ok && false {\n\t\treturn t\n\t}"), CUT, "want"),
    ("per is inferred from the first interval",
     (X, "\t\tif unit, ok = coarsestTemporalUnit(intervals); !ok {", "\t\tif unit, ok = coarsestTemporalUnit(intervals[:1]); !ok {"), AREA, MOVED),
    # The union.
    ("the union keeps the first high",
     (X, "\tif order.greaterHigh(h.iv, g.iv) {", "\tif order.greaterHigh(h.iv, g.iv) && false {"), UNION, "want"),
    # "a tie in value does not go to the closed high" moved to 034: the high is chosen by
    # its ending point now, so the tie is [.., 5] against [.., 6) and its mutation is
    # "collapse keeps the open high on a tie of the ends" in 034-overlaps-union.sh.
    ("a null high is not the greatest",
     (X, "\tcase a.High == nil:\n\t\treturn a.HighClosed && !isExtremeOf(o.typed(a), b.High, b.HighClosed, true) || !a.HighClosed && !isClosedHighExtreme(b)", "\tcase a.High == nil:\n\t\treturn false"), UNION, "want"),
    ("the reach does not grow with what merges",
     (X, "\t\tif cmp, err := compareVals(h.reach, g.reach); err == nil && (cmp > 0 ||",
      "\t\tif cmp, err := compareVals(h.reach, g.reach); err == nil && (cmp > 99 ||"), AREA, MOVED),
    ("an open low sorts before a closed one",
     (X, "\tif a.LowClosed != b.LowClosed {\n\t\treturn a.LowClosed", "\tif a.LowClosed != b.LowClosed {\n\t\treturn b.LowClosed"), AREA, MOVED),
    ("lows are ordered as written, not by their first instant",
     (X, "o.compare(startOfLow(a), startOfLow(b), LowBoundary, lowboundaryOf)",
      "func() int { c, _ := compareVals(startOfLow(a), startOfLow(b)); return c }()"), ORDER, "want"),
    ("the more precise low comes first on a tie",
     (X, "\t\treturn r < 0\n\t}\n\tif finerUnit(a.Low", "\t\treturn r > 0\n\t}\n\tif finerUnit(a.Low"), ORDER, "want"),
    ("on a tie of the start, the end that reaches less comes first",
     (X, "\t\treturn cmp > 0\n\t}\n\tif a.HighClosed != b.HighClosed {", "\t\treturn cmp < 0\n\t}\n\tif a.HighClosed != b.HighClosed {"), ORDER, "want"),
    ("on a tie of the start, the order of the list decides",
     (X, "\t\treturn finerUnit(a.Low, b.Low)\n\t}\n\treturn o.highLess(a, b)\n", "\t\treturn finerUnit(a.Low, b.Low)\n\t}\n\treturn false\n"), ORDER, "want"),
    ("an interval that starts where the union starts does not always merge",
     (X, "\tcase sameStart(startOfLow(iv), g.unionStart):", "\tcase false && sameStart(startOfLow(iv), g.unionStart):"), ORDER, "want"),
    ("an explicit per of 0 is an omitted per",
     (X, "\tif s.perVal != nil && amount.IsZero() {", "\tif false && amount.IsZero() {"), ZERO, "want"),
    ("a less precise bound is cut too",
     (X, "|| temporalRank(v) < s.perRank {", "|| temporalRank(v) < s.perRank-99 {"), COARSE, "want"),
    # The oracle and its files.
    ("the oracle gives a row another answer",
     ("testdata/collapses/oracle.tsv", "\nD1\t", "\nD1\tList[Interval[Integer 0, Integer 0]], "), ORACLE, "the oracle gives"),
    ("the snapshot gives a row another answer",
     ("testdata/snapshots/collapses.answers.tsv", "\nD2\t", "\nD2\tnull"), ORACLE, "the oracle gives"),
    ("a row of the oracle is not in the area",
     ("testdata/collapses/oracle.tsv", "\nD1\t", "\nD99999\tList[]\nD1\t"), ORACLE, "is in the oracle and not in the area"),
]

# A deliberate verdict of the area names its row in plan 027 (TestTheDivergencesAreConsistent).
plan = open(os.path.join(repo, "docs/plans/027-collapse-per-precision.md")).read()
divergences = [l.split("\t") for l in open(os.path.join(repo, "testdata/snapshots/collapses.divergences.tsv")).read().split("\n")
               if l and not l.startswith("#")]
named_once = [d[0] for d in divergences if d[2] == "deliberate" and "docs/plans/027-collapse-per-precision.md" in d[4]
              and len(re.findall(r"(?<![\w-])" + d[0] + r"(?![\w-])", plan)) == 1 and f" {d[0]} " in plan]
if not named_once:
    print("NO DELIBERATE ROW of plan 027 to mutate, named once in the plan as ` Dn `")
    sys.exit(2)
mutations.append(
    ("a deliberate row that cites a plan that does not name it",
     ("docs/plans/027-collapse-per-precision.md", f" {named_once[0]} ", " DX "), run("TestTheDivergencesAreConsistent"),
     "which does not name " + named_once[0]))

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
