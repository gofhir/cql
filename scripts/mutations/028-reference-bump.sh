#!/bin/sh
# Mutations of what plan 028 holds (docs/plans/028-reference-engine-5.8.md): the
# harness separates the evaluation from the encoding, so that an exception of
# encode(...), at any depth and in both entries, ends the run with a nonzero
# code instead of becoming a reference answer; the oracle of FHIR values uses or
# retires each exception it holds; and the inventory of the bump
# (scripts/reference-bump-inventory.py) rejects a row that is missing, repeated
# or unclassified, and a removed divergence that is not "corrected".
# Each is applied to a copy of the repository; the command it names has to fail,
# and its output has to say why. The harness mutations need Docker: one mutant is
# compiled once (against the repository's lib/, built by scripts/references.sh)
# and run on a tiny probe in both entries; they run only with CQL_MUTATIONS_DOCKER=1.
# The inventory ones run only with CQL_MUTATIONS_INVENTORY=1.
# Usage: sh scripts/mutations/028-reference-bump.sh [work-directory]
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
if [ $# -ge 1 ]; then
    work=$1
else
    work=$(mktemp -d "${TMPDIR:-/tmp}/mutations-028.XXXXXX")
    trap 'chmod -R u+w "$work" 2>/dev/null; rm -rf "$work"' EXIT
fi
python3 -I - "$repo" "$work" <<'PY'
import os, shutil, subprocess, sys

repo, work = sys.argv[1], sys.argv[2]
files = subprocess.run(["git", "-C", repo, "ls-files", "-co", "--exclude-standard"],
                       capture_output=True, text=True, check=True).stdout.split()
JAVA_IMAGE = "maven:3.10.0-eclipse-temurin-25"
EVALUATE = "internal/referenceharness/src/Evaluate.java"
INVENTORY = "docs/plans/028-inventory.tsv"
FHIR_ORACLE = "engine_fhir_oracle_test.go"
CLEAN_ENV = {k: v for k, v in os.environ.items() if not k.startswith("GITHUB_")}
CLEAN_ENV["CQL_INVENTORY_BASE_REPO"] = repo


def run(*names):
    return ["go", "test", "-count=1", "-run", "^(" + "|".join(names) + ")$", "."]


VALUES = run("TestTheFHIROracleValuesAreTheReferences")
CHECK = ["python3", "scripts/reference-bump-inventory.py", "--check"]


def lines_of(copy, path):
    return open(os.path.join(copy, path)).read().split("\n")


def delete_first_corrected(copy):
    rows = lines_of(copy, INVENTORY)
    i = next(i for i, l in enumerate(rows) if l.endswith("\tcorrected"))
    return "\n".join(rows[:i] + rows[i + 1:])


def duplicate_a_row(copy):
    rows = lines_of(copy, INVENTORY)
    return "\n".join(rows[:2] + [rows[1]] + rows[2:])


def unclassify_a_row(copy):
    rows = lines_of(copy, INVENTORY)
    rows[1] = rows[1].rsplit("\t", 1)[0] + "\tunclassified"
    return "\n".join(rows)


def corrected_as_kept(copy):
    rows = lines_of(copy, INVENTORY)
    i = next(i for i, l in enumerate(rows) if l.endswith("\tcorrected"))
    rows[i] = rows[i].rsplit("\t", 1)[0] + "\tstill reference defect"
    return "\n".join(rows)


def drop_a_kept_divergence(copy):
    """The first divergence of limits that is in no inventory row: its removal
    is not a correction."""
    inv = {tuple(l.split("\t")[:3]) for l in lines_of(copy, INVENTORY)[1:] if l}
    path = "testdata/snapshots/limits.divergences.tsv"
    rows = lines_of(copy, path)
    for i, l in enumerate(rows):
        c = l.split("\t")
        if i > 0 and len(c) > 6 and ("limits", c[0], c[1]) not in inv:
            return "\n".join(rows[:i] + rows[i + 1:])
    raise SystemExit("no kept divergence to drop")


# name, edits ((path, old, new) or (path, function of the copy)), command, text the failure has to hold
mutations = [
    ("an exception no row exercises",
     [(FHIR_ORACLE, "var fhirReferenceDefectValues = map[string]string{}",
       'var fhirReferenceDefectValues = map[string]string{"D99999 java": "an entry no row reaches"}')],
     VALUES, "D99999 java: no row exercises the exception"),
    ("an excepted value whose reference turns into an error",
     [(FHIR_ORACLE, "var fhirReferenceDefectValues = map[string]string{}",
       'var fhirReferenceDefectValues = map[string]string{"D345 java": "an entry the answer\'s type no longer reaches"}'),
      ("testdata/snapshots/fhir.java.json", '"D345" : {\n      "type" : "ValueSet",',
       '"D345" : {\n      "error" : "Boom",\n      "message" : "injected",\n      "type_" : "ValueSet",')],
     VALUES, "the exception is not exercised"),
    ("an inventory row deleted",
     [(INVENTORY, delete_first_corrected)], CHECK, "divergence removed and not a 'corrected' row"),
    ("an inventory row duplicated",
     [(INVENTORY, duplicate_a_row)], CHECK, "duplicated row"),
    ("an inventory row left unclassified",
     [(INVENTORY, unclassify_a_row)], CHECK, "unclassified row"),
    ("a removed divergence that is kept in the inventory",
     [(INVENTORY, corrected_as_kept)], CHECK, "divergence removed and not a 'corrected' row"),
    ("a divergence removed from the record with no correction behind it",
     [("testdata/snapshots/limits.divergences.tsv", drop_a_kept_divergence)], CHECK,
     "divergence removed and not a 'corrected' row"),
]


# The inventory is a frozen record of the bump (it is checked against the diff
# from the commit before it); a later increment that regenerates the references
# makes it stale, so its checks run only on request.
if os.environ.get("CQL_MUTATIONS_INVENTORY") != "1":
    mutations = [m for m in mutations if m[2] is not CHECK]
    print("skipped      the inventory baseline and mutations (set CQL_MUTATIONS_INVENTORY=1; "
          "the inventory is a frozen record of plan 028 and goes stale when a later increment regenerates the references)")


def fresh_copy():
    copy = os.path.join(work, "copy")
    shutil.rmtree(copy, ignore_errors=True)
    for f in files:
        src = os.path.join(repo, f)
        if os.path.isfile(src):
            os.makedirs(os.path.dirname(os.path.join(copy, f)), exist_ok=True)
            shutil.copy2(src, os.path.join(copy, f))
    return copy


def apply(copy, edits):
    for path, a, *b in edits:
        target = os.path.join(copy, path)
        source = open(target).read()
        if callable(a):
            mutated = a(copy)
            open(target, "w").write(mutated)
            continue
        if source.count(a) != 1:
            return f"{path}: found {source.count(a)} times"
        open(target, "w").write(source.replace(a, b[0]))
    return None


# Every command passes on an unmutated copy, or the mutations prove nothing.
baseline = fresh_copy()
for command in {tuple(m[2]) for m in mutations}:
    r = subprocess.run(list(command), cwd=baseline, capture_output=True, text=True, env=CLEAN_ENV)
    if r.returncode != 0:
        print(f"BASELINE FAILS: {' '.join(command)}\n{r.stdout[-2000:]}{r.stderr[-2000:]}")
        sys.exit(2)
print("baseline  passes")

survived = 0
for name, edits, command, text in mutations:
    copy = fresh_copy()
    miss = apply(copy, edits)
    if miss:
        print(f"NOT APPLIED  {name}: {miss}")
        survived += 1
        continue
    r = subprocess.run(command, cwd=copy, capture_output=True, text=True, env=CLEAN_ENV)
    output = r.stdout + r.stderr
    if "build failed" in output or "[setup failed]" in output:
        print(f"BUILD FAILED {name}: a mutation that does not compile proves nothing")
        survived += 1
    elif r.returncode == 0 or text not in output:
        print(f"SURVIVED     {name}: expected a failure saying {text!r}\n{output[-1500:]}")
        survived += 1
    else:
        print(f"caught       {name}")

# The harness: an exception thrown by encode(...), injected into a top-level
# Boolean (CQL_MUT=top) or into the Integer inside a list (CQL_MUT=nested), has
# to end both entries with a nonzero code and no reference written. One mutant,
# one compilation, six runs (two of them the control, with no injection).
INJECT = ('    static Object encodeValue(Value v) {\n        if (v == null) return null;\n',
          '    static Object encodeValue(Value v) {\n        if (v == null) return null;\n'
          '        if ("top".equals(System.getenv("CQL_MUT")) && v instanceof org.opencds.cqf.cql.engine.runtime.Boolean)\n'
          '            throw new IllegalStateException("injected");\n'
          '        if ("nested".equals(System.getenv("CQL_MUT")) && v instanceof org.opencds.cqf.cql.engine.runtime.Integer)\n'
          '            throw new IllegalStateException("injected");\n')
if os.environ.get("CQL_MUTATIONS_DOCKER") == "1":
    copy = fresh_copy()
    miss = apply(copy, [(EVALUATE, INJECT[0], INJECT[1])])
    harness = os.path.join(copy, "internal/referenceharness")
    lib = os.path.join(repo, "internal/referenceharness/lib")
    if miss:
        print(f"NOT APPLIED  the exception injected into encode: {miss}")
        survived += 1
    elif not os.path.isdir(lib):
        print(f"NOT APPLIED  the exception injected into encode: {lib} is not built; run scripts/references.sh first")
        survived += 1
    else:
        probe = os.path.join(work, "probe")
        shutil.rmtree(probe, ignore_errors=True)
        os.makedirs(probe)
        open(os.path.join(probe, "top.cql"), "w").write("library Top version '1.0'\n\ndefine D0: true\n")
        open(os.path.join(probe, "nested.cql"), "w").write("library Nested version '1.0'\n\ndefine D0: { 1 }\n")
        script = r'''
    cd /w && mkdir -p /m/out && javac -cp "/hl/*" -d /m/out src/*.java || { echo "build failed"; exit 0; }
    r() { # name, mutation, args...
        n=$1; m=$2; shift 2
        if [ "$m" = none ]; then unset CQL_MUT; else export CQL_MUT=$m; fi
        java -cp "/m/out:/hl/*" Evaluate "$@" > /m/$n.out 2> /m/$n.err
        echo "RUN $n exit=$?"
        if grep -q '"results"' /m/$n.out; then echo "RUN $n wrote-a-reference"; fi
        if grep -q EncodingError /m/$n.err; then echo "RUN $n says-EncodingError"; fi
    }
    r control-normal none /p/top.cql /p
    r control-each none -each /p/top.cql /p -
    r top-normal top /p/top.cql /p
    r top-each top -each /p/top.cql /p -
    r nested-normal nested /p/nested.cql /p
    r nested-each nested -each /p/nested.cql /p -
    '''
        mut = os.path.join(work, "mut")
        shutil.rmtree(mut, ignore_errors=True)
        os.makedirs(mut)
        r = subprocess.run(["docker", "run", "--rm", "-v", f"{harness}:/w:ro", "-v", f"{lib}:/hl:ro",
                            "-v", f"{probe}:/p:ro", "-v", f"{mut}:/m", JAVA_IMAGE, "sh", "-c", script],
                           capture_output=True, text=True, env=CLEAN_ENV)
        out = r.stdout
        if "build failed" in out or r.returncode != 0:
            print(f"BUILD FAILED the harness mutant: a mutation that does not compile proves nothing\n{out[-1500:]}{r.stderr[-1500:]}")
            survived += 1
        else:
            for c in ("control-normal", "control-each"):
                if f"RUN {c} exit=0" not in out:
                    print(f"BASELINE FAILS: the probe does not evaluate without an injection ({c})\n{out}")
                    sys.exit(2)
            for label, run_name in (("the exception injected into encode of a top-level value, normal entry", "top-normal"),
                                    ("the exception injected into encode of a top-level value, -each", "top-each"),
                                    ("the exception injected into encode of a list element, normal entry", "nested-normal"),
                                    ("the exception injected into encode of a list element, -each", "nested-each")):
                nonzero = f"RUN {run_name} exit=" in out and f"RUN {run_name} exit=0" not in out
                if nonzero and f"RUN {run_name} says-EncodingError" in out and f"RUN {run_name} wrote-a-reference" not in out:
                    print(f"caught       {label}")
                else:
                    print(f"SURVIVED     {label}: expected a nonzero exit saying EncodingError and no reference\n{out}")
                    survived += 1
else:
    print("skipped      the exception injected into encode (needs Docker and internal/referenceharness/lib; set CQL_MUTATIONS_DOCKER=1)")
sys.exit(1 if survived else 0)
PY
