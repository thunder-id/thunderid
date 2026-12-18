#!/usr/bin/env bash
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0
#
# run-e2e.sh - Local E2E test runner for ThunderID.
#
# Extracts the built quickstart pack (make build_quickstart) to tests/e2e/distribution/, runs its
# setup.sh once, then starts its two deployments (the Data Plane and the Control Plane). The suite exercises the Data Plane (https://localhost:8090), through the
# Control Plane console (https://localhost:8095) and the applications it authenticates. The Data Plane's resources are imported directly through its
# import API, authenticated with the management API key this script hands setup.sh (a Data Plane
# takes deployment-wide resources such as server configuration only from that key), and the
# Playwright test suite runs against it.
#
# Runs in two phases against two independently provisioned packs:
#   1. Everything tagged @wayfinder excluded, against a pack with the sample apps imported.
#   2. Only @wayfinder specs, against a fresh pack with the E2E admin app and the Wayfinder bundle
#      imported. The Wayfinder bundle replaces the server-wide CORS allowlist and default
#      resource server (full-replace import semantics, see server_config_import.go), so it must
#      not share a server with anything that depends on either setting; a fresh pack also avoids
#      a `Customer` user-type name collision with the sample apps' own `Customer` type. This phase
#      also starts the standalone Wayfinder sample app (port 5173) that the tryout specs
#      (tests/wayfinder/**) drive a real browser against.
# Any extra arguments are passed to BOTH phases, with each phase's own --grep/--grep-invert applied
# last so it always wins - phase 1 never runs a @wayfinder spec and phase 2 never runs anything else.
# Pass --phase=1 or --phase=2 to run only that phase; omit it to run both, as above.
#
# When both phases run, their blob reports are merged into one HTML report at the default
# playwright-report/ location afterward, so `playwright show-report` shows every test. A
# --phase=1|2 run leaves that phase's own report untouched (playwright-report/ or
# playwright-report-wayfinder/ respectively) and does not merge.
#
# Usage:
#   ./run-e2e.sh [--phase=1|2] [playwright-args...]
#
# Examples:
#   ./run-e2e.sh
#   ./run-e2e.sh --project=chromium
#   ./run-e2e.sh --grep @accessibility
#   ./run-e2e.sh --phase=2
#
# Requirements: curl, jq, python3, pnpm, lsof, unzip

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
SAMPLE_APP_DIR="$PROJECT_ROOT/samples/apps/react-sdk-sample"
VANILLA_SAMPLE_APP_DIR="$PROJECT_ROOT/samples/apps/vanilla-sample"
WAYFINDER_APP_DIR="$PROJECT_ROOT/samples/apps/wayfinder-sample/frontend"
SMTP_SERVER_DIR="$PROJECT_ROOT/samples/apps/wayfinder-sample/smtp-server"
SERVER_URL="${SERVER_URL:-https://localhost:8090}"
CONSOLE_URL="${BASE_URL:-https://localhost:8095}"
SAMPLE_URL="${SAMPLE_APP_URL:-https://localhost:3000}"
VANILLA_SAMPLE_URL="${VANILLA_SAMPLE_APP_URL:-https://localhost:3001}"
WAYFINDER_URL="${WAYFINDER_APP_URL:-http://localhost:5173}"
MOCK_SMTP_INBOX_URL="${MOCK_SMTP_INBOX_URL:-http://localhost:8788}"
# Extracts the port from a URL, falling back to the scheme's default port (443/80) when the URL
# has none (e.g. a portless override like https://myserver.example.com).
url_port() {
    local rest="${1#*://}"
    rest="${rest%%/*}"
    if [[ "$rest" == *:* ]]; then
        echo "${rest##*:}"
    elif [[ "$1" == https://* ]]; then
        echo 443
    else
        echo 80
    fi
}
SERVER_PORT=$(url_port "$SERVER_URL")
SAMPLE_PORT=$(url_port "$SAMPLE_URL")
VANILLA_SAMPLE_PORT=$(url_port "$VANILLA_SAMPLE_URL")
WAYFINDER_PORT=$(url_port "$WAYFINDER_URL")
MOCK_SMTP_INBOX_PORT=$(url_port "$MOCK_SMTP_INBOX_URL")

# Pull --phase=1|2 out of the arguments, leaving the rest to pass through to Playwright unchanged.
PHASE=""
PLAYWRIGHT_ARGS=()
for arg in "$@"; do
    case "$arg" in
        --phase=1|--phase=2)
            PHASE="${arg#--phase=}"
            ;;
        --phase=*)
            echo "ERROR: --phase must be 1 or 2 (got '${arg#--phase=}')." >&2
            exit 1
            ;;
        *)
            PLAYWRIGHT_ARGS+=("$arg")
            ;;
    esac
