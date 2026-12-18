#!/usr/bin/env bash
# Exercises the coverage gate's refusal paths on both the reports `make coverage`
# produced and deliberately broken copies of them.
#
# A green run here means every bad input was refused for the reason it is about:
# each case checks the exit code *and* the message the gate gave, so a non-zero
# exit from some other failure cannot stand in for a refusal. The real
# low-coverage case goes further: it proves the test subset itself passed and the
# rejection is the measured percentage against the threshold, and it prints the
# raw counts so the CI log carries the measurement, not just a verdict.
#
# Run it after `make coverage`: it reads that run's reports.
set -u

root=$(git rev-parse --show-toplevel) || exit 1
cd "$root" || exit 1
out=${COVERAGE_DIR:-dist/coverage}
go_report="$out/go.out"
node_report="$out/node.lcov"
for report in "$go_report" "$node_report"; do
  if [ ! -s "$report" ]; then
    echo "gate check: $report is missing; run make coverage first" >&2
    exit 1
  fi
done

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failures=0

# fixture makes a throwaway repository whose production sources are the named
# files under assets/, so a report can be checked against a real source set
# without touching this repository or leaving anything behind.
fixture() {
  dir=$1
  shift
  mkdir -p "$dir/assets"
  for file in "$@"; do : >"$dir/assets/$file"; done
  git -C "$dir" init -q
}

# run_fixture runs the gate inside a fixture repository: its root and production
# set are the fixture's, and report paths are passed relative to it.
run_fixture() {
  dir=$1
  shift
  ( cd "$dir" && bash "$root/hack/coverage.sh" "$@" )
}

# expect <label> <exit> <pattern> <command...> runs one case and requires both the
# exit code and the reason in the output.
expect() {
  label=$1
  want=$2
  pattern=$3
  shift 3
  "$@" >"$tmp/log" 2>&1
  got=$?
  if [ "$got" -ne "$want" ]; then
    printf 'FAIL  %-58s exit %d, want %d\n' "$label" "$got" "$want" >&2
    sed 's/^/  | /' "$tmp/log" | tail -4 >&2
    failures=$((failures + 1))
    return 0
  fi
  if ! grep -Eq "$pattern" "$tmp/log"; then
    printf 'FAIL  %-58s exit %d, but not for /%s/\n' "$label" "$got" "$pattern" >&2
    sed 's/^/  | /' "$tmp/log" | tail -4 >&2
    failures=$((failures + 1))
    return 0
  fi
  printf 'ok    %-58s exit %d  %s\n' "$label" "$got" \
    "$(grep -E "$pattern" "$tmp/log" | head -1 | sed 's/^[[:space:]]*//')"
}

# A threshold above the measurement must fail the gate on that measurement. The
# suite's measurement moves, so derive the next whole percentage above it
# instead of pinning a number a better-covered suite would outgrow.
read -r covered total <<<"$(bash hack/coverage.sh node-report "$node_report" | sed -n 's/^node lines: \([0-9]*\)\/\([0-9]*\)$/\1 \2/p')"
measured=$(( 100 * covered / total ))
# At 100% no whole-percentage threshold sits above the measurement, so the two
# refusal cases below only run while a higher threshold exists; the acceptance
# case above still proves the measurement itself passes.
if [ "$measured" -lt 100 ]; then
  above=$(( measured + 1 ))
  expect "a threshold above the node measurement" 1 \
    "node lines: [0-9]+/[0-9]+ \([0-9.]+%\), gate ${above}%" \
    env COVERAGE_MIN=$above bash hack/coverage.sh node-check "$node_report"
  # The threshold is a decimal whole percentage: 100 is compared as 100, and a
  # leading zero is refused instead of read as octal (`0100` would gate at 64%).
  expect "a threshold of 100 above the measurement" 1 \
    'node lines: [0-9]+/[0-9]+ \([0-9.]+%\), gate 100%' \
    env COVERAGE_MIN=100 bash hack/coverage.sh node-check "$node_report"
