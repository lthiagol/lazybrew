#!/bin/bash
# check-tests-touched.sh — a change to production Go code ships with a test
# Fails with exit code 1 when BASE..HEAD changes a non-test .go file under
# internal/ or cmd/ but no *_test.go file.
#
# BASE defaults to the merge-base with origin/HEAD (else origin/main), or
# HEAD~1 when that is HEAD itself. Escape hatch: a commit in the range
# with a `No-Test: <reason>` trailer.

set -e

if [ -z "$BASE" ]; then
    for ref in origin/HEAD origin/main; do
        BASE="$(git merge-base HEAD "$ref" 2>/dev/null)" && break
    done
    if [ -z "$BASE" ] || [ "$BASE" = "$(git rev-parse HEAD)" ]; then
        BASE="$(git rev-parse -q --verify HEAD~1 || true)"
    fi
fi
if [ -z "$BASE" ]; then
    echo "tests-touched: no base commit; skipped"
    exit 0
fi
range="$BASE..HEAD"

# Added, copied, modified or renamed: deleting code needs no new test.
prod="$(git diff --name-only --diff-filter=ACMR "$range" -- 'internal/*.go' 'cmd/*.go' \
    | grep -v '_test\.go$' | grep -v '/testdata/' || true)"
if [ -z "$prod" ]; then
    exit 0
fi
if git diff --name-only "$range" -- '*_test.go' | grep -q .; then
    exit 0
fi
reason="$(git log --format='%(trailers:key=No-Test,valueonly)' "$range" | grep -m1 '[^[:space:]]' || true)"
if [ -n "$reason" ]; then
    echo "tests-touched: no test change in $range (No-Test:$reason)"
    exit 0
fi

echo "FAIL: $range changes production Go code but no *_test.go:"
echo "$prod" | sed 's/^/  /'
echo "Add a test that fails without the change, or a commit trailer"
echo "'No-Test: <reason>' when none can."
exit 1
