#!/usr/bin/env pwsh
# Copyright 2025-2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0

# Quickstart setup: the one-time setup for two deployments that run together, already wired to each
# other: a Data Plane and a Control Plane. The Data Plane is the Control Plane's default gateway,
# where configuration is authored and versions are captured from, and it signs operators into the
# Control Plane's console.
#
# Run this once, then use start.ps1 to start both. It creates the certs, key material and default
# resources for both, registers the Data Plane as the Control Plane's default gateway, and writes
# the resources operators sign in with to the Data Plane. Running it again is safe (it skips what
# already exists and upserts what doesn't need to change), but it also resets any setting changed
# since, so start.ps1 does not run it.
#
# The Control Plane presents the Data Plane's TLS certificate, so an operator's browser trusts one
# self-signed certificate. It trusts the tokens the Data Plane issues through the Data Plane's
# published JWKS (trusted_issuer), and holds none of its private keys.
#
# The PowerShell counterpart of setup.sh.

$ErrorActionPreference = "Stop"

if ($PSVersionTable.PSVersion.Major -lt 7) {
    Write-Host "[ERROR] The quickstart requires PowerShell 7 (Core) or later." -ForegroundColor Red
    Write-Host "        Install it from https://github.com/PowerShell/PowerShell" -ForegroundColor Yellow
    exit 1
}

$SCRIPT_DIR = $PSScriptRoot
Set-Location $SCRIPT_DIR

foreach ($plane in @("dp", "cp")) {
    if (-not (Test-Path -LiteralPath $plane -PathType Container)) {
        Write-Host "[ERROR] Expected a dp/ and a cp/ directory next to this script (this is meant to be run from" -ForegroundColor Red
        Write-Host "        inside the unzipped quickstart distribution)." -ForegroundColor Red
        exit 1
    }
}

. (Join-Path $SCRIPT_DIR "quickstart-bootstrap.ps1")

# Defensive: a prior run that didn't exit cleanly (e.g. the terminal was closed) can leave either
# binary still running. Clear both ports before setup starts, so this run doesn't fail on a port
# conflict the operator never caused themselves.
Stop-PortListener -Port $CP_PORT
Stop-PortListener -Port $DP_PORT

# A marker from an earlier run must not let start.ps1 proceed if this run fails part-way.
Remove-Item -LiteralPath ".quickstart-setup-done" -Force -ErrorAction SilentlyContinue

Write-Host "========================================="
Write-Host "   ThunderID Quickstart Setup"
Write-Host "========================================="
Write-Host ""

# ============================================================================
# Account credentials: requested once, here. The admin is the Data Plane's own administrator, and
# signs into the Control Plane's console too (ADMIN_USERNAME / ADMIN_PASSWORD, the names the Data
# Plane's setup already reads).
#
# Left to each setup script, an operator would be prompted twice. This mirrors setup.ps1's own
# prompt (a generated password offered as the default, interactive only when stdin is a terminal)
# and exports the result so neither nested script prompts again or generates a password of its own.
# ============================================================================

