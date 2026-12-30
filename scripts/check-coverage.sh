#!/bin/bash
# check-coverage.sh — verify per-package coverage floors
# Fails with exit code 1 if any package falls below its minimum.
#
# Uses parallel arrays instead of `declare -A` so the script works under
# macOS system bash 3.2 (which lacks associative arrays). Keep the two
# arrays index-aligned.

set -e

declare -a PKGS=(
    "lazybrew/cmd/lazybrew"
    "lazybrew/internal/app"
    "lazybrew/internal/brew"
    "lazybrew/internal/config"
    "lazybrew/internal/gui"
    "lazybrew/internal/gui/anim"
    "lazybrew/internal/gui/modal"
    "lazybrew/internal/gui/presentation"
    "lazybrew/internal/gui/style"
    "lazybrew/internal/gui/task"
    "lazybrew/internal/gui/testutil"
    "lazybrew/internal/gui/textutil"
    "lazybrew/internal/logtail"
    "lazybrew/internal/snapshot"
)
declare -a FLOORS=(42 68 90 91 90 86 90 98 90 94 43 98 91 89)

# Floors are the measured coverage rounded down, less 2 points of headroom
# for small drift (Q-cover-floors, 2026-11-20). Every package with tests has
# one; a new package gets one in the slice that adds it. internal/gui/flows is
# tests only (no statements to measure), so it has none. Raise only when
# tests land; do not lower without a decision log entry.

FAILED=0

# A package with statements and tests must have a floor (a test-only package,
# such as internal/gui/flows, has no statements to measure).
for pkg in $(go list -f '{{if and .GoFiles (or .TestGoFiles .XTestGoFiles)}}{{.ImportPath}}{{end}}' ./...); do
    found=0
    for p in "${PKGS[@]}"; do
        if [ "$p" = "$pkg" ]; then found=1; fi
    done
    if [ "$found" -eq 0 ]; then
        echo "FAIL: $pkg has tests but no coverage floor in $0"
        FAILED=1
    fi
done

# Floors only go up. BASE (a commit, e.g. origin/wip) compares against that
# commit's floors; a drop needs a ruling in work/questions.md, named in
# FLOOR_DROP_RULING (e.g. FLOOR_DROP_RULING=Q-cover-floors).
if [ -n "${BASE:-}" ] && base_src=$(git show "$BASE:scripts/check-coverage.sh" 2>/dev/null); then
    base_pkgs=$(echo "$base_src" | sed -n '/^declare -a PKGS=(/,/^)/p' | grep '"' | tr -d ' "')
    base_floors=$(echo "$base_src" | sed -n 's/^declare -a FLOORS=(\(.*\))/\1/p')
    j=0
    for floor in $base_floors; do
        j=$((j + 1))
        bpkg=$(echo "$base_pkgs" | sed -n "${j}p")
        for i in "${!PKGS[@]}"; do
            if [ "${PKGS[$i]}" = "$bpkg" ] && [ "${FLOORS[$i]}" -lt "$floor" ]; then
                if [ -n "${FLOOR_DROP_RULING:-}" ] && grep -q "$FLOOR_DROP_RULING" work/questions.md; then
                    echo "OK:   $bpkg floor ${floor} -> ${FLOORS[$i]} (ruling $FLOOR_DROP_RULING)"
                else
                    echo "FAIL: $bpkg floor lowered ${floor} -> ${FLOORS[$i]} without a ruling (set FLOOR_DROP_RULING=<Q-id>)"
                    FAILED=1
                fi
            fi
        done
    done
fi

for i in "${!PKGS[@]}"; do
    pkg="${PKGS[$i]}"
    floor="${FLOORS[$i]}"
    output=$(go test -cover -count=1 "$pkg" 2>/dev/null)
    cov=$(echo "$output" | sed -n 's/.*coverage: \([0-9.]*\)%.*/\1/p')
    if [ -z "$cov" ]; then
        echo "FAIL: could not get coverage for $pkg"
        FAILED=1
        continue
    fi
    int_cov=$(echo "$cov" | cut -d. -f1)
    if [ "$int_cov" -lt "$floor" ] 2>/dev/null; then
        echo "FAIL: $pkg coverage ${cov}% < minimum ${floor}%"
        FAILED=1
    else
        echo "OK:   $pkg coverage ${cov}% >= ${floor}%"
    fi
done

if [ "$FAILED" -eq 0 ]; then
    echo "All coverage floors met"
fi
exit "$FAILED"
