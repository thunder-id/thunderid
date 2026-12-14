#!/usr/bin/env pwsh
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0

# Setup Test Configuration
# Generates the deployment.yaml for integration tests

param(
    [string]$DbType = $env:DB_TYPE
)

if (-not $DbType) {
    $DbType = "sqlite"
}

$configPath = "tests/integration/resources/deployment.yaml"

$header = @"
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
    mcp:
      # Set to an identifier other than the System resource server's (<server URL>/mcp), so the
      # configured-audience path runs: the MCP suite registers its own resource server with this
      # identifier. Keep in step with mcpResourceIdentifier in tests/integration/mcp/mcp_test.go.
      audience: "https://localhost:8095/mcp-integration"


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
"@

if ($DbType -eq "postgres") {
    $dbConfig = @"
  config:
    type: postgres
    hostname: localhost
    port: 5432
    name: configdb
    username: dbuser
    password: dbpassword
    sslmode: disable
    path: ""
    options: ""

  runtime_transient:
    type: postgres
    hostname: localhost
    port: 5432
    name: runtime_transient
    username: dbuser
    password: dbpassword
    sslmode: disable
    path: ""
    options: ""

  entity:
    type: postgres
    hostname: localhost
    port: 5432
    name: entitydb
    username: dbuser
    password: dbpassword
    sslmode: disable
    path: ""
    options: ""

  runtime_persistent:
    type: postgres
    hostname: localhost
    port: 5432
    name: runtime_persistent
    username: dbuser
    password: dbpassword
    sslmode: disable
    path: ""
    options: ""
"@
} else {
    $dbConfig = @"
  config:
    type: sqlite
    hostname: ""
    port: 0
    name: ""
    username: ""
    password: ""
    sslmode: ""
    path: "database/configdb.db"
    options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

  runtime_transient:
    type: sqlite
    hostname: ""
    port: 0
    name: ""
    username: ""
    password: ""
    sslmode: ""
    path: "database/runtime_transient.db"
    options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

  entity:
    type: sqlite
    hostname: ""
    port: 0
    name: ""
    username: ""
    password: ""
    sslmode: ""
    path: "database/entitydb.db"
    options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

  runtime_persistent:
    type: sqlite
    hostname: ""
    port: 0
    name: ""
    username: ""
    password: ""
    sslmode: ""
    path: "database/runtime_persistent.db"
    options: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
"@
}

$footer = @"


flow:
  max_version_history: 3

server_config:
  store: composite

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
"@

$content = $header + "`n" + $dbConfig + $footer
Set-Content -Path $configPath -Value $content -NoNewline
Write-Host "Generated test config: $configPath (DB_TYPE=$DbType)"
