-- Copyright 2026 The ThunderID Authors
-- SPDX-License-Identifier: Apache-2.0

-- Upgrade an existing runtime_persistent SESSION table to support OFFLINE sessions.
-- Run through upgrade_runtime_persistent_offline_sessions.sh; the wrapper skips this file
-- when ORIGIN_SESSION_ID already exists.

BEGIN;

ALTER TABLE "SESSION" ADD COLUMN IF NOT EXISTS ORIGIN_SESSION_ID VARCHAR(36);

DO $$
DECLARE
    constraint_row RECORD;
BEGIN
    -- The legacy table has unnamed CHECK constraints for the allowed type values and SSO fields.
    -- Replace only CHECK constraints that mention TYPE; preserve unrelated table constraints.
    FOR constraint_row IN
        SELECT conname
        FROM pg_constraint
        WHERE conrelid = '"SESSION"'::regclass
          AND contype = 'c'
          AND pg_get_constraintdef(oid) ILIKE '%TYPE%'
    LOOP
        EXECUTE format('ALTER TABLE "SESSION" DROP CONSTRAINT %I', constraint_row.conname);
    END LOOP;
END $$;

ALTER TABLE "SESSION"
    ADD CONSTRAINT session_type_check
        CHECK (TYPE IN ('SSO', 'DIRECT', 'OFFLINE')),
    ADD CONSTRAINT session_sso_fields_check
        CHECK (TYPE <> 'SSO' OR (FLOW_EXECUTION_ID IS NOT NULL AND HANDLE_ID IS NOT NULL)),
    ADD CONSTRAINT session_offline_origin_check
        CHECK (TYPE <> 'OFFLINE' OR
            (ORIGIN_SESSION_ID IS NOT NULL AND FLOW_EXECUTION_ID IS NULL AND HANDLE_ID IS NULL)),
    ADD CONSTRAINT session_direct_origin_check
        CHECK (TYPE <> 'DIRECT' OR ORIGIN_SESSION_ID IS NULL);

CREATE INDEX IF NOT EXISTS idx_session_consent_id ON "SESSION" ((PROPERTIES->>'consentId')) WHERE TYPE = 'OFFLINE';

COMMIT;