# New-RandomPassword returns a 12-character password mixing letters, digits, and special
# characters, the same way setup.ps1 does: the value flows through environment variables and a
# YAML bootstrap template, so the special set stays limited to shell- and YAML-safe punctuation.
function New-RandomPassword {
    $charset = ([char[]]'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789@#%+=_.?-')
    $special = [char[]]'@#%+=_.?-'
    while ($true) {
        $bytes = New-Object 'System.Byte[]' 12
        [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
        $candidate = -join ($bytes | ForEach-Object { $charset[$_ % $charset.Length] })
        if ($candidate -match '[0-9]' -and ($candidate.IndexOfAny($special) -ge 0)) { return $candidate }
    }
}

# Get-AccountCredentials fills an account's username and password from the environment, the
# prompt, or a default, in that order. Non-interactive with nothing supplied (e.g. CI): falls back
# to a generated password rather than leaving it empty, the same as setup.ps1 does on its own.
function Get-AccountCredentials {
    param([string]$Label, [string]$DefaultUser, [string]$UserVar, [string]$PassVar)

    $username = [Environment]::GetEnvironmentVariable($UserVar)
    $password = [Environment]::GetEnvironmentVariable($PassVar)
    $generated = $false
    $interactive = ([Console]::In -and -not [Console]::IsInputRedirected)

    if ($interactive -and (-not $username -or -not $password)) {
        Write-Host "Configure the $Label (press Enter to accept defaults):"
        Write-Host ""
        if (-not $username) {
            $answer = Read-Host "  Username [$DefaultUser]"
            $username = if ($answer) { $answer } else { $DefaultUser }
        }
        if (-not $password) {
            # Generated up front so it can be shown as the prompt default; a typed value overrides it.
            $password = New-RandomPassword
            $generated = $true
            $secure = Read-Host "  Password [$password]" -AsSecureString
            $typed = [System.Net.NetworkCredential]::new("", $secure).Password
            if ($typed) {
                $password = $typed
                $generated = $false
            }
        }
        Write-Host ""
    }
    if (-not $username) { $username = $DefaultUser }
    if (-not $password) {
        $password = New-RandomPassword
        $generated = $true
    }
    [Environment]::SetEnvironmentVariable($UserVar, $username)
    [Environment]::SetEnvironmentVariable($PassVar, $password)
    return $generated
}

$adminPasswordGenerated = Get-AccountCredentials -Label "admin (signs into the Data Plane and the Control Plane console)" `
    -DefaultUser "admin" -UserVar "ADMIN_USERNAME" -PassVar "ADMIN_PASSWORD"
$ADMIN_USERNAME = $env:ADMIN_USERNAME
$ADMIN_PASSWORD = $env:ADMIN_PASSWORD

Set-ConsoleUrls

# Invoke-PlaneSetup runs one plane's own setup script from that plane's directory with the given
# account. Each of those scripts removes ADMIN_USERNAME and ADMIN_PASSWORD from the environment
# when it finishes, so they are set again before every call rather than once above.
function Invoke-PlaneSetup {
    param([string]$Directory, [string]$Script, [string]$Username, [string]$Password)

    $env:ADMIN_USERNAME = $Username
    $env:ADMIN_PASSWORD = $Password
    Push-Location (Join-Path $SCRIPT_DIR $Directory)
    try {
        & (Join-Path (Get-Location) $Script)
        if ($LASTEXITCODE -ne 0) { throw "$Directory/$Script failed with exit code $LASTEXITCODE" }
    }
    finally {
        Pop-Location
    }
}

# The Control Plane registers the Data Plane as its default gateway with a key generated here, and
# the Data Plane trusts that key's digest, so the link needs no key committed to the repository.
New-GatewayKey
Set-GatewayKeyTrust

Write-Host "Setting up the Data Plane..."
Invoke-PlaneSetup -Directory "dp" -Script "setup.ps1" -Username $ADMIN_USERNAME -Password $ADMIN_PASSWORD

# Share the Data Plane's TLS certificate with the Control Plane before its setup runs, so both
# present the same certificate and an operator's browser trusts one. The Control Plane also verifies
# the Data Plane's JWKS endpoint against it (trusted_issuer.ca_cert_file, set at package time). The
# Control Plane generates its own signing keys: it checks the Data Plane's tokens against the Data
# Plane's published keys, and holds none of its private ones.
Write-Host ""
Write-Host "Sharing the Data Plane's TLS certificate with the Control Plane..."
$cpCerts = Join-Path "cp" "config/certs"
New-Item -ItemType Directory -Force -Path $cpCerts | Out-Null
foreach ($file in @("server.cert", "server.key")) {
    Copy-Item -LiteralPath (Join-Path "dp/config/certs" $file) -Destination $cpCerts -Force
}

# The Control Plane's bootstrap gateway resource trusts the Data Plane by its certificate.
Set-DpCaCertificate

Write-Host ""
Write-Host "Setting up the Control Plane, and registering the Data Plane as its default gateway..."
Invoke-PlaneSetup -Directory "cp" -Script "setup-cp.ps1" -Username $ADMIN_USERNAME -Password $ADMIN_PASSWORD

Write-Host ""
Write-Host "Writing the Control Plane's sign-in to the Data Plane..."
# Needs the Data Plane running, so it is started just long enough to take them, and they persist in
# its own stores.
$dpProcess = Start-Plane -Directory "dp" -Script "start.ps1"
try {
    Import-CpSignIn
}
finally {
    Stop-PortListener -Port $DP_PORT
    if ($dpProcess -and -not $dpProcess.HasExited) { Stop-Process -Id $dpProcess.Id -Force -ErrorAction SilentlyContinue }
}
New-Item -ItemType File -Force -Path ".quickstart-setup-done" | Out-Null

Write-Host ""
Write-Host "[OK] Setup complete. Run .\start.ps1 to start the quickstart." -ForegroundColor Green
Write-Host ""
Write-Host "  Account:"
Write-Host "    admin (signs into the Data Plane and the Control Plane console)"
Write-Host "      Username: $ADMIN_USERNAME"
if ($adminPasswordGenerated) { Write-Host "      Password: $ADMIN_PASSWORD (generated)" }
