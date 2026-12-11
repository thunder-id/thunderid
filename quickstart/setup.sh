#!/bin/bash
# Copyright 2025-2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0

# Quickstart setup: the one-time setup for two deployments that run together, already wired to each
# other: a Data Plane and a Control Plane. The Data Plane is the Control Plane's default gateway,
# where configuration is authored and versions are captured from, and it signs operators into the
# Control Plane's console.
#
# Run this once, then use start.sh to start both. It creates the certs, key material and default
# resources for both, registers the Data Plane as the Control Plane's default gateway, and writes
# the resources operators sign in with to the Data Plane. Running it again is safe (it skips what
# already exists and upserts what doesn't need to change), but it also resets any setting changed
# since, so start.sh does not run it.
#
# The Control Plane presents the Data Plane's TLS certificate, so an operator's browser trusts one
# self-signed certificate. It trusts the tokens the Data Plane issues through the Data Plane's
# published JWKS (trusted_issuer), and holds none of its private keys.

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

if [ ! -d "dp" ] || [ ! -d "cp" ]; then
    echo "❌ Expected a dp/ and a cp/ directory next to this script (this is meant to be run from"
    echo "   inside the unzipped quickstart distribution)."
    exit 1
fi

# shellcheck source=quickstart/bootstrap.sh
source "$SCRIPT_DIR/quickstart-bootstrap.sh"

# Defensive: a prior run that didn't exit cleanly (e.g. the terminal was closed) can leave either
# binary still running. Clear both ports before setup starts, so this run doesn't fail on a port
# conflict the operator never caused themselves.
kill_port "$CP_PORT"
kill_port "$DP_PORT"

# A marker from an earlier run must not let start.sh proceed if this run fails part-way.
rm -f .quickstart-setup-done

echo "========================================="
echo "   ThunderID Quickstart Setup"
echo "========================================="
echo ""

# ============================================================================
# Account credentials: requested once, here. The admin is the Data Plane's own administrator, and
# signs into the Control Plane's console too (ADMIN_USERNAME / ADMIN_PASSWORD, the names the Data
# Plane's setup already reads).
#
# Left to each setup script, an operator would be prompted twice. This mirrors setup.sh's own
# prompt (a generated password offered as the default, interactive only when stdin is a terminal)
# and exports the result so neither nested script prompts again or generates a password of its own.
# ============================================================================
ADMIN_PASSWORD_GENERATED=false

# random_password prints a 12-character password mixing letters, digits, and special characters,
# the same way setup.sh does: the value flows through environment variables and a YAML bootstrap
# template, so the special set stays limited to shell- and YAML-safe punctuation.
random_password() {
    local charset='A-Za-z0-9@#%+=_.?-' candidate
    while true; do
        candidate="$(LC_ALL=C tr -dc "$charset" < /dev/urandom 2>/dev/null | head -c 12 || true)"
        [ "${#candidate}" -eq 12 ] || continue
        case "$candidate" in *[0-9]*) ;; *) continue ;; esac
        case "$candidate" in *[@#%+=_.?-]*) printf '%s' "$candidate"; return 0 ;; esac
    done
}

# configure_account label default-username username-var password-var generated-var
# fills an account's username and password from the environment, the prompt, or a default, in that
# order. Non-interactive with nothing supplied (e.g. CI): falls back to a generated password rather
# than leaving it empty, the same as setup.sh does on its own.
configure_account() {
    local label="$1" default_user="$2" user_var="$3" pass_var="$4" generated_var="$5"
    local username="${!user_var:-}" password="${!pass_var:-}" generated=false input

    if [ -t 0 ] && [[ -z "$username" || -z "$password" ]]; then
        echo "Configure the $label (press Enter to accept defaults):"
        echo ""
        if [ -z "$username" ]; then
            read -r -p "  Username [$default_user]: " input
            username="${input:-$default_user}"
        fi
        if [ -z "$password" ]; then
            # Generated up front so it can be shown as the prompt default; a typed value overrides it.
            password="$(random_password)"
            generated=true
            read -r -s -p "  Password [$password]: " input
            echo ""
            if [ -n "$input" ]; then
                password="$input"
                generated=false
            fi
        fi
        echo ""
    fi
    username="${username:-$default_user}"
    if [ -z "$password" ]; then
        password="$(random_password)"
        generated=true
    fi
    printf -v "$user_var" '%s' "$username"
    printf -v "$pass_var" '%s' "$password"
    printf -v "$generated_var" '%s' "$generated"
}

configure_account "admin (signs into the Data Plane and the Control Plane console)" admin \
    ADMIN_USERNAME ADMIN_PASSWORD ADMIN_PASSWORD_GENERATED
export ADMIN_USERNAME ADMIN_PASSWORD

export_console_urls

# The Control Plane registers the Data Plane as its default gateway with a key generated here, and
# the Data Plane trusts that key's digest, so the link needs no key committed to the repository.
new_gateway_key
trust_gateway_key

echo "⚙️  Setting up the Data Plane..."
(cd dp && ./setup.sh)

# Share the Data Plane's TLS certificate with the Control Plane before its setup runs, so both
# present the same certificate and an operator's browser trusts one. The Control Plane also verifies
# the Data Plane's JWKS endpoint against it (trusted_issuer.ca_cert_file, set at package time). The
# Control Plane generates its own signing keys: it checks the Data Plane's tokens against the Data
# Plane's published keys, and holds none of its private ones.
echo ""
echo "⚙️  Sharing the Data Plane's TLS certificate with the Control Plane..."
mkdir -p cp/config/certs
cp dp/config/certs/server.cert dp/config/certs/server.key cp/config/certs/

# The Control Plane's bootstrap gateway resource trusts the Data Plane by its certificate.
export_dp_ca_certificate

echo ""
echo "⚙️  Setting up the Control Plane, and registering the Data Plane as its default gateway..."
(cd cp && ./setup-cp.sh)

echo ""
echo "⚙️  Writing the Control Plane's sign-in to the Data Plane..."
# Needs the Data Plane running, so it is started just long enough to take them, and they persist in
# its own stores.
(cd dp && ./start.sh) &
import_cp_sign_in || { kill_port "$DP_PORT"; exit 1; }
kill_port "$DP_PORT"
wait 2>/dev/null || true
touch .quickstart-setup-done

echo ""
echo "✅ Setup complete. Run ./start.sh to start the quickstart."
echo ""
echo "  Account:"
echo "    admin (signs into the Data Plane and the Control Plane console)"
echo "      Username: ${ADMIN_USERNAME}"
if [ "$ADMIN_PASSWORD_GENERATED" = "true" ]; then echo "      Password: ${ADMIN_PASSWORD} (generated)"; fi
