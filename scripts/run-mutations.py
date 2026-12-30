#!/usr/bin/env python3
"""Runs the oracle mutation scripts, several at a time.

Usage: python3 -I scripts/run-mutations.py [directory-or-script ...]

Without arguments it runs scripts/mutations. Each script's output is printed
whole, in name order, and the exit status is 1 if any of them failed.
MUTATION_JOBS is how many run at once: by default the number of cores in CI and
3 otherwise, which leaves the machine usable.
"""
import collections, glob, os, shutil, signal, subprocess, sys, tempfile, time

# The longest first, so that none of them is left to run alone at the end. A
# script that is not here runs before all of these: nothing is known of it.
ORDER = [
    "003-evidence.sh", "034-overlaps-union.sh", "024-same-precision-offset.sh", "008-fhirpath.sh",
    "022-duration-out-of-range.sh", "036-open-null.sh", "037-timing-words.sh", "004-code-fields.sh", "023-interval-start-end.sh", "010-quantity.sh",
    "032-millis.sh", "025-hour-spread.sh", "015-durations.sh", "013-null.sh", "019-date-promotion.sh",
    "016-uncertainty.sh", "014-conversions.sh", "017-ages.sh", "033-quantity-step.sh", "002-adr.sh",
    "031-open-bounds.sh", "027-collapse-per.sh", "009-decimal.sh", "026-expand-truncates.sh", "030-expand-instant.sh",
    "020-differences.sh", "006-membership-model.sh", "005-membership.sh", "007-references.sh", "011-literal.sh",
    "029-collapse-offset.sh", "021-durationrange.sh", "012-suite.sh", "018-default-offset.sh",
    "001-decimal-division.sh", "028-reference-bump.sh",
]

# These run alone, after the rest: each has a mutation that only a time limit
# detects (a test that does not return in 5s), so under the load of other scripts
# it could be counted as caught for being slow.
EXCLUSIVE = {"009-decimal.sh", "010-quantity.sh"}

# How long a group that was asked to end has before it is killed.
GRACE_SECONDS = 2

Result = collections.namedtuple("Result", "name code seconds output")


def jobs():
    default = os.cpu_count() if os.environ.get("CI") else 3
    n = int(os.environ.get("MUTATION_JOBS") or default)
    if n < 1:
        sys.exit(f"MUTATION_JOBS={n}: want at least 1")
    return n


def scripts_in(paths):
    """The scripts of each path, which is a script or a directory of them, each
    of them once however it is written."""
    found = {}
    for path in paths:
        for script in glob.glob(os.path.join(path, "*.sh")) if os.path.isdir(path) else [path]:
            found.setdefault(os.path.realpath(script), script)
    return sorted(found.values(), key=lambda script: (os.path.basename(script), script))


def priority(script):
    name = os.path.basename(script)
    return (ORDER.index(name) if name in ORDER else -1, name)


def signal_group(process, sig):
    try:
        os.killpg(process.pid, sig)
        return True
    except (ProcessLookupError, PermissionError):  # no process left in the group
        return False


def end_groups(processes):
    """Ends each script with everything it started."""
    for p in processes:
        signal_group(p, signal.SIGTERM)
    deadline = time.monotonic() + GRACE_SECONDS
    while time.monotonic() < deadline and any([p.poll() is None or signal_group(p, 0) for p in processes]):
        time.sleep(0.05)
    for p in processes:
        signal_group(p, signal.SIGKILL)
        p.wait()


def open_up(directory):
    os.chmod(directory, os.stat(directory).st_mode | 0o700)


def remove(directory):
    """Removes a directory, with what a script left read-only or closed in it."""
    if os.path.isdir(directory):
        open_up(directory)
    for path, subdirectories, _ in os.walk(directory):
        # os.walk reads a directory before it yields it, so each one is opened
        # up while its parent is visited.
        for name in subdirectories:
            if not os.path.islink(os.path.join(path, name)):
                open_up(os.path.join(path, name))
    shutil.rmtree(directory, ignore_errors=True)
    if os.path.lexists(directory):
        print(f"left behind: {directory}", file=sys.stderr, flush=True)


