<#
.SYNOPSIS
  Build the Windows-only Sovereign Wails v2 desktop client (dist/sovereign-desktop.exe).
.DESCRIPTION
  1. Builds frontend/out via Vite.
  2. Syncs frontend/out into desktop/frontend_dist (git-ignored).
  3. Compiles desktop/ as a Windows GUI binary (uses `wails build` when installed,
     otherwise falls back to `go build -tags production -ldflags="-H windowsgui -s -w"`).
#>
param(
    [switch]$SkipFrontend,
    [string]$OutFile = ""
)

$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$frontendDir = Join-Path $root "frontend"
$frontendOut = Join-Path $frontendDir "out"
$desktopDir = Join-Path $root "desktop"
$embedDir = Join-Path $desktopDir "frontend_dist"
if (-not $OutFile) {
    $OutFile = Join-Path $root "dist\sovereign-desktop.exe"
}

if (-not $SkipFrontend) {
    Write-Host "==> Building frontend..." -ForegroundColor Cyan
    Push-Location $frontendDir
    try {
        & npm run build
        if ($LASTEXITCODE -ne 0) { throw "frontend build failed" }
    } finally {
        Pop-Location
    }
}

if (-not (Test-Path -LiteralPath $frontendOut)) {
    throw "frontend/out not found; run without -SkipFrontend first"
}

Write-Host "==> Syncing frontend/out -> desktop/frontend_dist..." -ForegroundColor Cyan
if (Test-Path -LiteralPath $embedDir) {
    Remove-Item -Recurse -Force -LiteralPath $embedDir
}
New-Item -ItemType Directory -Force -Path $embedDir | Out-Null
Copy-Item -Recurse -Force -Path (Join-Path $frontendOut "*") -Destination $embedDir

New-Item -ItemType Directory -Force -Path (Split-Path -Parent $OutFile) | Out-Null

Write-Host "==> Building Windows desktop binary..." -ForegroundColor Cyan
Push-Location $desktopDir
try {
    $wailsCmd = Get-Command wails -ErrorAction SilentlyContinue
    if ($wailsCmd) {
        & wails build -platform windows/amd64 -s -o (Split-Path -Leaf $OutFile)
        if ($LASTEXITCODE -ne 0) { throw "wails build failed" }
        $built = Join-Path $desktopDir ("build\bin\" + (Split-Path -Leaf $OutFile))
        if (Test-Path -LiteralPath $built) {
            Copy-Item -Force -LiteralPath $built -Destination $OutFile
        }
    } else {
        Write-Host "    (wails CLI not installed; building directly with go build -tags production)" -ForegroundColor DarkGray
        $env:GOOS = "windows"
        $env:GOARCH = "amd64"
        $env:CGO_ENABLED = "0"
        & go build -tags production -ldflags="-H windowsgui -s -w" -o $OutFile .
        if ($LASTEXITCODE -ne 0) { throw "go build desktop failed" }
    }
} finally {
    Pop-Location
}

# The desktop shell must be a GUI-subsystem binary: a console-subsystem exe opens
# a black console window on launch even when it is started from Explorer. Read
# the PE optional-header Subsystem field (offset 0x5C: e_lfanew at 0x3C, then
# COFF header 20 bytes + optional header; Subsystem is the 69th word) and fail
# the build rather than shipping a console window.
function Get-PeSubsystem([string]$Path) {
    $bytes = [System.IO.File]::ReadAllBytes($Path)
    if ($bytes.Length -lt 0x40 -or $bytes[0] -ne 0x4D -or $bytes[1] -ne 0x5A) { return -1 }
    $peOffset = [System.BitConverter]::ToInt32($bytes, 0x3C)
    if ($peOffset -lt 0 -or ($peOffset + 0x5E) -ge $bytes.Length) { return -1 }
    if ($bytes[$peOffset] -ne 0x50 -or $bytes[$peOffset + 1] -ne 0x45) { return -1 }
    return [System.BitConverter]::ToUInt16($bytes, $peOffset + 0x5C)
}

$subsystem = Get-PeSubsystem (Resolve-Path -LiteralPath $OutFile).Path
if ($subsystem -ne 2) {
    throw "desktop binary is not Windows GUI subsystem (got $subsystem; need 2). Check -H windowsgui and wails build flags."
}

$sizeMB = [math]::Round((Get-Item -LiteralPath $OutFile).Length / 1MB, 2)
Write-Host "==> Done: $OutFile ($sizeMB MB)" -ForegroundColor Green
