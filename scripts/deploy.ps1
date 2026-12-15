<#
.SYNOPSIS
    Build, deploy and verify a Sovereign server instance.

.DESCRIPTION
    One command that takes the working tree to a running, verified server:

        preflight -> build (frontend bundle + Go binary) -> stop the old
        instance -> start the new one -> health/ready/login smoke -> rollback

    The previous binary is kept as sovereign-server.exe.prev. A new instance
    that does not come up healthy is rolled back to that binary and started
    again, so a bad build never leaves the box down.

    The build itself lives in scripts/build-embedded.ps1 (the canonical
    frontend -> webdist sync). This script only adds the deployment half.

.PARAMETER Config
    Config file to run with (default: config.yaml).

.PARAMETER Port
    Port for the deployment probes. 0 = read server.port from the config, else 8000.

.PARAMETER SkipChecks
    Skip the frontend gates (typecheck/lint/test/check) for a quick redeploy.

.PARAMETER SkipFrontend
    Skip the frontend build entirely (backend-only change).

.PARAMETER NoStart
    Build only: do not touch the running instance.

.PARAMETER NoRollback
    Do not roll back to the previous binary when the new instance fails.

.PARAMETER HealthTimeoutSeconds
    How long to wait for /health, /ready and /login (default 60).

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts/deploy.ps1

.EXAMPLE
    powershell -ExecutionPolicy Bypass -File scripts/deploy.ps1 -SkipChecks -Port 8000
