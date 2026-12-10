#!/usr/bin/env bash
# Coverage collection and gating for kos-appstore.
#
# Both languages use one collection entry and one counting formula so a before
# and an after measurement are comparable:
#   - Go: statement counts from the coverprofile (raw, not the rounded
#     `go tool cover -func` percentage). Only the packages that ship production
#     code are tested; `./tests/integration` would boot a control plane and is
#     contract evidence, not unit coverage.
#   - Node: line counts from the lcov report. The report only lists modules the
#     suite loaded, so the script compares that file set with
#     `git ls-files -- ':(glob)assets/**/*.js'` and refuses a report that missed
#     or added a source. Node 22 has no `--test-coverage-include-all`
#     (Node 26.7+), so this guard stands in for it. A source's identity is its
#     resolved path: an absolute SF is made repository-relative and a relative
#     SF is resolved against the lcov file's directory, so one file cannot be
#     counted twice under two spellings.
#
# Validation and counting are the same pass for each language: a report the gate
# compares is exactly a report the validator accepted, and a record it rejects is
# never added to the totals. A gate also refuses what it cannot judge — a
# threshold that is not a whole percentage in decimal, a profile or report that
# is malformed, duplicated, incomplete or out of order. The `*-report` entries
# only validate and count a file a case has already produced: they print a
# number and never declare it passing.
#
# Usage: hack/coverage.sh go|node                 collect and gate
#        hack/coverage.sh node-check <lcov>       gate one existing report
#        hack/coverage.sh go-report <profile>     validate and count only
#        hack/coverage.sh node-report <lcov>      validate and count only
# Env:
#   COVERAGE_DIR              report directory (default dist/coverage)
#   COVERAGE_MIN              minimum percentage, a whole number in decimal (default 80)
#   GO_RUN                    -run pattern for the Go unit tests (default .)
#   NODE_TEST_FILES           explicit test files (default: git ls-files tests/unit/**)
#   NODE_NAME_PATTERN         --test-name-pattern for a selected subset
set -u

root=$(git rev-parse --show-toplevel) || exit 1
cd "$root" || exit 1
out=${COVERAGE_DIR:-dist/coverage}
mkdir -p "$out" || exit 1
# Absolute from here on: the Node collector runs inside the report directory.
out=$(cd "$out" && pwd) || exit 1
min=${COVERAGE_MIN:-80}
go=${GO:-go}
node=${JS:-node}
# The packages whose statements belong in the Go denominator. Listing them keeps
# the integration suite and future test helpers out without a build tag;
# check_unit_packages refuses a production package this list forgot.
unit_packages="./appcenter ./artifact ./assets ./catalogue ./declaration ./cmd/..."

