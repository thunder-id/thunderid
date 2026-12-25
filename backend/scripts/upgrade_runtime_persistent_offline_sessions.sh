#!/usr/bin/env bash
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

TYPE=""
HOST=""
PORT=""
NAME=""
DB_PATH=""
USERNAME=""

usage() {
  cat <<'USAGE'
Usage:
  PGPASSWORD=... bash upgrade_runtime_persistent_offline_sessions.sh -type postgres -host HOST -port PORT -name DB -username USER
  bash upgrade_runtime_persistent_offline_sessions.sh -type sqlite -path /path/to/runtime_persistent.db

This performs only the additive OFFLINE-session schema upgrade. It does not create or alter
OAuth clients, deploy services, revoke sessions, or change production policy.
USAGE
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -type) TYPE="$2"; shift 2 ;;
    -host) HOST="$2"; shift 2 ;;
    -port) PORT="$2"; shift 2 ;;
    -name) NAME="$2"; shift 2 ;;
    -path) DB_PATH="$2"; shift 2 ;;
    -username) USERNAME="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown parameter: $1" >&2; usage >&2; exit 1 ;;
  esac
done

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCHEMA_DIR="$SCRIPT_DIR/../dbscripts/runtime_persistent"

case "$TYPE" in
  postgres)
    if [[ -z "$HOST" || -z "$PORT" || -z "$NAME" || -z "$USERNAME" || -z "${PGPASSWORD:-}" ]]; then
      echo "PostgreSQL requires -host, -port, -name, -username and PGPASSWORD in the environment." >&2
      exit 1
    fi
    column_exists="$(psql -X -v ON_ERROR_STOP=1 -h "$HOST" -p "$PORT" \
      -U "$USERNAME" -d "$NAME" -Atqc \
      "SELECT 1 FROM information_schema.columns WHERE table_name = 'SESSION' AND column_name = 'origin_session_id' LIMIT 1;")"
    if [[ "$column_exists" == "1" ]]; then
      echo "OFFLINE session schema is already present; no changes made."
      exit 0
    fi
    psql -X -v ON_ERROR_STOP=1 -h "$HOST" -p "$PORT" \
      -U "$USERNAME" -d "$NAME" -f "$SCHEMA_DIR/postgres-upgrade-offline-sessions.sql"
    ;;
  sqlite)
    if [[ -z "$DB_PATH" || ! -f "$DB_PATH" ]]; then
      echo "SQLite requires an existing database file via -path." >&2
      exit 1
    fi
    if sqlite3 "$DB_PATH" "PRAGMA table_info('SESSION');" | awk -F'|' '$2 == "ORIGIN_SESSION_ID" { found=1 } END { exit !found }'; then
      echo "OFFLINE session schema is already present; no changes made."
      exit 0
    fi
    sqlite3 -bail "$DB_PATH" < "$SCHEMA_DIR/sqlite-upgrade-offline-sessions.sql"
    ;;
  *)
    echo "Unsupported database type: $TYPE" >&2
    usage >&2
    exit 1
    ;;
esac

echo "OFFLINE session schema upgrade completed."
