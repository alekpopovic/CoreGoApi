#!/usr/bin/env bash
set -euo pipefail
grep -E '^mode:|/internal/(auth|billing)/' tmp/coverage.out >tmp/critical.out
result=0
check_coverage() {
  local actual
  actual=$(go tool cover -func="tmp/$1.out" | awk '/^total:/ {sub(/%$/, "", $NF); print $NF}')
  printf '%s %s%% (minimum %s%%)\n' "$1" "$actual" "$2"
  awk -v actual="$actual" -v minimum="$2" 'BEGIN {exit !(actual+0 >= minimum+0)}' || result=1
}
check_coverage coverage "$1"
check_coverage domain "$2"
check_coverage critical "$3"
exit "$result"
