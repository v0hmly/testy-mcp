def events($action): map(select(.Action == $action and .Package == $package));

def safe_test:
    if . == null then null
    elif test("^TestTestYOverStdio(/[a-zA-Z][a-zA-Z0-9_+-]{0,63})*$") then
        gsub("[a-fA-F0-9]{20,}"; "[redacted]")
    else "[other test]"
    end;

def failure_details($test):
    [
        events("output")[]
        | select(.Test == $test and (.Output | type) == "string")
        | .Output
        | capture("^\\s*(?<file>[a-z][a-zA-Z0-9_]{0,48}_test[.]go):(?<line>[0-9]{1,6}): (?<message>.*)")
        | . + {
            schema: (
                [.message | capture("^schema missing (?<method>get|put|post) (?<path>/[a-zA-Z0-9_/{}/-]+) \\(basePath /[a-zA-Z0-9_/.-]*\\)$")][0]
            ),
            request: (
                [
                    .message
                    | capture("^fixture (?<method>GET|POST|PUT|PATCH|DELETE|HEAD) (?<path>/(swagger[.]json|api/token/obtain/|api/v2/swagger/|api/v2/(projects|suites|users|roles|cases)(/([0-9]+|assign))?/))(\\?format=openapi)? returned (?<status>[1-5][0-9]{2});")
                    | .path |= gsub("/[0-9]+/"; "/{id}/")
                ][0]
            )
        }
        | del(.message)
    ] | unique;

. as $all
| {
    go_test_exit: $exit,
    package_pass: (events("pass") | any(.Test == null)),
    expected_test_pass: (events("pass") | any(.Test == $test)),
    passed_scenarios: [events("pass")[] | .Test | select(. != null and . != $test) | safe_test],
    skipped: (events("skip") | length),
    failed: (events("fail") | length),
    failures: [
        events("fail")[]
        | .Test as $name
        | select($name != null)
        | { test: ($name | safe_test), locations: ($all | failure_details($name)) }
    ]
}
