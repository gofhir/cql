#!/bin/sh
# Mutations of what plan 036 holds (docs/plans/036-open-null-bound-is-unknown.md): an open
# null bound is unknown in contains, includes, their properly forms, the same at a
# precision and with an uncertainty, starts and ends during, and in the ELM the precision
# of In and Contains is kept (CQL 1.5.3, Author's Guide, Interval Values). Each mutation
# is applied to a copy of the repository; the commands it names have to fail, and their
# output has to say why. A command is run from the cheapest.
# Usage: sh scripts/mutations/036-open-null.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-036.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()

TY = "types/interval.go"
ON = "types/open_null.go"
UN = "types/undecidable.go"
EV = "eval/evaluator.go"
UM = "eval/uncertain_membership.go"
FS = "funcs/interval_set.go"
IM = "elm/importer.go"


def test(name):
    return ["go", "test", "-count=1", "-failfast", "-run", name, "."]


HAND = test("^TestOpenNullByHand$")
ENUM = test("^TestOpenNullIsItsEnumeration$")
ELM = test("^TestOpenNullThroughImportedELM$")
AREA = test("^TestAnswersMatchTheSnapshots$/^opennull$")
TYPES = ["go", "test", "-count=1", "-failfast", "-run", "^TestTheUnknownBoundIsNotATemporalAmbiguity$", "./types"]
CHECK = ["python3", "-I", "scripts/opennull-area.py", "--check", "testdata/snapshots/opennull.answers.tsv"]
BY_HAND, BY_SETS, MOVED = (HAND, "want"), (ENUM, "enumeration"), (AREA, "moved")