def run(scripts, at_once, done):
    """Runs the scripts and calls done with each Result, in name order.

    Each script has its own process group and its own TMPDIR, which also holds
    its work directory, and, when GOTMPDIR is set, its own GOTMPDIR inside it.
    It also has its own GOCACHE, on GOTMPDIR's disk when it is set: what is
    compiled for a mutant is of no use to another script, and in a shared cache
    that of every script stayed, some 20 GB.
    What a script leaves is ended and removed when it finishes. On SIGINT,
    SIGTERM or SIGHUP the groups are ended, the directories removed and the
    interpreter exits.
    """
    scripts = scripts_in(scripts)
    # GOTMPDIR may be on a disk of its own, which is why it is set; it may also
    # not be mounted, which is said before anything is made.
    gotmp = os.environ.get("GOTMPDIR")
    if gotmp and not os.path.isdir(gotmp):
        sys.exit(f"GOTMPDIR={gotmp}: not a directory")
    queue = sorted((s for s in scripts if os.path.basename(s) not in EXCLUSIVE), key=priority)
    alone = sorted((s for s in scripts if os.path.basename(s) in EXCLUSIVE), key=priority)
    interrupted, running, results, reported = [], {}, {}, 0
    previous = {s: signal.signal(s, lambda number, _: interrupted.append(number))
                for s in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP)}
    # GOTMPDIR's first: if it cannot be written, nothing is left behind.
    try:
        gobase = tempfile.mkdtemp(prefix="mutations-run.", dir=gotmp) if gotmp else None
    except OSError as e:
        sys.exit(f"GOTMPDIR={gotmp}: {e.strerror}")
    base = tempfile.mkdtemp(prefix="mutations-run.")

    def start(script):
        name = f"{scripts.index(script)}-{os.path.splitext(os.path.basename(script))[0]}"
        directory = os.path.join(base, name)
        work = os.path.join(directory, "work")
        os.makedirs(work)
        env, own = dict(os.environ, TMPDIR=directory), [directory]
        if gobase:
            env["GOTMPDIR"] = os.path.join(gobase, name)
            os.mkdir(env["GOTMPDIR"])
            own.append(env["GOTMPDIR"])
        env["GOCACHE"] = os.path.join(own[-1], "go-cache")
        with open(directory + ".out", "wb") as out:
            process = subprocess.Popen(["sh", script, work], stdout=out, stderr=subprocess.STDOUT,
                                       env=env, start_new_session=True)
        running[script] = (process, own, time.monotonic())

    try:
        while reported < len(scripts) and not interrupted:
            while queue and len(running) < at_once:
                start(queue.pop(0))
            if not queue and not running and alone:
                start(alone.pop(0))
            time.sleep(0.05)
            for script, (process, own, began) in list(running.items()):
                if process.poll() is None:
                    continue
                seconds = time.monotonic() - began
                end_groups([process])
                del running[script]
                with open(own[0] + ".out", encoding="utf-8", errors="replace") as f:
                    results[script] = Result(os.path.basename(script), process.returncode, seconds, f.read())
                for directory in own:
                    remove(directory)
            while reported < len(scripts) and scripts[reported] in results:
                done(results.pop(scripts[reported]))
                reported += 1
        if interrupted:
            sys.exit(128 + interrupted[0])
    finally:
        end_groups([process for process, _, _ in running.values()])
        remove(base)
        if gobase:
            remove(gobase)
        for number, handler in previous.items():
            signal.signal(number, handler)


def main(paths):
    repo = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    scripts = scripts_in(paths or [os.path.join(repo, "scripts", "mutations")])
    if not scripts:
        sys.exit("no mutation scripts to run")
    at_once, failed = jobs(), []
    print(f"{len(scripts)} scripts, {at_once} at a time", flush=True)

    def show(result):
        print(f"== {result.name} (exit {result.code}, {result.seconds:.0f} s)\n{result.output.rstrip()}", flush=True)
        if result.code != 0:
            failed.append(result.name)

    run(scripts, at_once, show)
    if failed:
        print(f"{len(failed)} of {len(scripts)} scripts failed: {' '.join(failed)}")
        sys.exit(1)


if __name__ == "__main__":
    main(sys.argv[1:])
