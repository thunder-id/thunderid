# Copyright 2025-2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0

# Dot-sourced by setup.ps1 and start.ps1. Holds what the quickstart pack's bootstrap resources (the
# *.yaml files under quickstart/bootstrap/, layered onto each plane by build.ps1's
# Package-Quickstart) need from the environment, and the helpers both scripts share, so neither
# carries them. The PowerShell counterpart of bootstrap.sh.

$DP_PORT = 8090
$CP_PORT = 8095

# New-GatewayKey generates the management key the Data Plane trusts and the Control Plane's gateway
# resource (quickstart/bootstrap/cp/00-quickstart-gateway.yaml) registers it with, so no key is
# committed to the repository. A key already in $env:QUICKSTART_GATEWAY_KEY is kept, which is how
# a test pipeline learns the key it later imports deployment-wide resources with. It sets
# $QUICKSTART_GATEWAY_KEY and its SHA-256 hex digest $QUICKSTART_GATEWAY_KEY_HASH, and exports the
# key for the bootstrap template.
function New-GatewayKey {
    if ($env:QUICKSTART_GATEWAY_KEY) {
        $script:QUICKSTART_GATEWAY_KEY = $env:QUICKSTART_GATEWAY_KEY
    }
    else {
        $bytes = New-Object 'System.Byte[]' 32
        [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
        $script:QUICKSTART_GATEWAY_KEY = -join ($bytes | ForEach-Object { $_.ToString('x2') })
    }
    $digest = [System.Security.Cryptography.SHA256]::Create().ComputeHash(
        [System.Text.Encoding]::UTF8.GetBytes($script:QUICKSTART_GATEWAY_KEY))
    $script:QUICKSTART_GATEWAY_KEY_HASH = -join ($digest | ForEach-Object { $_.ToString('x2') })
    $env:QUICKSTART_GATEWAY_KEY = $script:QUICKSTART_GATEWAY_KEY
}

# Set-GatewayKeyTrust makes the Data Plane trust the generated key, by writing its digest
# into dp/deployment.yaml as server.security.management_api_key_hash right after the "  security:"
# line. A digest from an earlier setup is replaced, so running setup again re-keys the link.
function Set-GatewayKeyTrust {
    $path = (Resolve-Path -LiteralPath (Join-Path "dp" "deployment.yaml")).Path
    $lines = ([System.IO.File]::ReadAllText($path) -replace "`r`n", "`n") -split "`n"
    $out = foreach ($line in $lines) {
        if ($line -match '^    management_api_key_hash:') { continue }
        $line
        if ($line -match '^  security:') { "    management_api_key_hash: `"$script:QUICKSTART_GATEWAY_KEY_HASH`"" }
    }
    [System.IO.File]::WriteAllText($path, ($out -join "`n"), (New-Object System.Text.UTF8Encoding($false)))
    if (-not ([System.IO.File]::ReadAllText($path)).Contains("management_api_key_hash: `"$script:QUICKSTART_GATEWAY_KEY_HASH`"")) {
        throw "Could not set the Data Plane's management key in dp/deployment.yaml."
    }
}

# Set-ConsoleUrls exports the console redirect URIs the quickstart's resources are templated with:
# CP_CONSOLE_URL for the CP_CONSOLE application on the Data Plane.
function Set-ConsoleUrls {
    $env:CP_CONSOLE_URL = "https://localhost:$CP_PORT/console"
}

# Set-DpCaCertificate exports DP_CA_CERTIFICATE, the Data Plane's certificate, which the Control
# Plane's gateway resource trusts it by. Real newlines are escaped to a literal two-character "\n"
# so the multi-line PEM survives as one line of bootstrap-template text; the YAML parser turns them
# back into real newlines once the file is templated and decoded (a plain double-quoted YAML scalar
# interprets \n as a line break). Needs dp/config/certs/server.cert, so call it once the Data
# Plane's setup made it.
function Set-DpCaCertificate {
    $dpCert = (Get-Content -Raw -LiteralPath (Join-Path "dp" "config/certs/server.cert")).TrimEnd()
    $env:DP_CA_CERTIFICATE = $dpCert -replace "`r?`n", '\n'
}

# Import-CpSignIn writes the resources operators sign into the Control Plane's console with
# (dp/cp-sign-in/*.yaml: the Control Plane resource server, the console's CP_CONSOLE application and
# the Control Plane Administrator role) to the Data Plane through its managed import, presenting the
# generated key. What the managed import writes is read only on the Data Plane, so an operator
# cannot delete what they sign in with, and a version never carries it. Needs the Data Plane
# running, $QUICKSTART_GATEWAY_KEY and CP_CONSOLE_URL.
function Import-CpSignIn {
    $ready = $false
    for ($i = 0; $i -lt 60; $i++) {
        try {
            Invoke-WebRequest -Uri "https://localhost:$DP_PORT/health/readiness" -SkipCertificateCheck `
                -ErrorAction Stop | Out-Null
            $ready = $true
            break
        }
        catch { Start-Sleep -Milliseconds 500 }
    }
    if (-not $ready) { throw "The Data Plane did not become ready, so the Control Plane's sign-in was not set up." }
    $documents = Get-ChildItem -LiteralPath (Join-Path "dp" "cp-sign-in") -Filter "*.yaml" | Sort-Object Name |
        ForEach-Object { ((Get-Content -Raw -LiteralPath $_.FullName) -replace "`r`n", "`n").TrimEnd("`n") }
    $body = @{
        content   = ($documents -join "`n---`n")
        variables = @{ CP_CONSOLE_URL = $env:CP_CONSOLE_URL }
        options   = @{ target = "runtime" }
    } | ConvertTo-Json -Compress -Depth 5
    $answer = (Invoke-WebRequest -Method Post -Uri "https://localhost:$DP_PORT/import/managed" -SkipCertificateCheck `
        -SkipHttpErrorCheck -Headers @{ "API-Key" = $QUICKSTART_GATEWAY_KEY } -ContentType "application/json" `
        -Body $body -ErrorAction Stop).Content
    if (-not ([string]$answer).Contains('"failed":0')) {
        throw "The Data Plane did not take the Control Plane's sign-in resources: $answer"
    }
}

# Get-ProtectedProcessIds returns the current process and every ancestor of it. Stop-PortListener
# never kills one of those: setup.ps1 starts the Data Plane with Start-Plane while it still has
# work left to do (Import-CpSignIn, the .quickstart-setup-done marker), and a listener on the port
# can be reported as belonging to a process in that same tree.
function Get-ProtectedProcessIds {
    $ids = New-Object 'System.Collections.Generic.HashSet[int]'
    $cursor = [int]$PID
    while ($cursor -ne 0 -and $ids.Add($cursor)) {
        $parent = (Get-CimInstance Win32_Process -Filter "ProcessId=$cursor" -ErrorAction SilentlyContinue).ParentProcessId
        if (-not $parent) { break }
        $cursor = [int]$parent
    }
    # The comma stops PowerShell from unwrapping a one-element set into an Int32.
    return ,$ids
}

# Stop-PortListener kills whatever is bound to the port, not the PowerShell process that launched
# it: start.ps1 starts the actual server binary itself and waits on it, so stopping only the outer
# process would orphan that binary, which keeps holding the port. Killing the listener is correct
# regardless of how many process layers are in between. The current process and its ancestors are
# never killed.
function Stop-PortListener {
    param([int]$Port)

    try {
        $pids = Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction Stop |
            Select-Object -ExpandProperty OwningProcess -Unique
    }
    catch {
        $pids = @()
        $netstat = & netstat -ano 2>$null | Select-String ":$Port\s.*LISTENING"
        foreach ($line in $netstat) {
            $procId = (($line -split '\s+') | Where-Object { $_ -ne '' })[-1]
            if ([int]::TryParse($procId, [ref]$null)) { $pids += [int]$procId }
        }
    }

    $protected = Get-ProtectedProcessIds
    foreach ($procId in ($pids | Where-Object { $_ -and ($_ -ne 0) } | Select-Object -Unique)) {
        if ($protected.Contains([int]$procId)) { continue }
        Stop-Process -Id $procId -Force -ErrorAction SilentlyContinue
    }
}

# Start-Plane starts one plane's start script in the background, from that plane's own directory,
# and returns the process.
function Start-Plane {
    param([string]$Directory, [string]$Script)

    $shell = (Get-Process -Id $PID).Path
    return Start-Process -FilePath $shell -ArgumentList @("-NoProfile", "-File", $Script) `
        -WorkingDirectory (Join-Path $PSScriptRoot $Directory) -NoNewWindow -PassThru
}