# name, (path, old, new), commands with the text each failure has to hold
mutations = [
    # types: Contains and Includes without a precision.
    ("contains reads an open null high as no bound",
     (TY, "\t\tif i.HighClosed {\n\t\t\treturn true, nil\n\t\t}\n\t\treturn atOrBefore(exactly", "\t\tif true {\n\t\t\treturn true, nil\n\t\t}\n\t\treturn atOrBefore(exactly"),
     [BY_SETS, MOVED]),
    ("contains reads an open null low as no bound",
     (TY, "\t\tif i.LowClosed {\n\t\t\treturn true, nil\n\t\t}\n\t\treturn atOrBefore(i.startRange()", "\t\tif true {\n\t\t\treturn true, nil\n\t\t}\n\t\treturn atOrBefore(i.startRange()"),
     [BY_SETS, MOVED]),
    ("contains is always unknown past an open null high",
     (TY, "return atOrBefore(exactly(endpoint{value: point}), i.endRange())", "return false, errUnknownBound"),
     [BY_SETS, MOVED]),
    ("contains is always unknown before an open null low",
     (TY, "return atOrBefore(i.startRange(), exactly(endpoint{value: point}))", "return false, errUnknownBound"),
     [BY_SETS, MOVED]),
    ("an open null comparison never says false",
     (ON, "\tif err != nil || ever == 0 {", "\tif err != nil || ever == 0 && false {"),
     [BY_SETS, MOVED]),
    ("contains stops at a starting point it cannot decide",
     (TY, "\tif lowErr != nil && !UndecidableComparison(lowErr) || lowErr == nil && !lowOk {", "\tif lowErr != nil || !lowOk {"),
     [BY_HAND, MOVED]),
    ("includes stops at a starting point it cannot decide, losing the false of the and",
     (TY, "\tlowOk, lowErr := i.includesLow(other)\n", "\tlowOk, lowErr := i.includesLow(other)\n\tif lowErr != nil {\n\t\treturn false, lowErr\n\t}\n"),
     [BY_SETS, MOVED]),
    ("a closed null low is read as an open one",
     (ON, "return i.Low == nil && !i.LowClosed }", "return i.Low == nil }"),
     [BY_HAND, MOVED]),
    ("a closed null high is read as an open one",
     (ON, "return i.High == nil && !i.HighClosed }", "return i.High == nil }"),
     [BY_HAND, MOVED]),
    ("an unknown ending point is not held after the start",
     (ON, "\t\t\tr.min = i.startRange().min\n", ""),
     [BY_SETS, MOVED]),
    ("an unknown starting point is not held before the end",
     (ON, "\t\t\tr.max = i.endRange().max\n", ""),
     [BY_SETS, MOVED]),
    ("includes reads an open null low as written",
     (TY, "\tif i.openNullLow() || other.openNullLow() {\n\t\treturn atOrBefore(", "\tif false {\n\t\treturn atOrBefore("),
     [BY_SETS, MOVED]),
    ("includes reads an open null high as written",
     (TY, "\tif i.openNullHigh() || other.openNullHigh() {\n\t\treturn atOrBefore(", "\tif false {\n\t\treturn atOrBefore("),
     [BY_SETS, MOVED]),
    ("properly includes does not ask to be larger",
     (TY, "\treturn AndOfComparisons(included, err, !same, sameErr)\n", "\t_, _ = same, sameErr\n\treturn included, err\n"),
     [BY_SETS, MOVED]),
    ("properly includes compares the starting points of an open null as written",
     (TY, "\tif i.openNullLow() || other.openNullLow() {\n\t\treturn before(", "\tif false {\n\t\treturn before("),
     [BY_SETS, MOVED]),
    ("properly includes compares the ending points of an open null as written",
     (TY, "\tif i.openNullHigh() || other.openNullHigh() {\n\t\treturn before(", "\tif false {\n\t\treturn before("),
     [BY_SETS, MOVED]),
    ("the function properly includes is includes and not equal again",
     (FS, "\tresult, err := a.ProperlyIncludes(b)\n", "\tresult, err := a.Includes(b)\n\tresult = result && !a.Equal(b)\n"),
     [BY_SETS, MOVED]),
    ("the open null error is not an undecidable comparison",
     (UN, " || errors.Is(err, errUnknownBound)", " || errors.Is(err, nil) && false"),
     [BY_HAND, MOVED]),
    # eval: at a precision.
    ("at a precision an open null low is read as written",
     (EV, "\tif unknownLow(iv) {\n\t\tif low, err", "\tif false {\n\t\tif low, err"),
     [BY_HAND, MOVED]),
    ("at a precision an open null high is read as written",
     (EV, "\tif unknownHigh(iv) {\n\t\tif high, err", "\tif false {\n\t\tif high, err"),
     [BY_HAND, MOVED]),
    ("at a precision an unknown point never says false",
     (EV, "\tif err != nil || !isFalse(ever) {", "\tif true {"),
     [BY_HAND, MOVED]),
    ("at a precision an unknown ending point is not held after the start",
     (EV, "return boundRange{min: startRange(iv).min, max: limit{side: 1}}", "return boundRange{max: limit{side: 1}}"),
     [BY_HAND, MOVED]),
    ("includes at a precision compares the bounds, not what is known of them",
     (EV, "outerStart, outerEnd := startRange(outer), endRange(outer)",
      "outerStart := exactly(effectiveStart(outer), 0)\n\touterEnd := exactly(effectiveEnd(outer), 0)"),
     [BY_HAND, MOVED]),
    ("properly with a point is true past an unknown bound",
     (EV, "\tif unknownLow(iv) || unknownHigh(iv) {\n\t\treturn nil, nil\n\t}\n", ""),
     [BY_HAND, MOVED]),
    # eval: the extreme of the type an unknown point reaches, which is a limit and
    # not a date.
    ("an unknown starting point has no minimum",
     (EV, "return boundRange{min: limit{side: -1}, max: endRange(iv).max}", "return boundRange{max: endRange(iv).max}"),
     [BY_HAND, MOVED]),
    ("an unknown ending point has no maximum",
     (EV, "return boundRange{min: startRange(iv).min, max: limit{side: 1}}", "return boundRange{min: startRange(iv).min}"),
     [BY_HAND]),
    ("an unknown starting point reaches down to the maximum",
     (EV, "return boundRange{min: limit{side: -1}, max: endRange(iv).max}", "return boundRange{min: limit{side: 1}, max: endRange(iv).max}"),
     [BY_HAND]),
    ("an unknown ending point reaches up to the minimum",
     (EV, "return boundRange{min: startRange(iv).min, max: limit{side: 1}}", "return boundRange{min: startRange(iv).min, max: limit{side: -1}}"),
     [BY_HAND]),
    ("the minimum of a DateTime without offset is lost",
     (EV, "\t\treturn boundRange{min: limit{side: -1}, max: endRange(iv).max}\n",
      "\t\tside := -1\n\t\tif d, ok := effectiveEnd(iv).(fptypes.DateTime); ok && !d.HasTZ() {\n\t\t\tside = 0\n\t\t}\n\t\treturn boundRange{min: limit{side: side}, max: endRange(iv).max}\n"),
     [BY_HAND]),
    ("the limit of an unknown point is compared as a date at UTC",
     (EV, "\t\tif a.value == nil {\n\t\t\ta.value = b.value\n\t\t}\n\t\tif b.value == nil {\n\t\t\tb.value = a.value\n\t\t}\n",
      "\t}\n\tif a.value == nil && a.side != 0 {\n\t\ta.value = extremeLike(b.value, a.side > 0)\n\t}\n\tif b.value == nil && b.side != 0 {\n\t\tb.value = extremeLike(a.value, b.side > 0)\n\t}\n\tif false {\n"),
     [BY_HAND]),
    ("a closed null is not the limit of an unknown point",
     (EV, "if a.side != 0 && a.side == b.side {", "if false {"),
     [BY_HAND, MOVED]),
    ("the open null error is read as a temporal ambiguity",
     (UN, "return err != nil && fptypes.IsUnknownTemporalComparison(err)\n",
      "return err != nil && (fptypes.IsUnknownTemporalComparison(err) || errors.Is(err, errUnknownBound))\n"),
     [(TYPES, "AmbiguousTemporalComparison")]),
    # eval: an uncertainty as the point.
    ("an uncertainty reads an open null high as no bound",
     (UM, "\tcase !iv.HighClosed:\n\t\terr = add(uncertainBeyond(x, effectiveStart(iv), notAfter))\n", ""),
     [BY_HAND]),
    ("an uncertainty reads an open null low as no bound",
     (UM, "\tcase !iv.LowClosed:\n\t\terr = add(uncertainBeyond(x, effectiveEnd(iv), notBefore))\n", ""),
     [BY_HAND]),
    ("an uncertainty past an unknown bound is false, not unknown",
     (UM, "\tif err != nil || !isTrue(res) {", "\tif err != nil {"),
     [BY_HAND]),
    # eval: starts during and ends during.
    ("starts during with an unknown start is in nothing",
     (EV, "(b == \"starts\" && unknownLow(leftIv) || b == \"ends\" && unknownHigh(leftIv))", "(b == \"ends\" && unknownHigh(leftIv))"),
     [BY_HAND, MOVED]),
    ("ends during with an unknown end is in nothing",
     (EV, "(b == \"starts\" && unknownLow(leftIv) || b == \"ends\" && unknownHigh(leftIv))", "(b == \"starts\" && unknownLow(leftIv))"),
     [BY_HAND, MOVED]),
    ("properly is ignored in starts and ends during",
     (EV, "\t\t\tif n.Operator.Properly && point != nil {", "\t\t\tif false && point != nil {"),
     [BY_HAND, MOVED]),
    # the ELM.
    ("the importer drops the precision of in and contains",
     (IM, "if node.Precision != \"\" && (op == ast.OpIn || op == ast.OpContains) {", "if false {"),
     [(ELM, "want")]),
    ("the importer drops the precision of contains",
     (IM, "(op == ast.OpIn || op == ast.OpContains)", "(op == ast.OpIn)"),
     [(ELM, "want")]),
    # the area and its oracle.
    ("the check of the area does not see an answer that changes",
     ("testdata/snapshots/opennull.answers.tsv", "D1\tBoolean false", "D1\tBoolean true"),
     [(CHECK, "disagreements")]),
    ("the oracle reads millisecond as minute",
     ("scripts/opennull-area.py", "\"millisecond\": 6}", "\"millisecond\": 5}"),
     [(CHECK, "self-test")]),
    ("a known defect row that turns from true to false is accepted",
     ("testdata/snapshots/opennull.answers.tsv", "D641\tBoolean true", "D641\tBoolean false"),
     [(CHECK, "D641:")]),
    ("a known defect row that turns from null to true is accepted",
     ("testdata/snapshots/opennull.answers.tsv", "D184\tnull", "D184\tBoolean true"),
     [(CHECK, "D184:")]),
    ("a known defect row that turns from false to null is accepted",
     ("testdata/snapshots/opennull.answers.tsv", "D436\tBoolean false", "D436\tnull"),
     [(CHECK, "D436:")]),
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
