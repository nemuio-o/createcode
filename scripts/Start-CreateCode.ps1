$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
$server = Join-Path $root 'createcode.exe'
$desktop = Join-Path $root 'createcode-desktop.exe'
if (!(Test-Path -LiteralPath $server)) { throw 'createcode.exe is missing. Extract the complete CreateCode package before starting.' }

Write-Host ''
Write-Host 'CreateCodeをどちらで起動しますか？'
Write-Host '  1) CLI（ターミナル会話）'
Write-Host '  2) Desktop（画面アプリ）'
$choice = Read-Host '1 または 2'

if ($choice -eq '1') {
    $location = Get-Location
    $cliWorkspace = $location.Path
    $resolvedRoot = (Resolve-Path -LiteralPath $root).Path.TrimEnd('\')
    $resolvedWorkspace = $null
    if ($location.Provider.Name -eq 'FileSystem' -and (Test-Path -LiteralPath $cliWorkspace -PathType Container)) {
        $resolvedWorkspace = (Resolve-Path -LiteralPath $cliWorkspace).Path.TrimEnd('\')
    }

    # Explorer launches PowerShell in the package directory. Never make that
    # directory the implicit coding workspace; ask the user to choose one.
    if (!$resolvedWorkspace -or [string]::Equals($resolvedWorkspace, $resolvedRoot, [StringComparison]::OrdinalIgnoreCase)) {
        Add-Type -AssemblyName System.Windows.Forms
        $dialog = [System.Windows.Forms.FolderBrowserDialog]::new()
        $dialog.Description = 'CLIの作業フォルダを選択してください'
        $dialog.UseDescriptionForTitle = $true
        $dialog.ShowNewFolderButton = $false
        try {
            if ($dialog.ShowDialog() -ne [System.Windows.Forms.DialogResult]::OK) {
                throw 'CLIの作業フォルダが選択されませんでした。'
            }
            $cliWorkspace = $dialog.SelectedPath
        } finally { $dialog.Dispose() }
    }

    Write-Host "CLI workspace: $cliWorkspace"
    Push-Location -LiteralPath $cliWorkspace
    try { & $server chat; exit $LASTEXITCODE }
    finally { Pop-Location }
}
if ($choice -ne '2') { throw '1 または 2 を選択してください。' }
if (!(Test-Path -LiteralPath $desktop)) { throw 'createcode-desktop.exe is missing. Extract the complete Desktop ZIP to use Desktop mode.' }

$sid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
$sha = [Security.Cryptography.SHA256]::Create()
try {
    $nameHash = [BitConverter]::ToString($sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($sid))).Replace('-', '').Substring(0, 24).ToLowerInvariant()
} finally { $sha.Dispose() }
$pipeLeaf = "createcode-$nameHash"
$pipePath = "\\.\pipe\$pipeLeaf"
$env:CREATECODE_PIPE = $pipePath
Remove-Item Env:CREATECODE_TOKEN -ErrorAction SilentlyContinue
Remove-Item Env:CREATECODE_SERVE_TOKEN -ErrorAction SilentlyContinue
Remove-Item Env:CREATECODE_URL -ErrorAction SilentlyContinue

function Test-LocalServerPipe([string]$name) {
    $client = $null
    try {
        $client = [IO.Pipes.NamedPipeClientStream]::new('.', $name, [IO.Pipes.PipeDirection]::InOut, [IO.Pipes.PipeOptions]::None)
        $client.Connect(400)
        return $true
    } catch { return $false }
    finally { if ($client) { $client.Dispose() } }
}

$serverProcess = $null
$ownsServer = $false
try {
    if (!(Test-LocalServerPipe $pipeLeaf)) {
        $serverProcess = Start-Process -FilePath $server -ArgumentList @('serve', '--pipe', $pipePath) -PassThru -WindowStyle Hidden -WorkingDirectory $root
        $ownsServer = $true
        $ready = $false
        for ($i = 0; $i -lt 60; $i++) {
            if ($serverProcess.HasExited) { throw "CreateCode server exited with code $($serverProcess.ExitCode)." }
            if (Test-LocalServerPipe $pipeLeaf) { $ready = $true; break }
            Start-Sleep -Milliseconds 500
        }
        if (!$ready) { throw 'CreateCode server did not open its per-user Windows connection within 30 seconds.' }
    }

    $appProcess = Start-Process -FilePath $desktop -PassThru -WorkingDirectory $root
    $appProcess.WaitForExit()
}
finally {
    if ($ownsServer -and $serverProcess -and !$serverProcess.HasExited) { Stop-Process -Id $serverProcess.Id -Force }
    Remove-Item Env:CREATECODE_PIPE -ErrorAction SilentlyContinue
}
