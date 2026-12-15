#!/bin/sh
set -eu

workspace=$(dirname "$TESTY_E2E_BINARY")
mkdir -p "$workspace/data" "$workspace/runtime"
chmod 700 "$workspace/data" "$workspace/runtime"
export XDG_DATA_HOME="$workspace/data"
export XDG_RUNTIME_DIR="$workspace/runtime"

# An empty passphrase creates an unlocked collection inside this disposable container.
printf '\n' | gnome-keyring-daemon --unlock --components=secrets >/dev/null
printf '%s' ready | secret-tool store --label='TestY E2E startup check' testy-e2e readiness
test "$(secret-tool lookup testy-e2e readiness)" = ready
secret-tool clear testy-e2e readiness

go build -buildvcs=false -o "$TESTY_E2E_BINARY" ./cmd/testy-mcp-server
package="$(go list -m)/e2e"
test_name=TestTestYOverStdio
results="$workspace/test-events.json"
status=0
go test -json -count=1 -tags=e2e -v ./e2e >"$results" 2>"$workspace/test-stderr" || status=$?

# Restrict the report to assertion locations and allowlisted HTTP failures.
# Discard raw output and stderr with the container.
jq --slurp --arg package "$package" --arg test "$test_name" --argjson exit "$status" \
    -f /usr/local/share/test-summary.jq "$results" > /reports/test-summary.json
cat /reports/test-summary.json

if ! jq -e --arg test "$test_name" '
    .go_test_exit == 0 and .package_pass and .expected_test_pass and .skipped == 0 and .failed == 0 and
    ((["read_known_steps", "interactive_login", "search_within_a_project", "create_text_and_step_cases/text_case",
       "create_text_and_step_cases/step_case_and_required_suite_attribute", "session_and_project_permissions",
       "navigation_and_fields", "case_maintenance", "plans_and_results", "prepare_regression_plan", "execute_plan_tests", "publish_CI_results"]
       | map($test + "/" + .)) - .passed_scenarios | length == 0)
' /reports/test-summary.json >/dev/null; then
    echo "Expected a passing TestTestYOverStdio and package result, with no skipped tests." >&2
    exit 1
fi
