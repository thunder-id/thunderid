#!/bin/bash

DB_TYPE=${DB_TYPE:-sqlite}

cat > tests/integration/resources/deployment.yaml <<EOF
server:
  # The suite's mock identity providers, SMS and SMTP servers, HTTP request step targets, back-channel
  # logout receivers and other admin-configured endpoints listen on localhost.
  allow_private_addresses: true
  hostname: localhost
  port: 8095
  system_ou_id: "01900000-0000-7000-8000-000000000001"
  security:
    # Exercised by tests/integration/managementapikey: a deployment pipeline authenticating to the
    # import API without first obtaining OAuth client credentials. This is the SHA-256 digest of
    # "integration-management-api-key"; the key itself is never configured here.
    management_api_key_hash: "4955d93012fc5e2ee07b527f13ffe55de32900c410cc198f4d7a9971bb3a9a2d"
    # Shortened from the 60s default so revocation-enforcement tests (which check a token
    # immediately after revoking it) don't need a long sleep to observe the deny-list cache pick
    # up the revocation. Introspection (RFC 7009 hot path) is unaffected — it reads the store
    # directly rather than through this periodic cache.
    token_revocation:
      sync_interval_seconds: 2
    mcp:
      # Set explicitly to the identifier this harness already derives from the hostname/port above,
      # so the configured-audience path runs without changing what MCP enforces. Keep in step with
      # mcpResourceIdentifier in tests/integration/mcp/mcp_test.go.
      audience: "https://localhost:8095/mcp"

# Designates the declarative user type (usertype-declarative-1.yaml) as the only SCIM user type
# allowed to carry the core User schema. Test-created user types are extension-only.
scim:
  core_user_type_id: "decl-schema-1"

gateway:
  # The default of one gateway would refuse the second registration in every uniqueness test before
  # the rule under test was reached.
  max_gateways: 5
  # The suite registers gateways on localhost.
  allow_private_addresses: true

tls:
  cert_file: "config/certs/server.cert"
  key_file: "config/certs/server.key"

database:
EOF

if [ "$DB_TYPE" = "postgres" ]; then
  cat >> tests/integration/resources/deployment.yaml <<EOF
  config:
    type: postgres
    postgres:
      hostname: localhost
      port: 5432
      name: configdb
      username: dbuser
      password: dbpassword
      sslmode: disable
      # Without idle connections every query opens a new one, which dominates the run time.
      max_idle_conns: 2

  runtime_transient:
    type: postgres
    postgres:
      hostname: localhost
      port: 5432
      name: runtime_transient
      username: dbuser
      password: dbpassword
      sslmode: disable
      max_idle_conns: 2

  entity:
    type: postgres
    postgres:
      hostname: localhost
      port: 5432
      name: entitydb
      username: dbuser
      password: dbpassword
      sslmode: disable
      max_idle_conns: 2

  runtime_persistent:
    type: postgres
    postgres:
      hostname: localhost
      port: 5432
      name: runtime_persistent
      username: dbuser
      password: dbpassword
      sslmode: disable
      max_idle_conns: 2
EOF
elif [ "$DB_TYPE" = "redis" ]; then
  cat >> tests/integration/resources/deployment.yaml <<EOF
  config:
    type: sqlite
    sqlite:
      path: "database/configdb.db"
      options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

  runtime_transient:
    type: redis
    redis:
      address: "localhost:6379"
      db: 0
      key_prefix: "thunderid"

  entity:
    type: sqlite
    sqlite:
      path: "database/entitydb.db"
      options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

  runtime_persistent:
    type: sqlite
    sqlite:
      path: "database/runtime_persistent.db"
      options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
EOF
else
  cat >> tests/integration/resources/deployment.yaml <<EOF
  config:
    type: sqlite
    sqlite:
      path: "database/configdb.db"
      options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

  runtime_transient:
    type: sqlite
    sqlite:
      path: "database/runtime_transient.db"
      options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

  entity:
    type: sqlite
    sqlite:
      path: "database/entitydb.db"
      options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

  runtime_persistent:
    type: sqlite
    sqlite:
      path: "database/runtime_persistent.db"
      options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
EOF
fi

cat >> tests/integration/resources/deployment.yaml <<EOF


flow:
  max_version_history: 3

session:
  # Shortened from the 60s default so the SSO session timeout tests can use idle timeouts of a few
  # seconds; an idle timeout must be longer than this interval.
  activity_refresh_interval_seconds: 1

server_config:
  store: composite

authzen_pdp:
  store: composite

passkey:
  allowed_origins:
    - "https://localhost:8095"
    - "http://localhost:8095"

openid4vp:
  # The response_code for user code confirmation reaches the wallet only in the result redirect.
  result_redirect_uri: "https://localhost:3000/openid4vp/callback"

oauth:
  allow_wildcard_redirect_uri: true
  send_server_errors_to_client: true
  auth_class:
    amrs:
      - PWD
      - OTP
      - BIO
    acr_amr:
      "urn:thunder:acr:password":
        - PWD
      "urn:thunder:acr:generated-code":
        - OTP
      "urn:thunder:acr:biometrics":
        - BIO
EOF
