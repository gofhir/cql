#!/bin/sh
# Mutations of what plan 032 holds (docs/plans/032-seconds-against-milliseconds.md):
# without a precision stated, seconds and milliseconds are one precision, a Decimal,
# and an absent millisecond is .0 (CQL 1.5.3, Author's Guide, "Comparing Dates and
# Times"), in the ordering of the types (CompareTemporal), in the family of `same as`
# (the components of two temporals), in the ordering of Min, Max and sort, in the
# index of distinct, union, intersect and except for lists of more than 32 elements,
# and in the step of a successor and a predecessor, which keeps the precision
# written. A precision stated stops where it says, and `millisecond of` still finds
# a millisecond a value does not write. The hand cases, the area `millis` and the
# conformance suite hold the engine to the text. The amplification of the plan reads `meets` by
# the starting and the ending points, with a direction (Meets: the ending point equal to the
# predecessor of the starting point, or the starting point equal to the successor of the ending
# point), so a mutation of the successor against the predecessor, of the raw bounds against the
# points, of the three values of the `or`, of the null bounds and of the limits of the type is
# caught by the rows of `meets`. Each mutation is applied to a copy of
# the repository; the command it names has to fail, and its output has to say why.
# Usage: sh scripts/mutations/032-millis.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-032.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()

TC = "types/temporal_compare.go"
EV = "eval/evaluator.go"
SC = "types/successor.go"
HAND = ["go", "test", "-count=1", "-failfast", "-run", "^TestMillis", "."]
MEETS = ["go", "test", "-count=1", "-failfast", "-run", "^(TestMillisByHand|TestMillisMeetsNodesThroughImportedELM|TestMillisThroughImportedELM)$", "."]
CLOSEDNULL = ["go", "test", "-count=1", "-failfast", "-run", "^TestMeetsReadsAClosedNullBoundAsTheExtremeOfItsType$", "."]
TYPES = ["go", "test", "-count=1", "-failfast", "-run", "^TestCompareTemporal_", "./types"]
AREA = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheSnapshots$/^millis$", "."]
CONF = ["go", "test", "-count=1", "-failfast", "./conformance"]
REFS = ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheReferences$/^millis$", "."]
VERDICTS = ["go", "test", "-count=1", "-failfast", "-run", "^TestTheDivergencesAreConsistent$", "."]
FI = "funcs/interval.go"
TCN = "types/closed_null.go"
FS = "funcs/interval_set.go"
PENDING = ["go", "test", "-count=1", "-failfast", "-run", "^TestThePendingVerdictsDoNotGrow$", "."]

# The ordering of two values that write the second or the millisecond, read in the
# ordering of the type, as an error: the way CompareTemporal answered before the plan.
SEPARATE_TIME = ("\tresult, err := ac.Compare(b)\n\tif err != nil && cqltypes.AmbiguousTemporalComparison(err) {",
                 "\tresult, err := ac.Compare(b)\n"
                 "\tif ta, ok := a.(fptypes.Time); ok && err == nil {\n"
                 "\t\tif tb, ok := b.(fptypes.Time); ok && ta.Precision() != tb.Precision() &&\n"
                 "\t\t\tta.Precision() >= fptypes.SecondPrecision && tb.Precision() >= fptypes.SecondPrecision {\n"
                 "\t\t\treturn 0, fptypes.ErrPrecisionMismatch\n\t\t}\n\t}\n"
                 "\tif err != nil && cqltypes.AmbiguousTemporalComparison(err) {")
SEPARATE_DATETIME = ("\tresult, err := ac.Compare(b)\n\tif err != nil && cqltypes.AmbiguousTemporalComparison(err) {",
                     "\tresult, err := ac.Compare(b)\n"
                     "\tif da, ok := a.(fptypes.DateTime); ok && err == nil {\n"
                     "\t\tif db, ok := b.(fptypes.DateTime); ok && da.Precision() != db.Precision() &&\n"
                     "\t\t\tda.Precision() >= fptypes.DTSecondPrecision && db.Precision() >= fptypes.DTSecondPrecision {\n"
                     "\t\t\treturn 0, fptypes.ErrPrecisionMismatch\n\t\t}\n\t}\n"
                     "\tif err != nil && cqltypes.AmbiguousTemporalComparison(err) {")

