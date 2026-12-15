#!/usr/bin/env bash
set -euo pipefail
IFS=$'\n\t'

# CRAP scores (change risk = cyclomatic complexity squared x coverage) via go-crap.
# https://github.com/padiazg/go-crap
#
# Usage: ./scripts/analyze.go.crap.sh [go-crap scan flags...]
#
# Environment:
#   CRAP_THRESHOLD=10        score above which a function is reported (default 10)
#   CRAP_FAIL=1              exit 1 when any function exceeds the threshold
#   CRAP_COVERAGE=path       reuse an existing coverage profile instead of running tests
#   CRAP_PACKAGES=./...      package pattern used to collect coverage (default ./...)
#   CRAP_MUTATION_REPORT=path  gremlins JSON report to cross-check coverage reliability
#   CRAP_BOOTSTRAP=1         try to install go-crap if missing (default 1)

SCRIPT_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" &>/dev/null && pwd)
REPO_ROOT=$(cd -- "${SCRIPT_DIR}/.." &>/dev/null && pwd)
cd "${REPO_ROOT}"

if ! command -v go-crap >/dev/null 2>&1; then
  if [[ "${CRAP_BOOTSTRAP:-1}" == "1" ]]; then
    echo "go-crap not found; installing github.com/padiazg/go-crap@latest" >&2
    go install github.com/padiazg/go-crap@latest
    export PATH="$(go env GOPATH)/bin:${PATH}"
  fi
  command -v go-crap >/dev/null 2>&1 || {
    echo "go-crap not found (see https://github.com/padiazg/go-crap)" >&2
    exit 127
  }
fi

threshold="${CRAP_THRESHOLD:-10}"
packages="${CRAP_PACKAGES:-./...}"

coverage="${CRAP_COVERAGE:-}"
if [[ -z "${coverage}" ]]; then
  coverage="$(mktemp "${TMPDIR:-/tmp}/lcs-crap-coverage.XXXXXX")"
  trap 'rm -f "${coverage}"' EXIT
  # -coverpkg makes cross-package tests (e.g. main_test.go exercising server) count
  go test ${packages} -coverpkg="${packages}" -coverprofile="${coverage}" >&2
fi

args=(scan --coverage-profile "${coverage}" --threshold "${threshold}")
# test/ holds separate sample modules; *_enumer.go is generated code.
args+=(--exclude '(^|/)test/.*\.go$' --exclude '(_enumer|_gen)\.go$')
if [[ "${CRAP_FAIL:-0}" == "1" ]]; then
  args+=(--fail-above)
fi
if [[ -n "${CRAP_MUTATION_REPORT:-}" ]]; then
  args+=(--mutation-report "${CRAP_MUTATION_REPORT}")
fi

exec go-crap "${args[@]}" "$@"
