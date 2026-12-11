[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][ValidatePattern('^v[0-9A-Za-z.+_-]+$')][string]$Version,
    [string]$OutDir = 'dist'
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$outPath = if ([IO.Path]::IsPathRooted($OutDir)) { $OutDir } else { Join-Path $repoRoot $OutDir }
$stage = Join-Path $outPath ('.createcode-desktop-stage-' + [guid]::NewGuid().ToString('N'))
$frontend = Join-Path $repoRoot 'desktop/frontend'
$desktop = Join-Path $repoRoot 'desktop'
$null = New-Item -ItemType Directory -Force -Path $outPath
$null = New-Item -ItemType Directory -Force -Path $stage

Push-Location $frontend
try { npm ci; if ($LASTEXITCODE -ne 0) { throw 'npm ci failed' }; npm run build; if ($LASTEXITCODE -ne 0) { throw 'frontend build failed' } }
finally { Pop-Location }

$env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
Push-Location $repoRoot
try { go build -trimpath -o (Join-Path $stage 'createcode.exe') ./cmd/createcode; if ($LASTEXITCODE -ne 0) { throw 'CLI build failed' } }
finally { Pop-Location }
Push-Location $desktop
try { go build -trimpath -o (Join-Path $stage 'createcode-desktop.exe') .; if ($LASTEXITCODE -ne 0) { throw 'Desktop build failed' } }
finally { Pop-Location }
Copy-Item -LiteralPath (Join-Path $repoRoot 'README.md') -Destination $stage
Copy-Item -LiteralPath (Join-Path $repoRoot 'LICENSE') -Destination $stage
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Start-CreateCode.ps1') -Destination $stage
$zip = Join-Path $outPath "createcode-desktop-$Version-windows-amd64.zip"
if (Test-Path -LiteralPath $zip) { Remove-Item -LiteralPath $zip -Force }
Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip
$hash = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant()
Set-Content -LiteralPath "$zip.sha256" -Value "$hash  $(Split-Path -Leaf $zip)" -NoNewline -Encoding ascii
Write-Output "Desktop zip: $zip"
Write-Output "SHA-256: $hash"
Remove-Item -LiteralPath $stage -Recurse -Force
