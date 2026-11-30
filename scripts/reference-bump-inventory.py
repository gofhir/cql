#!/usr/bin/env python3
"""Inventory of what a reference-engine bump changed (plan 028).

Reads every reference JSON that differs from main (git show main:<file> against
the working tree) and, for each file with a "results" map, every definition
whose answer changed (the "engine" field is ignored). One row per changed
(file, definition): area, definition, reference (java or js), the old answer, the
new answer and a class:

  corrected              the definition is no longer in the area's
                         testdata/snapshots/<area>.divergences.tsv for that reference
  still <class>          it stays there, with its class ("still reference defect",
                         "still deliberate", "still own defect")
  new divergence         it was not recorded on main and is recorded now
  still agrees           the answer changed and the engine agrees with it before
                         and after (not recorded either side)

Files that are not result maps (the ELM files, reference/probe.expected.json) go
to a second file as "elm changed".

The script exits nonzero when a row is missing, duplicated or unclassified, and
when the inventory disagrees with the diff of the *.divergences.tsv files: a
removed divergence has to be a "corrected" row, and every changed or added one
has to appear.

  python3 scripts/reference-bump-inventory.py          writes docs/plans/028-inventory{,-elm}.tsv
  python3 scripts/reference-bump-inventory.py --check  also reads the files on disk and fails when
                                                       they are not what the diff gives, or are
                                                       inconsistent with the divergence records
"""
import json
import os
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT = os.path.join(ROOT, "docs", "plans", "028-inventory.tsv")
OUT_ELM = os.path.join(ROOT, "docs", "plans", "028-inventory-elm.tsv")
# The commit before the bump: the inventory is the record of what the bump changed
# since then, so it must not follow main, whose diff against this branch is empty
# once it is merged.
BASE = "0fc09ed07c2c99ee43b20e029b07a789f2aceeaa"
HEADER = "area\tdefinition\treference\told answer\tnew answer\tclass"
CLASSES = ("corrected", "new divergence", "still agrees",
           "still reference defect", "still deliberate", "still own defect", "still unclassified")


# The base is read from this repository, or from the one CQL_INVENTORY_BASE_REPO names
# (the mutation scripts run on a copy that holds no .git).
BASE_REPO = os.environ.get("CQL_INVENTORY_BASE_REPO", ROOT)


def git(*args):
    return subprocess.run(["git", "-C", BASE_REPO, *args], check=True, capture_output=True, text=True).stdout


def base_text(path):
    r = subprocess.run(["git", "-C", BASE_REPO, "show", f"{BASE}:{path}"], capture_output=True, text=True)
    return r.stdout if r.returncode == 0 else None


def work_text(path):
    full = os.path.join(ROOT, path)
    return open(full).read() if os.path.exists(full) else None


def changed_files(top, suffixes):
    """Files under top that differ from main, by content: the working tree against
    git show main:<file>, whatever the index holds."""
    names = set(git("ls-tree", "-r", "--name-only", BASE, "--", top).split())
    for d, _, fs in os.walk(os.path.join(ROOT, top)):
        for f in fs:
            names.add(os.path.relpath(os.path.join(d, f), ROOT))
    return sorted(n for n in names if n.endswith(suffixes) and base_text(n) != work_text(n))


def tsv_rows(text):
    """Divergence rows keyed (definition, reference) -> the columns."""
    rows = {}
    for line in (text or "").splitlines():
        if not line or line.startswith("#"):
            continue
        cols = line.split("\t")
        if len(cols) < 7:
            fail(f"malformed divergence row: {line[:80]}")
        rows[(cols[0], cols[1])] = cols
    return rows


MISSING = object()


def show(a):
    if a is MISSING:
        return "(absent)"
    if isinstance(a, dict) and "error" in a:
        return f"error {a['error']}: {a.get('message', '')}"
    if isinstance(a, dict) and set(a) == {"type", "value"}:
        return f"{a['type']} {a['value']}"
    return json.dumps(a, separators=(",", ":"), ensure_ascii=False)


def clean(s):
    return s.replace("\\", "\\\\").replace("\t", "\\t").replace("\n", "\\n").replace("\r", "\\r")


def fail(msg):
    print("reference-bump-inventory: " + msg, file=sys.stderr)
    sys.exit(1)


def area_and_ref(path):
    """testdata/snapshots/limits.java.json -> (limits, java); None for a file that
    is not a reference of an area."""
    base = os.path.basename(path)
    for ref in ("java", "js"):
        if base.endswith(f".{ref}.json"):
            return base[: -len(f".{ref}.json")], ref
    if base == "runtime.expected.json":
        return "runtime", "java"
    if base == "runtime.expected.js.json":
        return "runtime", "js"
    return None


def divergence_path(area):
    return os.path.join("testdata", "snapshots", area + ".divergences.tsv")


