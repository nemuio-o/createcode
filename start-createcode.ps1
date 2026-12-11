[CmdletBinding()]
param(
    [switch]$Browser,
    [switch]$NoDesktop,
    [switch]$NoServer,
    [switch]$RefreshKey,
    [switch]$Stop
)

$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$stateDir = Join-Path $env:USERPROFILE '.createcode'
New-Item -ItemType Directory -Force -Path $stateDir | Out-Null
$pidFile = Join-Path $stateDir 'local-stack.json'
$tokenFile = Join-Path $stateDir 'serve-token'
$baseUrl = 'http://127.0.0.1:8090'

if ($Stop) {
    if (Test-Path $pidFile) {
        $state = Get-Content $pidFile -Raw | ConvertFrom-Json
        foreach ($entry in @($state.server, $state.desktop)) {
            if ($entry) {
                Stop-Process -Id $entry -Force -ErrorAction SilentlyContinue
            }
        }
        Remove-Item -Force $pidFile
    }
    Write-Output 'CreateCode local stack stopped.'
    return
}

function Get-ApiKeyFromEnvironment {
    if ($env:CREATECODE_API_KEY) { return $env:CREATECODE_API_KEY }
    $authFile = Join-Path $env:USERPROFILE '.commandcode\auth.json'
    if (Test-Path $authFile) {
        $key = (Get-Content $authFile -Raw | ConvertFrom-Json).apiKey
        if ($key) { return $key }
    }
    return ''
}

function Test-HasStoredCredential([string]$cliExe) {
    $out = & $cliExe auth list 2>&1 | Out-String
    return -not ($out -match 'no stored credentials')
}

function Ensure-ProviderKey([string]$cliExe, [bool]$refresh) {
    if ($env:CREATECODE_API_KEY) {
        & $cliExe auth set --replace $env:CREATECODE_API_KEY | Out-Null
        if ($LASTEXITCODE -eq 0) {
            Write-Output 'provider key saved to ~/.createcode/secrets.json'
        }
        return
    }
    if (-not $refresh -and (Test-HasStoredCredential $cliExe)) { return }
    $key = Get-ApiKeyFromEnvironment
    if (-not $key) {
        throw 'No provider key found. Run once: createcode provider setup'
    }
    & $cliExe auth set --replace $key | Out-Null
    if ($LASTEXITCODE -ne 0) {
        $env:CREATECODE_API_KEY = $key
        return
    }
    Write-Output 'provider key saved once to ~/.createcode/secrets.json'
}

function Test-ServerUp {
    try {
        $r = Invoke-WebRequest -UseBasicParsing -Uri "$baseUrl/health" -TimeoutSec 2
        return $r.StatusCode -eq 200
    } catch {
        return $false
    }
}

function Resolve-Tool([string]$exe, [string]$buildDir, [string]$package, [string]$name) {
    if (Test-Path $exe) { return $exe }
    $target = Join-Path (Join-Path $root $buildDir) ($name + '.exe')
    New-Item -ItemType Directory -Force -Path (Split-Path $target) | Out-Null
    Write-Output "building $name..."
    & go build -C (Join-Path $root $buildDir) -o $target $package
    if ($LASTEXITCODE -ne 0) { throw "go build failed for $name" }
    return $target
}

$serverExe = Resolve-Tool (Join-Path $root '.agent\bin\createcode-server.exe') '.agent\bin' './cmd/createcode-server' 'createcode-server'
$cliExe = Resolve-Tool (Join-Path $root '.agent\bin\createcode.exe') '.agent\bin' './cmd/createcode' 'createcode'

Ensure-ProviderKey $cliExe ([bool]$RefreshKey)

$env:CREATECODE_SERVER_URL = $baseUrl
$env:CREATECODE_URL = $baseUrl

$serverPid = $null
if (-not $NoServer -and -not (Test-ServerUp)) {
    Write-Output "starting server on $baseUrl ..."
    $outLog = Join-Path $stateDir 'local-server.out.log'
    $errLog = Join-Path $stateDir 'local-server.err.log'
    $server = Start-Process -FilePath $serverExe -ArgumentList '--addr', '127.0.0.1:8090' -PassThru -WindowStyle Hidden -RedirectStandardOutput $outLog -RedirectStandardError $errLog
    $serverPid = $server.Id
    $up = $false
    for ($i = 0; $i -lt 60; $i++) {
        if (Test-ServerUp) { $up = $true; break }
        Start-Sleep -Milliseconds 250
    }
    if (-not $up) { throw "server did not answer /health; see $errLog" }
    if (-not (Test-Path $tokenFile)) { throw "server did not create the local token at $tokenFile" }
} elseif (Test-ServerUp) {
    Write-Output "server already running on $baseUrl"
}

$desktopPid = $null
if (-not $NoDesktop) {
    $desktopExe = Join-Path $root 'desktop\createcode-desktop.exe'
    if (-not (Test-Path $desktopExe)) { $desktopExe = Join-Path $root 'desktop\desktop.exe' }
    if (-not (Test-Path $desktopExe)) { throw 'desktop binary not found; build desktop/ first' }
    if ($Browser) {
        $desktop = Start-Process -FilePath $desktopExe -ArgumentList '-browser-dev' -PassThru
        $desktopPid = $desktop.Id
        for ($i = 0; $i -lt 40; $i++) {
            try {
                $ui = Invoke-WebRequest -UseBasicParsing -Uri 'http://127.0.0.1:9147/' -TimeoutSec 2
                if ($ui.StatusCode -eq 200) { break }
            } catch {
                Start-Sleep -Milliseconds 250
            }
        }
        Start-Process 'http://127.0.0.1:9147/'
        Write-Output 'GUI (browser verification): http://127.0.0.1:9147/'
    } else {
        $desktop = Start-Process -FilePath $desktopExe -PassThru
        $desktopPid = $desktop.Id
        Write-Output 'GUI: desktop window launched'
    }
}

@{ server = $serverPid; desktop = $desktopPid } | ConvertTo-Json | Set-Content -Path $pidFile -Encoding utf8

Write-Output ''
Write-Output 'CLI (this session):'
Write-Output "  & '$cliExe' chat"
Write-Output "  & '$cliExe' chat --server $baseUrl"
Write-Output ''
Write-Output 'CLI (new shell, no token needed):'
Write-Output "  `$env:CREATECODE_SERVER_URL='$baseUrl'"
Write-Output "  & '$cliExe' chat --server $baseUrl"
Write-Output ''
Write-Output "Stop with: .\start-createcode.ps1 -Stop"