else
  printf 'ok    %-58s skipped  %s\n' "a threshold above the node measurement" \
    "the measurement is already 100%"
  printf 'ok    %-58s skipped  %s\n' "a threshold of 100 above the measurement" \
    "the measurement is already 100%"
fi

expect "a threshold written with a leading zero" 2 \
  "COVERAGE_MIN must be a whole percentage in decimal, got '0100'" \
  env COVERAGE_MIN=0100 bash hack/coverage.sh node-check "$node_report"

# A threshold the gate cannot compare against must be refused, not read as zero.
expect "a non-numeric threshold" 2 \
  "COVERAGE_MIN must be a whole percentage, got 'abc'" \
  env COVERAGE_MIN=abc bash hack/coverage.sh node-check "$node_report"
expect "a threshold outside 1..100" 2 \
  'COVERAGE_MIN must be between 1 and 100, got .101.' \
  env COVERAGE_MIN=101 bash hack/coverage.sh go

# A source's identity is its resolved path. A report can spell one file in
# absolute and relative form, but both resolve to the same file: counting them
# separately would inflate the numerator, so the duplicate is refused.
one="$tmp/one"
fixture "$one" app.js
printf 'SF:%s/assets/app.js\nLH:10\nLF:10\nend_of_record\nSF:assets/app.js\nLH:0\nLF:5\nend_of_record\n' \
  "$one" >"$one/two-spellings.lcov"
expect "an absolute and a relative record for one file" 1 \
  'the report carries assets/app.js more than once' \
  run_fixture "$one" node-check two-spellings.lcov

# The same file is accepted when it is named once, in either spelling, and a
# relative name is resolved against the directory the report lives in.
printf 'SF:assets/app.js\nLH:10\nLF:10\nend_of_record\n' >"$one/relative.lcov"
expect "a single relative source record" 0 \
  'node lines: 10/10 \(100\.00%\), gate 80%' \
  run_fixture "$one" node-check relative.lcov
printf 'SF:%s/assets/app.js\nLH:10\nLF:10\nend_of_record\n' "$one" >"$one/absolute.lcov"
expect "a single absolute source record" 0 \
  'node lines: 10/10 \(100\.00%\), gate 80%' \
  run_fixture "$one" node-check absolute.lcov
mkdir -p "$one/dist/coverage"
printf 'SF:../../assets/app.js\nLH:10\nLF:10\nend_of_record\n' >"$one/dist/coverage/nested.lcov"
expect "a relative record resolved against the report directory" 0 \
  'node lines: 10/10 \(100\.00%\), gate 80%' \
  run_fixture "$one" node-check dist/coverage/nested.lcov

# A repository total is the sum over every source: a fully covered first file
# must not hide a second file that drags the whole report below the threshold,
# and the same two sources pass when their total is above it.
two="$tmp/two"
fixture "$two" one.js two.js
printf 'SF:assets/one.js\nLH:10\nLF:10\nend_of_record\nSF:assets/two.js\nLH:0\nLF:10\nend_of_record\n' \
  >"$two/low.lcov"
expect "a multi-source report whose total is below the threshold" 1 \
  'node lines: 10/20 \(50\.00%\), gate 80%' \
  run_fixture "$two" node-check low.lcov
printf 'SF:assets/one.js\nLH:10\nLF:10\nend_of_record\nSF:assets/two.js\nLH:8\nLF:10\nend_of_record\n' \
  >"$two/pass.lcov"
expect "a multi-source report whose total passes" 0 \
  'node lines: 18/20 \(90\.00%\), gate 80%' \
  run_fixture "$two" node-check pass.lcov

# A report the gate cannot trust must be refused, each for its own reason.
printf 'SF:assets/app.js\nLH:2000\nLF:1795\nend_of_record\n' >"$one/impossible.lcov"
expect "a report with more hit lines than the file has" 1 \
  'reports 2000 of 1795 lines' \
  run_fixture "$one" node-check impossible.lcov

