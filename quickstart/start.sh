#!/bin/bash
# Copyright 2025-2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0

# Quickstart start: starts the two deployments that setup.sh prepared: the Data Plane and the
# Control Plane. Run setup.sh once first.

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

if [ ! -f ".quickstart-setup-done" ]; then
    echo "❌ The quickstart has not been set up yet. Run ./setup.sh first."
    exit 1
fi

# shellcheck source=quickstart/bootstrap.sh
source "$SCRIPT_DIR/quickstart-bootstrap.sh"

cleaned=false
cleanup() {
    $cleaned && return 0
    cleaned=true
    echo -e "\n🛑 Stopping the Control Plane and the Data Plane..."
    kill_port "$CP_PORT"
    kill_port "$DP_PORT"
    wait 2>/dev/null || true
    echo "✅ Stopped."
}
trap cleanup INT TERM EXIT

kill_port "$CP_PORT"
kill_port "$DP_PORT"

echo "========================================="
echo "   ThunderID Quickstart"
echo "========================================="
echo ""
echo "⚡ Starting the Data Plane..."
(cd dp && ./start.sh) &

echo "⚡ Starting the Control Plane..."
(cd cp && ./start-cp.sh) &

sleep 2

echo ""
echo "🚀 Quickstart running:"
echo "  🛠️  Control Plane Console: https://localhost:$CP_PORT/console"
echo "  📱 Data Plane (the default gateway):"
echo "      🚪 Gate (Login/Register): https://localhost:$DP_PORT/gate"
echo "      🛠️  Admin Console (Users, Agents, Groups, Roles): https://localhost:$DP_PORT/console"
echo ""
echo "  Sign into the Control Plane's console as the admin: you sign in at the Data Plane, and the"
echo "  console authors on it. Capture a version of what you built there on the Control Plane, and"
echo "  populate any other gateway you register from that version."
echo ""
echo "Press Ctrl+C to stop both."

wait
