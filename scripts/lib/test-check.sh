#!/usr/bin/env bash
# test-check.sh — the assertions shell tests share. Source it, then
#   check "<what should hold>" <command> [args…]
# for each assertion and `finish` last; it prints PASS or FAIL (n) and sets
# the exit status. A test that defines `on_fail` gets it called after each
# failed check, to print what it captured. bash 3.2 compatible.

failures=0

check() {
  local name="$1"; shift
  if "$@"; then
    echo "  ok    $name"
  else
    echo "  FAIL  $name"
    failures=$((failures + 1))
    if type on_fail > /dev/null 2>&1; then on_fail; fi
  fi
}

is() { [ "$1" = "$2" ]; }
# File $1 contains text $2 (no regex).
has() { grep -qF -- "$2" "$1"; }
missing() { [ ! -e "$1" ]; }

finish() {
  echo
  if [ "$failures" -eq 0 ]; then
    echo "PASS"
  else
    echo "FAIL ($failures)"
    exit 1
  fi
}
