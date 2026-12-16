-- Copyright 2026 The ThunderID Authors
-- SPDX-License-Identifier: Apache-2.0

-- Table to store revoked token JTIs (single-token revocation deny list).
-- Part of the database.runtime_persistent classification: authoritative authorization
-- enforcement state that must survive a runtime database flush.
CREATE TABLE "REVOKED_TOKEN" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL PRIMARY KEY,
    JTI VARCHAR(255) NOT NULL,
    REVOCATION_REASON VARCHAR(30) NOT NULL CHECK (REVOCATION_REASON IN ('explicit', 'refresh_rotation')),
    REVOKED_AT DATETIME NOT NULL,
    EXPIRY_TIME DATETIME NOT NULL
);

-- Unique index backs the hot deny-list lookup by (deployment, jti) and enforces idempotent revocation writes.
CREATE UNIQUE INDEX idx_revoked_token_jti_deployment ON "REVOKED_TOKEN" (DEPLOYMENT_ID, JTI);

-- Index for expiry time on REVOKED_TOKEN (supports cleanup and expiry checks).
CREATE INDEX idx_revoked_token_expiry_time ON "REVOKED_TOKEN" (EXPIRY_TIME);

-- Table to store criteria-based (many-token) revocations: a generalized attribute deny list.
-- CRITERION_TYPE names the dimension ('token_family' today; subject/client/consent are future types)
-- and CRITERION_VALUE holds the revoked value (the tfid for 'token_family'). Part of the
-- database.runtime_persistent classification: authoritative enforcement state that must survive a
-- runtime database flush.
CREATE TABLE "REVOCATION_CRITERIA" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL PRIMARY KEY,
    CRITERION_TYPE VARCHAR(30) NOT NULL,
    CRITERION_VALUE VARCHAR(2048) NOT NULL,
    REASON VARCHAR(30) NOT NULL,
    REVOKED_AT DATETIME NOT NULL,
    EXPIRY_TIME DATETIME NOT NULL
);

-- Unique index backs the hot lookup by (deployment, type, value) and enforces idempotent writes.
CREATE UNIQUE INDEX idx_revocation_criteria_lookup
    ON "REVOCATION_CRITERIA" (DEPLOYMENT_ID, CRITERION_TYPE, CRITERION_VALUE);

-- Index for expiry time on REVOCATION_CRITERIA (supports cleanup and expiry checks).
CREATE INDEX idx_revocation_criteria_expiry_time ON "REVOCATION_CRITERIA" (EXPIRY_TIME);

-- Table to store login sessions. TYPE is SSO for a session that later logins can reuse, grouped by
-- flow (FLOW_ID) and resolved by an opaque handle, or DIRECT for a session tied to a single login. A
-- direct session has no handle, so no later login can resume it, and records no flow execution, since one
-- execution can sign in more than one subject. HANDLE_ID and FLOW_EXECUTION_ID are required for SSO
-- sessions only.
-- Part of the database.runtime_persistent classification: persistent session state that must survive a
-- runtime database flush.
CREATE TABLE "SESSION" (
    SESSION_ID VARCHAR(36) NOT NULL,
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    TYPE VARCHAR(10) NOT NULL CHECK (TYPE IN ('SSO', 'DIRECT')),
    SUBJECT_ID VARCHAR(36) NOT NULL,
    FLOW_ID VARCHAR(36) NOT NULL,
    FLOW_VERSION INTEGER NOT NULL,
    FLOW_EXECUTION_ID VARCHAR(255),
    HANDLE_ID VARCHAR(255),
    AUTHENTICATED_AT DATETIME NOT NULL,
    CREATED_AT TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    LAST_ACTIVE_AT DATETIME NOT NULL,
    IDLE_EXPIRES_AT DATETIME NOT NULL,
    ABSOLUTE_EXPIRES_AT DATETIME NOT NULL,
    PROPERTIES TEXT,
    STATE VARCHAR(50) NOT NULL,
    VERSION INTEGER NOT NULL,
    UPDATED_AT TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (SESSION_ID, DEPLOYMENT_ID),
    CHECK (TYPE <> 'SSO' OR (FLOW_EXECUTION_ID IS NOT NULL AND HANDLE_ID IS NOT NULL))
);

-- Unique index for handle lookup on SESSION (one session per handle, per deployment)
CREATE UNIQUE INDEX idx_session_handle_id ON "SESSION" (HANDLE_ID, DEPLOYMENT_ID);

-- Unique index enforcing one session per establishing flow execution (per deployment). Lets
-- concurrent joins in a single flow execution converge on one session instead of duplicating it.
CREATE UNIQUE INDEX idx_session_flow_execution ON "SESSION" (FLOW_EXECUTION_ID, DEPLOYMENT_ID);

-- Index for absolute expiry on SESSION (supports cleanup)
CREATE INDEX idx_session_absolute_expires_at ON "SESSION" (ABSOLUTE_EXPIRES_AT);

-- Index for subject lookups on SESSION, used to list a subject's sessions and to end them all.
CREATE INDEX idx_session_subject ON "SESSION" (DEPLOYMENT_ID, SUBJECT_ID);

-- Table to store the durable session context for an SSO session, one row per checkpoint.
CREATE TABLE "SSO_SESSION_CONTEXT" (
    SESSION_ID VARCHAR(36) NOT NULL,
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    CHECKPOINT_ID VARCHAR(255) NOT NULL,
    CONTEXT TEXT,
    CONTEXT_VERSION INTEGER NOT NULL,
    CREATED_AT TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (SESSION_ID, DEPLOYMENT_ID, CHECKPOINT_ID)
);

