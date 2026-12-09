#!/bin/sh
# Mutations of what plan 030 holds (docs/plans/030-expand-orders-by-instant.md):
# expand of DateTimes at the hour or finer orders the intervals by the instant
# their truncated low bounds start at, merges what lies within a unit of per by
# instants, finds the first partition on or after a low bound by instant, and
# cuts the last partition by the instant of the high bound, where an offset
# written or the evaluation's gives each DateTime its instant; a pair that
# cannot be ordered by instant is compared as written. The hand cases hold the
# order, the merge and the first partition; the cases of an interval alone hold
# the last one; the property holds the engine to a model of instants that knows
# nothing of it; and the areas `expansions` and `expansionsoffset` hold it to
# their oracle. Each is applied to a copy of the repository; the command it
# names has to fail, and its output has to say why.
# Usage: sh scripts/mutations/030-expand-instant.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-030.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()


def run(*names, package="."):
    return ["go", "test", "-count=1", "-failfast", "-run", "^(" + "|".join(names) + ")$", package]


X = "funcs/interval_expand.go"
T = "engine_expand_offset_test.go"
ROWS = run("TestExpandOrdersAndCutsByInstant")
HAND = run("TestExpandHandCasesByInstant")
ALONE = run("TestExpandASingleIntervalByInstant")
PROPERTY = run("TestExpandMatchesAnInstantModel")
ORACLE = run("TestTheExpansionsAreTheirOracle")
# The snapshot of the area is what runs the engine.
AREA = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheSnapshots$/^expansions", "."]
# The oracle files are written by the script that holds the oracle: a mutation of
# the script has to be written out before the test reads them.
ORACLE_FROM_SCRIPT = ["sh", "-c", "python3 -I scripts/expansions-area.py --oracle > testdata/expansions/oracle.tsv && "
                      "python3 -I scripts/expansions-area.py --area expansionsoffset --oracle > testdata/expansions/oracle-offset.tsv && "
                      "go test -count=1 -failfast -run '^TestTheExpansionsAreTheirOracle$' ."]

# name, (path, old, new), command, text the failure has to hold
mutations = [
    # The order of the intervals.
    ("the list is ordered as written",
     (X, "c, err := compareStarts(ranges[i].lo, ranges[j].lo)", "c, err := compareVals(ranges[i].lo, ranges[j].lo)"), ROWS, "want"),
    # What lies within a unit of per joins.
    ("an interval joins by its low as written",
     (X, "if c, err := compareStarts(r.lo, oneUnit(last.hi)); err == nil && c <= 0 {", "if c, err := compareVals(r.lo, oneUnit(last.hi)); err == nil && c <= 0 {"), HAND, "want"),
    ("the merged high is chosen as written",
     (X, "if c, err := compareStarts(r.hi, last.hi); err == nil && c > 0 {", "if c, err := compareVals(r.hi, last.hi); err == nil && c > 0 {"), HAND, "want"),
    # The first partition of an interval after the anchor.
    ("the first partition is found as written",
     (X, "c, err := compareStarts(v, r.lo)", "c, err := compareVals(v, r.lo)"), HAND, "want"),
    # The last partition: an interval alone, whose answer a list of the intervals
    # ordered as written does not change.
    ("the last partition is cut as written",
     (X, "if c, err := compareStarts(end, r.hi); err != nil || c > 0 {", "if c, err := compareVals(end, r.hi); err != nil || c > 0 {"), ALONE, "want"),
    ("the last partition is cut one unit early",
     (X, "if c, err := compareStarts(end, r.hi); err != nil || c > 0 {", "if c, err := compareStarts(end, r.hi); err != nil || c >= 0 {"), ALONE, "want"),
    # What decides the instant.
    ("every comparison is as written",
     (X, "\tif hourOrFiner(a) && hourOrFiner(b) {\n\t\tif c, err := compareVals(complete(a, LowBoundary), complete(b, LowBoundary)); err == nil {\n\t\t\treturn c, nil\n\t\t}\n\t}\n",
      "\tif false {\n\t\tif c, err := compareVals(complete(a, LowBoundary), complete(b, LowBoundary)); err == nil {\n\t\t\treturn c, nil\n\t\t}\n\t}\n"), ROWS, "want"),
    ("the instant of an hour is not taken",
     (X, "return ok && dt.Precision() >= fptypes.DTHourPrecision", "return ok && dt.Precision() >= fptypes.DTMinutePrecision"), ROWS, "want"),
    ("a DateTime that writes no offset is placed at UTC",
     (X, "compareVals(complete(a, LowBoundary), complete(b, LowBoundary))", "compareVals(complete(a, lowboundaryOf), complete(b, lowboundaryOf))"), ROWS, "want"),
    ("the instant is the one of the high boundary of the first only",
     (X, "compareVals(complete(a, LowBoundary), complete(b, LowBoundary))", "compareVals(complete(a, LowBoundary), complete(b, HighBoundary))"), PROPERTY, "differ from the model"),
    # The model of the property: a model that never joins, one that joins
    # everything, one that does not cut to the unit, and one that reads an open
    # low as closed, each have to disagree with the engine.
    ("the model never joins",
     (T, "if n := len(runs); n > 0 && s.lo <= runs[n-1].hi {", "if n := len(runs); n > 0 && s.lo <= runs[n-1].hi && false {"), PROPERTY, "differ from the model"),
    ("the model joins everything",
     (T, "if n := len(runs); n > 0 && s.lo <= runs[n-1].hi {", "if n := len(runs); n > 0 && (s.lo <= runs[n-1].hi || true) {"), PROPERTY, "differ from the model"),
    ("the model does not cut to the unit",
     (T, "lo, hi := cutTo(iv.first(), iv.low.offset, unit), cutTo(iv.last(), iv.high.offset, unit)", "lo, hi := iv.first(), iv.last()"), PROPERTY, "differ from the model"),
    ("the model reads an open low as closed",
     (T, "\tif iv.low.closed {\n\t\treturn iv.low.at\n\t}\n\treturn iv.low.at + iv.unit", "\treturn iv.low.at"), PROPERTY, "differ from the model"),
    ("the model anchors at the first of the list",
     (T, "if !anchored || lo < anchor {", "if !anchored {"), PROPERTY, "differ from the model"),
    # The areas: the oracle with no offset for what is written with none, and a row
    # of the block given another answer.
    ("the oracle reads a DateTime that writes no offset as UTC",
     ("scripts/expansions-area.py", '"expansions": -180,', '"expansions": 0,'), ORACLE_FROM_SCRIPT, "the oracle gives"),
    ("the oracle anchors at the last of the list on a tie",
     ("scripts/expansions-area.py", "pick = min(ranges, key=", "pick = min(reversed(ranges), key="), ORACLE_FROM_SCRIPT, "the oracle gives"),
    ("the oracle gives a row of the block another answer",
     ("testdata/expansions/oracle.tsv", "\nD1000\t", "\nD1000\tList[Interval[Integer 0, Integer 0]], "), ORACLE, "the oracle gives"),
    ("the area moves when a partition is dropped",
     (X, "if c, err := compareStarts(end, r.hi); err != nil || c > 0 {", "if c, err := compareVals(end, r.hi); err != nil || c > 0 {"), AREA, "moved"),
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
