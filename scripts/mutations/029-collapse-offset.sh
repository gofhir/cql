#!/bin/sh
# Mutations of what plan 029 holds (docs/plans/029-collapse-keeps-every-interval.md):
# collapse orders the intervals by the first instant of their start and the last
# instant of their end, and a DateTime that writes no offset (ToDateTime,
# DateTime(...), a FHIR dateTime) is at the offset of the evaluation, so it sorts
# by its instant next to values that write theirs; the property holds the engine to
# a model of instants that knows nothing of it, and the area `collapses` holds it to
# its oracle, which learned that offset. A list that holds a DateTime coarser than
# the hour with no offset is read as on main (decision of 01-12-2026): the guard
# is held by the chain of review round 2 and by the population of lists drawn
# against main's answers. Each is applied to a copy of the
# repository; the command it names has to fail, and its output has to say why.
# Usage: sh scripts/mutations/029-collapse-offset.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-029.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()


def run(*names, package="."):
    return ["go", "test", "-count=1", "-failfast", "-run", "^(" + "|".join(names) + ")$", package]


X = "funcs/interval_collapse.go"
T = "engine_collapse_offset_test.go"
HAND = run("TestCollapseKeepsEveryIntervalWithNoOffset", "TestCollapseDoesNotDependOnTheOrderWithNoOffset",
           "TestCollapseOrdersWrittenOffsetsNextToNoOffset", "TestCollapseKeepsAFHIRDateTimeWithNoOffset")
ENDS = run("TestCollapseOrdersTheEndsOfIntervalsThatStartTogether")
# The lists that hold a DateTime coarser than the hour with no offset answer as main does.
MAINS = run("TestCollapseKeepsMainsAnswerForTheChainOfRound2", "TestCollapseKeepsMainsAnswerForTheDayAmongHours",
            "TestCollapseWithAnUnplacedCoarseValueIsMains", "TestCollapseWhatBacklog1c56Leaves")
REACH = run("TestCollapseTakesTheHighThatReachesFurtherWithNoUnplacedValue")
PROPERTY = run("TestCollapseMatchesAnInstantModel")
ORACLE = run("TestTheCollapsesAreTheirOracle")
# The snapshot of the area is what runs the engine: D415 and D419 are in it.
AREA = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheSnapshots$/^collapses$", "."]
# The oracle file is written by the script that holds the oracle: a mutation of
# the script has to be written out before the test reads it.
ORACLE_FROM_SCRIPT = ["sh", "-c", "python3 -I scripts/collapses-area.py --oracle > testdata/collapses/oracle.tsv && "
                      "go test -count=1 -failfast -run '^TestTheCollapsesAreTheirOracle$' ."]

# name, (path, old, new), command, text the failure has to hold
mutations = [
    # The order of the intervals.
    ("lowLess drops the offset of a DateTime that writes none",
     (X, "o.compare(startOfLow(a), startOfLow(b), LowBoundary, lowboundaryOf)", "o.compare(startOfLow(a), startOfLow(b), lowboundaryOf, lowboundaryOf)"), HAND, "want"),
    ("highLess drops the offset of a DateTime that writes none",
     (X, "if cmp := o.compare(endOfHigh(a), endOfHigh(b), HighBoundary, highboundaryOf); cmp != 0", "if cmp := o.compare(endOfHigh(a), endOfHigh(b), highboundaryOf, highboundaryOf); cmp != 0"), ENDS, "want"),
    # Two highs that cannot be ordered as written: the one that may reach further
    # wins (decision of 01-12-2026, plan 029, code review round 1).
    ("greaterHigh keeps the first high when the two cannot be ordered",
     (X, "\t\treturn !o.legacy && o.compare(endOfHigh(a), endOfHigh(b), HighBoundary, highboundaryOf) > 0\n", "\t\treturn false\n"),
     REACH, "want"),
    ("a pair that cannot be ordered with the offset is left without an order (D415, D419)",
     (X, "\tcmp, _ := compareVals(complete(a, bare), complete(b, bare)) //nolint:errcheck // best-effort order\n\treturn cmp",
      "\tcmp, _ := compareVals(complete(a, bare), complete(b, bare)) //nolint:errcheck // best-effort order\n\treturn cmp * 0"), AREA, "moved"),
    # The guard: a list with a DateTime coarser than the hour and no offset is read as on main.
    ("the guard is removed: a list with an unplaced coarse DateTime is ordered by instants",
     (X, "if isUnplacedCoarse(iv.Low) || isUnplacedCoarse(iv.High) {", "if false && (isUnplacedCoarse(iv.Low) || isUnplacedCoarse(iv.High)) {"), MAINS, "want"),
    ("the guard is always on: every list is read as on main",
     (X, "\treturn collapseOrder{}\n}", "\treturn collapseOrder{legacy: true}\n}"), ENDS, "want"),
    ("a legacy list takes the high that reaches further",
     (X, "!o.legacy && o.compare(endOfHigh(a), endOfHigh(b), HighBoundary, highboundaryOf) > 0", "o.compare(endOfHigh(a), endOfHigh(b), HighBoundary, highboundaryOf) > 0"), MAINS, "want"),
    # The model of the property: a model that never joins, and one that joins
    # everything, each have to disagree with the engine.
    ("the model never joins",
     (T, "joins := len(out) > 0 && lowCut <= reach+step", "joins := len(out) > 0 && lowCut <= reach+step && false"), PROPERTY, "differ from the model"),
    ("the model joins everything",
     (T, "joins := len(out) > 0 && lowCut <= reach+step", "joins := len(out) > 0 && (lowCut <= reach+step || true)"), PROPERTY, "differ from the model"),
    ("the model does not cut to per",
     (T, "lowCut := cutTo(iv.start(), iv.low.offset, step)", "lowCut := iv.start()"), PROPERTY, "differ from the model"),
    ("the model reads an open low as closed",
     (T, "\tif iv.low.closed {\n\t\treturn iv.low.at\n\t}\n\treturn iv.low.at + 1", "\treturn iv.low.at"), PROPERTY,
     "differ from the model"),
    # The area: the oracle with no offset for what is written with none.
    ("the oracle reads a DateTime that writes no offset as UTC",
     ("scripts/collapses-area.py", "DEFAULT_OFFSET = -180", "DEFAULT_OFFSET = 0"), ORACLE_FROM_SCRIPT, "the oracle gives"),
    ("the oracle gives a row of the new block another answer",
     ("testdata/collapses/oracle.tsv", "\nD715\t", "\nD715\tList[Interval[Integer 0, Integer 0]], "), ORACLE, "the oracle gives"),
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
