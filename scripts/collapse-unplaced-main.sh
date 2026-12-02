#!/usr/bin/env bash
# Regenerates testdata/collapses/unplaced-main.tsv: the answers of main's collapse
# for the population of lists with a DateTime coarser than the hour and no offset
# (plan 029, decision of 01-12-2026). The lists are drawn by
# engine_collapse_unplaced_test.go from a fixed seed; this script runs that test on a
# worktree of main, which writes what main answers, and removes the worktree.
# Usage: scripts/collapse-unplaced-main.sh [main-ref]   (default: main)
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
ref="${1:-main}"
tree="$(mktemp -d)"
trap 'git -C "$root" worktree remove --force "$tree" 2>/dev/null || true' EXIT
git -C "$root" worktree add --detach "$tree" "$ref" >/dev/null
cp "$root/engine_collapse_unplaced_test.go" "$tree/"
(cd "$tree" && UNPLACED_MAIN_WRITE="$tree/out.tsv" go test -count=1 -run TestCollapseWithAnUnplacedCoarseValueIsMains .)
mkdir -p "$root/testdata/collapses"
cp "$tree/out.tsv" "$root/testdata/collapses/unplaced-main.tsv"
echo "wrote testdata/collapses/unplaced-main.tsv from $(git -C "$tree" rev-parse --short HEAD)"
