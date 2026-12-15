#!/bin/sh
set +x
set -eu

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)

random_hex() {
    od -An -N24 -tx1 /dev/urandom | tr -d ' \n'
}

project="testy-e2e-$(random_hex)"
export TESTY_E2E_ADMIN=e2e-admin
export TESTY_E2E_PASSWORD="$(random_hex)"
export E2E_DB_PASSWORD="$(random_hex)"
export E2E_DJANGO_SECRET="$(random_hex)"
E2E_REPORT_DIR=$(mktemp -d "${TMPDIR:-/tmp}/testy-e2e.XXXXXXXX")
export E2E_REPORT_DIR
stage=preflight

compose() {
    docker compose --env-file /dev/null --project-name "$project" --file "$root/e2e/infra/compose.yaml" --profile e2e "$@"
}

cleanup() {
    status=$?
    trap - EXIT HUP INT TERM
    if [ "$stage" != preflight ] && [ "$status" -ne 0 ]; then
        compose ps --all > "$E2E_REPORT_DIR/compose-ps.txt" || true
    fi
    if [ "$stage" != preflight ] && ! compose down --volumes --remove-orphans --rmi local; then
        echo "Could not remove the E2E project $project" >&2
        if [ "$status" -eq 0 ]; then
            status=1
        fi
    fi
    if [ "$status" -ne 0 ]; then
        artifact_dir="$root/artifacts/e2e/$project"
        (
            umask 077
            mkdir -p "$artifact_dir"
            printf 'stage=%s\nexit_code=%s\n' "$stage" "$status" > "$artifact_dir/status.txt"
            for report in compose-ps.txt test-summary.json; do
                if [ -f "$E2E_REPORT_DIR/$report" ]; then
                    cp "$E2E_REPORT_DIR/$report" "$artifact_dir/$report"
                fi
            done
            echo "E2E diagnostics saved in $artifact_dir" >&2
        ) || echo "Could not save E2E diagnostics" >&2
    fi
    rm -rf -- "$E2E_REPORT_DIR"
    exit "$status"
}

trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

docker compose version >/dev/null
docker info --format '{{.ServerVersion}}' >/dev/null
stage=build
compose build
stage=startup
compose up --no-build --detach --wait --wait-timeout 240 testy
stage=tests
compose run --rm --no-deps -T runner
stage=cleanup
