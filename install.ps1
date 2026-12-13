<#
.SYNOPSIS
    Checksum-verifying installer for the Agent Hub CLI (hub.exe) on Windows.
.PARAMETER Version
    Release tag to install (e.g. v0.1.0), or "latest".
.PARAMETER Prefix
    Installation directory (default: $env:LOCALAPPDATA\agent-hub\bin).
#>
[CmdletBinding()]
param(
    [string]$Version = "latest",
    [string]$Prefix = (Join-Path $env:LOCALAPPDATA "agent-hub\bin")
)

$ErrorActionPreference = "Stop"

$Repo = if ($env:HUB_REPO) { $env:HUB_REPO } else { "example-org/agent-hub" }

$archRaw = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLowerInvariant()
switch ($archRaw) {
    "x64"   { $Arch = "amd64" }
    "amd64" { $Arch = "amd64" }
    "arm64" { $Arch = "arm64" }
    default { throw "Unsupported Windows architecture: $archRaw" }
}

$BinName = "hub-windows-$Arch.exe"

if ($env:HUB_RELEASE_BASE) {
    $Base = "$($env:HUB_RELEASE_BASE.TrimEnd('/'))/$Version"
} elseif ($Version -eq "latest") {
    $Base = "https://github.com/$Repo/releases/latest/download"
} else {
    $Base = "https://github.com/$Repo/releases/download/$Version"
}

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("agent-hub-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
    $BinPath = Join-Path $TmpDir $BinName
    $SumsPath = Join-Path $TmpDir "SHA256SUMS"

    Invoke-WebRequest -Uri "$Base/$BinName" -OutFile $BinPath -UseBasicParsing
    Invoke-WebRequest -Uri "$Base/SHA256SUMS" -OutFile $SumsPath -UseBasicParsing

    $Expected = $null
    foreach ($line in Get-Content -Path $SumsPath) {
        if ($line -match '^\s*([A-Fa-f0-9]{64})\s+\*?(.+?)\s*$') {
            if ($Matches[2] -eq $BinName) {
                $Expected = $Matches[1].ToLowerInvariant()
                break
            }
        }
    }
    if (-not $Expected) {
        throw "Checksum entry for $BinName not found in SHA256SUMS"
    }

    $Actual = (Get-FileHash -Path $BinPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($Actual -ne $Expected) {
        throw "Checksum mismatch for $BinName (expected $Expected, got $Actual)"
    }

    New-Item -ItemType Directory -Path $Prefix -Force | Out-Null
    $Target = Join-Path $Prefix "hub.exe"
    $StageTarget = Join-Path $Prefix (".hub.tmp." + $PID + ".exe")
    Copy-Item -Path $BinPath -Destination $StageTarget -Force
    Move-Item -Path $StageTarget -Destination $Target -Force

    # Add $Prefix to User PATH if not already present.
    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $entries = @()
    if ($userPath) {
        $entries = $userPath.Split(';') | Where-Object { $_ -ne "" }
    }
    $alreadyInPath = $false
    foreach ($entry in $entries) {
        if ($entry.TrimEnd('\').Equals($Prefix.TrimEnd('\'), [System.StringComparison]::OrdinalIgnoreCase)) {
            $alreadyInPath = $true
            break
        }
    }
    if (-not $alreadyInPath) {
        $newPath = if ($userPath) { "$userPath;$Prefix" } else { $Prefix }
        [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
        if ($env:Path -notlike "*$Prefix*") {
            $env:Path = "$env:Path;$Prefix"
        }
    }

    Write-Host "Installed hub ($Version, windows/$Arch) to $Target"
} finally {
    Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
