#!/bin/bash
# Copyright 2025-2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0

# Sourced by setup.sh and start.sh. Holds what the quickstart pack's bootstrap resources (the
# *.yaml files under quickstart/bootstrap/, layered onto each plane by build.sh's
# package_quickstart) need from the environment, and the helpers both scripts share, so neither
# carries them.

DP_PORT=8090
CP_PORT=8095

# new_gateway_key generates the management key the Data Plane trusts and the Control Plane's
# gateway resource (quickstart/bootstrap/cp/00-quickstart-gateway.yaml) registers it with, so no
# key is committed to the repository. A key already in QUICKSTART_GATEWAY_KEY is kept, which is how
# a test pipeline learns the key it later imports deployment-wide resources with. It sets
# QUICKSTART_GATEWAY_KEY and its SHA-256 hex digest QUICKSTART_GATEWAY_KEY_HASH, and exports the
# key for the bootstrap template.
new_gateway_key() {
    QUICKSTART_GATEWAY_KEY="${QUICKSTART_GATEWAY_KEY:-$(openssl rand -hex 32)}"
    QUICKSTART_GATEWAY_KEY_HASH="$(printf '%s' "$QUICKSTART_GATEWAY_KEY" | openssl dgst -sha256 | awk '{print $NF}')"
    export QUICKSTART_GATEWAY_KEY
}

# trust_gateway_key makes the Data Plane trust the generated key, by writing its digest into
# dp/deployment.yaml as server.security.management_api_key_hash right after the "  security:" line.
# A digest from an earlier setup is replaced, so running setup again re-keys the link.
trust_gateway_key() {
    awk -v hash="$QUICKSTART_GATEWAY_KEY_HASH" '
        /^    management_api_key_hash:/ { next }
        { print }
        /^  security:/ { print "    management_api_key_hash: \"" hash "\"" }
    ' dp/deployment.yaml > dp/deployment.yaml.tmp
    mv dp/deployment.yaml.tmp dp/deployment.yaml
    grep -q "management_api_key_hash: \"$QUICKSTART_GATEWAY_KEY_HASH\"" dp/deployment.yaml || {
        echo "❌ Could not set the Data Plane's management key in dp/deployment.yaml."
        return 1
    }
}

# export_console_urls exports the console redirect URIs the quickstart's resources are templated
# with: CP_CONSOLE_URL for the CP_CONSOLE application, and ADMIN_CONSOLE_URL for the ADMIN_CONSOLE
# application, both on the Data Plane. A value already in the environment is kept, which is how
# build.sh's dev run points the consoles at their dev servers.
export_console_urls() {
    export CP_CONSOLE_URL="${CP_CONSOLE_URL:-https://localhost:$CP_PORT/console}"
    export ADMIN_CONSOLE_URL="${ADMIN_CONSOLE_URL:-https://localhost:$DP_PORT/console}"
}

# export_dp_ca_certificate exports DP_CA_CERTIFICATE, the Data Plane's certificate, which the
# Control Plane's gateway resource trusts it by. Real newlines are escaped to a literal
# two-character "\n" so the multi-line PEM survives as one line of bootstrap-template text; the
# YAML parser turns them back into real newlines once the file is templated and decoded (a plain
# double-quoted YAML scalar interprets \n as a line break). Needs dp/config/certs/server.cert, so
# call it once the Data Plane's setup made it.
export_dp_ca_certificate() {
    local dp_cert
    dp_cert="$(cat dp/config/certs/server.cert)"
    export DP_CA_CERTIFICATE="${dp_cert//$'\n'/\\n}"
}

# json_string prints its argument as a JSON string literal.
json_string() {
    printf '%s' "$1" | awk '
        BEGIN { ORS = ""; print "\"" }
        {
            gsub(/\\/, "\\\\"); gsub(/"/, "\\\""); gsub(/\t/, "\\t"); gsub(/\r/, "\\r")
            if (NR > 1) print "\\n"
            print
        }
        END { print "\"" }
    '
}

# import_cp_sign_in writes the resources operators sign into the Control Plane's console with
# (dp/cp-sign-in/*.yaml: the Control Plane resource server, the console's CP_CONSOLE application and
# the Control Plane Administrator role) to the Data Plane through its managed import, presenting the
# generated key. What the managed import writes is read only on the Data Plane, so an operator
# cannot delete what they sign in with, and a version never carries it. Needs the Data Plane
# running, QUICKSTART_GATEWAY_KEY and CP_CONSOLE_URL.
import_cp_sign_in() {
    local ready=false
    for _ in $(seq 1 60); do
        if curl -sk -f -o /dev/null "https://localhost:$DP_PORT/health/readiness"; then ready=true; break; fi
        sleep 0.5
    done
    if [ "$ready" != "true" ]; then
        echo "❌ The Data Plane did not become ready, so the Control Plane's sign-in was not set up."
        return 1
    fi
    local content="" file answer
    for file in dp/cp-sign-in/*.yaml; do
        [ -n "$content" ] && content+=$'\n---\n'
        content+="$(cat "$file")"
    done
    answer="$(curl -sk -X POST "https://localhost:$DP_PORT/import/managed" \
        -H "API-Key: $QUICKSTART_GATEWAY_KEY" \
        -H "Content-Type: application/json" \
        -d "{\"content\":$(json_string "$content"),\"variables\":{\"CP_CONSOLE_URL\":$(json_string "$CP_CONSOLE_URL")},\"options\":{\"target\":\"runtime\"}}")"
    if ! printf '%s' "$answer" | grep -q '"failed":0'; then
        echo "❌ The Data Plane did not take the Control Plane's sign-in resources: $answer"
        return 1
    fi
}
# Stopping by port, not by the PID of the subshell that launched it: start.sh/start-cp.sh each
# background the actual server binary themselves and wait on it, so killing only the outer
# subshell orphans that binary — it keeps running and keeps holding the port, which is what made
# the next run fail with "port already in use" with no obvious process to blame. Killing whatever
# is actually bound to the port is correct regardless of how many process layers are in between.
#
# TERM first, KILL only if it ignores that: the binary already handles SIGTERM itself (graceful
# shutdown, closing its database connections cleanly). A bare SIGKILL gives it no chance to do
# that — harmless the vast majority of the time under SQLite's WAL mode, but it's an unforced risk
# to a database mid-write for no benefit over just asking first.
kill_port() {
    local port="$1"
    local pids
    # lsof exits non-zero when nothing matches — the normal case here — which under `set -e`
    # would otherwise kill this script outright the first time a port is already free.
    pids="$(lsof -ti "tcp:$port" 2>/dev/null || true)"
    [ -z "$pids" ] && return 0
    # shellcheck disable=SC2086
    kill -TERM $pids 2>/dev/null || true
    for _ in 1 2 3 4 5 6 7 8 9 10; do
        lsof -ti "tcp:$port" >/dev/null 2>&1 || return 0
        sleep 0.3
    done
    # shellcheck disable=SC2086
    kill -KILL $pids 2>/dev/null || true
}
