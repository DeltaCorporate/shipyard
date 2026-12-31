# Run scripts/install.ps1 against a fake release made of a binary of this repository.
# Only for a throwaway machine: it installs into the profile of the user, and changes its PATH.
# ASCII only: Windows PowerShell 5.1 misreads anything else in this file.
param([Parameter(Mandatory = $true)][string]$Binary)

$ErrorActionPreference = "Stop"
if ($env:CI -ne "true") { throw "This installs software on the machine. Set CI=true on a throwaway one." }

$script = Join-Path $PSScriptRoot "..\..\scripts\install.ps1"
$installed = "$env:USERPROFILE\bin\shipyard.exe"
$asset = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "shipyard-windows-arm64.exe" } else { "shipyard-windows-amd64.exe" }
$release = Join-Path ([IO.Path]::GetTempPath()) "shipyard-release"
New-Item -ItemType Directory -Force $release, (Split-Path $installed) | Out-Null

$server = Start-Process python -ArgumentList "-m", "http.server", "8765", "--bind", "127.0.0.1", "--directory", $release -PassThru
$env:SHIPYARD_RELEASE_URL = "http://127.0.0.1:8765"
$env:INSTALL_K3S = "false"

function Install {
    powershell -NoProfile -ExecutionPolicy Bypass -File $script | Out-Host
    return $LASTEXITCODE
}

function Expect-Refused($name) {
    if ((Install) -eq 0) { throw "${name}: installed" }
    if ((Get-Content $installed) -ne "previous") { throw "${name}: the previous version is gone" }
    if (Get-ChildItem (Split-Path $installed) -Filter "shipyard-*") { throw "${name}: files are left" }
    Write-Host "ok: $name is refused"
}

try {
    foreach ($attempt in 1..20) {
        try { Invoke-WebRequest $env:SHIPYARD_RELEASE_URL -UseBasicParsing | Out-Null; break } catch { Start-Sleep 1 }
    }
    Set-Content $installed "previous"
    $sum = (Get-FileHash -Algorithm SHA256 $Binary).Hash.ToLower()

    Expect-Refused "a missing binary"

    Copy-Item $Binary (Join-Path $release $asset)
    Set-Content (Join-Path $release "checksums.txt") "$sum  shipyard-other"
    Expect-Refused "a release without checksum"

    Set-Content (Join-Path $release "checksums.txt") "$("0" * 64)  $asset"
    Expect-Refused "a damaged binary"

    Set-Content (Join-Path $release "checksums.txt") "$sum  $asset"
    if ((Install) -ne 0) { throw "the installation failed" }
    if ((Get-FileHash -Algorithm SHA256 $installed).Hash.ToLower() -ne $sum) { throw "another binary is installed" }
    Write-Host "ok: the CLI is installed"
} finally {
    Stop-Process $server
}
