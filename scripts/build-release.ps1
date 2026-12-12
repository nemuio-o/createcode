[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$Version,

    [string]$OutDir = 'dist',

    [switch]$Publish,

    [string]$Notes
)

$ErrorActionPreference = 'Stop'

$repoRoot = Split-Path -Parent $PSScriptRoot
$go = (Get-Command go -ErrorAction Stop).Source

$arguments = @('run', './cmd/release', '-version', $Version, '-out', $OutDir)
if ($Publish) {
    $arguments += '-publish'
}
if ($Notes) {
    $arguments += @('-notes', $Notes)
}

Push-Location -LiteralPath $repoRoot
try {
    & $go @arguments
    if ($LASTEXITCODE -ne 0) {
        throw "go run ./cmd/release exited with code $LASTEXITCODE"
    }
}
finally {
    Pop-Location
}
