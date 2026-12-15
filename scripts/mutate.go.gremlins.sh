#!/usr/bin/env bash
set -euo pipefail
IFS=$'\n\t'

# Mutation testing via gremlins: checks that the tests kill the mutants they should.
# https://gremlins.dev
#
# Usage: ./scripts/mutate.go.gremlins.sh [package] [gremlins unleash flags...]
#        default package: ./cmd (fast, fully covered by its own tests)
#        The integration tests live in the root package, so use `./... -i` (or
#        GREMLINS_INTEGRATION=1 with the root `.`) to mutate server and
#        infrastructure code against those tests.
#
# Environment:
#   GREMLINS_DRY_RUN=1               list mutants without running tests
#   GREMLINS_INTEGRATION=1           run the whole test suite for each mutant (-i)
#   GREMLINS_TIMEOUT_COEFFICIENT=N   timeout multiplier (default 20; low values
#                                    count test-binary build time as a timeout)
#   GREMLINS_THRESHOLD_EFFICACY=PCT  fail below this test efficacy (KILLED/(KILLED+LIVED))
#   GREMLINS_THRESHOLD_MCOVER=PCT    fail below this mutant coverage
#   GREMLINS_WORKERS=N               parallel test workers
#   GREMLINS_REPORT=path             write the JSON report (feed it to CRAP_MUTATION_REPORT)
#   GREMLINS_COVERPKG=./...          package pattern for coverage gathering
#   GREMLINS_EXCLUDE='regex'         exclude files matching regex
#   GREMLINS_BOOTSTRAP=1             try to install gremlins if missing (default 1)

SCRIPT_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" &>/dev/null && pwd)
REPO_ROOT=$(cd -- "${SCRIPT_DIR}/.." &>/dev/null && pwd)
cd "${REPO_ROOT}"

# Go may serve cached test results for the coverage run, which under-measures
# the baseline and makes gremlins' per-mutant timeout too short.
if [[ "${GOFLAGS:-}" != *"-count=1"* ]]; then
  export GOFLAGS="${GOFLAGS:+${GOFLAGS} }-count=1"
fi

if ! command -v gremlins >/dev/null 2>&1; then
  if [[ "${GREMLINS_BOOTSTRAP:-1}" == "1" ]]; then
    echo "gremlins not found; installing github.com/go-gremlins/gremlins/cmd/gremlins@latest" >&2
    go install github.com/go-gremlins/gremlins/cmd/gremlins@latest
    export PATH="$(go env GOPATH)/bin:${PATH}"
  fi
  command -v gremlins >/dev/null 2>&1 || {
    echo "gremlins not found (see https://gremlins.dev)" >&2
    exit 127
  }
fi

target="${1:-./cmd}"
if [[ $# -gt 0 ]]; then
  shift
fi

args=(unleash "${target}" --timeout-coefficient "${GREMLINS_TIMEOUT_COEFFICIENT:-20}")
if [[ "${GREMLINS_DRY_RUN:-0}" == "1" ]]; then
  args+=(-d)
fi
if [[ "${GREMLINS_INTEGRATION:-0}" == "1" ]]; then
  args+=(-i)
fi
if [[ -n "${GREMLINS_THRESHOLD_EFFICACY:-}" ]]; then
  args+=(--threshold-efficacy "${GREMLINS_THRESHOLD_EFFICACY}")
fi
if [[ -n "${GREMLINS_THRESHOLD_MCOVER:-}" ]]; then
  args+=(--threshold-mcover "${GREMLINS_THRESHOLD_MCOVER}")
fi
if [[ -n "${GREMLINS_WORKERS:-}" ]]; then
  args+=(--workers "${GREMLINS_WORKERS}")
fi
if [[ -n "${GREMLINS_REPORT:-}" ]]; then
  args+=(-o "${GREMLINS_REPORT}")
fi
if [[ -n "${GREMLINS_COVERPKG:-}" ]]; then
  args+=(--coverpkg "${GREMLINS_COVERPKG}")
fi
if [[ -n "${GREMLINS_EXCLUDE:-}" ]]; then
  args+=(-E "${GREMLINS_EXCLUDE}")
fi

exec gremlins "${args[@]}" "$@"
