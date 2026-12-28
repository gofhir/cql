#!/bin/sh
# Mutations of the oracles of increment 001 (docs/plans/001-decimal-division.md).
# Each is applied to a copy of the repository; the command it
# names has to fail, and its output has to say why.
# Usage: sh scripts/mutations/001-decimal-division.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    # A directory of its own, removed when the script ends: each run copied the
    # repository into one and left it, until the disk was full.
    work=$(mktemp -d)
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()

DIV = "eval/evaluator.go"
ANS = "internal/referenceharness/answers/answers.go"
CONF = "conformance/conformance_test.go"


def only(name, package="."):
    return ["go", "test", "-count=1", "-run", f"^{name}$", package]


def area_test(test, area):
    return ["go", "test", "-count=1", "-run", f"^{test}$/^{area}$", "."]


def snapshots(area):
    return area_test("TestAnswersMatchTheSnapshots", area)


def references(area):
    return area_test("TestAnswersMatchTheReferences", area)


# name, (path, old, new), command, text the failure has to hold
mutations = [
    ("an Integer again", (DIV,
     "\t\treturn newDecimalFromD(quotient), nil\n\tcase ast.OpMod:",
     "\t\treturn funcs.IntegerOf(quotient), nil\n\tcase ast.OpMod:"),
     ["go", "test", "-count=1", "-run", "^TestConformance$/^CqlArithmeticFunctionsTest$/^Truncated_Divide$/^TruncatedDivide10d1ByNeg3D1$", "./conformance/"], "got:  -3 (types.Integer)"),
    ("Div rounded to 16 places, then truncated", (DIV,
     "quotient, _ := ld.QuoRem(rd, 0)", "quotient := ld.Div(rd).Truncate(0)"),
     references("division"), "divergences of division from the references are not"),
    ("floored instead of truncated toward zero", (DIV,
     "quotient, _ := ld.QuoRem(rd, 0)", "quotient := ld.Div(rd).Floor()"),
     references("division"), "divergences of division from the references are not"),
    ("scaled to 8 places (FLOOR) before truncating", (DIV,
     "quotient, _ := ld.QuoRem(rd, 0)", "quotient := funcs.ScaleDecimal(ld.DivRound(rd, 20)).Truncate(0)"),
     references("division"), "divergences of division from the references are not"),
    ("no Decimal range guard", (DIV,
     "if !funcs.WithinDecimal(quotient) {", "if false {"),
     only("TestATruncatedQuotientPastTheDecimalRangeIsNull"), "X = 9999999999999999999999999999; want null"),
    ("the int64 guard kept", (DIV,
     "if !funcs.WithinDecimal(quotient) {", "if !funcs.WithinDecimal(quotient) || !quotient.BigInt().IsInt64() {"),
     references("division"), "divergences of division from the references are not"),
    ("a large quotient moved by one", (DIV,
     "quotient, _ := ld.QuoRem(rd, 0)",
     "quotient, _ := ld.QuoRem(rd, 0)\n\t\tif quotient.Abs().GreaterThan(decimal.New(1, 18)) {\n\t\t\tquotient = quotient.Add(decimal.New(1, 0))\n\t\t}"),
     references("division"), "divergences of division from the references are not"),
    ("a large quotient moved by a hundred thousand", (DIV,
     "quotient, _ := ld.QuoRem(rd, 0)",
     "quotient, _ := ld.QuoRem(rd, 0)\n\t\tif quotient.Abs().GreaterThan(decimal.New(1, 18)) {\n\t\t\tquotient = quotient.Add(decimal.New(1, 5))\n\t\t}"),
     references("division"), "divergences of division from the references are not"),
    ("10^19 answered as 10^19 + 1", (DIV,
     "quotient, _ := ld.QuoRem(rd, 0)",
     "quotient, _ := ld.QuoRem(rd, 0)\n\t\tif quotient.Equal(decimal.New(1, 19)) {\n\t\t\tquotient = quotient.Add(decimal.New(1, 0))\n\t\t}"),
     snapshots("division"), "answers moved in division"),
    ("Same by value only", (ANS,
     "\t\tif isDecimal(a) != isDecimal(b) {\n\t\t\treturn false\n\t\t}\n", ""),
     only("TestNumbersAreComparedByValueWithinTheirType", "./internal/referenceharness/answers/"), "an Integer and a Decimal: Same("),
    ("Same blind to a reference Decimal against an Integer", (ANS,
     "\t\tif isDecimal(a) != isDecimal(b) {", "\t\tif !isDecimal(a) && isDecimal(b) {"),
     only("TestNumbersAreComparedByValueWithinTheirType", "./internal/referenceharness/answers/"), "a Decimal and an Integer: Same("),
    ("Same blind inside containers", (ANS,
     "\tif isDecimal(a) {\n\t\treturn \"Decimal \" + a.Num.String()\n\t}\n\treturn a.Num.String()",
     "\treturn a.Num.String()"),
     only("TestAContainersNumbersKeepTheirType", "./internal/referenceharness/answers/"), "a list: an Integer and a Decimal were reported the same"),
    ("Same tolerant of large whole numbers", (ANS,
     "max(writtenDigits(a.Num), writtenDigits(b.Num)) > floatWrittenDigits", "false"),
     only("TestAFloat64sNumbersAreTheSameAcrossPlatforms", "./internal/referenceharness/answers/"), "Same(99999999999999999999, 99999999999999999998) = true; want false"),
    ("SameExactly with the tolerance", (ANS,
     "\t\treturn isDecimal(a) == isDecimal(b) && a.Num.Equal(b.Num)\n", "\t\treturn Same(a, b)\n"),
     only("TestACorpusWithoutFloatsIsComparedExactly", "./internal/referenceharness/answers/"), "SameExactly(Decimal 10000000000000000000, Decimal 10000000000000100000) = true; want false"),
    ("valuesEqual by value only", (CONF,
     "return got.Equal(want) && sameNumberTypes(got, want)", "return got.Equal(want)"),
     only("TestValuesEqualTellsAnIntegerFromADecimal", "./conformance/"), "a nested list: an Integer answered for a Decimal passed"),
    ("an untyped output compared by value", (CONF,
     "return func(got, want fptypes.Value) bool { return valuesEqual(got, asDecimals(want)) }",
     "return func(got, want fptypes.Value) bool { return got != nil && want != nil && got.Equal(want) }"),
     only("TestAnUntypedOutputIsReadAsDecimals", "./conformance/"), "an Integer among the Decimal points passed"),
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
    source = open(target).read()
    if source.count(old) != 1:
        print(f"NOT APPLIED  {name}: {path}: found {source.count(old)} times")
        survived += 1
        continue
    open(target, "w").write(source.replace(old, new))
    r = subprocess.run(command, cwd=copy, capture_output=True, text=True, env=CLEAN_ENV)
    output = r.stdout + r.stderr
    if "build failed" in output or "[setup failed]" in output:
        print(f"BUILD FAILED {name}: a mutation that does not compile proves nothing")
        survived += 1
    elif r.returncode == 0 or text not in output:
        print(f"SURVIVED     {name}: expected a failure saying {text!r}")
        survived += 1
    else:
        print(f"caught       {name}")
sys.exit(1 if survived else 0)
PY