# name, (path, old, new), command, text the failure has to hold
mutations = [
    # CompareTemporal: the second and the millisecond are two precisions again.
    ("CompareTemporal separates the millisecond again (the hand cases)",
     (TC, "\tif shared >= precSecond {\n\t\treturn cmp, nil\n\t}", "\tif false {\n\t\treturn cmp, nil\n\t}"), HAND, "want"),
    ("CompareTemporal separates the millisecond again (its own tests)",
     (TC, "\tif shared >= precSecond {\n\t\treturn cmp, nil\n\t}", "\tif false {\n\t\treturn cmp, nil\n\t}"), TYPES, "want"),
    ("CompareTemporal separates the millisecond again (the area)",
     (TC, "\tif shared >= precSecond {\n\t\treturn cmp, nil\n\t}", "\tif false {\n\t\treturn cmp, nil\n\t}"), AREA, "moved"),
    ("CompareTemporal separates the millisecond again (the three official tests pass again)",
     (TC, "\tif shared >= precSecond {\n\t\treturn cmp, nil\n\t}", "\tif false {\n\t\treturn cmp, nil\n\t}"), CONF, "passes now"),
    # The family of `same as`: the components of two temporals.
    ("the components of two temporals separate the millisecond again (the hand cases)",
     (EV, "secondOrFiner := !explicitPrecision &&", "secondOrFiner := false && !explicitPrecision &&"), HAND, "want"),
    ("the components of two temporals separate the millisecond again (the area)",
     (EV, "secondOrFiner := !explicitPrecision &&", "secondOrFiner := false && !explicitPrecision &&"), AREA, "moved"),
    ("the components combine the millisecond with a precision stated (the hand controls)",
     (EV, "secondOrFiner := !explicitPrecision &&", "secondOrFiner :="), HAND, "want"),
    ("the components combine the millisecond with a precision stated (the suite controls)",
     (EV, "secondOrFiner := !explicitPrecision &&", "secondOrFiner :="), CONF, "expression: @T12:00:00 properly included in millisecond of Interval[@T12:00:00.001, @T21:59:59.999]\n                    got:  false"),
    ("an absent millisecond is .999 in the components",
     (EV, "\t\tlMaxPrec, rMaxPrec = precisionIndex(\"millisecond\"), precisionIndex(\"millisecond\")\n",
      "\t\tif lMaxPrec == 5 {\n\t\t\tlComps[6] = 999\n\t\t}\n\t\tif rMaxPrec == 5 {\n\t\t\trComps[6] = 999\n\t\t}\n"
      "\t\tlMaxPrec, rMaxPrec = precisionIndex(\"millisecond\"), precisionIndex(\"millisecond\")\n"), HAND, "want"),
    ("the components combine the minute with the millisecond too",
     (EV, "lMaxPrec >= precisionIndex(\"second\") && rMaxPrec >= precisionIndex(\"second\")",
      "lMaxPrec >= precisionIndex(\"minute\") && rMaxPrec >= precisionIndex(\"minute\")"), HAND, "want"),
    # The ordering of Min, Max and sort, which is not CompareTemporal's.
    ("compareValues separates the millisecond again for a Time (Min, Max and sort)", (EV,) + SEPARATE_TIME, HAND, "want"),
    ("compareValues separates the millisecond again for a DateTime (Min, Max and sort)", (EV,) + SEPARATE_DATETIME, HAND, "want"),
    # The index of the lists of more than 32 elements, apart from the pairwise one.
    ("the index of distinct keys a DateTime by its precision as well",
     (EV, "return \"t\" + x.ToTime().UTC().Format(time.RFC3339Nano), true",
      "return \"t\" + x.ToTime().UTC().Format(time.RFC3339Nano) + strconv.Itoa(int(x.Precision())), true"), HAND, "want"),
    # The step keeps the precision written.
    ("the successor of a Time to the second is a millisecond",
     (SC, "\tcase fptypes.SecondPrecision:\n\t\ts += delta\n\tcase fptypes.MinutePrecision:\n\t\tm += delta",
      "\tcase fptypes.SecondPrecision:\n\t\tms += delta\n\tcase fptypes.MinutePrecision:\n\t\tm += delta"), HAND, "want"),
    ("the successor of a DateTime to the second is a millisecond",
     (SC, "\tcase fptypes.DTSecondPrecision:\n\t\treturn \"second\"", "\tcase fptypes.DTSecondPrecision:\n\t\treturn \"millisecond\""), HAND, "want"),
    # The area and its references.
    # The amplification: `meets` reads the starting and the ending points, with a direction
    # (CQL 1.5.3, Appendix B, Meets), at the precision each writes.
    ("meets before reads the successor where the text reads the predecessor",
     (FS, "return intervalMeetsPoints(pr[0], pr[1], false)", "return intervalMeetsPoints(pr[0], pr[1], true)"), MEETS, "want"),
    ("meets after reads the successor of the starting point instead of the ending point",
     (FS, "return intervalMeetsPoints(pr[1], pr[0], true)", "return intervalMeetsPoints(pr[0], pr[1], true)"), MEETS, "want"),
    ("one undirected helper: before and after both step by the predecessor",
     (FI, "\t\tif successor {\n\t\t\tstep = cqltypes.Successor\n\t\t}\n", ""), MEETS, "want"),
    ("the starting point is the raw low bound, not the first point included",
     (FI, "point, err = iv.Start()", "point, err = iv.Low, nil"), MEETS, "want"),
    ("the ending point is the raw high bound, not the last point included",
     (FI, "point, err = iv.End()", "point, err = iv.High, nil"), MEETS, "want"),
    ("an equality that cannot be settled answers false instead of null",
     (FI, "\tif err != nil || !known {\n\t\treturn nil, err\n\t}", "\tif err != nil {\n\t\treturn nil, err\n\t}\n\tif !known {\n\t\treturn fptypes.NewBoolean(false), nil\n\t}"), MEETS, "want"),
    ("meets reads an unknown half as false instead of the three-valued or",
     (FI, "\treturn threeValuedOr(before, after), nil\n}\n\n// threeValuedOr", "\tif before == nil {\n\t\tbefore = fptypes.NewBoolean(false)\n\t}\n\tif after == nil {\n\t\tafter = fptypes.NewBoolean(false)\n\t}\n\treturn threeValuedOr(before, after), nil\n}\n\n// threeValuedOr"), MEETS, "want"),
    ("meets answers with the first half only",
     (FI, "\treturn threeValuedOr(before, after), nil\n}\n\n// threeValuedOr", "\t_ = after\n\treturn before, nil\n}\n\n// threeValuedOr"), MEETS, "want"),
    ("the null of one half is eager: meets is null when either half is",
     (FI, "\treturn threeValuedOr(before, after), nil",
      "\tif before == nil || after == nil {\n\t\treturn nil, nil\n\t}\n\treturn threeValuedOr(before, after), nil"), MEETS, "want"),
    ("two open bounds never meet",
     (FI, "\tend, err := meetingPoint(ending, true)\n",
      "\tif !ending.HighClosed && !starting.LowClosed {\n\t\treturn fptypes.NewBoolean(false), nil\n\t}\n\tend, err := meetingPoint(ending, true)\n"), MEETS, "want"),
    ("a closed null bound of a number is unknown, as only a temporal one was read",
     (FI, "return closedNullPoint(iv, end), nil",
      "other := iv.High\n\t\t\tif end {\n\t\t\t\tother = iv.Low\n\t\t\t}\n\t\t\treturn cqltypes.ExtremeLike(other, end), nil"), CLOSEDNULL, "want"),
    ("an integer closed null bound takes the extreme of Integer or Long by the magnitude of the other bound",
     (FI, "\t\tif maximum {\n\t\t\treturn fptypes.NewInteger(math.MaxInt64)\n\t\t}\n\t\treturn fptypes.NewInteger(math.MinInt64)",
      "\t\tlo, hi := int64(math.MinInt32), int64(math.MaxInt32)\n\t\tif n := v.(fptypes.Integer).Value(); n < lo || n > hi {\n\t\t\tlo, hi = math.MinInt64, math.MaxInt64\n\t\t}\n\t\tif maximum {\n\t\t\treturn fptypes.NewInteger(hi)\n\t\t}\n\t\treturn fptypes.NewInteger(lo)"),
     ["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheSnapshots$/^overlapsunion$", "."], "moved"),
    ("the extreme of a Quantity is left unknown",
     (TCN, "\t\treturn fptypes.NewQuantityFromDecimal(extremeDecimal(maximum), \"1\")", "\t\treturn nil"), CLOSEDNULL, "want"),
    ("a closed null bound is unknown, not the extreme of the type",
     (TCN, "\treturn ExtremeLike(sample, maximum)\n}", "\t_ = ExtremeLike(sample, maximum)\n\treturn nil\n}"), MEETS, "want"),
    ("an open null bound is the extreme of the type, not unknown",
     (FI, "if closed {\n\t\t\treturn closedNullPoint", "if closed || !closed {\n\t\t\treturn closedNullPoint"), MEETS, "want"),
    ("the step past the limit of the type is an error, not null",
     (FI, "if errors.Is(err, cqltypes.ErrPastRange) {", "if errors.Is(err, errors.ErrUnsupported) {"), MEETS, "want"),
    ("the or of meets is an and",
     (FI, "} else if t, ok := v.(fptypes.Boolean); ok && t.Bool() {\n\t\t\treturn v", "} else if t, ok := v.(fptypes.Boolean); ok && !t.Bool() {\n\t\t\treturn v"), MEETS, "want"),
    ("the area moves when an answer of the engine changes",
     ("testdata/snapshots/millis.answers.tsv", "D1\tBoolean false", "D1\tBoolean true"), AREA, "moved"),
    ("an answer of the Java engine changes",
     ("testdata/snapshots/millis.java.json", "\"D7\" : {\n      \"type\" : \"Boolean\",\n      \"value\" : false",
      "\"D7\" : {\n      \"type\" : \"Boolean\",\n      \"value\" : true"), REFS, "not the ones recorded"),
    ("an answer of cql-execution changes",
     ("testdata/snapshots/millis.js.json", "\"D7\": {\n      \"type\": \"Boolean\",\n      \"value\": false",
      "\"D7\": {\n      \"type\": \"Boolean\",\n      \"value\": true"), REFS, "not the ones recorded"),
    ("a verdict of a reference defect becomes an own defect",
     ("testdata/snapshots/millis.divergences.tsv", "D1\tjava\treference defect", "D1\tjava\town defect"), VERDICTS,
      "an own defect expects an answer other than this engine's"),
    # millis has no own defect since plan 034 closed D1023; the verdict check is the
    # same for every area, so the row is one of overlapsunion.
    ("a verdict of an own defect becomes a reference defect",
     ("testdata/snapshots/overlapsunion.divergences.tsv", "D2172\tjs\town defect", "D2172\tjs\treference defect"), VERDICTS,
      "a reference defect expects this engine's answer"),
    ("a verdict becomes unclassified",
     ("testdata/snapshots/millis.divergences.tsv", "D1\tjava\treference defect", "D1\tjava\tunclassified"), PENDING,
      "has no verdict"),
    ("a definition of the hand tests is missing from the corpus",
     ("testdata/snapshots/millis.cql", "define D2: @T10:30:00 != @T10:30:00.500", "define D2: @T10:30:00 != @T10:30:00.501"), HAND, "is a row of the hand tests"),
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