-- Table to record the applications participating in a session (1:many by SESSION_ID), one row per
-- application and the organization unit it signed in under ('' when the sign-in had none). TFID is the
-- token family the participant's grants carry, which logout revokes, so every participant holds one.
CREATE TABLE "SESSION_PARTICIPANT" (
    SESSION_ID VARCHAR(36) NOT NULL,
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    APP_ID VARCHAR(36) NOT NULL,
    OU_ID VARCHAR(36) NOT NULL DEFAULT '',
    TFID VARCHAR(36) NOT NULL,
    FIRST_JOINED_AT DATETIME NOT NULL,
    LAST_ACTIVE_AT DATETIME NOT NULL,
    PRIMARY KEY (SESSION_ID, DEPLOYMENT_ID, APP_ID, OU_ID)
);

-- Index for participation lookups by application, used when an application is deleted and its
-- participation must be detached from every session it joined.
CREATE INDEX idx_session_participant_app ON "SESSION_PARTICIPANT" (DEPLOYMENT_ID, APP_ID);

-- Index for participant lookups by token family, used when a client revokes a grant through RFC 7009 and the
-- participant holding its family leaves the session.
CREATE INDEX idx_session_participant_tfid ON "SESSION_PARTICIPANT" (DEPLOYMENT_ID, TFID);

-- Table to store consent records.
CREATE TABLE "CONSENT" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL PRIMARY KEY,
    GROUP_ID VARCHAR(36) NOT NULL,
    STATUS VARCHAR(20) NOT NULL,
    VALIDITY_TIME DATETIME,
    PURPOSES TEXT,
    PROPERTIES TEXT,
    CREATED_AT TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UPDATED_AT TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Composite index for group + status consent search.
CREATE INDEX idx_consent_group_status ON "CONSENT" (DEPLOYMENT_ID, GROUP_ID, STATUS);

-- Table to store the authorization records of a consent (1:many by CONSENT_ID).
-- USER_ID is normalized out of the consent row so consents can be searched by user.
CREATE TABLE "CONSENT_AUTHORIZATION" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL PRIMARY KEY,
    CONSENT_ID VARCHAR(36) NOT NULL,
    USER_ID VARCHAR(36) NOT NULL,
    TYPE VARCHAR(20) NOT NULL,
    STATUS VARCHAR(20) NOT NULL,
    UPDATED_TIME DATETIME,
    FOREIGN KEY (CONSENT_ID) REFERENCES "CONSENT" (ID) ON DELETE CASCADE
);

-- Composite index for user-based consent search (join CONSENT_AUTHORIZATION -> CONSENT).
CREATE INDEX idx_consent_authz_user ON "CONSENT_AUTHORIZATION" (DEPLOYMENT_ID, USER_ID);

-- Index for loading a consent's authorization records.
CREATE INDEX idx_consent_authz_consent ON "CONSENT_AUTHORIZATION" (CONSENT_ID, DEPLOYMENT_ID);

-- Table to store ThunderID-owned runtime data per entity: state, runtime attributes and revision.
-- Part of the database.runtime_persistent classification: authoritative account-access state that
-- must survive a runtime database flush.
CREATE TABLE "ENTITY_RUNTIME_DATA" (
    DEPLOYMENT_ID       VARCHAR(255) NOT NULL,
    ENTITY_ID           VARCHAR(36) NOT NULL,
    STATE               VARCHAR(50) NOT NULL,
    RUNTIME_ATTRIBUTES  TEXT NOT NULL DEFAULT '{}',
    REVISION            BIGINT NOT NULL DEFAULT 0,
    CREATED_AT          TEXT NOT NULL,
    UPDATED_AT          TEXT NOT NULL,
    PRIMARY KEY (DEPLOYMENT_ID, ENTITY_ID),
    CHECK (json_valid(RUNTIME_ATTRIBUTES) AND json_type(RUNTIME_ATTRIBUTES) = 'object')
);

-- Table to store the status of issued verifiable credentials (OpenID4VCI) by their position in a Token
-- Status List (draft-ietf-oauth-status-list). LIST_INDEX is drawn at random per credential, so positions
-- do not reveal issuance order. Part of the database.runtime_persistent classification: authoritative
-- revocation state that must survive a runtime database flush. A row is removable once the credential
-- itself has expired.
CREATE TABLE "ISSUED_CREDENTIAL" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL PRIMARY KEY,
    LIST_ID VARCHAR(36) NOT NULL,
    LIST_INDEX INTEGER NOT NULL,
    SUBJECT_ID VARCHAR(36) NOT NULL,
    CREDENTIAL_CONFIGURATION VARCHAR(255) NOT NULL,
    STATUS VARCHAR(20) NOT NULL CHECK (STATUS IN ('valid', 'invalid', 'suspended')),
    ISSUED_AT DATETIME NOT NULL,
    UPDATED_AT DATETIME NOT NULL,
    EXPIRY_TIME DATETIME NOT NULL
);

-- Unique index allocates each list position once per deployment.
CREATE UNIQUE INDEX idx_issued_credential_position ON "ISSUED_CREDENTIAL" (DEPLOYMENT_ID, LIST_ID, LIST_INDEX);

-- Index for listing a subject's credentials.
CREATE INDEX idx_issued_credential_subject ON "ISSUED_CREDENTIAL" (DEPLOYMENT_ID, SUBJECT_ID);

-- Index for expiry time on ISSUED_CREDENTIAL (supports cleanup and expiry checks).
CREATE INDEX idx_issued_credential_expiry_time ON "ISSUED_CREDENTIAL" (EXPIRY_TIME);