# validate_min refuses a threshold the gate cannot compare against: a value that
# is not a whole percentage would be read as 0 in the arithmetic below and let
# every report through. The comparison is base 10: shell arithmetic reads a
# leading zero as octal, so "0100" would otherwise gate at 64%, and the gate
# accepts only the decimal spelling of a whole percentage.
validate_min() {
  case $min in
    "" | *[!0-9]*)
      echo "coverage: COVERAGE_MIN must be a whole percentage, got '$min'" >&2
      exit 2
      ;;
  esac
  if [ "$min" != "$((10#$min))" ]; then
    echo "coverage: COVERAGE_MIN must be a whole percentage in decimal, got '$min'" >&2
    exit 2
  fi
  min=$((10#$min))
  if [ "$min" -lt 1 ] || [ "$min" -gt 100 ]; then
    echo "coverage: COVERAGE_MIN must be between 1 and 100, got '$min'" >&2
    exit 2
  fi
}

# check_unit_packages refuses a production package the fixed list does not name:
# a new package would otherwise stay out of the denominator while the gate kept
# reading a percentage of the older, smaller set.
check_unit_packages() {
  expected=$(mktemp)
  listed=$(mktemp)
  forgotten=$(mktemp)
  trap 'rm -f "$expected" "$listed" "$forgotten"' EXIT
  git ls-files --cached --others --exclude-standard -- '*.go' |
    grep -v '_test\.go$' |
    grep -v '^tests/' |
    xargs -r -n1 dirname |
    sort -u >"$expected"
  # The listed patterns carry Go's "..." suffix, so they are resolved through the
  # toolchain instead of being compared as text.
  unit=$(printf '%s\n' $unit_packages)
  # shellcheck disable=SC2086
  if ! "$go" list -f '{{.Dir}}' $unit >/dev/null 2>&1; then
    echo "go coverage: the fixed package list is not something the toolchain resolves: $unit_packages" >&2
    exit 1
  fi
  # shellcheck disable=SC2086
  "$go" list -f '{{.Dir}}' $unit | sed "s|^$root/||" | sort -u >"$listed"
  comm -23 "$expected" "$listed" >"$forgotten"
  if [ -s "$forgotten" ]; then
    echo "go coverage: these production packages are outside the fixed list:" >&2
    sed 's/^/  /' "$forgotten" >&2
    echo "go coverage: name them in unit_packages in hack/coverage.sh" >&2
    exit 1
  fi
}

# go_counts validates one coverprofile and prints its raw statement counts in the
# same pass: a "mode: count" header, then three numeric columns per block. The
# third column counts executions and may exceed the statements a block has, so
# only its shape is checked.
go_counts() {
  profile=$1
  awk '
    function fail(message) { printf "go coverage: %s\n", message > "/dev/stderr"; bad = 1 }
    NR == 1 {
      if ($0 != "mode: count") fail("the first line must be \"mode: count\", got \"" $0 "\"")
      next
    }
    NF != 3 { fail("line " NR " is not \"file:range statements executions\": " $0); next }
    $1 !~ /:/ { fail("line " NR " names no file and range: " $0); next }
    $2 !~ /^[0-9]+$/ || $3 !~ /^[0-9]+$/ { fail("line " NR " carries a non-numeric count: " $0); next }
    { blocks++; total += $2; if ($3 > 0) hit += $2 }
    END {
      if (!bad && blocks == 0) fail("the profile carries no block")
      if (bad) exit 1
      printf "go statements: %d/%d\n", hit, total
    }
  ' "$profile"
}

# node_counts validates one lcov report and prints its raw line counts in the
# same pass, so the number the gate compares is the number the validator
# accepted. A record must carry exactly one SF, one LH and one LF in that order,
# with LH <= LF and LF >= 1; a file may appear once; an unknown field is refused.
# The accepted source list is written to the file named by the second argument,
# so the source-set guard reads the same parse.
node_counts() {
  report=$1
  sources=$2
  # Relative SF values are resolved against this directory, so a report means
  # the same files wherever it is copied to.
  report_dir=$(cd -- "$(dirname -- "$report")" && pwd) || return 1
  awk -v sources="$sources" -v report_dir="$report_dir" -v root="$root" '
    function fail(message) { printf "node coverage: %s\n", message > "/dev/stderr"; bad = 1 }
    # canonical resolves one SF to the identity the production set uses. An
    # absolute path stays absolute; a relative one is resolved against the
    # report directory. "//", "/./" and "/../" segments are folded lexically so
    # two spellings of one file cannot count separately.
    function canonical(source,    absolute, count, i, part, depth, parts, result) {
      absolute = (source ~ /^\//) ? source : report_dir "/" source
      count = split(absolute, parts, "/")
      depth = 0
      for (i = 1; i <= count; i++) {
        part = parts[i]
        if (part == "" || part == ".") continue
        if (part == "..") { if (depth > 0) depth--; continue }
        parts[++depth] = part
      }
      result = "/"
      for (i = 1; i <= depth; i++) result = result (i > 1 ? "/" : "") parts[i]
      if (index(result, root "/") == 1) return substr(result, length(root) + 2)
      return result
    }
    /^TN:/ { next }
    /^$/ { next }
    /^SF:/ {
      if (open) fail("the record for " source " is not closed")
      source = substr($0, 4)
      if (source == "") { fail("a record carries no file name"); open = 0; next }
      source = canonical(source)
      if (seen[source]++) fail("the report carries " source " more than once")
      print source > sources
      open = 1; hit = -1; total = -1
      next
    }
    /^LH:/ {
      if (!open) { fail("an LH line stands outside a record"); next }
      if (hit >= 0) { fail("the record for " source " carries more than one LH line"); next }
      value = substr($0, 4)
      if (value !~ /^[0-9]+$/) { fail("the LH line of " source " is not a whole number: " value); next }
      hit = value + 0
      next
    }
    /^LF:/ {
      if (!open) { fail("an LF line stands outside a record"); next }
      if (total >= 0) { fail("the record for " source " carries more than one LF line"); next }
      if (hit < 0) { fail("the LF line of " source " comes before its LH line"); next }
      value = substr($0, 4)
      if (value !~ /^[0-9]+$/) { fail("the LF line of " source " is not a whole number: " value); next }
      total = value + 0
      next
    }
    /^end_of_record$/ {
      if (!open) { fail("an end_of_record line stands outside a record"); next }
      if (hit < 0) { fail("the record for " source " carries no LH line"); next }
      if (total < 1) { fail("the record for " source " declares no countable line"); next }
      if (hit > total) { fail("the record for " source " reports " hit " of " total " lines"); next }
      printf "  %-40s %5d/%-5d\n", source, hit, total > "/dev/stdout"
      hit_total += hit; total_lines += total
      open = 0; records++
      next
    }
    # The per-line and per-function evidence of a record is not counted here, so
    # it is accepted and ignored; an unknown field is still refused.
    /^DA:[0-9]+,[0-9]+$/ { next }
    /^(FN|FNDA|FNF|FNH|BRDA|BRF|BRH):/ { next }
    { fail("unexpected line in the report: " $0) }
    END {
      if (open) fail("the report ends inside the record for " source)
      if (!bad && records == 0) fail("the report carries no record")
      if (bad) exit 1
      printf "node lines: %d/%d\n", hit_total, total_lines
    }
  ' "$report"
}

# check_node_sources compares the source set of one accepted report with the
# production set. The expected and actual sets must match exactly: a missing
# source would shrink the denominator, and an extra source would add lines the
# repository does not own.
check_node_sources() {
  sources=$1
  expected=$(mktemp)
  actual=$(mktemp)
  missing=$(mktemp)
  unexpected=$(mktemp)
  trap 'rm -f "$expected" "$actual" "$missing" "$unexpected"' EXIT
  # node_counts already wrote canonical, repository-relative identities.
  git ls-files --cached --others --exclude-standard -- ':(glob)assets/**/*.js' | sort >"$expected"
  sort -u "$sources" >"$actual"
  comm -23 "$expected" "$actual" >"$missing"
  comm -13 "$expected" "$actual" >"$unexpected"

  if [ -s "$unexpected" ]; then
    echo "node coverage: the report carries sources outside the production set:" >&2
    sed 's/^/  /' "$unexpected" >&2
    exit 1
  fi

  if [ -s "$missing" ]; then
    echo "node coverage: the suite never loaded these production sources:" >&2
    sed 's/^/  /' "$missing" >&2
    exit 1
  fi
}

# node_checked_counts validates one report, checks its source set and prints the
# counts of that same accepted parse.
node_checked_counts() {
  report=$1
  sources=$(mktemp)
  if ! counts=$(node_counts "$report" "$sources"); then
    rm -f "$sources"
    return 1
  fi
  check_node_sources "$sources"
  rm -f "$sources"
  printf '%s\n' "$counts"
}

# gate_measurement reads "hit/total" from the last count line and applies the
# threshold, printing the counts, the percentage and the gate. A Node count block
# carries one line per source above the repository total; only the total is gated.
gate_measurement() {
  label=$1
  counts=$2
  measurement=$(printf '%s\n' "$counts" | tail -n 1)
  read -r hit total <<<"$(printf '%s\n' "$measurement" | awk '{ split($NF, parts, "/"); print parts[1], parts[2] }')"
  printf '%s (%s), gate %d%%\n' "$counts" "$(awk -v hit="$hit" -v total="$total" 'BEGIN { printf "%.2f%%", (total ? 100 * hit / total : 0) }')" "$min"
  [ "$total" -gt 0 ] && [ $((hit * 100)) -ge $((min * total)) ]
}

case ${1:-} in
go)
  validate_min
  check_unit_packages
  # shellcheck disable=SC2086
  "$go" test $unit_packages -count=1 -covermode=count -run "${GO_RUN:-.}" \
    -coverprofile="$out/go.out" || exit $?
  counts=$(go_counts "$out/go.out") || exit 1
  gate_measurement "go" "$counts" || exit 1
  ;;
node)
  validate_min
  if [ -n "${NODE_TEST_FILES:-}" ]; then
    # shellcheck disable=SC2206
    files=(${NODE_TEST_FILES})
  else
    mapfile -t files < <(git ls-files --cached --others --exclude-standard -- ':(glob)tests/unit/**/*.test.js')
  fi
  if [ ${#files[@]} -eq 0 ]; then
    echo "node coverage: no test files selected" >&2
    exit 1
  fi
  # The lcov reporter writes each SF relative to its working directory. Running
  # from the report directory therefore makes the report name its sources
  # relative to itself, which is the identity node_counts resolves. Test files
  # are passed absolute because the run no longer starts at the repository root.
  test_files=()
  for file in "${files[@]}"; do
    case $file in
      /*) test_files+=("$file") ;;
      *) test_files+=("$root/$file") ;;
    esac
  done
  args=(--test --experimental-test-coverage --test-coverage-include="$root/assets/**"
    --test-reporter=spec --test-reporter-destination=stdout
    --test-reporter=lcov --test-reporter-destination="$out/node.lcov")
  if [ -n "${NODE_NAME_PATTERN:-}" ]; then
    args+=("--test-name-pattern=$NODE_NAME_PATTERN")
  fi
  ( cd "$out" && "$node" "${args[@]}" "${test_files[@]}" ) || exit $?
  counts=$(node_checked_counts "$out/node.lcov") || exit 1
  gate_measurement "node" "$counts" || exit 1
  ;;
node-check)
  [ -n "${2:-}" ] || { echo "usage: hack/coverage.sh node-check <lcov>" >&2; exit 2; }
  validate_min
  counts=$(node_checked_counts "$2") || exit 1
  gate_measurement "node" "$counts" || exit 1
  ;;
go-report)
  [ -n "${2:-}" ] || { echo "usage: hack/coverage.sh go-report <profile>" >&2; exit 2; }
  go_counts "$2"
  ;;
node-report)
  [ -n "${2:-}" ] || { echo "usage: hack/coverage.sh node-report <lcov>" >&2; exit 2; }
  node_checked_counts "$2"
  ;;
*)
  echo "usage: hack/coverage.sh go|node|node-check <lcov>|go-report <profile>|node-report <lcov>" >&2
  exit 2
  ;;
esac
