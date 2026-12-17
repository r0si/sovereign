# install-qt6.ps1 - detect or install Qt 6.8.3 (win64_mingw + qtwebsockets)
# and tools_mingw1310 into C:\Qt via aqtinstall.
#
#   powershell -ExecutionPolicy Bypass -File scripts\install-qt6.ps1
#
param(
    [string]$QtRoot = "C:\Qt",
    [string]$BaseUrl = ""
)

$ErrorActionPreference = "Stop"

$qtDir = Join-Path $QtRoot "6.8.3\mingw_64"
$qtConfig = Join-Path $qtDir "lib\cmake\Qt6\Qt6Config.cmake"
$qtWebSocketsConfig = Join-Path $qtDir "lib\cmake\Qt6WebSockets\Qt6WebSocketsConfig.cmake"
$windeployqt = Join-Path $qtDir "bin\windeployqt.exe"
$mingwGxx = Join-Path $QtRoot "Tools\mingw1310_64\bin\g++.exe"

$needQt = -not ((Test-Path -LiteralPath $qtConfig) -and (Test-Path -LiteralPath $qtWebSocketsConfig) -and (Test-Path -LiteralPath $windeployqt))
$needMingw = -not (Test-Path -LiteralPath $mingwGxx)

if (-not $needQt -and -not $needMingw) {
    Write-Host "Qt 6.8.3 (mingw_64 + qtwebsockets) and mingw1310_64 already present under $QtRoot."
    exit 0
}

function Invoke-Python {
    param(
        [string]$Exe,
        [string[]]$Arguments,
        [switch]$Quiet
    )
    $prev = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        if ($Quiet) {
            & $Exe @Arguments 1>$null 2>$null
        } else {
            & $Exe @Arguments
        }
        return $LASTEXITCODE
    } finally {
        $ErrorActionPreference = $prev
    }
}

function Find-PythonWithPip {
    $candidates = @()

    foreach ($cmd in (Get-Command python -All -ErrorAction SilentlyContinue)) {
        if ($cmd.Source -and ($cmd.Source -notmatch '\\WindowsApps\\')) {
            $candidates += $cmd.Source
        }
    }

    if (Get-Command py -ErrorAction SilentlyContinue) {
        $prev = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        try {
            $pyExe = (& py -3 -c "import sys; print(sys.executable)" 2>$null) | Select-Object -First 1
            if ($LASTEXITCODE -eq 0 -and $pyExe -and (Test-Path -LiteralPath $pyExe)) {
                $candidates += $pyExe.Trim()
            }
        } finally {
            $ErrorActionPreference = $prev
        }
    }

    $searchGlobs = @(
        (Join-Path $env:LOCALAPPDATA "Programs\Python\Python3*\python.exe"),
        "C:\Python3*\python.exe",
        (Join-Path $env:ProgramFiles "Python3*\python.exe")
    )
    foreach ($glob in $searchGlobs) {
        $found = Get-ChildItem -Path $glob -ErrorAction SilentlyContinue | Sort-Object FullName -Descending
        foreach ($item in $found) {
            $candidates += $item.FullName
        }
    }

    foreach ($exe in ($candidates | Select-Object -Unique)) {
        if (-not (Test-Path -LiteralPath $exe)) { continue }
        $rc = Invoke-Python -Exe $exe -Arguments @("-m", "pip", "--version") -Quiet
        if ($rc -eq 0) {
            return $exe
        }
    }

    throw "No usable Python installation with pip was found. Install Python 3.10+ (not the Windows Store stub) and retry."
}

$python = Find-PythonWithPip
Write-Host "Using Python: $python"

$rc = Invoke-Python -Exe $python -Arguments @("-m", "aqt", "version") -Quiet
if ($rc -ne 0) {
    Write-Host "Installing aqtinstall..."
    $rc = Invoke-Python -Exe $python -Arguments @("-m", "pip", "install", "-q", "aqtinstall")
    if ($rc -ne 0) {
        throw "Failed to install aqtinstall via pip (exit code $rc)."
    }
}

New-Item -ItemType Directory -Force -Path $QtRoot | Out-Null

if ($needQt) {
    Write-Host "Installing Qt 6.8.3 (win64_mingw, module qtwebsockets) into $QtRoot ..."
    $qtArgs = @("-m", "aqt", "install-qt", "windows", "desktop", "6.8.3", "win64_mingw", "-m", "qtwebsockets", "--timeout", "60", "-O", $QtRoot)
    if ($BaseUrl) { $qtArgs += @("-b", $BaseUrl) }
    $rc = Invoke-Python -Exe $python -Arguments $qtArgs
    if ($rc -ne 0) {
        throw "aqt install-qt failed with exit code $rc."
    }
}

if ($needMingw) {
    Write-Host "Installing tools_mingw1310 (qt.tools.win64_mingw1310) into $QtRoot ..."
    $toolArgs = @("-m", "aqt", "install-tool", "windows", "desktop", "tools_mingw1310", "qt.tools.win64_mingw1310", "--timeout", "60", "-O", $QtRoot)
    if ($BaseUrl) { $toolArgs += @("-b", $BaseUrl) }
    $rc = Invoke-Python -Exe $python -Arguments $toolArgs
    if ($rc -ne 0) {
        throw "aqt install-tool failed with exit code $rc."
    }
}

$requiredPaths = @(
    $qtConfig,
    $qtWebSocketsConfig,
    $windeployqt,
    $mingwGxx
)
foreach ($path in $requiredPaths) {
    if (-not (Test-Path -LiteralPath $path)) {
        throw "Verification failed: expected file not found at $path"
    }
    Write-Host "Verified: $path"
}

Write-Host "Qt 6.8.3 toolchain setup complete."
