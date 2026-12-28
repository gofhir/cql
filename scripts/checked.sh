#!/bin/sh
# What make check checked, as the id of a git tree: the content of the tracked
# files and of the untracked ones that are not ignored, without docs/plans/,
# whose local records are never pushed. The user's index, refs and working tree
# are not touched.
#
# Usage: sh scripts/checked.sh id [commit]   prints the id of the working tree,
#                                            or of a commit
#        sh scripts/checked.sh run           runs make check-steps on a copy of
#                                            the working tree and records its id
#                                            if it passes
#        sh scripts/checked.sh passed id     whether that id is the recorded one
set -eu
cd "$(git rev-parse --show-toplevel)"

# The tree of the whole working tree, or of a commit: made in an index of its
# own. With "all" it keeps docs/plans/, which the tests read.
tree() {
    temp=$(mktemp -d)
    (
        trap 'rm -rf "$temp"' EXIT
        if [ "$1" = commit ]; then
            GIT_INDEX_FILE=$temp/index git read-tree "$2"
        else
            # The tracked files are listed from the user's index, so that one
            # that is ignored too is read, and then what is untracked.
            git ls-files -z >"$temp/tracked"
            GIT_INDEX_FILE=$temp/index git update-index --add --remove -z --stdin <"$temp/tracked"
            GIT_INDEX_FILE=$temp/index git add -A
        fi
        if [ "$1" != all ]; then
            # -f: a plan may differ in this index, in HEAD and on disk.
            GIT_INDEX_FILE=$temp/index git rm -r -q -f --cached --ignore-unmatch docs/plans
        fi
        GIT_INDEX_FILE=$temp/index git write-tree
    )
}

# In the common git directory, which linked worktrees share.
record=$(cd "$(git rev-parse --git-common-dir)" && pwd)/checked-tree

usage() {
    echo "usage: sh scripts/checked.sh id [commit] | run | passed id" >&2
    exit 2
}

case ${1:-} in
id)
    if [ $# -ge 2 ]; then tree commit "$2"; else tree working; fi
    ;;
run)
    [ $# -eq 1 ] || usage
    # What is checked is a commit of the content as it is now, which no ref
    # names, so that editing may go on while it is checked.
    content=$(tree all)
    commit=$(GIT_AUTHOR_NAME=checked GIT_AUTHOR_EMAIL=checked@localhost \
        GIT_COMMITTER_NAME=checked GIT_COMMITTER_EMAIL=checked@localhost \
        git commit-tree "$content" -p HEAD -m "make check")
    # The id to record is computed now: once the steps run, nothing of the
    # working tree is run, which may have moved to another branch.
    checked=$(tree commit "$commit")
    exec python3 -I - "$commit" "$record" "$checked" <<'PY'
import os, shutil, signal, subprocess, sys, tempfile, time

commit, record, checked = sys.argv[1:]
repo = os.getcwd()
# How long what runs has to end, when asked to, before it is killed: the
# mutation runner ends its own groups and removes its directories.
GRACE_SECONDS = 10

interrupted = []
for number in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
    signal.signal(number, lambda number, _: interrupted.append(number))


def alive(process):
    try:
        os.killpg(process.pid, 0)
        return True
    except (ProcessLookupError, PermissionError):
        return False


def end(process):
    """Ends the process with everything it started."""
    if alive(process):
        os.killpg(process.pid, signal.SIGTERM)
        deadline = time.monotonic() + GRACE_SECONDS
        while time.monotonic() < deadline and (process.poll() is None or alive(process)):
            time.sleep(0.05)
        if alive(process):
            os.killpg(process.pid, signal.SIGKILL)
    process.wait()


def call(directory, env, *command):
    """Runs a command in a process group of its own, and fails if it does."""
    process = subprocess.Popen(command, cwd=directory, env=env, stdin=subprocess.DEVNULL, start_new_session=True)
    try:
        while process.poll() is None and not interrupted:
            time.sleep(0.05)
    finally:
        end(process)
    if interrupted:
        sys.exit(128 + interrupted[0])
    if process.returncode != 0:
        sys.exit(process.returncode if process.returncode > 0 else 1)


# Without what points git at this repository, and without the flags of the make
# that runs this: with -i a failed step would pass, and be recorded.
local = subprocess.run(["git", "rev-parse", "--local-env-vars"], capture_output=True, text=True, check=True).stdout.split()
env = {k: v for k, v in os.environ.items() if k not in local and k not in ("MAKEFLAGS", "MFLAGS", "MAKELEVEL")}
# The real path: tools that resolve links (TMPDIR has one on macOS) see one name.
temp = os.path.realpath(tempfile.mkdtemp(prefix="checked."))
try:
    copy = os.path.join(temp, "repo")
    # --shared: the history, and the commit no ref names, are read from here.
    call(repo, env, "git", "clone", "-q", "--shared", "--no-checkout", repo, copy)
    call(copy, env, "git", "checkout", "-q", "--detach", commit)
    call(copy, env, "make", "check-steps")
    if interrupted:
        sys.exit(128 + interrupted[0])
    with open(record, "w") as f:
        f.write(checked + "\n")
finally:
    subprocess.run(["chmod", "-R", "u+rwx", temp], capture_output=True)
    shutil.rmtree(temp, ignore_errors=True)
PY
    ;;
passed)
    [ -f "$record" ] && [ "$(cat "$record")" = "$2" ]
    ;;
*)
    usage
    ;;
esac
