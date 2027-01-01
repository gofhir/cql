#!/bin/sh
# Mutations of what plan 041 holds (docs/plans/041-model-values-by-element.md):
# two values of the model are equal by their elements (CQL 1.5.3, Appendix B,
# Equal), in each place that compares two values of any type, and a child with no
# value does not split a bucket of distinct; and a logarithmic scale against another
# unit has no answer. Each mutation is applied to a copy
# of the repository; the command it names has to fail, and its output has to say
# why.
# Usage: sh scripts/mutations/041-model-values.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-041.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
# A cache of its own, removed with the work directory.
export GOCACHE="$work/go-cache"
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()

EV = "eval/evaluator.go"
TY = "types/interval.go"
FN = "funcs/interval_set.go"


def test(name, package, text):
    return (["go", "test", "-count=1", "-failfast", "-run", "^" + name + "$", package], text)


def by_element(text):
    return test("TestModelValuesAreComparedByElement", "./eval", text)


# name, (path, old, new), commands with the text each failure has to hold
mutations = [
    ("= compares two model values as FHIRPath does",
     (EV, "return fptypes.NewBoolean(cqltypes.EqualValues(left, right)), nil",
      "return fptypes.NewBoolean(left.Equal(right)), nil"), [by_element(": Equal = true")]),
    ("!= compares two model values as FHIRPath does",
     (EV, "return fptypes.NewBoolean(!cqltypes.EqualValues(left, right)), nil",
      "return fptypes.NewBoolean(!left.Equal(right)), nil"), [by_element(": NotEqual = false")]),
    ("case compares two model values as FHIRPath does",
     (EV, "cqltypes.EqualValues(comp, when)", "comp.Equal(when)"), [by_element(": Case = 1")]),
    ("point from compares two model values as FHIRPath does",
     (EV, "cqltypes.EqualValues(start, end)", "start.Equal(end)"), [by_element(": PointFrom = {")]),
    ("IntervalPointFrom compares two model values as FHIRPath does",
     (FN, "cqltypes.EqualValues(interval.Low, interval.High)", "interval.Low.Equal(interval.High)"),
     [test("TestPointFromAnIntervalOfModelValues", "./funcs", "point from Interval")]),
    ("element equality of types has no rule for model values",
     (TY, "if equal, decided := ModelValuesEqual(a, b); decided {\n\t\treturn equal\n\t}\n\t", ""),
     [test("TestModelValuesAreEqualByElement", "./types", "valuesEqual(")]),
    ("containers have no rule for model values",
     (EV, "if equal, decided := cqltypes.ModelValuesEqual(a, b); decided {\n\t\tif equal {",
      "if equal, decided := cqltypes.ModelValuesEqual(a, b); decided && false {\n\t\tif equal {"),
     [by_element(": ListEqual = true")]),
    ("the collections have no rule for model values",
     (EV, "if equal, decided := cqltypes.ModelValuesEqual(a, b); decided {\n\t\treturn equal\n\t}\n\t", ""),
     [by_element(": Distinct = 1")]),
    ("an element with no value is counted in the key of an object",
     (EV, "items := valued(o.GetCollection(k))", "items := o.GetCollection(k)"),
     [test("TestDistinctOfNamesWithAndWithoutANullElement", "./eval", "keeps 2")]),
    ("the extensions of an element have no key",
     (EV, 'if k == "" || k == "resourceType" {', "if k == \"\" || k == \"resourceType\" || k[0] == '_' {"),
     [test("TestNamesThatDifferInAnExtensionFillTheirOwnBuckets", "./eval", "fill 1 buckets")]),
    ("an object is walked whole to learn that it holds something",
     (EV, "if _, object := c.(*fptypes.ObjectValue); !object {", "if _, object := c.(*fptypes.ObjectValue); !object && false {"),
     [test("TestTheKeyOfADeepObjectDoesNotWalkIt", "./eval", "the key of nine levels takes")]),
    ("a comparison through fhirpath's index of equal items passes the guard",
     (FN, "cqltypes.EqualValues(interval.Low, interval.High)",
      "fptypes.NewEqualityIndex(1).Contains(interval.Low)"),
     [test("TestEqualityOfValuesGoesThroughTheModel", ".", "funcs.IntervalPointFrom compares two values")]),
    ("a scale against another unit is unequal instead of unknown",
     (EV, "!lq.Decidable(rq)", "!lq.Comparable(rq)"),
     [test("TestAScaleAgainstAnotherUnitHasNoAnswer", ".", "2 'B' = 100 '1' = false")]),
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
