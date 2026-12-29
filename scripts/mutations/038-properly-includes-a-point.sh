#!/bin/sh
# Mutations of what plan 038 holds (docs/plans/038-properly-includes-a-point.md):
# `properly includes` a point is `contains` and an interval that is not the unit
# interval of the point (CQL 1.5.3, Appendix B, Properly Includes), and `properly
# between` stays > and <. Each mutation is applied to a copy of the repository;
# the commands it names have to fail, and their output has to say why. A command
# is run from the cheapest.
# Usage: sh scripts/mutations/038-properly-includes-a-point.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-038.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()

EV = "eval/evaluator.go"
UM = "eval/uncertain_membership.go"
TR = "elm/translator.go"


def test(name, package="."):
    return ["go", "test", "-count=1", "-failfast", "-run", "^" + name + "$", package]


TYPE = (test("TestProperlyIncludesAPointByType"), "want")
AT = (test("TestProperlyIncludesAPointAtAPrecision"), "want")
OFFSET = (test("TestProperlyIncludesAPointReadsTheHourInTheEvaluationOffset"), "at +05:30")
HAND = (test("TestProperlyIncludesAPointByHand"), "want")
DEFINITION = (test("TestProperlyIncludesAPointIsItsDefinition"), "want")
ELM = (test("TestProperlyIncludesAPointFromOurELM"), "from our ELM")
BETWEEN = (test("TestTranslate_BetweenExpression_Properly", "./elm"), "expected And(Greater, Less)")
MOVED = (["go", "test", "-count=1", "-failfast", "-run", "^TestAnswersMatchTheSnapshots$/^properpoints$", "."],
         "moved in properpoints")
CHECK = ["python3", "-I", "scripts/properpoints-area.py", "--check", "testdata/snapshots/properpoints.answers.tsv"]

END = "\treturn ThreeValuedAnd(contained, larger), nil\n"


def strict_at(end):
    return ("\tif p, err := " + end + "(iv); err == nil && p != nil && point.Equal(p) {\n"
            "\t\treturn fptypes.NewBoolean(false), nil\n\t}\n" + END)


# name, (path, old, new), commands with the text each failure has to hold
mutations = [
    ("the starting point is not properly included", (EV, END, strict_at("startOf")), [TYPE, MOVED]),
    ("the ending point is not properly included", (EV, END, strict_at("endOf")), [TYPE, MOVED]),
    ("a unit interval properly includes its point",
     (EV, END, "\t_ = larger\n\treturn contained, nil\n"), [TYPE, MOVED]),
    ("the unit interval is measured without the precision",
     (EV, "larger, err := holdsMoreThanOnePoint(frame, iv, point, precision)",
      "larger, err := holdsMoreThanOnePoint(frame, iv, point, \"\")"), [AT, MOVED]),
    ("the bounds are stepped before they are promoted",
     (EV, "\tiv = funcs.PromotedWithPoint(iv, point)\n", ""), [HAND, MOVED]),
    ("the question is asked of [p, p] at a precision",
     (EV, "contained, _ = membershipAtPrecision(frame, iv, point, precision)",
      "contained, _ = membershipAtPrecision(frame, iv, cqltypes.NewInterval(point, point, true, true), precision)"),
     [AT, MOVED]),
    ("the question is asked of [p, p]",
     (EV, "\t\tin, err := iv.Contains(point)\n",
      "\t\tin, err := iv.Includes(cqltypes.NewInterval(point, point, true, true))\n"), [HAND]),
    ("a null is not read at the end of the type",
     (EV, "\tif low == nil {\n\t\tsample := high", "\tif false && low == nil {\n\t\tsample := high"), [AT]),
    ("the end of the type is that of the point",
     (EV, "\t\tsample := low\n\t\tif sample == nil {", "\t\tvar sample fptypes.Value\n\t\t_ = low\n\t\tif sample == nil {"), [ELM]),
    ("every open null is unknown",
     (EV, "\tlow, high := iv.Low, iv.High\n", "\tif unknown {\n\t\treturn nil, nil\n\t}\n\tlow, high := iv.Low, iv.High\n"), [AT, MOVED]),
    ("an open null is read as known",
     (EV, "\tif unknown && !isFalse(larger) {", "\tif false && unknown {"), [TYPE, MOVED]),
    ("an uncertain low bound is one of its values",
     (EV, "range possibleValues(iv.Low) {", "range possibleValues(iv.Low)[:1] {"), [HAND, MOVED]),
    ("an uncertain high bound is one of its values",
     (EV, "range possibleValues(iv.High) {", "range possibleValues(iv.High)[:1] {"), [HAND, MOVED]),
    ("values that disagree answer as the first",
     (EV, "answers[0] == nil || isTrue(answer) != isTrue(answers[0]) {\n\t\t\treturn nil, nil",
      "answers[0] == nil || isTrue(answer) != isTrue(answers[0]) {\n\t\t\treturn answers[0], nil"), [HAND, MOVED]),
    ("a Decimal is not compared with a Quantity",
     (EV, "cmp, err := cqltypes.CompareTemporal(start, end); err == nil {\n\t\t// The comparison `<`",
      "cmp, err := start.(fptypes.Comparable).Compare(end); err == nil {\n\t\t// The comparison `<`"), [ELM, AT, DEFINITION]),
    ("the hour is read at UTC",
     (EV, "larger, err = temporalBefore(frame, start, end, precision)",
      "larger, err = temporalBefore(time.UTC, start, end, precision)"), [OFFSET, DEFINITION]),
    ("an uncertainty takes the strict path",
     (UM, "res, err := uncertainWithin(x, c, false)\n\t\tif err != nil || !properly {",
      "res, err := uncertainWithin(x, c, properly)\n\t\tif err != nil || true {"), [HAND, MOVED]),
    ("properly between is written as an inclusion",
     (TR, "\tif b.Properly {\n", "\tif b.Properly && false {\n"), [BETWEEN, ELM]),
    # the area and its oracle.
    ("the check of the area does not see an answer that changes",
     ("testdata/snapshots/properpoints.answers.tsv", "\nD1\tBoolean false", "\nD1\tBoolean true"), [(CHECK, "D1:")]),
    ("the oracle properly includes the point of a unit interval",
     ("scripts/properpoints-area.py", "return contained if form == \"contains\" else and3(contained, larger)",
      "return contained"), [(CHECK, "disagreements")]),
    ("the oracle answers for an interval that ends before it starts",
     ("scripts/properpoints-area.py", "raise ValueError(f\"not an interval: {self.interval()}\")", "pass"),
     [(CHECK, "not modeled and not refused: Interval[5, 1]")]),
    ("the oracle answers at a precision finer than the point",
     ("scripts/properpoints-area.py", "raise ValueError(f\"not modeled: {precision} of {point} in {low}, {high}\")", "pass"),
     [(CHECK, "not modeled and not refused: Interval[@T10, @T11]")]),
    ("the oracle answers for a DateTime with an offset next to one without it",
     ("scripts/properpoints-area.py", "raise ValueError(f\"not modeled: an offset in one of {low}, {high}, {point}\")", "pass"),
     [(CHECK, "not modeled and not refused: Interval[@2020-01-01T10:00:00Z")]),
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