#>
param(
    [string]$Config = "config.yaml",
    [int]$Port = 0,
    [switch]$SkipChecks,
    [switch]$SkipFrontend,
    [switch]$NoStart,
    [switch]$NoRollback,
    [int]$HealthTimeoutSeconds = 60
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot

# Read a scalar only from the top-level server section. Missing tls_enabled
# means enabled, matching config.Load's secure default.
function Get-ServerSetting {
    param([string]$Key, [string]$Default = "")
    $inServer = $false
    foreach ($line in Get-Content -LiteralPath $Config) {
        if ($line -match '^[^\s#][^:]*:') {
            $inServer = $line -match '^server:\s*$'
            continue
        }
        if ($inServer -and $line -match ("^\s*" + [regex]::Escape($Key) + ":\s*([^#]+)")) {
            return $Matches[1].Trim().Trim('"', "'")
        }
    }
    return $Default
}

function Test-DeploymentPort {
    param([int]$Port)
    $client = New-Object System.Net.Sockets.TcpClient
    try {
        $connect = $client.BeginConnect("127.0.0.1", $Port, $null, $null)
        if (-not $connect.AsyncWaitHandle.WaitOne(500)) { return $false }
        $client.EndConnect($connect)
        return $true
    } catch {
        return $false
    } finally {
        $client.Dispose()
    }
}

# Windows PowerShell 5.1 predates -SkipCertificateCheck. Its process-wide
# certificate policy is used only for this loopback probe; PowerShell 6+ uses
# the per-request switch. Every endpoint uses the configured scheme, so a TLS
# deployment is never declared healthy by a plaintext /ready or /login probe.
function Invoke-DeploymentProbe {
    param([string]$Scheme, [int]$Port, [string]$Path)
    $uri = "${Scheme}://127.0.0.1:${Port}${Path}"
    $parameters = @{
        Uri = $uri
        TimeoutSec = 3
        UseBasicParsing = $true
        ErrorAction = "Stop"
    }
    if ($Scheme -eq "https") {
        if ($PSVersionTable.PSVersion.Major -ge 6) {
            $parameters.SkipCertificateCheck = $true
        } else {
            Add-Type @"
using System.Net;
using System.Security.Cryptography.X509Certificates;
public class SovereignDeployCertPolicy : ICertificatePolicy {
    public bool CheckValidationResult(ServicePoint srvPoint, X509Certificate certificate, WebRequest request, int certificateProblem) {
        return true;
    }
}
"@ -ErrorAction SilentlyContinue
            [System.Net.ServicePointManager]::CertificatePolicy = New-Object SovereignDeployCertPolicy
        }
    }
    return Invoke-WebRequest @parameters
}

function Wait-ForDeployment {
    param(
        [System.Diagnostics.Process]$Process,
        [int]$Port,
        [string]$Scheme,
        [int]$TimeoutSeconds = 60
    )
    $script:ProbeError = "no response"
    $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
    while ((Get-Date) -lt $deadline) {
        if ($Process -and $Process.HasExited) {
            $script:ProbeError = "process $($Process.Id) exited"
            return $false
        }
        if (-not (Test-DeploymentPort -Port $Port)) {
            $script:ProbeError = "port $Port is not accepting connections"
            Start-Sleep -Seconds 1
            continue
        }
        try {
            $health = Invoke-DeploymentProbe -Scheme $Scheme -Port $Port -Path "/health"
            $healthBody = $health.Content | ConvertFrom-Json
            if ($health.StatusCode -ne 200 -or $healthBody.status -ne "ok") {
                throw "/health returned a non-ok response"
            }
            $ready = Invoke-DeploymentProbe -Scheme $Scheme -Port $Port -Path "/ready"
            $readyBody = $ready.Content | ConvertFrom-Json
            if ($ready.StatusCode -ne 200 -or $readyBody.status -ne "ok") {
                throw "/ready returned a non-ok response: $($ready.Content)"
            }
            $login = Invoke-DeploymentProbe -Scheme $Scheme -Port $Port -Path "/login"
            if ($login.StatusCode -ne 200 -or $login.Content.Length -le 100 -or $login.Content -notmatch '<html') {
                throw "/login did not serve the console bundle"
            }
            return $true
        } catch {
            $script:ProbeError = $_.Exception.Message
        }
        Start-Sleep -Seconds 1
    }
    return $false
}

Push-Location $root
try {
    function Step($msg) { Write-Host "`n==> $msg" -ForegroundColor Cyan }
    function Ok($msg) { Write-Host "  OK   $msg" -ForegroundColor Green }
    function Warn($msg) { Write-Host "  WARN $msg" -ForegroundColor Yellow }
    function Fail($msg) { Write-Host "  FAIL $msg" -ForegroundColor Red }

    # ---------------------------------------------------------------- 0. preflight
    Step "Preflight"
    foreach ($cmd in @("go", "node", "npm")) {
        if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
            throw "$cmd is not on PATH - install it before deploying"
        }
    }
    if (-not (Test-Path $Config)) {
        throw "config '$Config' not found - run 'bash scripts/setup-dev.sh' or copy config.example.yaml"
    }
    Ok "toolchain and config present"

    # The argument wins, then the environment override, then server.port.
    if ($Port -le 0) {
        if ($env:FORGEC2_PORT) {
            $Port = [int]$env:FORGEC2_PORT
        } else {
            $configuredPort = Get-ServerSetting -Key "port"
            $Port = if ($configuredPort) { [int]$configuredPort } else { 8000 }
        }
    }
    Ok "probe port $Port"
    $probeScheme = if ((Get-ServerSetting -Key "tls_enabled" -Default "true") -eq "false") { "http" } else { "https" }
    $probeBase = "${probeScheme}://127.0.0.1:${Port}"
    Ok "probe scheme $probeScheme"

    # The bind address decides whether the console is reachable from another
    # host. Same-origin access needs no allowlist, so a wildcard bind means
    # any host that can route here can reach the login page - the exposure is
    # worth calling out even though authentication still gates everything.
    $bindHost = if ($env:FORGEC2_HOST) { $env:FORGEC2_HOST } else { Get-ServerSetting -Key "host" -Default "0.0.0.0" }
    if ($bindHost -eq "0.0.0.0" -or $bindHost -eq "::" -or $bindHost -eq "") {
        Warn "the console binds $bindHost - any host that can route to this machine can reach the login page; set server.host: 127.0.0.1 to keep it local"
    }

    # ------------------------------------------------------------------ 1. build
    Step "Build headless teamserver"
    $binary = Join-Path $root "sovereign-server.exe"
    $candidate = Join-Path $root "sovereign-server.new.exe"
    $previous = Join-Path $root "sovereign-server.exe.prev"
    Push-Location $root
    try {
        if (-not $SkipChecks -and -not $SkipFrontend) {
            Push-Location (Join-Path $root "frontend")
            try {
                & npm run check
                if ($LASTEXITCODE -ne 0) { throw "static checks failed" }
            } finally { Pop-Location }
        }
        & go build -o $candidate ./cmd/server
        if ($LASTEXITCODE -ne 0) { throw "go build failed" }
    } finally { Pop-Location }
    Ok "build finished"
    if (-not (Test-Path -LiteralPath $candidate)) {
        throw "build reported success but candidate '$candidate' is missing"
    }

    if ($NoStart) {
        Write-Host "`nBuild only (-NoStart): candidate ready at $candidate; the running instance was not touched." -ForegroundColor DarkGray
        return
    }

    # ------------------------------------------------- 2. keep the last good build
    if (Test-Path -LiteralPath $binary) {
        Copy-Item -LiteralPath $binary -Destination $previous -Force
        Ok "previous binary kept as sovereign-server.exe.prev"
    }

    # ------------------------------------------------------------ 3. stop the old one
    Step "Stop the running instance"
    $running = Get-Process -Name "sovereign-server" -ErrorAction SilentlyContinue
    if ($running) {
        foreach ($proc in $running) {
            Write-Host "  stopping PID $($proc.Id)"
            Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
        }
        # Wait for the port to be released: the new instance cannot bind while
        # the old one still holds it.
        for ($i = 0; $i -lt 20; $i++) {
            Start-Sleep -Milliseconds 500
            $stillUp = Get-Process -Name "sovereign-server" -ErrorAction SilentlyContinue
            if (-not $stillUp) { break }
        }
        if (Get-Process -Name "sovereign-server" -ErrorAction SilentlyContinue) {
            Fail "the old instance is still running - aborting before the port fight"
            exit 1
        }
        Ok "old instance stopped"
    } else {
        Ok "no running instance found"
    }

    # The candidate was completed before the old process stopped. Replace the
    # locked executable only now, while the previous binary is available for
    # rollback.
    if (Test-Path -LiteralPath $binary) {
        Remove-Item -LiteralPath $binary -Force
    }
    Move-Item -LiteralPath $candidate -Destination $binary
    Ok "candidate promoted to sovereign-server.exe"

    # --------------------------------------------------------------- 4. start it up
    Step "Start the new instance"
    if (-not (Test-Path "logs")) { New-Item -ItemType Directory -Path "logs" | Out-Null }
    # The server builds payloads in-process: `go build` needs a writable GOCACHE and
    # os.MkdirTemp a writable TEMP. Under a service-ish account the default cache
    # (%LOCALAPPDATA%\go-build) is not writable, /api/generate/toolchain then answers
    # gocache.writable=false, and every payload request returns 500 while the server
    # looks healthy. Point them inside the repo for the child only (the gates above
    # already ran in the caller's environment).
    $buildRoot = (Get-Location).Path
    $buildTmp = Join-Path $buildRoot 'data\tmp'
    $buildCache = Join-Path $buildRoot 'data\gocache'
    foreach ($dir in @($buildTmp, $buildCache)) {
        if (-not (Test-Path -LiteralPath $dir)) { New-Item -ItemType Directory -Force -Path $dir | Out-Null }
    }
    $savedEnv = @{
        TEMP = $env:TEMP; TMP = $env:TMP; GOCACHE = $env:GOCACHE; GOTMPDIR = $env:GOTMPDIR; GOTOOLCHAIN = $env:GOTOOLCHAIN
    }
    $env:TEMP = $buildTmp
    $env:TMP = $buildTmp
    $env:GOCACHE = $buildCache
    $env:GOTMPDIR = $buildTmp
    # Never pin GOTOOLCHAIN=local here: the `go` on PATH can be an sdk launcher older
    # than go.mod's requirement and must stay free to switch to the pinned toolchain.
    $env:GOTOOLCHAIN = $null
    # Redirect both streams: inherited console handles keep the caller blocked
    # until the child exits.
    $proc = $null
    try {
        $proc = Start-Process -WindowStyle Hidden -FilePath $binary `
            -ArgumentList "-config $Config" -PassThru `
            -RedirectStandardOutput "logs\stdout.log" -RedirectStandardError "logs\stderr.log"
        if (-not $proc -or $proc.HasExited) { throw "process exited during startup" }
        Ok "started (PID $($proc.Id))"
    } catch {
        Fail "the new instance failed to start: $($_.Exception.Message)"
        if (Test-Path "logs/stderr.log") { Get-Content "logs/stderr.log" -Tail 30 }
        if ($NoRollback -or -not (Test-Path $previous)) {
            Fail "no previous binary to roll back to - the box stays down until the build is fixed"
            exit 1
        }
        Step "Rollback"
        Copy-Item -Force $previous $binary
        $rollback = Start-Process -WindowStyle Hidden -FilePath $binary `
            -ArgumentList "-config $Config" -PassThru `
            -RedirectStandardOutput "logs\stdout.log" -RedirectStandardError "logs\stderr.log"
        if (Wait-ForDeployment -Process $rollback -Port $Port -Scheme $probeScheme -TimeoutSeconds $HealthTimeoutSeconds) {
            Ok "rolled back to the previous build (PID $($rollback.Id)) - the console is ready again"
        } else {
            Fail "the rollback did not become ready either ($script:ProbeError) - check logs/sovereign.log"
        }
        exit 1
    } finally {
        # The child read these at spawn; the caller's session keeps its own values.
        foreach ($name in $savedEnv.Keys) {
            Set-Item -Path "Env:$name" -Value $savedEnv[$name]
        }
    }

    # ----------------------------------------------------------------- 5. verify
    Step "Health, readiness and login check"
    $healthy = Wait-ForDeployment -Process $proc -Port $Port -Scheme $probeScheme -TimeoutSeconds $HealthTimeoutSeconds
    if (-not $healthy) {
        Fail "the new instance did not pass health + ready + login within ${HealthTimeoutSeconds}s: $script:ProbeError"
        if (Test-Path "logs/sovereign.log") {
            Write-Host "--- logs/sovereign.log (tail) ---" -ForegroundColor Yellow
            Get-Content "logs/sovereign.log" -Tail 30
        }
        if ($NoRollback) { exit 1 }
        if (-not (Test-Path $previous)) {
            Fail "no previous binary to roll back to - the box stays down until the build is fixed"
            exit 1
        }

        Step "Rollback"
        Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue
        if (-not $proc.WaitForExit(10000)) {
            Fail "the failed new process did not stop; refusing to start a competing rollback"
            exit 1
        }
        Copy-Item -Force $previous $binary
        $rollback = Start-Process -WindowStyle Hidden -FilePath $binary `
            -ArgumentList "-config $Config" -PassThru `
            -RedirectStandardOutput "logs\stdout.log" -RedirectStandardError "logs\stderr.log"
        if (Wait-ForDeployment -Process $rollback -Port $Port -Scheme $probeScheme -TimeoutSeconds $HealthTimeoutSeconds) {
            Ok "rolled back to the previous build (PID $($rollback.Id)) - health, readiness and login are ok"
        } else {
            Fail "the rollback did not become ready either ($script:ProbeError) - check logs/sovereign.log"
        }
        exit 1
    }
    Ok "health ok"
    Ok "ready ok"
    Ok "console bundle served"

    Write-Host "`n==> Deployed (PID $($proc.Id))" -ForegroundColor Green
    Write-Host "    console : $probeBase/  (bound to $bindHost)"
    Write-Host "    health  : $probeBase/health"
    Write-Host "    ready   : $probeBase/ready"
    Write-Host "    logs    : logs/sovereign.log, logs/stdout.log, logs/stderr.log"
}
finally {
    Pop-Location
}
