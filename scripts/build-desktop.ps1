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

$sizeMB = [math]::Round((Get-Item -LiteralPath $OutFile).Length / 1MB, 2)
Write-Host "==> Done: $OutFile ($sizeMB MB)" -ForegroundColor Green