done
if [ ${#PLAYWRIGHT_ARGS[@]} -gt 0 ]; then
    set -- "${PLAYWRIGHT_ARGS[@]}"
else
    set --
fi

# Resolve the distribution zip for the current platform.
GO_OS=$(go env GOOS)
GO_ARCH=$(go env GOARCH)
[ "$GO_OS" = "darwin" ] && PKG_OS="macos" || PKG_OS="$GO_OS"
[ "$GO_ARCH" = "amd64" ] && GO_ARCH="x64"
VERSION=$(sed 's/^v//' "$PROJECT_ROOT/version.txt")
DIST_FOLDER="thunderid-${VERSION}-${PKG_OS}-${GO_ARCH}"
DIST_HOME="$SCRIPT_DIR/distribution"
DIST_ZIP="$PROJECT_ROOT/target/dist/${DIST_FOLDER}.zip"

# The pack's admin: the account that signs into the Data Plane's Console.
ADMIN_USER="${ADMIN_USERNAME:-admin}"
ADMIN_PASS="${ADMIN_PASSWORD:-admin}"

# The Data Plane's management API key. The pack's setup.sh keeps a key already in
# QUICKSTART_GATEWAY_KEY instead of generating one, so the Data Plane trusts this key.
MANAGEMENT_API_KEY=$(openssl rand -hex 32)

kill_port() {
    lsof -ti tcp:"$1" | xargs kill -9 2>/dev/null || true
}

wait_for_url() {
    local url="$1" label="$2" i=0
    echo "Waiting for $label at $url..."
    while [ $i -lt 60 ]; do
        if curl -skf "$url" > /dev/null 2>&1; then
            echo "$label is ready."
            return 0
        fi
        i=$((i + 1))
        sleep 2
    done
    echo "ERROR: $label did not become ready after 120s."
    return 1
}

# The pack's two deployments: the Data Plane under test and the Control Plane.
kill_pack_ports() {
    kill_port "$SERVER_PORT"
    kill_port 8095
}

cleanup() {
    echo "Cleaning up..."
    kill_port "$SAMPLE_PORT"
    kill_port "$VANILLA_SAMPLE_PORT"
    kill_port "$WAYFINDER_PORT"
    kill_port "$MOCK_SMTP_INBOX_PORT"
    kill_pack_ports
    rm -rf "$DIST_HOME"
}
trap cleanup EXIT

# Extracts a fresh distribution into tests/e2e/distribution/, bootstraps it, and starts the
# server. Always starts from a clean unzip, so a stale writable-layer config (CORS, a user type)
# from a previous phase can never leak into the next.
start_fresh_server() {
    rm -rf "$DIST_HOME"
    if [ ! -f "$DIST_ZIP" ]; then
        echo "ERROR: Quickstart pack not found at $DIST_ZIP. Run 'make build' first."
        exit 1
    fi
    echo "Extracting the quickstart pack to $DIST_HOME..."
    mkdir -p "$DIST_HOME"
    unzip -q "$DIST_ZIP" -d "$SCRIPT_DIR/distribution-tmp"
    mv "$SCRIPT_DIR/distribution-tmp/$DIST_FOLDER/"* "$DIST_HOME/"
    rm -rf "$SCRIPT_DIR/distribution-tmp"

    if [ "${1:-}" = "--with-mock-social" ]; then
        # Redirect the backend's Google and GitHub endpoints to the local mock servers used by the social
        # login E2E tests (see utils/mock-google-oidc-server.ts and utils/mock-github-oauth-server.ts),
        # without touching the checked-in deployment.yaml. Production leaves these unset, so the real
        # providers are used unchanged. Ports must match MOCK_GOOGLE_BASE_URL/MOCK_GITHUB_BASE_URL in
        # defaults.env.
        MOCK_GOOGLE_BASE_URL="${MOCK_GOOGLE_BASE_URL:-http://localhost:8093}"
        MOCK_GITHUB_BASE_URL="${MOCK_GITHUB_BASE_URL:-http://localhost:8092}"
        if grep -q "identity_provider:" "$DIST_HOME/dp/deployment.yaml"; then
            echo "dp/deployment.yaml already has an identity_provider: block; leaving it as-is (mock URLs not appended)."
        else
            cat >> "$DIST_HOME/dp/deployment.yaml" <<EOF

identity_provider:
  google_base_url: "$MOCK_GOOGLE_BASE_URL"
  github_base_url: "$MOCK_GITHUB_BASE_URL"
EOF
        fi
    fi

    # Run setup.sh to bootstrap both deployments, with the admin the suite signs in with.
    echo "Running setup..."
    (cd "$DIST_HOME" && ADMIN_USERNAME="$ADMIN_USER" ADMIN_PASSWORD="$ADMIN_PASS" \
        QUICKSTART_GATEWAY_KEY="$MANAGEMENT_API_KEY" ./setup.sh)

    echo "Starting the quickstart pack..."
    (cd "$DIST_HOME" && ./start.sh) &
    wait_for_url "$SERVER_URL/health/liveness" "Data Plane"
    wait_for_url "https://localhost:8095/health/liveness" "Control Plane"
}

# Stops the server started by start_fresh_server and removes its distribution, so the next
# start_fresh_server call is not racing an orphaned process still holding the sqlite files.
stop_server() {
    echo "Stopping the quickstart pack..."
    kill_pack_ports
    local i=0
    while curl -skf "$SERVER_URL/health/liveness" > /dev/null 2>&1 && [ $i -lt 30 ]; do
        sleep 1
        i=$((i + 1))
    done
    if curl -skf "$SERVER_URL/health/liveness" > /dev/null 2>&1; then
        echo "ERROR: ThunderID server at $SERVER_URL did not stop within 30s."
        return 1
    fi
    rm -rf "$DIST_HOME"
}

# Converts a KEY=VALUE .env-style file into a JSON object on stdout, or "{}" if the file is absent.
env_to_json() {
    local vars_file="$1"
    if [ ! -f "$vars_file" ]; then
        echo "{}"
        return
    fi
    python3 - "$vars_file" <<'PYEOF'
import sys, json
pairs = {}
for line in open(sys.argv[1]):
    line = line.rstrip()
    if '=' in line and not line.startswith('#'):
        k, _, v = line.partition('=')
        try:
            pairs[k.strip()] = json.loads(v.strip())
        except (ValueError, json.JSONDecodeError):
            pairs[k.strip()] = v.strip()
print(json.dumps(pairs))
PYEOF
}

# Imports one declarative config file via POST /import, upsert enabled. `vars_file`, if given, is
# converted to the request's `variables` map. Must be called plainly (never inside an `if`/`||`):
# its `exit 1` calls need to reach `set -e` directly.
import_config() {
    local config="$1" vars_file="${2:-}" label="${3:-$1}"
    local vars_json="{}"
    [ -n "$vars_file" ] && vars_json=$(env_to_json "$vars_file")

    local content
    content=$(jq -Rs . < "$config")
    local response_file
    response_file=$(mktemp)
    local http_status
    http_status=$(curl -sk -o "$response_file" -w "%{http_code}" \
        -X POST "$SERVER_URL/import" \
        -H "Content-Type: application/json" \
        -H "API-Key: $MANAGEMENT_API_KEY" \
        -d "{\"content\": $content, \"variables\": $vars_json, \"options\": {\"upsert\": true}}")

    if [ "$http_status" != "200" ]; then
        echo "ERROR: import returned HTTP $http_status for $label:"
        cat "$response_file"; echo ""; rm -f "$response_file"; exit 1
    fi
    local failed_count
    failed_count=$(jq -r '.summary.failed // 0' "$response_file" || echo "0")
    if [ "$failed_count" != "0" ]; then
        echo "ERROR: import of $label had $failed_count failed resource(s):"
        cat "$response_file"; echo ""; rm -f "$response_file"; exit 1
    fi
    rm -f "$response_file"
    echo "  Imported $label."
}

# Builds (if not already built) and starts the sample app used by the non-Wayfinder specs.
start_sample_app() {
    echo "Setting up sample app..."
    cd "$SAMPLE_APP_DIR"
    if [ ! -d "dist" ]; then
        echo "Building sample app..."
        pnpm install --frozen-lockfile
        pnpm run build
    fi
    pnpm start &
    wait_for_url "$SAMPLE_URL" "Sample app"
    cd "$SCRIPT_DIR"
}

# Starts the vanilla sample from source, installed with the workspace. It runs the dev server, the only
# one of its servers that does HTTPS: WebKit drops its Secure session cookies over plain HTTP. It serves
# with the server's own certificate, also named as the CA so its server-side calls trust the server.
# Its settings are .env.example's, which match the basic bundle imported above, passed to the process so
# they win over any .env.local a developer keeps.
start_vanilla_sample() {
    echo "Setting up vanilla sample..."
    local certs="$DIST_HOME/dp/config/certs"
    cd "$VANILLA_SAMPLE_APP_DIR"
    (
        set -a
        # shellcheck source=/dev/null
        . ./.env.example
        set +a
        export THUNDERID_SERVER_URL="$SERVER_URL"
        exec pnpm exec next dev -p "$VANILLA_SAMPLE_PORT" --experimental-https \
            --experimental-https-key "$certs/server.key" --experimental-https-cert "$certs/server.cert" \
            --experimental-https-ca "$certs/server.cert"
    ) &
    wait_for_url "$VANILLA_SAMPLE_URL" "Vanilla sample"
    cd "$SCRIPT_DIR"
}

# Starts the standalone Wayfinder sample app (its own npm workspace, not pnpm) for the
# tests/wayfinder/** tryout specs. A plain Vite dev server, no build step needed.
start_wayfinder_app() {
    echo "Setting up Wayfinder sample app..."
    cd "$WAYFINDER_APP_DIR"
    [ -f .env ] || cp .env.example .env
    [ -d node_modules ] || npm install
    npm run dev &
    wait_for_url "$WAYFINDER_URL" "Wayfinder sample app"
    cd "$SCRIPT_DIR"
}

# Starts the mock SMTP server + web inbox that TC006 reads the password-reset email from (see
# mock-email.page.ts). Defaults (127.0.0.1:2525 SMTP, 127.0.0.1:8788 inbox) match the email
# provider connection the Wayfinder bundle imports, so no config changes are needed. Mirrors the
# "Start Wayfinder Mock SMTP Server" step in .github/workflows/pr-builder.yml.
start_mock_smtp_server() {
    echo "Setting up Wayfinder mock SMTP server..."
    cd "$SMTP_SERVER_DIR"
    [ -d node_modules ] || npm install
    npm run build
    node src/index.js &
    wait_for_url "$MOCK_SMTP_INBOX_URL/health" "Wayfinder mock SMTP inbox"
    cd "$SCRIPT_DIR"
}

# Creates a default .env if missing and exports the values resolved for this run, which always
# take precedence over .env: dotenv.config() in playwright.config.ts does not override
# already-set process.env values.
setup_env() {
    if [ ! -f "$SCRIPT_DIR/.env" ]; then
        echo "Creating default .env for E2E tests..."
        cp "$SCRIPT_DIR/defaults.env" "$SCRIPT_DIR/.env"
    fi
    export BASE_URL="$CONSOLE_URL"
    export SERVER_URL="$SERVER_URL"
    export ADMIN_USERNAME="$ADMIN_USER"
    export ADMIN_PASSWORD="$ADMIN_PASS"
    export SAMPLE_APP_URL="$SAMPLE_URL"
    export VANILLA_SAMPLE_APP_URL="$VANILLA_SAMPLE_URL"
    export WAYFINDER_APP_URL="$WAYFINDER_URL"
    export MANAGEMENT_API_KEY
}

# Runs "$@" without tripping `set -e` on a non-zero exit, returning its exit code instead. A
# failure in one phase must not abort the script before the other phase's server has even been
# provisioned - call as `run_phase ... || rc=$?`, never bare.
run_phase() {
    set +e
    "$@"
    local rc=$?
    set -e
    return $rc
}

# Abort if a server is already running to avoid silently disrupting it.
if curl -sk "$SERVER_URL/health/liveness" > /dev/null 2>&1; then
    echo "A ThunderID server is already running at $SERVER_URL."
    echo "Stop it before running this script, which needs to manage the server lifecycle."
    echo "To run tests against an already-running server: cd tests/e2e && npx playwright test"
    exit 1
fi

setup_env
cd "$SCRIPT_DIR"
pnpm install --frozen-lockfile

rc1=0
rc2=0

if [ -z "$PHASE" ] || [ "$PHASE" = "1" ]; then
    # Phase 1: everything except @wayfinder, against a server with the sample apps imported.
    start_fresh_server --with-mock-social

    echo "Importing declarative resources..."
    for sample in vanilla-sample react-sdk-sample; do
        config="$PROJECT_ROOT/samples/apps/$sample/thunderid-config/thunderid-config.yaml"
        vars_file="$PROJECT_ROOT/samples/apps/$sample/thunderid-config/thunderid.env"

        # vanilla-sample keeps its default config under a 'basic/' subdirectory.
        if [ ! -f "$config" ]; then
            config="$PROJECT_ROOT/samples/apps/$sample/thunderid-config/basic/thunderid-config.yaml"
            vars_file="$PROJECT_ROOT/samples/apps/$sample/thunderid-config/basic/thunderid.env"
        fi

        [ -f "$config" ] || { echo "  No config for $sample, skipping."; continue; }
        import_config "$config" "$vars_file" "$sample"
    done
    import_config "$SCRIPT_DIR/thunderid-config.yaml" "" "E2E admin app"
    import_config "$SCRIPT_DIR/thunderid-config-sample-apps.yaml" "" "E2E sample-app infrastructure"

    start_sample_app
    start_vanilla_sample

    echo "Running Playwright E2E tests (core)..."
    run_phase npx playwright test "$@" --grep-invert @wayfinder --pass-with-no-tests || rc1=$?
fi

if [ -z "$PHASE" ] || [ "$PHASE" = "2" ]; then
    # Phase 2: only @wayfinder, against a fresh server with just the E2E admin app imported. Run
    # regardless of phase 1's result - this is a different server, so phase 1 tells us nothing about
    # it, and re-running phase 1 to see phase 2 would cost the whole run again.
    if [ -z "$PHASE" ]; then
        # Only phase 1's server/sample-app need tearing down when phase 1 just ran in this
        # invocation - a --phase=2 run never started them.
        kill_port "$SAMPLE_PORT"
        kill_port "$VANILLA_SAMPLE_PORT"
        stop_server
    fi
    start_fresh_server
    wayfinder_config="$PROJECT_ROOT/samples/apps/wayfinder-sample/thunderid-config/redirect"
    # thunderid.env ships SKYPASS_ISSUER_CERTIFICATE empty: each server generates its own signing
    # certificate. The appended line wins over the empty one when the file becomes JSON.
    wayfinder_env=$(mktemp)
    { cat "$wayfinder_config/thunderid.env"; echo
      echo "SKYPASS_ISSUER_CERTIFICATE=$(awk '{printf "%s\\n", $0}' "$DIST_HOME/dp/config/certs/ecdsa-signing.cert")"
    } > "$wayfinder_env"
    import_config "$wayfinder_config/thunderid-config.yaml" "$wayfinder_env" "Wayfinder bundle"
    rm -f "$wayfinder_env"
    # After the Wayfinder bundle, whose CORS allowlist would otherwise replace this one's, which also
    # allows the Wayfinder app and the Control Plane console.
    import_config "$SCRIPT_DIR/thunderid-config.yaml" "" "E2E admin app"
    start_wayfinder_app
    start_mock_smtp_server

    # Own report paths, or this phase's run would delete phase 1's reports and traces outright.
    echo "Running Playwright E2E tests (wayfinder)..."
    PLAYWRIGHT_BLOB_OUTPUT_DIR=blob-report-wayfinder \
    PLAYWRIGHT_HTML_OUTPUT_DIR=playwright-report-wayfinder \
    PLAYWRIGHT_JSON_OUTPUT_FILE=test-results-wayfinder/test-results.json \
    PLAYWRIGHT_JUNIT_OUTPUT_FILE=test-results-wayfinder/junit.xml \
    run_phase npx playwright test "$@" --output=test-results-wayfinder --grep @wayfinder --pass-with-no-tests || rc2=$?
fi

if [ -z "$PHASE" ]; then
    # Both phases just ran in this invocation, each into its own blob dir (see the comment above
    # phase 2's run). Merge them into one HTML report at the default playwright-report/ location,
    # so `playwright show-report` (no args) shows every test, not just phase 1's.
    echo "Merging core and wayfinder reports..."
    rm -rf blob-report-combined
    mkdir -p blob-report-combined
    cp blob-report/*.zip blob-report-wayfinder/*.zip blob-report-combined/
    npx playwright merge-reports --reporter html blob-report-combined
    rm -rf blob-report-combined
fi

if [ $rc1 -ne 0 ] || [ $rc2 -ne 0 ]; then
    [ $rc1 -ne 0 ] && echo "ERROR: core phase failed (exit $rc1)."
    [ $rc2 -ne 0 ] && echo "ERROR: wayfinder phase failed (exit $rc2)."
    exit 1
fi
