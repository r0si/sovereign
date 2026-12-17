<#
.SYNOPSIS
  Build and package the Windows Sovereign Qt 6 Widgets client and local Teamserver into dist/sovereign-qt/.
.DESCRIPTION
  1. Builds sovereign-server.exe into dist/sovereign-qt/sovereign-server.exe.
  2. Configures and builds client-qt/ with CMake preset windows-mingw-release (Qt 6.8.3 + MinGW 13.1).
  3. Runs ctest --preset windows-mingw-release --output-on-failure (unless -SkipTests is passed).
  4. Copies sovereign-qt.exe into dist/sovereign-qt/, runs windeployqt, and ensures MinGW runtime DLLs are beside the binary.
#>
param(
    [switch]$SkipTests,
    [switch]$SkipServer,
    [string]$OutDir = "",
    [string]$QtDir = "C:\Qt\6.8.3\mingw_64",
    [string]$MingwDir = "C:\Qt\Tools\mingw1310_64"
)

$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$clientDir = Join-Path $root "client-qt"
if (-not $OutDir) {
    $OutDir = Join-Path $root "dist\sovereign-qt"
}

$windeployqt = Join-Path $QtDir "bin\windeployqt.exe"
$mingwBin = Join-Path $MingwDir "bin"
$qtBin = Join-Path $QtDir "bin"

if (-not (Test-Path -LiteralPath $windeployqt)) {
    throw "windeployqt.exe not found at $windeployqt (run scripts/install-qt6.ps1 first)"
}
if (-not (Test-Path -LiteralPath $mingwBin)) {
    throw "MinGW bin directory not found at $mingwBin (run scripts/install-qt6.ps1 first)"
}

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

if (-not $SkipServer) {
    Write-Host "==> Building sovereign-server.exe..." -ForegroundColor Cyan
    $serverOut = Join-Path $OutDir "sovereign-server.exe"
    $savedGoos = $env:GOOS
    $savedGoarch = $env:GOARCH
    $savedCgo = $env:CGO_ENABLED
    Push-Location $root
    try {
        $env:GOOS = "windows"
        $env:GOARCH = "amd64"
        $env:CGO_ENABLED = "0"
        & go build "-ldflags=-s -w" -o $serverOut ./cmd/server
        if ($LASTEXITCODE -ne 0) { throw "go build sovereign-server.exe failed" }
    } finally {
        if ($null -eq $savedGoos) { Remove-Item Env:GOOS -ErrorAction SilentlyContinue } else { $env:GOOS = $savedGoos }
        if ($null -eq $savedGoarch) { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue } else { $env:GOARCH = $savedGoarch }
        if ($null -eq $savedCgo) { Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue } else { $env:CGO_ENABLED = $savedCgo }
        Pop-Location
    }
}

$savedPath = $env:PATH
$env:PATH = "$qtBin;$mingwBin;$savedPath"

try {
    Push-Location $clientDir
    try {
        $cmakeQtDir = $QtDir -replace "\\", "/"
        $cmakeGxx = (Join-Path $mingwBin "g++.exe") -replace "\\", "/"
        Write-Host "==> Configuring client-qt (windows-mingw-release)..." -ForegroundColor Cyan
        & cmake --preset windows-mingw-release "-DCMAKE_PREFIX_PATH=$cmakeQtDir" "-DCMAKE_CXX_COMPILER=$cmakeGxx"
        if ($LASTEXITCODE -ne 0) { throw "cmake configure failed" }

        Write-Host "==> Building client-qt (windows-mingw-release)..." -ForegroundColor Cyan
        & cmake --build --preset windows-mingw-release
        if ($LASTEXITCODE -ne 0) { throw "cmake build failed" }

        if (-not $SkipTests) {
            Write-Host "==> Running ctest (windows-mingw-release)..." -ForegroundColor Cyan
            & ctest --preset windows-mingw-release --output-on-failure
            if ($LASTEXITCODE -ne 0) { throw "ctest failed" }
        }
    } finally {
        Pop-Location
    }

    $builtExe = Join-Path $clientDir "build\windows-mingw-release\sovereign-qt.exe"
    if (-not (Test-Path -LiteralPath $builtExe)) {
        throw "built sovereign-qt.exe not found at $builtExe"
    }

    $qtOut = Join-Path $OutDir "sovereign-qt.exe"
    Copy-Item -Force -LiteralPath $builtExe -Destination $qtOut

    Write-Host "==> Deploying Qt runtime via windeployqt..." -ForegroundColor Cyan
    & $windeployqt --release --no-translations --no-opengl-sw $qtOut
    if ($LASTEXITCODE -ne 0) { throw "windeployqt failed" }

    Write-Host "==> Copying MinGW runtime DLLs..." -ForegroundColor Cyan
    $mingwDlls = @(
        "libgcc_s_seh-1.dll",
        "libstdc++-6.dll",
        "libwinpthread-1.dll"
    )
    foreach ($dll in $mingwDlls) {
        $src = Join-Path $mingwBin $dll
        if (-not (Test-Path -LiteralPath $src)) {
            throw "Required MinGW runtime DLL not found: $src"
        }
        Copy-Item -Force -LiteralPath $src -Destination (Join-Path $OutDir $dll)
    }
} finally {
    $env:PATH = $savedPath
}

function Get-PeSubsystem([string]$Path) {
    $bytes = [System.IO.File]::ReadAllBytes($Path)
    if ($bytes.Length -lt 0x40 -or $bytes[0] -ne 0x4D -or $bytes[1] -ne 0x5A) { return -1 }
    $peOffset = [System.BitConverter]::ToInt32($bytes, 0x3C)
    if ($peOffset -lt 0 -or ($peOffset + 0x5E) -ge $bytes.Length) { return -1 }
    if ($bytes[$peOffset] -ne 0x50 -or $bytes[$peOffset + 1] -ne 0x45) { return -1 }
    return [System.BitConverter]::ToUInt16($bytes, $peOffset + 0x5C)
}

$subsystem = Get-PeSubsystem (Resolve-Path -LiteralPath (Join-Path $OutDir "sovereign-qt.exe")).Path
if ($subsystem -ne 2) {
    throw "sovereign-qt.exe is not Windows GUI subsystem (got $subsystem; need 2)."
}

$files = Get-ChildItem -Recurse -File -LiteralPath $OutDir
$totalMB = [math]::Round((($files | Measure-Object -Property Length -Sum).Sum) / 1MB, 2)
$qtSizeMB = [math]::Round((Get-Item -LiteralPath (Join-Path $OutDir "sovereign-qt.exe")).Length / 1MB, 2)
Write-Host "==> Done: $OutDir (sovereign-qt.exe $qtSizeMB MB, $($files.Count) files, $totalMB MB total)" -ForegroundColor Green
