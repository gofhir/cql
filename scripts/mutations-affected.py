#!/usr/bin/env python3
"""Runs the mutation scripts that the changes since main affect.

Usage: python3 -I scripts/mutations-affected.py

It is for the development cycle: make check runs every script. It chooses only
when what changed is production code, running whole each script that names a
changed file, and runs all of them when in doubt.
"""
import glob, os, re, subprocess, sys

repo = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def git(*args):
    return subprocess.run(["git", "-C", repo, *args], capture_output=True, text=True)


def listed(*args):
    result = git(*args)
    if result.returncode != 0:
        sys.exit(f"git {' '.join(args)}: {result.stderr}")
    return [p for p in result.stdout.split("\0") if p]


def changed_since(base):
    """The files that differ from base, in the working tree or the index, and
    the untracked ones. A rename is its two paths."""
    diff = ["diff", "--name-only", "--no-renames", "-z"]
    return sorted(set(listed(*diff, base) + listed(*diff, "--cached", base) +
                      listed("ls-files", "-o", "--exclude-standard", "-z")))


def cited(path):
    """Whether a test or its data name a document, whose content the tests then
    read."""
    result = git("grep", "-qF", "--untracked", "-e", path, "--", "*_test.go", "testdata/*", "*/testdata/*")
    if result.returncode > 1:
        sys.exit(f"git grep {path}: {result.stderr}")
    return result.returncode == 0


def code_of(script):
    # A file that only a comment speaks of is not one the script names.
    with open(script, encoding="utf-8") as f:
        return "".join(line for line in f if not line.lstrip().startswith("#"))


def names(code, path):
    # The whole path: engine.go is not named by internal/engine.go.
    return re.search(r"(?<![\w./-])" + re.escape(path) + r"(?![\w/-]|\.\w)", code) is not None


def choose(scripts):
    """The scripts to run, each with why, or None and why all of them."""
    base = git("merge-base", "HEAD", "main")
    if base.returncode != 0:
        return None, "there is no common base with main"
    code = {s: code_of(s) for s in scripts}
    chosen = {}
    for path in changed_since(base.stdout.strip()):
        if path.endswith("_test.go") or "testdata" in path.split("/") or path.startswith(("scripts/", "docs/adr/")):
            return None, f"{path} changed, which any script may depend on"
        if path.endswith(".md") and (not os.path.exists(os.path.join(repo, path)) or cited(path)):
            return None, f"{path} changed, which the tests read"
        naming = [s for s in scripts if names(code[s], path)]
        if not path.endswith((".go", ".md")):
            return None, f"{path} changed, which is not production code"
        if path.endswith(".go") and not naming:
            return None, f"no script names {path}"
        for s in naming:
            chosen.setdefault(s, []).append(path)
    return chosen, ""


def main():
    scripts = sorted(glob.glob(os.path.join(repo, "scripts", "mutations", "*.sh")))
    chosen, why = choose(scripts)
    if chosen is None:
        print(f"every script: {why}")
        selected = scripts
    else:
        selected = sorted(chosen)
        for s in selected:
            print(f"{os.path.basename(s)}: {', '.join(chosen[s])} changed")
        if not selected:
            print("nothing to run: no changed file is one a mutation script names")
            return
    sys.stdout.flush()
    runner = os.path.join(repo, "scripts", "run-mutations.py")
    os.execv(sys.executable, [sys.executable, "-I", runner, *selected])


if len(sys.argv) > 1:
    sys.exit("usage: python3 -I scripts/mutations-affected.py (it takes no arguments)")
main()
