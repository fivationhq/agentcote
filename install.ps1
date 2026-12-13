<#
.SYNOPSIS
    Checksum-verifying installer for the AgentCote CLI (cote.exe) on Windows.
.PARAMETER Version
    Release tag to install (e.g. v0.1.0), or "latest".
.PARAMETER Prefix
    Installation directory (default: $env:LOCALAPPDATA\agentcote\bin).
#>
[CmdletBinding()]
param(
    [string]$Version = "latest",
    [string]$Prefix = (Join-Path $env:LOCALAPPDATA "agentcote\bin")
)

$ErrorActionPreference = "Stop"

$Repo = if ($env:COTE_REPO) {
    $env:COTE_REPO
} elseif ($env:HUB_REPO) {
    $env:HUB_REPO
} else {
    "farhad-abtahi/agentcote"
}

$ReleaseBase = if ($env:COTE_RELEASE_BASE) {
    $env:COTE_RELEASE_BASE
} elseif ($env:HUB_RELEASE_BASE) {
    $env:HUB_RELEASE_BASE
} else {
    ""
}

$archRaw = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLowerInvariant()
switch ($archRaw) {
    "x64"   { $Arch = "amd64" }
    "amd64" { $Arch = "amd64" }
    "arm64" { $Arch = "arm64" }
    default { throw "Unsupported Windows architecture: $archRaw" }
}

$ArchiveName = "cote_windows_$Arch.zip"

if ($ReleaseBase) {
    $Base = "$($ReleaseBase.TrimEnd('/'))/$Version"
} elseif ($Version -eq "latest") {
    $Base = "https://github.com/$Repo/releases/latest/download"
} else {
    $Base = "https://github.com/$Repo/releases/download/$Version"
}

$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("agentcote-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir -Force | Out-Null

try {
    $ArchivePath = Join-Path $TmpDir $ArchiveName
    $SumsPath = Join-Path $TmpDir "SHA256SUMS"

    Invoke-WebRequest -Uri "$Base/$ArchiveName" -OutFile $ArchivePath -UseBasicParsing
    Invoke-WebRequest -Uri "$Base/SHA256SUMS" -OutFile $SumsPath -UseBasicParsing

    $Expected = $null
    foreach ($line in Get-Content -Path $SumsPath) {
        if ($line -match '^\s*([A-Fa-f0-9]{64})\s+\*?(.+?)\s*$') {
            if ($Matches[2] -eq $ArchiveName) {
                $Expected = $Matches[1].ToLowerInvariant()
                break
            }
        }
    }
    if (-not $Expected) {
        throw "Checksum entry for $ArchiveName not found in SHA256SUMS"
    }

    $Actual = (Get-FileHash -Path $ArchivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($Actual -ne $Expected) {
        throw "Checksum mismatch for $ArchiveName (expected $Expected, got $Actual)"
    }

    $ExtractDir = Join-Path $TmpDir "extract"
    Expand-Archive -Path $ArchivePath -DestinationPath $ExtractDir -Force
    $ExtractedBin = Join-Path $ExtractDir "cote.exe"
    if (-not (Test-Path -Path $ExtractedBin)) {
        throw "cote.exe not found inside $ArchiveName"
    }

    New-Item -ItemType Directory -Path $Prefix -Force | Out-Null
    $Target = Join-Path $Prefix "cote.exe"
    $StageTarget = Join-Path $Prefix (".cote.tmp." + $PID + ".exe")
    Copy-Item -Path $ExtractedBin -Destination $StageTarget -Force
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

    Write-Host "Installed cote ($Version, windows/$Arch) to $Target"
} finally {
    Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