printf 'SF:assets/app.js\nLH:10\nLH:0\nLF:10\nend_of_record\n' >"$one/two-hit.lcov"
expect "a record carrying two LH lines" 1 \
  'the record for assets/app.js carries more than one LH line' \
  run_fixture "$one" node-check two-hit.lcov

printf 'SF:assets/app.js\nLH:10\nLF:10\nLF:10\nend_of_record\n' >"$one/two-total.lcov"
expect "a record carrying two LF lines" 1 \
  'the record for assets/app.js carries more than one LF line' \
  run_fixture "$one" node-check two-total.lcov

printf 'SF:assets/app.js\nLF:10\nLH:10\nend_of_record\n' >"$one/reordered.lcov"
expect "a record whose LF line precedes its LH line" 1 \
  'the LF line of assets/app.js comes before its LH line' \
  run_fixture "$one" node-check reordered.lcov

printf 'SF:assets/app.js\nLH:10\nLF:10\nend_of_record\nSF:assets/app.js\nLH:5\nLF:10\nend_of_record\n' \
  >"$one/duplicate.lcov"
expect "a report that lists one source twice" 1 \
  'the report carries assets/app.js more than once' \
  run_fixture "$one" node-check duplicate.lcov

printf 'SF:assets/not-shipped.js\nLH:1\nLF:1\nend_of_record\n' >"$one/foreign.lcov"
expect "a report carrying a source outside the production set" 1 \
  'sources outside the production set' \
  run_fixture "$one" node-check foreign.lcov

# The real low-coverage case: the Go test subset must run and pass, and the
# refusal must be that measured percentage against the threshold. The counts are
# printed so the CI log carries the measurement itself.
COVERAGE_DIR="$tmp/subset" GO_RUN=TestDeclaration bash hack/coverage.sh go \
  >"$tmp/subset.log" 2>&1
subset_exit=$?
subset_ok=$(grep -cE '^ok[[:space:]]+github\.com/tsic404/kos-appstore' "$tmp/subset.log")
subset_fail=$(grep -cE '^(FAIL|--- FAIL)' "$tmp/subset.log")
counts=$(grep -E '^go statements: [0-9]+/[0-9]+' "$tmp/subset.log" | tail -1)
gate_line=$(grep -E '^go statements: [0-9]+/[0-9]+ \([0-9.]+%\), gate 80%' "$tmp/subset.log" | tail -1)
hit=$(printf '%s\n' "$counts" | sed -n 's|^go statements: \([0-9]*\)/.*|\1|p')
total=$(printf '%s\n' "$counts" | sed -n 's|^go statements: [0-9]*/\([0-9]*\).*|\1|p')
if [ "$subset_exit" -eq 1 ] && [ "$subset_fail" -eq 0 ] && [ "$subset_ok" -ge 1 ] &&
  [ -n "$hit" ] && [ -n "$total" ] && [ $((hit * 100)) -lt $((80 * total)) ]; then
  printf 'ok    %-58s exit %d\n' "a real Go test subset measured below the threshold" "$subset_exit"
  printf '      the subset itself passed: %d package(s) ok, %d FAIL\n' "$subset_ok" "$subset_fail"
  printf '      refused on the measurement: %s — %d*100 < 80*%d\n' "$gate_line" "$hit" "$total"
else
  printf 'FAIL  %-58s exit %d (packages ok %d, FAIL %d, measured %s)\n' \
    "a real Go test subset measured below the threshold" "$subset_exit" \
    "$subset_ok" "$subset_fail" "${counts:-unknown}" >&2
  sed 's/^/  | /' "$tmp/subset.log" | tail -6 >&2
  failures=$((failures + 1))
fi

# The control: the same reports pass when nothing is wrong with them.
expect "the reports the coverage step produced" 0 \
  'node lines: [0-9]+/[0-9]+ \([0-9.]+%\), gate 80%' \
  bash hack/coverage.sh node-check "$node_report"

if [ "$failures" -ne 0 ]; then
  echo "gate check: $failures case(s) did not behave as required" >&2
  exit 1
fi
echo "gate check: every refusal path behaved as required"
