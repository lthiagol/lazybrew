#!/bin/sh
# doctor — read-only dependency check for lazybrew.
# Contract: conventions/makefile-pattern-definition.md §2.7 — inspect only:
# never installs, writes, warms caches, or touches the network; suggestions
# are printed, never executed. Exit 0 iff every REQUIRED dependency is met.
# Floors come from go.mod, never from here.
#
# brew is checked with `--version` only: data commands (list/info/tap-info)
# fetch Homebrew's JSON API on brew 7 and would both slow this down and
# violate the read-only, no-network rule.
set -u
q=${1:-}
miss_req=0
miss_opt=0
ver_ge() { [ "$(printf '%s\n' "$2" "$1" | sort -V | head -1)" = "$2" ]; }
row() {
	g=$1 s=$2 n=$3 d=$4
	case $s in
		ok)  [ "$q" = "-q" ] && return 0; m='✓';;
		opt) m='!'; miss_opt=$((miss_opt + 1));;
		bad) m='✗'; miss_req=$((miss_req + 1));;
	esac
	if [ "$g" != "$group" ]; then group=$g; printf '%s\n' "$group:"; fi
	printf '%s\n' "$m $n${d:+ — $d}"
}
group=

# ---- build ----
floor=$(sed -n 's/^go \([0-9.]*\)$/\1/p' go.mod | head -1)
v=$(go version 2>/dev/null | sed 's/^go version go//; s/ .*//')
if printf '%s' "$v" | grep -q devel; then
	row build ok "go" "devel toolchain ($v) — floor check skipped"
elif [ -n "$v" ] && ver_ge "$v" "$floor"; then
	row build ok "go" "found $v (go.mod wants $floor+)"
elif [ -n "$v" ]; then
	row build bad "go" "found $v, go.mod wants $floor+"
else
	row build bad "go" "not found — https://go.dev/dl/"
fi
command -v gofmt >/dev/null 2>&1 && row build ok "gofmt" "make fmt-check" ||
	row build bad "gofmt" "not found — ships with go"
if [ "$(go env CGO_ENABLED 2>/dev/null)" = "1" ] && { command -v gcc >/dev/null 2>&1 || command -v clang >/dev/null 2>&1; }; then
	row build ok "cgo" "the race tests need it (make test)"
else
	row build bad "cgo" "off or no C compiler — the race tests (make test, in ci) need CGO_ENABLED=1 and cc"
fi

# ---- runtime ----
v=$(brew --version 2>/dev/null | awk 'NR==1 {print $2}')
if [ -n "$v" ]; then
	row runtime ok "brew" "found $v — the whole app drives it"
else
	row runtime bad "brew" "not found — https://brew.sh (Homebrew on Linux works too)"
fi

if [ "$miss_req" -gt 0 ]; then
	osuffix=
	[ "$miss_opt" -gt 0 ] && osuffix=", $miss_opt optional"
	echo "doctor: $miss_req required dependency(ies) missing$osuffix"
	exit 1
fi
suffix=
[ "$miss_opt" -gt 0 ] && suffix=" ($miss_opt optional unmet)"
[ "$q" = "-q" ] || echo "doctor: all required dependencies met$suffix"