def build():
    rows, elm, tsv_changes = [], [], []
    seen_tsv = {}
    for path in changed_files("testdata", (".json",)):
        old_text = base_text(path)
        new_text = work_text(path)
        old = json.loads(old_text) if old_text else None
        new = json.loads(new_text) if new_text else None
        is_results = any(isinstance(x, dict) and "results" in x for x in (old, new))
        if not is_results:
            elm.append(f"{path}\telm changed")
            continue
        ar = area_and_ref(path)
        if ar is None:
            fail(f"{path} has a results map and no area: classify it")
        area, ref = ar
        o = (old or {}).get("results", {})
        n = (new or {}).get("results", {})
        if area not in seen_tsv:
            seen_tsv[area] = (tsv_rows(base_text(divergence_path(area))),
                              tsv_rows(work_text(divergence_path(area))))
        before, after = seen_tsv[area]
        for name in sorted(set(o) | set(n)):
            if o.get(name, MISSING) == n.get(name, MISSING):
                continue
            key = (name, ref)
            was, is_ = key in before, key in after
            if was and not is_:
                cls = "corrected"
            elif was and is_:
                cls = "still " + after[key][2]
            elif not was and is_:
                cls = "new divergence"
            else:
                cls = "still agrees"
            rows.append((area, name, ref, clean(show(o.get(name, MISSING))), clean(show(n.get(name, MISSING))), cls))
    rows.sort(key=lambda r: (r[0], int(r[1][1:]) if r[1][1:].isdigit() else 0, r[1], r[2]))
    return rows, sorted(elm)


def reconcile(rows):
    """The rows against themselves and against the diff of the divergence records."""
    keys = {}
    for r in rows:
        if len(r) != 6 or not all(r):
            fail(f"row with an empty column: {r}")
        if r[5] not in CLASSES:
            fail(f"unclassified row: {r[:3]} class {r[5]!r}")
        k = r[:3]
        if k in keys:
            fail(f"duplicated row: {k}")
        keys[k] = r
    areas = {r[0] for r in rows}
    tsvs = set(changed_files("testdata/snapshots", (".divergences.tsv",)))
    for p in tsvs:
        areas.add(os.path.basename(p)[: -len(".divergences.tsv")])
    for area in sorted(areas):
        p = divergence_path(area)
        before = tsv_rows(base_text(p))
        after = tsv_rows(work_text(p))
        for key in sorted(set(before) | set(after)):
            name, ref = key
            row = keys.get((area, name, ref))
            b, a = before.get(key), after.get(key)
            if b is not None and a is None:
                if row is None or row[5] != "corrected":
                    fail(f"{area} {name} {ref}: divergence removed and not a 'corrected' row")
            elif b is None and a is not None:
                if row is None or row[5] != "new divergence":
                    fail(f"{area} {name} {ref}: divergence added and not a 'new divergence' row")
            elif b is not None and a is not None:
                # Evidence text alone may change; the class, the pinned answers may not
                # without the reference's answer having changed.
                if b[2] != a[2] or b[3:4] != a[3:4] or b[5:7] != a[5:7]:
                    if row is None:
                        fail(f"{area} {name} {ref}: divergence changed and has no row")
                    if row[5] != "still " + a[2]:
                        fail(f"{area} {name} {ref}: kept divergence has class {row[5]!r}, record says {a[2]!r}")
        for r in rows:
            if r[0] != area:
                continue
            key = (r[1], r[2])
            if r[5] == "corrected" and (key not in before or key in after):
                fail(f"{area} {r[1]} {r[2]}: 'corrected' but the record did not drop it")
            if r[5].startswith("still ") and r[5] != "still agrees" and key not in after:
                fail(f"{area} {r[1]} {r[2]}: {r[5]!r} but it is not in the record")
            if r[5] == "new divergence" and (key in before or key not in after):
                fail(f"{area} {r[1]} {r[2]}: 'new divergence' but the record does not add it")
            if r[5] == "still agrees" and (key in before or key in after):
                fail(f"{area} {r[1]} {r[2]}: 'still agrees' but the record holds it")


def read_inventory(path):
    lines = open(path).read().splitlines()
    if not lines or lines[0] != HEADER:
        fail(f"{path}: header is not the expected one")
    out = []
    for line in lines[1:]:
        out.append(tuple(line.split("\t")))
    return out


def main():
    check = "--check" in sys.argv[1:]
    rows, elm = build()
    reconcile(rows)
    text = HEADER + "\n" + "".join("\t".join(r) + "\n" for r in rows)
    elm_text = "file\tclass\n" + "".join(e + "\n" for e in elm)
    if check:
        disk = read_inventory(OUT)
        reconcile(disk)  # what is on disk, against the records
        if open(OUT).read() != text:
            fail(f"{OUT} is not what the diff against {BASE} gives: regenerate it")
        if open(OUT_ELM).read() != elm_text:
            fail(f"{OUT_ELM} is not what the diff against {BASE} gives: regenerate it")
        print(f"inventory ok: {len(rows)} rows, {len(elm)} elm files")
        return
    with open(OUT, "w") as f:
        f.write(text)
    with open(OUT_ELM, "w") as f:
        f.write(elm_text)
    counts = {}
    for r in rows:
        counts[r[5]] = counts.get(r[5], 0) + 1
    print(f"{len(rows)} rows, {len(elm)} elm files:", ", ".join(f"{k} {v}" for k, v in sorted(counts.items())))


main()
