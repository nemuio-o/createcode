$ErrorActionPreference = 'Stop'
$scriptPath = Join-Path $PSScriptRoot 'director.ps1'
$tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("createcode-director-test-" + [guid]::NewGuid().ToString('N'))
$utf8 = [System.Text.UTF8Encoding]::new($false)
$priorPath = $env:PATH
$priorApiKey = $env:OPENAI_API_KEY
$priorBaseUrl = $env:OPENAI_BASE_URL
$priorFakeCodexLogin = $env:CREATECODE_FAKE_CODEX_LOGIN
$priorCommandCodeKey = $env:CREATECODE_COMMANDCODE_API_KEY
$fakeCodexBin = Join-Path $tempRoot 'bin'
$fakeCodexShim = Join-Path $fakeCodexBin 'codex.ps1'
New-Item -ItemType Directory -Force (Join-Path $tempRoot 'docs/autonomy') | Out-Null
New-Item -ItemType Directory -Force $fakeCodexBin | Out-Null
$env:PATH = "$fakeCodexBin;$priorPath"
$fakeCodexShimSource = @'
if ($env:CREATECODE_FAKE_CODEX_LOGIN -eq 'timeout') { Start-Sleep -Seconds 10 }
if ($env:CREATECODE_FAKE_CODEX_LOGIN -eq 'no') { 'Not logged in'; exit 1 }
if ($env:CREATECODE_FAKE_CODEX_LOGIN -eq 'api-key') { 'Logged in using API key'; exit 0 }
'Logged in using ChatGPT'
'@
[System.IO.File]::WriteAllText($fakeCodexShim, $fakeCodexShimSource, $utf8)

function Assert($Condition, $Message) { if (-not $Condition) { throw $Message } }

$diagnosticSource = Get-Content (Join-Path $PSScriptRoot 'codex-cycle.ps1') -Raw
$diagnosticAst = [System.Management.Automation.Language.Parser]::ParseInput($diagnosticSource, [ref]$null, [ref]$null)
$diagnosticFunction = $diagnosticAst.Find({ param($node) $node -is [System.Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Get-RoleDiagnostics' }, $true)
. ([scriptblock]::Create($diagnosticFunction.Extent.Text))
$privateEvents = @('{"type":"thread.started","thread_id":"PRIVATE_MARKER"}')
$privateEvents += @(1..20 | ForEach-Object { '{"type":"item.completed","item":{"text":"PRIVATE_MARKER"}}' })
$privateEvents += @('PRIVATE_MARKER malformed', '{"type":"error","message":"stream disconnected Bearer PRIVATE_MARKER"}', '{"type":"turn.failed","error":{"message":"PRIVATE_MARKER"}}')
$safeDiagnostics = Get-RoleDiagnostics @{ exitCode = 1; stdout = ($privateEvents -join "`n"); stderr = 'PRIVATE_MARKER' }
Assert ($safeDiagnostics.parsedEvents -eq 23 -and $safeDiagnostics.invalidEventLines -eq 1 -and $safeDiagnostics.omittedEvents -eq 7 -and $safeDiagnostics.events.Count -eq 16) 'Failure event bounds or counts changed'
Assert ($safeDiagnostics.events[-2].reason -eq 'transport' -and $safeDiagnostics.events[-1].reason -eq 'redacted_unknown') 'Structured failure reasons were lost'
Assert (($safeDiagnostics | ConvertTo-Json -Depth 10) -notmatch 'PRIVATE_MARKER|Bearer') 'Private event content leaked'
$emptyDiagnostics = Get-RoleDiagnostics @{ exitCode = 1; stdout = ''; stderr = '' }
Assert ($emptyDiagnostics.events.Count -eq 0 -and $null -eq $emptyDiagnostics.stderrReason) 'Empty failure diagnostics changed'
function Get-TestJsonHash($Value) {
  $json = $Value | ConvertTo-Json -Compress -Depth 30
  $bytes = [System.Text.Encoding]::UTF8.GetBytes($json)
  return [BitConverter]::ToString([System.Security.Cryptography.SHA256]::HashData($bytes)).Replace('-', '').ToLowerInvariant()
}
function Invoke-Director($Arguments, $ExpectFailure = $false, $Root = $tempRoot) {
  $output = & pwsh -NoProfile -File $scriptPath @Arguments -Root $Root 2>&1
  if ($LASTEXITCODE -ne 0 -and -not $ExpectFailure) { throw "Director failed for $($Arguments -join ' '): $($output -join "`n")" }
  if ($LASTEXITCODE -eq 0 -and $ExpectFailure) { throw "Director unexpectedly accepted an invalid transition: $($Arguments -join ' ')" }
  return $output
}

try {
  $concurrentRoot = Join-Path $tempRoot 'concurrent'
  New-Item -ItemType Directory -Force (Join-Path $concurrentRoot 'docs/autonomy') | Out-Null
  $concurrentFixture = @{
    schemaVersion = 1; status = 'ready'; startedAtUtc = $null; deadlineUtc = $null
    limits = @{ maxRuntimeMinutes = 90; maxCycleStarts = 2; maxTokens = 120000; maxTaskTokens = 25000; strictTokenEnforcementAvailable = $false }
    cycleStarts = 0; cyclesCompleted = 0; currentCycle = $null; completedTaskIds = @()
    interruptedCycles = @(); nextTask = 'test'; stopReason = $null; lastEventId = 0
    usagePreflight = @{ status = 'account_managed'; remainingPercent = $null; checkedAtUtc = [DateTime]::UtcNow.ToString('o'); source = 'isolated test fixture' }
  }
  [System.IO.File]::WriteAllText((Join-Path $concurrentRoot 'docs/autonomy/STATE.json'), ($concurrentFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $concurrentRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $pwshPath = (Get-Command pwsh).Source
  $processes = @()
  foreach ($rootArgument in @($concurrentRoot, (Join-Path $concurrentRoot '.'))) {
    $stdoutPath = Join-Path $tempRoot ([guid]::NewGuid().ToString('N') + '.out')
    $stderrPath = Join-Path $tempRoot ([guid]::NewGuid().ToString('N') + '.err')
    $startInfo = [System.Diagnostics.ProcessStartInfo]::new($pwshPath)
    $startInfo.UseShellExecute = $false
    $startInfo.RedirectStandardOutput = $true
    $startInfo.RedirectStandardError = $true
    foreach ($argument in @('-NoProfile','-File',$scriptPath,'-Action','start','-TaskId',([guid]::NewGuid().ToString('N')),'-Task','concurrent start','-Root',$rootArgument)) { $startInfo.ArgumentList.Add($argument) }
    $process = [System.Diagnostics.Process]::Start($startInfo)
    $processes += [pscustomobject]@{ process = $process; stdoutPath = $stdoutPath; stderrPath = $stderrPath }
  }
  foreach ($item in $processes) {
    $stdout = $item.process.StandardOutput.ReadToEnd()
    $stderr = $item.process.StandardError.ReadToEnd()
    $item.process.WaitForExit()
    [System.IO.File]::WriteAllText($item.stdoutPath, $stdout, $utf8)
    [System.IO.File]::WriteAllText($item.stderrPath, $stderr, $utf8)
  }
  $concurrentExitCodes = @($processes | ForEach-Object { $_.process.ExitCode })
  if ((@($concurrentExitCodes | Where-Object { $_ -eq 0 }).Count) -ne 1) {
    $processDetails = $processes | ForEach-Object { "exit=$($_.process.ExitCode) stdout=$([System.IO.File]::ReadAllText($_.stdoutPath)) stderr=$([System.IO.File]::ReadAllText($_.stderrPath))" }
    throw "Expected exactly one concurrent start to succeed; $($processDetails -join ' || ')"
  }
  Assert ((@($concurrentExitCodes | Where-Object { $_ -ne 0 }).Count) -eq 1) 'The competing concurrent start was not rejected'
  $concurrentState = Get-Content (Join-Path $concurrentRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($concurrentState.cycleStarts -eq 1 -and $null -ne $concurrentState.currentCycle) 'Concurrent start corrupted the active cycle state'
  Assert ($concurrentState.usagePreflight.status -eq 'account_managed' -and $null -eq $concurrentState.usagePreflight.remainingPercent) 'ChatGPT plan usage was misrepresented as a measured percentage'
  $forgedUsageOutput = & pwsh -NoProfile -File $scriptPath -Action start -TaskId forged-usage -Task 'caller supplied quota' -UsageStatus available -RemainingPercent 90 -UsageSource 'forged' -UsageObservedAtUtc ([DateTime]::UtcNow.ToString('o')) -Root $concurrentRoot 2>&1
  Assert ($LASTEXITCODE -ne 0) 'Director accepted a caller-supplied usage snapshot'

  $legacyUsageRoot = Join-Path $tempRoot 'legacy-usage-schema'
  New-Item -ItemType Directory -Force (Join-Path $legacyUsageRoot 'docs/autonomy') | Out-Null
  $legacyUsageFixture = $concurrentFixture | ConvertTo-Json -Depth 10 | ConvertFrom-Json -DateKind String
  $legacyUsageFixture.PSObject.Properties.Remove('usagePreflight')
  $legacyUsageFixture | Add-Member -NotePropertyName usage -NotePropertyValue @{ inputTokens = $null; accountRateLimitSnapshot = @{ primaryUsedPercent = 30; observedAtUtc = 'historical' } }
  [System.IO.File]::WriteAllText((Join-Path $legacyUsageRoot 'docs/autonomy/STATE.json'), ($legacyUsageFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $legacyUsageRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $legacyUsageOutput = & pwsh -NoProfile -File $scriptPath -Action usage-check -Root $legacyUsageRoot 2>&1
  Assert ($LASTEXITCODE -eq 0) "Usage preflight did not migrate the older state shape: $($legacyUsageOutput -join "`n")"
  $legacyUsageAfter = Get-Content (Join-Path $legacyUsageRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($legacyUsageAfter.usagePreflight.status -eq 'account_managed' -and $null -eq $legacyUsageAfter.usagePreflight.remainingPercent) 'Old-schema state did not record usage without inventing a quota value'
  Assert ($legacyUsageAfter.usage.accountRateLimitSnapshot.primaryUsedPercent -eq 30 -and $legacyUsageAfter.usage.accountRateLimitSnapshot.observedAtUtc -eq 'historical') 'Usage preflight overwrote the legacy account snapshot'

  $lockedRoot = Join-Path $tempRoot 'locked'
  New-Item -ItemType Directory -Force (Join-Path $lockedRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $lockedRoot 'docs/autonomy/STATE.json'), ($concurrentFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $lockedRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $normalizedLockedRoot = [System.IO.Path]::GetFullPath($lockedRoot).ToUpperInvariant()
  $repoKey = [BitConverter]::ToString([System.Security.Cryptography.SHA256]::HashData([System.Text.Encoding]::UTF8.GetBytes($normalizedLockedRoot))).Replace('-', '').ToLowerInvariant()
  $heldLock = [System.IO.File]::Open((Join-Path $env:TEMP "createcode-director-$repoKey.lock"), [System.IO.FileMode]::OpenOrCreate, [System.IO.FileAccess]::ReadWrite, [System.IO.FileShare]::None)
  try {
    $lockOutput = & pwsh -NoProfile -File $scriptPath -Action start -TaskId 'must-see-lock' -Task 'lock assertion' -Root (Join-Path $lockedRoot '.') 2>&1
    Assert ($LASTEXITCODE -ne 0) 'A second process entered while the shared lock was explicitly held'
  } finally { $heldLock.Dispose() }
  $lockedState = Get-Content (Join-Path $lockedRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($lockedState.cycleStarts -eq 0 -and $null -eq $lockedState.currentCycle) 'Rejected locked start changed state'

  $stopWaitRoot = Join-Path $tempRoot 'stop-before-wait'
  New-Item -ItemType Directory -Force (Join-Path $stopWaitRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $stopWaitRoot 'docs/autonomy/STATE.json'), ($concurrentFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $stopWaitRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  Invoke-Director @('-Action','stop','-Reason','user stop wins over usage wait') $false $stopWaitRoot | Out-Null
  Invoke-Director @('-Action','wait','-WaitStatus','waiting_usage','-Reason','usage was unavailable') $true $stopWaitRoot | Out-Null
  $stopWaitState = Get-Content (Join-Path $stopWaitRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($stopWaitState.status -eq 'stopped') 'An automatic wait transition overwrote an explicit stop'

  $loginTimeoutRoot = Join-Path $tempRoot 'login-timeout'
  New-Item -ItemType Directory -Force (Join-Path $loginTimeoutRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $loginTimeoutRoot 'docs/autonomy/STATE.json'), ($concurrentFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $loginTimeoutRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_LOGIN = 'timeout'
  $usageInfo = [System.Diagnostics.ProcessStartInfo]::new($pwshPath)
  $usageInfo.UseShellExecute = $false; $usageInfo.RedirectStandardOutput = $true; $usageInfo.RedirectStandardError = $true
  foreach ($argument in @('-NoProfile','-File',$scriptPath,'-Action','usage-check','-Root',$loginTimeoutRoot)) { $usageInfo.ArgumentList.Add($argument) }
  $usageProcess = [System.Diagnostics.Process]::Start($usageInfo)
  $usageOutputTask = $usageProcess.StandardOutput.ReadToEndAsync()
  $usageErrorTask = $usageProcess.StandardError.ReadToEndAsync()
  Start-Sleep -Milliseconds 100
  $stopTimer = [System.Diagnostics.Stopwatch]::StartNew()
  Invoke-Director @('-Action','stop','-Reason','login check must not block stop') $false $loginTimeoutRoot | Out-Null
  $stopTimer.Stop()
  Assert ($stopTimer.Elapsed.TotalSeconds -lt 3) 'A stalled Codex login check held the Director state lock and blocked stop'
  Assert ($usageProcess.WaitForExit(7000)) 'A stalled Codex login check exceeded its timeout'
  $usageTimedOutState = Get-Content (Join-Path $loginTimeoutRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($usageTimedOutState.status -eq 'stopped' -and $usageTimedOutState.usagePreflight.status -eq 'unknown') 'A timed-out login check changed stop state or was accepted as available'
  $env:CREATECODE_FAKE_CODEX_LOGIN = $null

  $env:CREATECODE_FAKE_CODEX_LOGIN = 'api-key'
  $apiLoginOutput = & pwsh -NoProfile -File $scriptPath -Action usage-check -Root $loginTimeoutRoot 2>&1
  Assert ($LASTEXITCODE -eq 0) 'API-key-only login classification check failed'
  $apiLoginState = ($apiLoginOutput -join "`n") | ConvertFrom-Json -DateKind String
  Assert ($apiLoginState.usagePreflight.status -eq 'unknown' -and $null -eq $apiLoginState.usagePreflight.remainingPercent) 'API-key CLI authentication was accepted as ChatGPT plan usage'
  $env:CREATECODE_FAKE_CODEX_LOGIN = $null
  $env:OPENAI_BASE_URL = 'https://api.example.invalid/v1'
  $apiEndpointOutput = & pwsh -NoProfile -File $scriptPath -Action usage-check -Root $loginTimeoutRoot 2>&1
  Assert ($LASTEXITCODE -eq 0) 'Custom API endpoint rejection check failed'
  $apiEndpointState = ($apiEndpointOutput -join "`n") | ConvertFrom-Json -DateKind String
  Assert ($apiEndpointState.usagePreflight.status -eq 'unknown' -and $null -eq $apiEndpointState.usagePreflight.remainingPercent) 'A custom API endpoint was accepted as ChatGPT plan usage'
  $env:OPENAI_BASE_URL = $priorBaseUrl

  $recoveryRoot = Join-Path $tempRoot 'journal-recovery'
  New-Item -ItemType Directory -Force (Join-Path $recoveryRoot 'docs/autonomy') | Out-Null
  $recoveryState = $concurrentFixture | ConvertTo-Json -Depth 10 | ConvertFrom-Json -DateKind String
  [System.IO.File]::WriteAllText((Join-Path $recoveryRoot 'docs/autonomy/STATE.json'), ($recoveryState | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $recoveryRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $baseRecoveryState = $recoveryState | ConvertTo-Json -Depth 10 | ConvertFrom-Json -DateKind String
  $recoveryEvent = [ordered]@{ id = 1; atUtc = [DateTime]::UtcNow.ToString('o'); type = 'cycle_started'; cycleStarts = 1; taskId = 'recovered-start'; detail = 'simulated interrupted journal commit' }
  $recoveryState.cycleStarts = 1
  $recoveryState.status = 'running'
  $recoveryState.currentCycle = [ordered]@{ taskId = 'recovered-start'; task = 'journal recovery test'; startedAtUtc = [DateTime]::UtcNow.ToString('o') }
  $recoveryState.lastEventId = 1
  $recoveryState | Add-Member -NotePropertyName updatedAtUtc -NotePropertyValue ([DateTime]::UtcNow.ToString('o'))
  $recoveryTransaction = [ordered]@{
    schemaVersion = 1; baseLastEventId = 0; baseState = $baseRecoveryState; baseStateHash = Get-TestJsonHash $baseRecoveryState
    state = $recoveryState; targetStateHash = Get-TestJsonHash $recoveryState
    events = @($recoveryEvent); targetEvents = @($recoveryEvent)
  }
  [System.IO.File]::WriteAllText((Join-Path $recoveryRoot 'docs/autonomy/STATE.transaction.json'), ($recoveryTransaction | ConvertTo-Json -Depth 20), $utf8)
  $recoveryOutput = & pwsh -NoProfile -File $scriptPath -Action status -Root $recoveryRoot 2>&1
  Assert ($LASTEXITCODE -eq 0) "Pending journal recovery failed: $($recoveryOutput -join "`n")"
  $recoveredState = Get-Content (Join-Path $recoveryRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  $recoveredEvents = @(Get-Content (Join-Path $recoveryRoot 'docs/autonomy/EVENTS.jsonl') | ForEach-Object { $_ | ConvertFrom-Json })
  Assert ($recoveredState.currentCycle.taskId -eq 'recovered-start' -and $recoveredEvents.Count -eq 1) 'Pending transaction was not recovered atomically on process restart'
  Assert (-not (Test-Path (Join-Path $recoveryRoot 'docs/autonomy/STATE.transaction.json'))) 'Recovered transaction journal was not cleared'
  [System.IO.File]::WriteAllText((Join-Path $recoveryRoot 'docs/autonomy/STATE.transaction.json'), ($recoveryTransaction | ConvertTo-Json -Depth 20), $utf8)
  $replayedOutput = & pwsh -NoProfile -File $scriptPath -Action status -Root $recoveryRoot 2>&1
  Assert ($LASTEXITCODE -eq 0) "Already-applied transaction replay failed: $($replayedOutput -join "`n")"
  Assert (-not (Test-Path (Join-Path $recoveryRoot 'docs/autonomy/STATE.transaction.json'))) 'Already-applied transaction journal was not cleared after replay'

  $invalidJournalRoot = Join-Path $tempRoot 'invalid-journal'
  New-Item -ItemType Directory -Force (Join-Path $invalidJournalRoot 'docs/autonomy') | Out-Null
  $invalidBase = $concurrentFixture | ConvertTo-Json -Depth 10 | ConvertFrom-Json -DateKind String
  [System.IO.File]::WriteAllText((Join-Path $invalidJournalRoot 'docs/autonomy/STATE.json'), ($invalidBase | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $invalidJournalRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $invalidTarget = $invalidBase | ConvertTo-Json -Depth 10 | ConvertFrom-Json -DateKind String
  $invalidTarget.cycleStarts = 1; $invalidTarget.status = 'running'; $invalidTarget.lastEventId = 1
  $invalidEvent = [ordered]@{ id = 2; atUtc = [DateTime]::UtcNow.ToString('o'); type = 'cycle_started'; cycleStarts = 1; taskId = 'invalid-journal'; detail = 'must be rejected' }
  $invalidJournal = [ordered]@{
    schemaVersion = 1; baseLastEventId = 0; baseState = $invalidBase; baseStateHash = Get-TestJsonHash $invalidBase
    state = $invalidTarget; targetStateHash = Get-TestJsonHash $invalidTarget
    events = @($invalidEvent); targetEvents = @($invalidEvent)
  }
  [System.IO.File]::WriteAllText((Join-Path $invalidJournalRoot 'docs/autonomy/STATE.transaction.json'), ($invalidJournal | ConvertTo-Json -Depth 20), $utf8)
  $invalidOutput = & pwsh -NoProfile -File $scriptPath -Action status -Root $invalidJournalRoot 2>&1
  Assert ($LASTEXITCODE -ne 0) 'Invalid transaction event sequence was accepted'
  $invalidAfter = Get-Content (Join-Path $invalidJournalRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($invalidAfter.cycleStarts -eq 0 -and (Test-Path (Join-Path $invalidJournalRoot 'docs/autonomy/STATE.transaction.json'))) 'Invalid journal changed state or was silently cleared'

  $corruptRoot = Join-Path $tempRoot 'corrupt-log'
  New-Item -ItemType Directory -Force (Join-Path $corruptRoot 'docs/autonomy') | Out-Null
  $corruptFixture = @{
    schemaVersion = 1; status = 'ready'; startedAtUtc = $null; deadlineUtc = $null
    limits = @{ maxRuntimeMinutes = 90; maxCycleStarts = 2; maxTokens = 120000; maxTaskTokens = 25000; strictTokenEnforcementAvailable = $false }
    cycleStarts = 0; cyclesCompleted = 0; currentCycle = $null; completedTaskIds = @()
    interruptedCycles = @(); nextTask = 'test'; stopReason = $null; lastEventId = 0
    usagePreflight = @{ status = 'account_managed'; remainingPercent = $null; checkedAtUtc = [DateTime]::UtcNow.ToString('o'); source = 'isolated test fixture' }
  }
  [System.IO.File]::WriteAllText((Join-Path $corruptRoot 'docs/autonomy/STATE.json'), ($corruptFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $corruptRoot 'docs/autonomy/EVENTS.jsonl'), '{"id":2}' + "`n", $utf8)
  $corruptOutput = & pwsh -NoProfile -File $scriptPath -Action start -TaskId 'must-not-start' -Task 'corrupt event log' -Root $corruptRoot 2>&1
  Assert ($LASTEXITCODE -ne 0) 'Corrupt event log was accepted'
  $corruptAfter = Get-Content (Join-Path $corruptRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($corruptAfter.cycleStarts -eq 0 -and $null -eq $corruptAfter.currentCycle) 'Corrupt event log changed state before rejecting the transition'

  $fixture = @{
    schemaVersion = 1; status = 'ready'; startedAtUtc = $null; deadlineUtc = $null
    limits = @{ maxRuntimeMinutes = 90; maxCycleStarts = 2; maxTokens = 120000; maxTaskTokens = 25000; strictTokenEnforcementAvailable = $false }
    cycleStarts = 0; cyclesCompleted = 0; currentCycle = $null; completedTaskIds = @()
    interruptedCycles = @(); nextTask = 'test'; stopReason = $null; lastEventId = 0
    usagePreflight = @{ status = 'account_managed'; remainingPercent = $null; checkedAtUtc = [DateTime]::UtcNow.ToString('o'); source = 'isolated test fixture' }
  }
  [System.IO.File]::WriteAllText((Join-Path $tempRoot 'docs/autonomy/STATE.json'), ($fixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $tempRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)

  Invoke-Director @('-Action','start','-TaskId','cycle-a','-Task','audit A') | Out-Null
  Invoke-Director @('-Action','start','-TaskId','duplicate','-Task','must not overlap') $true | Out-Null
  $state = Get-Content (Join-Path $tempRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($state.cycleStarts -eq 1 -and $state.currentCycle.taskId -eq 'cycle-a') 'Concurrent start changed active state'
  Invoke-Director @('-Action','finish','-TaskId','cycle-a','-Outcome','cycle one persisted') | Out-Null
  $state = Get-Content (Join-Path $tempRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($state.status -eq 'ready' -and $null -eq $state.deadlineUtc) 'The legacy runtime deadline was not retired'

  Invoke-Director @('-Action','start','-TaskId','cycle-b','-Task','independent follow-up') | Out-Null
  Invoke-Director @('-Action','finish','-TaskId','cycle-b','-Outcome','cycle two persisted') | Out-Null
  Invoke-Director @('-Action','start','-TaskId','cycle-c','-Task','continue beyond retired cap') | Out-Null
  Invoke-Director @('-Action','finish','-TaskId','cycle-c','-Outcome','third cycle persisted') | Out-Null
  $state = Get-Content (Join-Path $tempRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($state.cycleStarts -eq 3 -and $state.cyclesCompleted -eq 3 -and $state.status -eq 'ready') 'Retired cycle cap still stopped continuation'
  Assert ($null -eq $state.deadlineUtc) 'The retired runtime deadline was still enforced'
  Assert (@($state.completedTaskIds).Count -eq 3) 'Completed tasks were not persisted'
  $eventRecords = @(Get-Content (Join-Path $tempRoot 'docs/autonomy/EVENTS.jsonl') | ForEach-Object { $_ | ConvertFrom-Json })
  Assert ($eventRecords.Count -ge 9) 'Event log did not persist transitions'
  $eventIds = @($eventRecords | ForEach-Object { [int]$_.id })
  Assert (($eventIds | Select-Object -Unique).Count -eq $eventIds.Count) 'Event IDs were duplicated across process transitions'

  $staleFinishRoot = Join-Path $tempRoot 'stale-finish-owner'
  New-Item -ItemType Directory -Force (Join-Path $staleFinishRoot 'docs/autonomy') | Out-Null
  $staleFinishFixture = $fixture.Clone()
  $staleFinishFixture.status = 'running'; $staleFinishFixture.cycleStarts = 1
  $staleFinishFixture.currentCycle = @{ taskId = 'stale-finish'; task = 'reject stale finish'; runnerProcessId = 2147483647; runnerStartedAtUtc = [DateTime]::UtcNow.AddHours(-1).ToString('o') }
  $staleFinishFixture.activeRunner = @{ processId = 2147483647; startedAtUtc = [DateTime]::UtcNow.AddHours(-1).ToString('o') }
  [System.IO.File]::WriteAllText((Join-Path $staleFinishRoot 'docs/autonomy/STATE.json'), ($staleFinishFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $staleFinishRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  Invoke-Director @('-Action','finish','-TaskId','stale-finish','-Outcome','must be rejected') $true $staleFinishRoot | Out-Null
  $staleFinishState = Get-Content (Join-Path $staleFinishRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($staleFinishState.cyclesCompleted -eq 0 -and $staleFinishState.currentCycle.taskId -eq 'stale-finish') 'A stale runner finished an active cycle'


  $state.status = 'ready'; $state.cycleStarts = 0; $state.cyclesCompleted = 0; $state.currentCycle = $null; $state.completedTaskIds = @(); $state.interruptedCycles = @(); $state.startedAtUtc = $null; $state.deadlineUtc = $null; $state.stopReason = $null
  [System.IO.File]::WriteAllText((Join-Path $tempRoot 'docs/autonomy/STATE.json'), ($state | ConvertTo-Json -Depth 10), $utf8)
  Invoke-Director @('-Action','start','-TaskId','interrupted','-Task','crash-window task') | Out-Null
  Invoke-Director @('-Action','resume') | Out-Null
  $state = Get-Content (Join-Path $tempRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($state.cycleStarts -eq 1 -and $null -eq $state.currentCycle -and @($state.interruptedCycles).Count -eq 1) 'Interrupted cycle was not checkpointed safely'
  Invoke-Director @('-Action','start','-TaskId','after-restart','-Task','new selection after restart') | Out-Null
  Invoke-Director @('-Action','finish','-TaskId','after-restart','-Outcome','resumed in new process without replay') | Out-Null
  $state = Get-Content (Join-Path $tempRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($state.cycleStarts -eq 2 -and @($state.completedTaskIds).Count -eq 1 -and $state.completedTaskIds[0] -eq 'after-restart') 'Restart transition replayed an interrupted task or lost state'

  $stopRoot = Join-Path $tempRoot 'stop-active-cycle'
  New-Item -ItemType Directory -Force (Join-Path $stopRoot 'docs/autonomy') | Out-Null
  $stopFixture = $fixture.Clone()
  $stopFixture.status = 'running'; $stopFixture.cycleStarts = 1; $stopFixture.currentCycle = @{ taskId = 'stop-active'; task = 'stop an active role' }
  [System.IO.File]::WriteAllText((Join-Path $stopRoot 'docs/autonomy/STATE.json'), ($stopFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $stopRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  Invoke-Director @('-Action','stop','-Reason','test cancellation') $false $stopRoot | Out-Null
  $stopState = Get-Content (Join-Path $stopRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert (@($stopState.interruptedCycles | Where-Object { $_.taskId -eq 'stop-active' }).Count -eq 1) 'Stopping an active cycle did not durably mark its task interrupted'
  Assert ($null -eq $stopState.currentCycle -and $stopState.status -eq 'stopped') 'Stopping an active cycle left a replayable task active'
  Invoke-Director @('-Action','resume') $false $stopRoot | Out-Null
  Invoke-Director @('-Action','start','-TaskId','stop-active','-Task','must not replay') $true $stopRoot | Out-Null

  $pendingStopRoot = Join-Path $tempRoot 'pending-stop-barrier'
  New-Item -ItemType Directory -Force (Join-Path $pendingStopRoot 'docs/autonomy') | Out-Null
  $pendingStopFixture = $fixture.Clone()
  $testRunner = Get-Process -Id $PID
  $pendingStopFixture.status = 'stopping'; $pendingStopFixture.cycleStarts = 1
  $pendingStopFixture.currentCycle = @{ taskId = 'pending-stop'; task = 'stop barrier'; runnerProcessId = $PID; runnerStartedAtUtc = $testRunner.StartTime.ToUniversalTime().ToString('o'); stopRequested = $true }
  $pendingStopFixture.activeRunner = @{ processId = $PID; startedAtUtc = $testRunner.StartTime.ToUniversalTime().ToString('o') }
  [System.IO.File]::WriteAllText((Join-Path $pendingStopRoot 'docs/autonomy/STATE.json'), ($pendingStopFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $pendingStopRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  Invoke-Director @('-Action','finish','-TaskId','pending-stop','-Outcome','must not override stop') $true $pendingStopRoot | Out-Null
  Invoke-Director @('-Action','resume') $true $pendingStopRoot | Out-Null

  $orphanedStopRoot = Join-Path $tempRoot 'orphaned-stop-recovery'
  New-Item -ItemType Directory -Force (Join-Path $orphanedStopRoot 'docs/autonomy') | Out-Null
  $orphanedStopFixture = $fixture.Clone()
  $orphanedStopFixture.status = 'stopping'; $orphanedStopFixture.cycleStarts = 1
  $orphanedStopFixture.currentCycle = @{ taskId = 'orphaned-stop'; task = 'recover after runner exit'; runnerProcessId = 2147483647; runnerStartedAtUtc = [DateTime]::UtcNow.AddHours(-1).ToString('o'); stopRequested = $true }
  $orphanedStopFixture.activeRunner = @{ processId = 2147483647; startedAtUtc = [DateTime]::UtcNow.AddHours(-1).ToString('o') }
  [System.IO.File]::WriteAllText((Join-Path $orphanedStopRoot 'docs/autonomy/STATE.json'), ($orphanedStopFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $orphanedStopRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  Invoke-Director @('-Action','resume') $false $orphanedStopRoot | Out-Null
  $orphanedStopState = Get-Content (Join-Path $orphanedStopRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($orphanedStopState.status -eq 'ready' -and $null -eq $orphanedStopState.currentCycle -and @($orphanedStopState.interruptedCycles | Where-Object { $_.taskId -eq 'orphaned-stop' }).Count -eq 1) 'A dead runner left a pending stop permanently unrecoverable or replayable'
  Assert ($null -eq $orphanedStopState.activeRunner) 'Resuming after a dead runner retained a stale activeRunner identity'

  $legacyRoot = Join-Path $tempRoot 'legacy-stop'
  New-Item -ItemType Directory -Force (Join-Path $legacyRoot 'docs/autonomy') | Out-Null
  $legacyFixture = @{
    schemaVersion = 1; status = 'stopped'; startedAtUtc = [DateTime]::UtcNow.AddHours(-3).ToString('o'); deadlineUtc = [DateTime]::UtcNow.AddHours(-2).ToString('o')
    limits = @{ maxRuntimeMinutes = 90; maxCycleStarts = 2; maxTokens = 120000; maxTaskTokens = 25000; strictTokenEnforcementAvailable = $false }
    cycleStarts = 2; cyclesCompleted = 2; currentCycle = $null; completedTaskIds = @('legacy-1','legacy-2')
    interruptedCycles = @(); nextTask = $null; stopReason = 'cycle-start limit reached'; lastEventId = 0
    usagePreflight = @{ status = 'account_managed'; remainingPercent = $null; checkedAtUtc = [DateTime]::UtcNow.ToString('o'); source = 'isolated test fixture' }
  }
  [System.IO.File]::WriteAllText((Join-Path $legacyRoot 'docs/autonomy/STATE.json'), ($legacyFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $legacyRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  Invoke-Director @('-Action','resume') $false $legacyRoot | Out-Null
  $legacyState = Get-Content (Join-Path $legacyRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($legacyState.status -eq 'ready' -and $null -eq $legacyState.stopReason) 'Legacy stopped run did not resume'
  Assert ($legacyState.cycleStarts -eq 2 -and $legacyState.cyclesCompleted -eq 2) 'Resume lost prior cycle counters'
  Assert ($null -eq $legacyState.limits.maxCycleStarts -and $null -eq $legacyState.limits.maxRuntimeMinutes) 'Legacy fixed limits were not retired'
  Assert (@($legacyState.retiredLimitProfiles).Count -eq 1 -and @($legacyState.resumeHistory).Count -eq 1) 'Resume did not preserve the prior limit profile and stop cause'
  Invoke-Director @('-Action','start','-TaskId','after-legacy-cap','-Task','continue after retired cycle and runtime limits') $false $legacyRoot | Out-Null
  Invoke-Director @('-Action','finish','-TaskId','after-legacy-cap','-Outcome','legacy cap no longer blocks progress') $false $legacyRoot | Out-Null
  $legacyState = Get-Content (Join-Path $legacyRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($legacyState.cycleStarts -eq 3 -and $legacyState.status -eq 'ready') 'Legacy cycle or runtime cap still blocked progress after resume'

  $cycleRoot = Join-Path $tempRoot 'codex-cycle'
  $cycleReportRoot = Join-Path $tempRoot 'codex-cycle-reports'
  New-Item -ItemType Directory -Force (Join-Path $cycleRoot 'docs/autonomy') | Out-Null
  $largeEvidence = 'historical evidence marker ' * 1200
  [System.IO.File]::WriteAllText((Join-Path $cycleRoot 'docs/autonomy/ROADMAP.md'), $largeEvidence, $utf8)
  [System.IO.File]::WriteAllText((Join-Path $cycleRoot 'docs/autonomy/SURFACE_AUDIT.md'), $largeEvidence, $utf8)
  $cycleFixture = @{
    schemaVersion = 1; status = 'ready'; startedAtUtc = $null; deadlineUtc = $null; limits = @{ maxRuntimeMinutes = $null; maxCycleStarts = $null; maxTokens = $null; maxTaskTokens = $null; strictTokenEnforcementAvailable = $false }
    cycleStarts = 0; cyclesCompleted = 0; currentCycle = $null; completedTaskIds = @(); interruptedCycles = @(); nextTask = 'test'; stopReason = $null; lastEventId = 0
    usagePreflight = @{ status = 'account_managed'; remainingPercent = $null; checkedAtUtc = [DateTime]::UtcNow.ToString('o'); source = 'isolated test fixture' }
  }
  $cycleFixture.status = 'waiting_auth'; $cycleFixture.stopReason = 'test starting from authentication wait'
  [System.IO.File]::WriteAllText((Join-Path $cycleRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $cycleRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $fakeCodexPath = Join-Path $tempRoot 'fake-codex.ps1'
  $fakeCodexLog = Join-Path $tempRoot 'fake-codex-log.jsonl'
  $fakeCodexSource = @'
$ErrorActionPreference = 'Stop'
$hadApprovalBypass = $args[0] -eq '--dangerously-bypass-approvals-and-sandbox'
if ($hadApprovalBypass) { $args = @($args | Select-Object -Skip 1) }
if ($env:CREATECODE_FAKE_CODEX_ALL_LOG) { [System.IO.File]::AppendAllText($env:CREATECODE_FAKE_CODEX_ALL_LOG, ($args -join ' ') + "`n") }
if ($args -contains 'sandbox') {
  if (@($args | Where-Object { $_ -eq 'windows.sandbox="unelevated"' }).Count -eq 0 -or @($args | Where-Object { $_ -eq ':workspace' }).Count -eq 0) { throw 'Windows sandbox preflight did not use the workspace profile' }
  if ($env:CREATECODE_FAKE_CODEX_SANDBOX -eq 'no') { [Console]::Error.WriteLine('mock Windows sandbox unavailable'); exit 1 }
  'SANDBOX_OK'; exit 0
}
if ($args[0] -eq 'login') {
  if ($env:CREATECODE_FAKE_CODEX_AUTH -eq 'no') { 'Not logged in'; exit 1 }
  if ($env:CREATECODE_FAKE_CODEX_AUTH -eq 'api-key') { 'Logged in using API key'; exit 0 }
  'Logged in using ChatGPT'; exit 0
}
if ($args[0] -ne 'exec') { throw "Unexpected fake command: $($args -join ' ')" }
# Decode the raw wire bytes strictly; StreamReader BOM detection would hide a BOM.
$wire = [System.IO.MemoryStream]::new()
[Console]::OpenStandardInput().CopyTo($wire)
$prompt = [System.Text.UTF8Encoding]::new($false, $true).GetString($wire.ToArray())
if ($prompt.StartsWith([string][char]0xFEFF, [System.StringComparison]::Ordinal)) { throw 'Unexpected stdin BOM' }
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)
$sandbox = $args[([Array]::IndexOf($args, '--sandbox') + 1)]
$outputIndex = [Array]::IndexOf($args, '-o') + 1
$schemaIndex = [Array]::IndexOf($args, '--output-schema')
$role = if ($sandbox -eq 'workspace-write') { 'developer' } elseif ($schemaIndex -ge 0 -and $args[$schemaIndex + 1] -like '*review.schema.json') { 'reviewer' } elseif ($schemaIndex -ge 0) { 'director' } else { 'reviewer' }
if ($role -eq 'developer' -and $env:CREATECODE_FAKE_CODEX_BLOCK -eq 'yes') {
  $blockedProcess = Get-Process -Id $PID
  [System.IO.File]::WriteAllText($env:CREATECODE_FAKE_CODEX_BLOCK_MARKER, (@{ processId = $PID; startedAtUtc = $blockedProcess.StartTime.ToUniversalTime().ToString('o') } | ConvertTo-Json -Compress))
  while ($true) { Start-Sleep -Milliseconds 25 }
}
$priorCalls = if (Test-Path $env:CREATECODE_FAKE_CODEX_LOG) { @(Get-Content $env:CREATECODE_FAKE_CODEX_LOG | ForEach-Object { $_ | ConvertFrom-Json }) } else { @() }
$priorRoleCalls = @($priorCalls | Where-Object { $_.role -eq $role }).Count
if ($role -eq 'developer') { $message = 'Developer summary: isolated tests passed. 日本語「確認」—完了…' }
elseif ($role -eq 'reviewer') {
  [string[]]$verdicts = @('approved')
  if ($env:CREATECODE_FAKE_CODEX_REVIEW) { $verdicts = [string[]]($env:CREATECODE_FAKE_CODEX_REVIEW -split ',') }
  $verdict = $verdicts[[Math]::Min($priorRoleCalls, $verdicts.Count - 1)]
  [string[]]$findings = @()
  if ($verdict -eq 'changes_requested') { $findings = @('Test finding: preserve safety') }
  $message = @{ verdict = $verdict; findings = $findings; summary = "Reviewer summary: $verdict." } | ConvertTo-Json -Compress
  if ($env:CREATECODE_FAKE_CODEX_REVIEW_FORMAT -eq 'missing-findings') { $message = @{ verdict = $verdict; summary = "Reviewer summary: $verdict." } | ConvertTo-Json -Compress }
  if ($env:CREATECODE_FAKE_CODEX_REVIEW_FORMAT -eq 'wrong-findings-type') { $message = @{ verdict = $verdict; findings = 'not-an-array'; summary = "Reviewer summary: $verdict." } | ConvertTo-Json -Compress }
  if ($env:CREATECODE_FAKE_CODEX_REVIEW_FORMAT -eq 'wrong-verdict-type') { $message = @{ verdict = @('approved'); findings = @(); summary = 'Reviewer summary: approved.' } | ConvertTo-Json -Compress }
}
else {
  [string[]]$decisions = @('accept_continue','accept_continue','accept_stop')
  if ($env:CREATECODE_FAKE_CODEX_DECISIONS) { $decisions = [string[]]($env:CREATECODE_FAKE_CODEX_DECISIONS -split ',') }
  $decision = $decisions[[Math]::Min($priorRoleCalls, $decisions.Count - 1)]
  $nextTaskId = if ($decision -eq 'accept_continue') { 'auto-' + ($priorRoleCalls + 2) } else { '' }
  $nextTask = if ($decision -eq 'accept_continue') { 'run bounded mock cycle ' + ($priorRoleCalls + 2) } else { '' }
  $message = @{ decision = $decision; reason = 'mock Director decision'; taskId = $nextTaskId; task = $nextTask } | ConvertTo-Json -Compress
  if ($env:CREATECODE_FAKE_CODEX_DECISION_FORMAT -eq 'wrong-reason-type') { $message = @{ decision = $decision; reason = 4; taskId = $nextTaskId; task = $nextTask } | ConvertTo-Json -Compress }
  if ($env:CREATECODE_FAKE_CODEX_DECISION_FORMAT -eq 'wrong-decision-type') { $message = @{ decision = @('accept_stop'); reason = 'mock Director decision'; taskId = ''; task = '' } | ConvertTo-Json -Compress }
}
$commandCodeConfig = @($args | Where-Object { $_ -match '^model_provider=|^model_providers\.commandcode\.' }).Count -gt 0
$selectedModelIndex = [Array]::IndexOf($args, '-m') + 1
$selectedModel = if ($selectedModelIndex -gt 0 -and $selectedModelIndex -lt $args.Count) { $args[$selectedModelIndex] } else { $null }
$commandCodeResponsesApi = @($args | Where-Object { $_ -eq 'model_providers.commandcode.wire_api="responses"' }).Count -gt 0
$windowsSandbox = @($args | Where-Object { $_ -eq 'windows.sandbox="unelevated"' }).Count -gt 0
$approvalNever = @($args | Where-Object { $_ -eq 'approval_policy="never"' }).Count -gt 0
$approvalBypass = $hadApprovalBypass
$effortArg = @($args | Where-Object { $_ -like 'model_reasoning_effort=*' }) | Select-Object -First 1
$modelReasoningEffort = if ($effortArg) { ([string]$effortArg) -replace '^model_reasoning_effort="?', '' -replace '"$', '' } else { '' }
[System.IO.File]::AppendAllText($env:CREATECODE_FAKE_CODEX_LOG, (@{ role = $role; modelReasoningEffort = $modelReasoningEffort; outputPath = $args[$outputIndex]; sandbox = $sandbox; command = $args[0]; prompt = $prompt; promptLength = $prompt.Length; commandCodeKeyPresent = -not [string]::IsNullOrWhiteSpace($env:CREATECODE_COMMANDCODE_API_KEY); commandCodeConfig = $commandCodeConfig; commandCodeResponsesApi = $commandCodeResponsesApi; selectedModel = $selectedModel; windowsSandbox = $windowsSandbox; approvalNever = $approvalNever; approvalBypass = $approvalBypass; developerGotReviewFeedback = ($role -eq 'developer' -and $prompt -match 'Test finding: preserve safety'); directorSawReview = ($role -eq 'director' -and $prompt -match 'Independent Reviewer result:') } | ConvertTo-Json -Compress) + "`n")
if ($role -eq 'director' -and $env:CREATECODE_FAKE_CODEX_DIRECTOR_FAIL -eq 'yes') { [Console]::Error.WriteLine('mock Director transport failure'); exit 23 }
if ($env:CREATECODE_FAKE_CODEX_RATE -eq $role) {
  1..6 | ForEach-Object { '{"type":"item.completed","item":{"text":"PRIVATE_MARKER"}}' }
  '{"type":"turn.failed","error":{"message":"rate limit exceeded PRIVATE_MARKER"}}'
  [Console]::Error.WriteLine('rate limit exceeded'); exit 1
}
[System.IO.File]::WriteAllText($args[$outputIndex], $message, [System.Text.UTF8Encoding]::new($false))
[Console]::Error.WriteLine('診断「確認」—完了…')
'{"type":"turn.completed"}'
'@
  [System.IO.File]::WriteAllText($fakeCodexPath, $fakeCodexSource, $utf8)
  $env:CREATECODE_FAKE_CODEX_LOG = $fakeCodexLog
  $env:CREATECODE_FAKE_CODEX_AUTH = 'yes'
  $env:CREATECODE_FAKE_CODEX_DECISIONS = $null
  $linkedRoot = Join-Path $tempRoot 'codex-cycle-linked-worktree'
  $linkedMetadata = Join-Path $tempRoot 'codex-cycle-linked-metadata'
  New-Item -ItemType Directory -Force $linkedRoot | Out-Null
  & git init $linkedMetadata | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'Could not create isolated Git metadata fixture' }
  $linkedGitDirectory = Join-Path $linkedMetadata '.git'
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot '.git'), ("gitdir: $linkedGitDirectory`n"), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'README.md'), 'baseline content', $utf8)
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'unrelated.txt'), 'unrelated baseline', $utf8)
  New-Item -ItemType Directory -Force (Join-Path $linkedRoot 'config') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'config/settings.json'), '{}', $utf8)
  New-Item -ItemType Directory -Force (Join-Path $linkedRoot 'docs/archive.v1') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'docs/archive.v1/unreferenced.md'), 'directory baseline', $utf8)
  & git -C $linkedRoot config user.name 'isolated test'
  & git -C $linkedRoot config user.email 'isolated@example.invalid'
  & git -C $linkedRoot add README.md unrelated.txt
  & git -C $linkedRoot add config/settings.json
  & git -C $linkedRoot add docs/archive.v1/unreferenced.md
  & git -C $linkedRoot commit -m baseline | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'Could not create isolated Git baseline commit' }
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'README.md'), 'referenced staged content', $utf8)
  & git -C $linkedRoot add README.md
  if ($LASTEXITCODE -ne 0) { throw 'Could not stage isolated referenced change' }
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'README.md'), 'current content', $utf8)
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'docs/archive.v1/unreferenced.md'), 'UNREFERENCED_DIRECTORY_PATCH', $utf8)
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'config/settings.json'), '{"setting":"REFERENCED_JSON_CHANGE"}', $utf8)
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'unrelated.txt'), ('UNRELATED_PATCH_MARKER' * 10000), $utf8)
  # Exercise snapshot fallback and its unchanged guard directly, using only this disposable repository.
  $snapshotFunction = $diagnosticAst.Find({ param($node) $node -is [System.Management.Automation.Language.FunctionDefinitionAst] -and $node.Name -eq 'Get-GitReviewContext' }, $true)
  & {
    $Root = $linkedRoot
    . ([scriptblock]::Create($snapshotFunction.Extent.Text))
    $guardRejected = $false
    try { Get-GitReviewContext -IncludeDiff -TaskText 'no file references' | Out-Null }
    catch { if ($_.Exception.Message -notmatch 'exceeded the safe prompt limit') { throw }; $guardRejected = $true }
    Assert $guardRejected 'No-path fallback bypassed the snapshot size guard'
    foreach ($unsafePath in @('../README.md', '/README.md', 'C:/README.md', 'docs/../../README.md', ':(glob)/*.md')) {
      $unsafeRejected = $false
      try { Get-GitReviewContext -IncludeDiff -TaskText $unsafePath | Out-Null }
      catch { if ($_.Exception.Message -notmatch 'exceeded the safe prompt limit') { throw }; $unsafeRejected = $true }
      Assert $unsafeRejected "Unsafe task reference narrowed patch capture: $unsafePath"
    }
    [System.IO.File]::WriteAllText((Join-Path $Root 'unrelated.txt'), 'UNRELATED_PATCH_MARKER small fallback', $utf8)
    $fallback = Get-GitReviewContext -IncludeDiff
    Assert ($fallback -match 'UNRELATED_PATCH_MARKER small fallback' -and $fallback -match 'current content') 'No-path fallback lost repository patches'
    [System.IO.File]::WriteAllText((Join-Path $Root 'unrelated.txt'), ('UNRELATED_PATCH_MARKER' * 10000), $utf8)
  }
  New-Item -ItemType Directory -Force (Join-Path $linkedRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'docs/review-task.md'), 'task-specific untracked evidence', $utf8)
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'docs/evidence.txt'), 'REFERENCED_TXT_EVIDENCE', $utf8)
  New-Item -ItemType Directory -Force (Join-Path $linkedRoot 'linked-evidence') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'linked-evidence/secret.md'), 'OUTSIDE_LINK_SECRET', $utf8)
  [System.IO.File]::WriteAllText((Join-Path $linkedRoot 'private.env'), 'UNRELATED_PRIVATE_MARKER=do-not-forward', $utf8)
  & {
    $Root = $linkedRoot
    . ([scriptblock]::Create($snapshotFunction.Extent.Text))
    foreach ($references in @('config', 'docs', 'review `config`', 'review docs', 'config/', 'docs/', 'docs/archive.v1', 'docs/archive.v1/', 'docs/autonomy', 'docs/autonomy/', 'scripts/autonomy', 'scripts/autonomy/', 'config README.md docs/review-task.md', 'docs/archive.v1 README.md docs/review-task.md', 'docs/autonomy/ README.md docs/review-task.md')) {
      $directorySnapshot = Get-GitReviewContext -IncludeDiff -TaskText $references
      Assert ($directorySnapshot.Length -lt 20000 -and $directorySnapshot -notmatch 'UNREFERENCED_DIRECTORY_PATCH|REFERENCED_JSON_CHANGE|UNRELATED_PATCH_MARKER|diff --git a/docs/archive.v1/') 'Directory reference included unreferenced descendant patches or triggered full fallback'
      Assert ($directorySnapshot -match 'M docs/archive.v1/unreferenced.md') 'Directory exclusion lost full status metadata'
      Assert ($directorySnapshot -match 'Patch contents are limited to task and Developer-summary file references') 'Directory reference enabled full-diff fallback'
      if ($references -match 'README.md') {
        Assert ($directorySnapshot -match 'current content' -and $directorySnapshot -match 'task-specific untracked evidence') 'Directory filtering lost referenced file patches or evidence'
      }
    }
    foreach ($references in @('config/settings.json', 'docs/evidence.txt', 'config/settings.json docs/evidence.txt README.md')) {
      $extensionSnapshot = Get-GitReviewContext -IncludeDiff -TaskText $references
      Assert ($extensionSnapshot.Length -lt 20000 -and $extensionSnapshot -notmatch 'UNRELATED_PATCH_MARKER') "Extension reference failed to bound snapshot: $references"
      if ($references -match 'settings.json') { Assert ($extensionSnapshot -match 'REFERENCED_JSON_CHANGE') 'Referenced JSON patch omitted' }
      if ($references -match 'evidence.txt') { Assert ($extensionSnapshot -match 'REFERENCED_TXT_EVIDENCE') 'Referenced text evidence omitted' }
    }
    # Simulate link metadata without requiring Windows symbolic-link privileges.
    function Get-Item {
      param($LiteralPath)
      $result = Microsoft.PowerShell.Management\Get-Item -LiteralPath $LiteralPath
      if ($LiteralPath -eq (Join-Path $Root 'docs/evidence.txt')) {
        return [pscustomobject]@{ Attributes = [System.IO.FileAttributes]::ReparsePoint; FullName = $LiteralPath }
      }
      if ($LiteralPath -eq (Join-Path $Root 'linked-evidence/secret.md')) {
        return [pscustomobject]@{ Attributes = [System.IO.FileAttributes]::Normal; FullName = $LiteralPath; Parent = [pscustomobject]@{ Attributes = [System.IO.FileAttributes]::ReparsePoint; FullName = (Join-Path $Root 'linked-evidence') } }
      }
      return $result
    }
    try {
      $linkSnapshot = Get-GitReviewContext -IncludeDiff -TaskText 'README.md linked-evidence/secret.md'
      Assert ($linkSnapshot -notmatch 'OUTSIDE_LINK_SECRET') 'Referenced directory link disclosed outside evidence'
      $fileLinkSnapshot = Get-GitReviewContext -IncludeDiff -TaskText 'docs/evidence.txt'
      Assert ($fileLinkSnapshot -notmatch 'REFERENCED_TXT_EVIDENCE') 'Referenced file reparse point content was read'
    } finally { Remove-Item Function:Get-Item }
    $scoped = Get-GitReviewContext -IncludeDiff -TaskText "Task: docs/review-task.md`nDeveloper summary: README.md"
    Assert ($scoped.Length -lt 20000 -and $scoped -match 'M unrelated\.txt' -and $scoped -match 'referenced staged content' -and $scoped -match 'current content' -and $scoped -match 'task-specific untracked evidence' -and $scoped -notmatch 'UNRELATED_PATCH_MARKER|diff --git a/unrelated\.txt') 'Combined task and Developer references did not scope staged, unstaged and untracked contents'
    [System.IO.File]::WriteAllText((Join-Path $Root 'docs/review-task.md'), ('x' * 50001), $utf8)
    $untrackedRejected = $false
    try { Get-GitReviewContext -IncludeDiff -TaskText 'docs/review-task.md' | Out-Null }
    catch { if ($_.Exception.Message -notmatch 'Referenced untracked review file exceeds') { throw }; $untrackedRejected = $true }
    Assert $untrackedRejected 'Referenced untracked file size guard changed'
    [System.IO.File]::WriteAllText((Join-Path $Root 'docs/review-task.md'), 'task-specific untracked evidence', $utf8)
  }
  $linkedLog = Join-Path $tempRoot 'linked-worktree-codex-log.jsonl'
  $env:CREATECODE_FAKE_CODEX_LOG = $linkedLog
  $env:CREATECODE_FAKE_CODEX_DECISIONS = 'accept_stop'
  $linkedMetadataOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'linked-worktree-snapshot' -Task 'review README.md and docs/review-task.md' -Root $linkedRoot -CodexPath $fakeCodexPath -ReportRoot (Join-Path $tempRoot 'codex-cycle-linked-reports') 2>&1
  Assert ($LASTEXITCODE -eq 0) "Linked worktree metadata fixture failed: $($linkedMetadataOutput -join "`n")"
  $linkedCalls = @(Get-Content -LiteralPath $linkedLog | ForEach-Object { $_ | ConvertFrom-Json })
  $reviewerSnapshot = [string](@($linkedCalls | Where-Object { $_.role -eq 'reviewer' })[0].prompt)
  $directorSnapshot = [string](@($linkedCalls | Where-Object { $_.role -eq 'director' })[0].prompt)
  Assert ($linkedCalls.Count -eq 3 -and $reviewerSnapshot -match 'M README\.md' -and $reviewerSnapshot -match 'diff --git a/README\.md b/README\.md' -and $directorSnapshot -match 'M README\.md') 'Roles did not receive host-captured Git status and diffs for a linked worktree'
  Assert ($reviewerSnapshot -match 'docs/review-task\.md' -and $reviewerSnapshot -match 'task-specific untracked evidence' -and $reviewerSnapshot -notmatch 'UNRELATED_PRIVATE_MARKER|do-not-forward') 'Reviewer snapshot did not include only task-referenced untracked evidence'
  Assert ($reviewerSnapshot.Length -lt 20000 -and $reviewerSnapshot -match 'current content' -and $reviewerSnapshot -match 'M unrelated\.txt' -and $reviewerSnapshot -notmatch 'UNRELATED_PATCH_MARKER|diff --git a/unrelated\.txt') 'Reviewer patch scope overflowed or included unrelated patch contents'
  $effortRoot = Join-Path $tempRoot 'codex-cycle-effort'
  $effortLog = Join-Path $tempRoot 'effort-codex-log.jsonl'
  $effortReports = Join-Path $tempRoot 'codex-cycle-effort-reports'
  New-Item -ItemType Directory -Force (Join-Path $effortRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $effortRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $effortRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $effortAllCallsLog = Join-Path $tempRoot 'effort-codex-all-calls.log'
  $env:CREATECODE_FAKE_CODEX_LOG = $effortLog
  $env:CREATECODE_FAKE_CODEX_ALL_LOG = $effortAllCallsLog
  $env:CREATECODE_FAKE_CODEX_DECISIONS = 'accept_stop'
  $effortOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'effort-contract' -Task 'verify reasoning effort propagation' -Root $effortRoot -CodexPath $fakeCodexPath -ReportRoot $effortReports -ReasoningEffort 'xhigh' 2>&1
  $effortExit = $LASTEXITCODE
  $effortAllCalls = @(if (Test-Path -LiteralPath $effortAllCallsLog) { Get-Content -LiteralPath $effortAllCallsLog })
  $env:CREATECODE_FAKE_CODEX_ALL_LOG = $null
  Assert ($effortExit -eq 0) "Effort contract run failed: $($effortOutput -join "`n")"
  Assert (@($effortAllCalls | Where-Object { $_ -match '^login(\s|$)' }).Count -ge 1 -and @($effortAllCalls | Where-Object { $_ -match '(^|\s)windows\.sandbox="unelevated"' }).Count -ge 1) 'Effort run did not exercise the auth and Windows sandbox preflight calls'
  Assert (@($effortAllCalls | Where-Object { $_ -match 'model_reasoning_effort' -and $_ -notmatch '^exec(\s|$)' }).Count -eq 0) 'Reasoning effort leaked into a non-exec Codex call'
  $effortCalls = @(Get-Content -LiteralPath $effortLog | ForEach-Object { $_ | ConvertFrom-Json })
  Assert ($effortCalls.Count -ge 1 -and @($effortCalls | Where-Object { $_.modelReasoningEffort -ne 'xhigh' }).Count -eq 0) 'Reasoning effort was not passed to every Codex exec call'
  $effortReportPath = (Get-ChildItem -LiteralPath $effortReports -Filter 'effort-contract-*.json' | Sort-Object LastWriteTime | Select-Object -Last 1).FullName
  $effortReport = Get-Content -LiteralPath $effortReportPath -Raw | ConvertFrom-Json
  Assert ($effortReport.reasoningEffort -eq 'xhigh') 'Report did not record the requested reasoning effort'
  $badEffortOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'effort-invalid' -Task 'reject unknown effort' -Root $effortRoot -CodexPath $fakeCodexPath -ReportRoot $effortReports -ReasoningEffort 'bogus' 2>&1
  Assert ($LASTEXITCODE -ne 0 -and ($badEffortOutput -join "`n") -match 'minimal') 'Unknown reasoning effort was not rejected at parameter binding'
  $env:CREATECODE_FAKE_CODEX_LOG = $fakeCodexLog
  $env:CREATECODE_FAKE_CODEX_DECISIONS = $null
  $sandboxFailureRoot = Join-Path $tempRoot 'codex-cycle-sandbox-failure'
  $sandboxFailureReports = Join-Path $tempRoot 'codex-cycle-sandbox-failure-reports'
  New-Item -ItemType Directory -Force (Join-Path $sandboxFailureRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $sandboxFailureRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $sandboxFailureRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_SANDBOX = 'no'
  $sandboxFailureOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'sandbox-unavailable' -Task 'stop before usage when Windows sandbox is not available' -Root $sandboxFailureRoot -CodexPath $fakeCodexPath -ReportRoot $sandboxFailureReports 2>&1
  $sandboxFailureExit = $LASTEXITCODE
  $env:CREATECODE_FAKE_CODEX_SANDBOX = $null
  $sandboxFailureReport = Get-ChildItem -LiteralPath $sandboxFailureReports -Filter '*.json' | Select-Object -First 1 | ForEach-Object { Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json }
  $sandboxFailureState = Get-Content -LiteralPath (Join-Path $sandboxFailureRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json
  Assert ($sandboxFailureExit -eq 11 -and $sandboxFailureReport.status -eq 'sandbox_unavailable' -and $sandboxFailureReport.sandboxPreflight.result -eq 'unavailable') "Unavailable sandbox did not stop cleanly before inference: $($sandboxFailureOutput -join "`n")"
  Assert ($sandboxFailureState.cycleStarts -eq 0 -and $null -eq $sandboxFailureState.currentCycle -and $sandboxFailureState.status -eq 'waiting_auth') 'Unavailable sandbox changed Director state or started a cycle'

  $stopProcessRoot = Join-Path $tempRoot 'codex-cycle-stop-process'
  $stopProcessReports = Join-Path $tempRoot 'codex-cycle-stop-process-reports'
  $stopMarker = Join-Path $tempRoot 'codex-cycle-stop-role-started'
  New-Item -ItemType Directory -Force (Join-Path $stopProcessRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $stopProcessRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $stopProcessRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_BLOCK = 'yes'
  $env:CREATECODE_FAKE_CODEX_BLOCK_MARKER = $stopMarker
  $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot 'stop-process-codex-log.jsonl'
  $cycleScriptPath = Join-Path $PSScriptRoot 'codex-cycle.ps1'
  $stopProcessInfo = [System.Diagnostics.ProcessStartInfo]::new((Get-Command pwsh).Source)
  $stopProcessInfo.UseShellExecute = $false
  $stopProcessInfo.RedirectStandardOutput = $true
  $stopProcessInfo.RedirectStandardError = $true
  foreach ($argument in @('-NoProfile','-File',$cycleScriptPath,'-TaskId','stop-process','-Task','cancel the active Developer','-Root',$stopProcessRoot,'-CodexPath',$fakeCodexPath,'-ReportRoot',$cycleReportRoot)) { $stopProcessInfo.ArgumentList.Add($argument) }
  $cycleProcess = [System.Diagnostics.Process]::Start($stopProcessInfo)
  $cycleStdoutTask = $cycleProcess.StandardOutput.ReadToEndAsync()
  $cycleStderrTask = $cycleProcess.StandardError.ReadToEndAsync()
  $startedDeadline = [DateTime]::UtcNow.AddSeconds(15)
  while (-not (Test-Path -LiteralPath $stopMarker) -and [DateTime]::UtcNow -lt $startedDeadline) { Start-Sleep -Milliseconds 25 }
  if (-not (Test-Path -LiteralPath $stopMarker)) { throw "The blocking fake Developer did not start within the test deadline; exited=$($cycleProcess.HasExited) stdout=$($cycleStdoutTask.GetAwaiter().GetResult()) stderr=$($cycleStderrTask.GetAwaiter().GetResult())" }
  Invoke-Director @('-Action','stop','-Reason','test active-role cancellation') $false $stopProcessRoot | Out-Null
  $pendingStopState = Get-Content (Join-Path $stopProcessRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($pendingStopState.status -eq 'stopping' -and $pendingStopState.currentCycle.stopRequested) 'Stop did not preserve the active runner cancellation barrier'
  Invoke-Director @('-Action','finish','-TaskId','stop-process','-Outcome','must not override stop') $true $stopProcessRoot | Out-Null
  Assert ($cycleProcess.WaitForExit(15000)) 'Director stop did not terminate the active role process'
  $cycleStdout = $cycleStdoutTask.GetAwaiter().GetResult()
  $cycleStderr = $cycleStderrTask.GetAwaiter().GetResult()
  $env:CREATECODE_FAKE_CODEX_BLOCK = $null
  $env:CREATECODE_FAKE_CODEX_BLOCK_MARKER = $null
  $stopProcessState = Get-Content (Join-Path $stopProcessRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($cycleProcess.ExitCode -eq 0) "Cancelled cycle did not exit cleanly: $cycleStdout $cycleStderr"
  Assert ($stopProcessState.status -eq 'stopped' -and $null -eq $stopProcessState.currentCycle) 'Cancelled cycle did not acknowledge the stop and clear its active state'
  Assert (@($stopProcessState.interruptedCycles | Where-Object { $_.taskId -eq 'stop-process' }).Count -eq 1) 'Cancelled task was not recorded as interrupted'
  $fakeChildIdentity = Get-Content -LiteralPath $stopMarker -Raw | ConvertFrom-Json
  $fakeChildStillAlive = $false
  try {
    $fakeChild = Get-Process -Id ([int]$fakeChildIdentity.processId) -ErrorAction Stop
    $fakeChildStillAlive = [Math]::Abs(($fakeChild.StartTime.ToUniversalTime() - [DateTime]::Parse([string]$fakeChildIdentity.startedAtUtc).ToUniversalTime()).TotalSeconds) -lt 2
  } catch { $fakeChildStillAlive = $false }
  Assert (-not $fakeChildStillAlive) 'Stop returned while the fake Codex child process was still alive'
  $stopRoleCalls = if (Test-Path -LiteralPath $env:CREATECODE_FAKE_CODEX_LOG) { @(Get-Content -LiteralPath $env:CREATECODE_FAKE_CODEX_LOG | ForEach-Object { $_ | ConvertFrom-Json }) } else { @() }
  Assert (@($stopRoleCalls | Where-Object { $_.role -eq 'reviewer' -or $_.role -eq 'director' }).Count -eq 0) 'A role after the cancelled Developer was started'
  Invoke-Director @('-Action','resume') $false $stopProcessRoot | Out-Null
  $stopReplay = & pwsh -NoProfile -File $cycleScriptPath -TaskId 'stop-process' -Task 'must not replay cancelled task' -Root $stopProcessRoot -CodexPath $fakeCodexPath -ReportRoot $cycleReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 8) 'A stopped and resumed task ID was allowed to replay'
  $env:CREATECODE_FAKE_CODEX_LOG = $fakeCodexLog
  $env:CREATECODE_FAKE_CODEX_RATE = $null
  $cycleOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'mock-cycle' -Task '日本語のタスク「確認」—引用符“保持”…' -Root $cycleRoot -CodexPath $fakeCodexPath -ReportRoot $cycleReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 0) "Mock Codex cycle failed: $($cycleOutput -join "`n")"
  $cycleReport = Get-ChildItem -LiteralPath $cycleReportRoot -Filter '*.json' | Select-Object -First 1 | ForEach-Object { Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json }
  Assert ($cycleReport.status -eq 'stopped' -and @($cycleReport.cycles).Count -eq 3 -and $cycleReport.developer.exitCode -eq 0 -and $cycleReport.reviewer.exitCode -eq 0) 'Mock Director loop did not persist three successful task cycles and a stop decision'
  Assert ($cycleReport.developer.summary -like '*Developer summary*' -and $cycleReport.reviewer.summary -like '*Reviewer summary*') 'Role summaries were not captured in the run report'
  $roleCalls = @(Get-Content -LiteralPath $fakeCodexLog | ForEach-Object { $_ | ConvertFrom-Json })
  Assert ($roleCalls.Count -eq 9) 'Automatic next-task loop did not invoke all three roles for each task'
  for ($i = 0; $i -lt $roleCalls.Count; $i += 3) {
    Assert ($roleCalls[$i].role -eq 'developer' -and $roleCalls[$i].sandbox -eq 'workspace-write') 'Developer role did not use its separate writable context'
    Assert ($roleCalls[$i + 1].role -eq 'reviewer' -and $roleCalls[$i + 1].sandbox -eq 'read-only') 'Reviewer role did not use its separate read-only context'
    Assert ($roleCalls[$i + 2].role -eq 'director' -and $roleCalls[$i + 2].sandbox -eq 'read-only') 'Director decision did not use a separate read-only context'
    Assert ($roleCalls[$i].windowsSandbox -and $roleCalls[$i + 1].windowsSandbox -and $roleCalls[$i + 2].windowsSandbox) 'A role did not select the tested Windows sandbox'
    Assert ($roleCalls[$i].approvalNever -and $roleCalls[$i + 1].approvalNever -and $roleCalls[$i + 2].approvalNever) 'A non-interactive role still required an approval prompt'
    Assert (-not $roleCalls[$i].approvalBypass -and -not $roleCalls[$i + 1].approvalBypass -and -not $roleCalls[$i + 2].approvalBypass) 'Approval bypass leaked into a role without explicit Developer provider opt-in'
    Assert ($roleCalls[$i + 2].promptLength -lt 10000) 'Director prompt embedded full roadmap/audit documents instead of asking the role to inspect files'
  }

  $commandCodeRoot = Join-Path $tempRoot 'codex-cycle-commandcode-developer'
  $commandCodeReports = Join-Path $tempRoot 'codex-cycle-commandcode-reports'
  $commandCodeLog = Join-Path $tempRoot 'commandcode-role-routing.jsonl'
  New-Item -ItemType Directory -Force (Join-Path $commandCodeRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $commandCodeRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $commandCodeRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_COMMANDCODE_API_KEY = 'test-only-commandcode-secret-marker'
  $env:CREATECODE_FAKE_CODEX_LOG = $commandCodeLog
  $env:CREATECODE_FAKE_CODEX_DECISIONS = 'accept_stop'
  $commandCodeOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'commandcode-route' -Task 'verify coding-only Command Code routing' -Root $commandCodeRoot -CodexPath $fakeCodexPath -ReportRoot $commandCodeReports -DeveloperPrefixArguments @('--dangerously-bypass-approvals-and-sandbox') -CommandCodeDeveloper 2>&1
  Assert ($LASTEXITCODE -eq 0) "Command Code Developer route failed in the isolated harness: $($commandCodeOutput -join "`n")"
  $commandCodeCalls = @(Get-Content -LiteralPath $commandCodeLog | ForEach-Object { $_ | ConvertFrom-Json })
  $commandCodeReport = Get-ChildItem -LiteralPath $commandCodeReports -Filter '*.json' | Select-Object -First 1 | ForEach-Object { Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json }
  Assert ($commandCodeCalls.Count -eq 3) 'Command Code route did not invoke the three expected roles'
  Assert ($commandCodeCalls[0].role -eq 'developer' -and $commandCodeCalls[0].commandCodeConfig -and $commandCodeCalls[0].commandCodeResponsesApi -and $commandCodeCalls[0].commandCodeKeyPresent -and $commandCodeCalls[0].selectedModel -eq 'deepseek/deepseek-v4.1-flash') 'Developer did not receive the selected Command Code model and scoped credential'
  Assert (@($commandCodeCalls | Where-Object { $_.role -ne 'developer' -and ($_.commandCodeKeyPresent -or $_.commandCodeConfig) }).Count -eq 0) 'Command Code provider settings or credential reached Reviewer or Director'
  Assert ($commandCodeCalls[0].approvalBypass -and -not $commandCodeCalls[1].approvalBypass -and -not $commandCodeCalls[2].approvalBypass) 'Developer approval bypass was not isolated from Reviewer and Director'
  Assert ($commandCodeReport.developer.provider -eq 'commandcode' -and $commandCodeReport.developer.model -eq 'deepseek/deepseek-v4.1-flash') 'Run report did not record the Developer provider and model'
  Assert (($commandCodeReport | ConvertTo-Json -Depth 20) -notmatch 'test-only-commandcode-secret-marker') 'Command Code key appeared in the persisted run report'
  Assert ((Get-Content -LiteralPath $commandCodeLog -Raw) -notmatch 'test-only-commandcode-secret-marker') 'Command Code key appeared in fake role logs'
  $commandCodeRateRoot = Join-Path $tempRoot 'codex-cycle-commandcode-rate-limit'
  $commandCodeRateReports = Join-Path $tempRoot 'codex-cycle-commandcode-rate-reports'
  New-Item -ItemType Directory -Force (Join-Path $commandCodeRateRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $commandCodeRateRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $commandCodeRateRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot 'commandcode-rate-role-routing.jsonl'
  $env:CREATECODE_FAKE_CODEX_RATE = 'developer'
  $commandCodeRateOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'commandcode-rate-route' -Task 'verify provider-specific rate limit handling' -Root $commandCodeRateRoot -CodexPath $fakeCodexPath -ReportRoot $commandCodeRateReports -CommandCodeDeveloper 2>&1
  Assert ($LASTEXITCODE -eq 4) 'Command Code rate limit did not stop the coding role safely'
  $commandCodeRateState = Get-Content (Join-Path $commandCodeRateRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($commandCodeRateState.status -eq 'waiting_rate_limit' -and $commandCodeRateState.stopReason -like 'Command Code Developer API*') 'Command Code rate limit was mislabeled as a ChatGPT Codex limit'
  $env:CREATECODE_FAKE_CODEX_RATE = $null
  $env:CREATECODE_COMMANDCODE_API_KEY = $null
  # Compare the entire received prompt against the role template, including Unicode
  # from the task, prior role output, and the Director's own instructions.
  $cycleSource = Get-Content -LiteralPath $cycleScriptPath -Raw
  $developerGitContext = 'This isolated fixture is not a Git worktree; no Git snapshot is available.'
  $reviewerGitContext = $developerGitContext
  $directorGitContext = $developerGitContext
  for ($i = 0; $i -lt $roleCalls.Count; $i += 3) {
    $currentTaskId = if ($i -eq 0) { 'mock-cycle' } else { 'auto-' + ($i / 3 + 1) }
    $currentTask = if ($i -eq 0) { '日本語のタスク「確認」—引用符“保持”…' } else { 'run bounded mock cycle ' + ($i / 3 + 1) }
    $revisionFeedback = ''
    $developerSummary = 'Developer summary: isolated tests passed. 日本語「確認」—完了…'
    $reviewerSummary = $cycleReport.cycles[$i / 3].rounds[0].reviewer.summary
    foreach ($offset in 0..2) {
      $call = $roleCalls[$i + $offset]
      $template = [regex]::Match($cycleSource, '(?s)\$' + $call.role + 'Prompt = @"\r?\n(.*?)\r?\n"@').Groups[1].Value
      Assert ($template.Length -gt 0) "Missing prompt template for $($call.role)"
      $expectedPrompt = $ExecutionContext.InvokeCommand.ExpandString($template)
      Assert ($call.prompt -ceq $expectedPrompt) "Exact UTF-8 prompt changed for $($call.role) in cycle $($i / 3 + 1)"
    }
  }
  foreach ($cycle in $cycleReport.cycles) {
    foreach ($role in @('developer','reviewer')) {
      Assert ($cycle.rounds[0].$role.diagnostics -ceq '診断「確認」—完了…') "UTF-8 stderr decoding changed for $role"
    }
  }
  Assert ($cycleReport.director.diagnostics -ceq '診断「確認」—完了…') 'UTF-8 Director stderr decoding changed'
  Assert (@($roleCalls.outputPath | Select-Object -Unique).Count -eq $roleCalls.Count) 'Role output paths were reused across tasks'
  $cycleState = Get-Content (Join-Path $cycleRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($cycleState.status -eq 'stopped' -and $cycleState.cyclesCompleted -eq 3 -and $cycleState.currentCycle -eq $null) 'Director loop did not persist the stop after three completed cycles'
  Assert ($cycleState.resumeHistory[0].priorStatus -eq 'waiting_auth') 'An authenticated continuation did not formally resume the waiting_auth state'

  $directorFailureRoot = Join-Path $tempRoot 'codex-cycle-director-failure'
  $directorFailureReports = Join-Path $tempRoot 'codex-cycle-director-failure-reports'
  New-Item -ItemType Directory -Force (Join-Path $directorFailureRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $directorFailureRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $directorFailureRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_DIRECTOR_FAIL = 'yes'
  $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot 'director-failure-codex-log.jsonl'
  $directorFailureOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'director-failure' -Task 'record role failure details' -Root $directorFailureRoot -CodexPath $fakeCodexPath -ReportRoot $directorFailureReports 2>&1
  Assert ($LASTEXITCODE -eq 7) 'A failed Director role did not stop at the safe incomplete state'
  $directorFailureReport = Get-ChildItem -LiteralPath $directorFailureReports -Filter '*.json' | Select-Object -First 1 | ForEach-Object { Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json }
  Assert ($directorFailureReport.status -eq 'director_incomplete' -and $directorFailureReport.director.exitCode -eq 23 -and $directorFailureReport.director.diagnostics.stderrReason -eq 'transport') 'Director role failure diagnostics were not persisted to its run report'
  Assert ($directorFailureReport.cycles[0].director.exitCode -eq 23) 'Director failure details were omitted from the cycle record'
  Assert ($directorFailureReport.reviewer.summary.Length -gt 0 -and $directorFailureReport.director.summary -eq '' -and $directorFailureReport.cycles[0].director.summary -eq '') 'Failed Director reused the prior Reviewer summary'
  $env:CREATECODE_FAKE_CODEX_DIRECTOR_FAIL = $null

  $reviewerFailureRoot = Join-Path $tempRoot 'codex-cycle-reviewer-failure'
  $reviewerFailureReports = Join-Path $tempRoot 'codex-cycle-reviewer-failure-reports'
  New-Item -ItemType Directory -Force (Join-Path $reviewerFailureRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $reviewerFailureRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $reviewerFailureRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_RATE = 'reviewer'
  $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot 'reviewer-failure-codex-log.jsonl'
  $reviewerFailureOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'reviewer-failure' -Task 'isolate failed role results' -Root $reviewerFailureRoot -CodexPath $fakeCodexPath -ReportRoot $reviewerFailureReports 2>&1
  Assert ($LASTEXITCODE -eq 5) 'Failed Reviewer did not stop the cycle'
  $reviewerFailureReport = Get-ChildItem -LiteralPath $reviewerFailureReports -Filter '*.json' | Select-Object -First 1 | ForEach-Object { Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json }
  Assert ($reviewerFailureReport.developer.exitCode -eq 0 -and $reviewerFailureReport.developer.summary.Length -gt 0) 'Regression fixture did not first write a successful Developer result'
  foreach ($record in @($reviewerFailureReport.reviewer, $reviewerFailureReport.cycles[0].reviewer)) {
    Assert ($record.summary -eq '' -and $record.exitCode -eq 1 -and $record.diagnostics.stderrReason -eq 'rate_limit') 'Failed Reviewer summary, exit code, or diagnostics were not isolated and persisted'
  }
  $env:CREATECODE_FAKE_CODEX_RATE = $null

  $reviewerFailureCalls = @(Get-Content -LiteralPath $env:CREATECODE_FAKE_CODEX_LOG | ForEach-Object { $_ | ConvertFrom-Json })
  Assert ($reviewerFailureCalls.Count -eq 2 -and @($reviewerFailureCalls.outputPath | Select-Object -Unique).Count -eq 2) 'Developer and failed Reviewer must receive unique output paths'

  $reviewBlockRoot = Join-Path $tempRoot 'codex-cycle-review-block'
  $reviewBlockReportRoot = Join-Path $tempRoot 'codex-cycle-review-block-reports'
  New-Item -ItemType Directory -Force (Join-Path $reviewBlockRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $reviewBlockRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $reviewBlockRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_AUTH = 'yes'
  $env:CREATECODE_FAKE_CODEX_RATE = $null
  $env:CREATECODE_FAKE_CODEX_REVIEW = 'changes_requested'
  $env:CREATECODE_FAKE_CODEX_DECISIONS = 'hold'
  $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot 'review-block-codex-log.jsonl'
  $reviewBlockOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'review-block' -Task 'stop on independent reviewer findings' -Root $reviewBlockRoot -CodexPath $fakeCodexPath -ReportRoot $reviewBlockReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 0) "Reviewer finding workflow failed: $($reviewBlockOutput -join "`n")"
  $reviewBlockReport = Get-ChildItem -LiteralPath $reviewBlockReportRoot -Filter '*.json' | Select-Object -First 1 | ForEach-Object { Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json }
  $reviewBlockState = Get-Content (Join-Path $reviewBlockRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  $reviewBlockCalls = @(Get-Content -LiteralPath $env:CREATECODE_FAKE_CODEX_LOG | ForEach-Object { $_ | ConvertFrom-Json })
  Assert ($reviewBlockReport.status -eq 'held' -and $reviewBlockState.status -eq 'blocked' -and $reviewBlockState.cyclesCompleted -eq 0) 'Director hold did not preserve the task as incomplete'
  Assert ($reviewBlockCalls.Count -eq 3 -and @($reviewBlockCalls | Where-Object { $_.role -eq 'director' }).Count -eq 1) 'Director did not adjudicate the Reviewer finding before holding'
  Assert (@($reviewBlockState.interruptedCycles | Where-Object { $_.taskId -eq 'review-block' }).Count -eq 1) 'Held task was not checkpointed as interrupted'

  $reviewReturnRoot = Join-Path $tempRoot 'codex-cycle-review-return'
  $reviewReturnReportRoot = Join-Path $tempRoot 'codex-cycle-review-return-reports'
  New-Item -ItemType Directory -Force (Join-Path $reviewReturnRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $reviewReturnRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $reviewReturnRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_REVIEW = 'changes_requested,approved'
  $env:CREATECODE_FAKE_CODEX_DECISIONS = 'return,accept_stop'
  $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot 'review-return-codex-log.jsonl'
  $reviewReturnOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'review-return' -Task 'return review feedback to Developer and accept the revision' -Root $reviewReturnRoot -CodexPath $fakeCodexPath -ReportRoot $reviewReturnReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 0) "Reviewer return workflow failed: $($reviewReturnOutput -join "`n")"
  $reviewReturnReport = Get-ChildItem -LiteralPath $reviewReturnReportRoot -Filter '*.json' | Select-Object -First 1 | ForEach-Object { Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json }
  $reviewReturnState = Get-Content (Join-Path $reviewReturnRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  $reviewReturnCalls = @(Get-Content -LiteralPath $env:CREATECODE_FAKE_CODEX_LOG | ForEach-Object { $_ | ConvertFrom-Json })
  Assert ($reviewReturnReport.status -eq 'stopped' -and @($reviewReturnReport.cycles).Count -eq 1 -and @($reviewReturnReport.cycles[0].rounds).Count -eq 2) 'Returned task did not retain both review rounds before acceptance'
  Assert ($reviewReturnState.status -eq 'stopped' -and $reviewReturnState.cyclesCompleted -eq 1 -and @($reviewReturnState.interruptedCycles).Count -eq 0) 'Director did not complete the task only after Reviewer approval'
  Assert (@($reviewReturnCalls.outputPath | Select-Object -Unique).Count -eq 6) 'Role output paths were reused across review rounds'
  Assert ($reviewReturnCalls.Count -eq 6 -and @($reviewReturnCalls | Where-Object { $_.role -eq 'developer' }).Count -eq 2 -and @($reviewReturnCalls | Where-Object { $_.role -eq 'reviewer' }).Count -eq 2 -and @($reviewReturnCalls | Where-Object { $_.role -eq 'director' }).Count -eq 2) 'Director return decision did not trigger a separate revision and review pass'
  Assert (@($reviewReturnCalls | Where-Object { $_.role -eq 'developer' -and $_.developerGotReviewFeedback }).Count -eq 1) 'Developer did not receive the Reviewer findings on the returned pass'
  Assert (@($reviewReturnCalls | Where-Object { $_.role -eq 'director' -and $_.directorSawReview }).Count -eq 2) 'Director adjudication did not receive the independent review result'

  foreach ($formatCase in @('missing-findings','wrong-findings-type','wrong-verdict-type')) {
    $malformedRoot = Join-Path $tempRoot "codex-cycle-malformed-review-$formatCase"
    $malformedReportRoot = Join-Path $tempRoot "codex-cycle-malformed-review-$formatCase-reports"
    New-Item -ItemType Directory -Force (Join-Path $malformedRoot 'docs/autonomy') | Out-Null
    [System.IO.File]::WriteAllText((Join-Path $malformedRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
    [System.IO.File]::WriteAllText((Join-Path $malformedRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
    $env:CREATECODE_FAKE_CODEX_REVIEW = 'approved'
    $env:CREATECODE_FAKE_CODEX_REVIEW_FORMAT = $formatCase
    $env:CREATECODE_FAKE_CODEX_DECISION_FORMAT = $null
    $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot "malformed-review-$formatCase.jsonl"
    $malformedOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId "malformed-$formatCase" -Task 'reject malformed reviewer structure' -Root $malformedRoot -CodexPath $fakeCodexPath -ReportRoot $malformedReportRoot 2>&1
    Assert ($LASTEXITCODE -ne 0) "Malformed Reviewer output was accepted: $formatCase"
    $malformedState = Get-Content (Join-Path $malformedRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
    Assert ($malformedState.cyclesCompleted -eq 0 -and $null -ne $malformedState.currentCycle) "Malformed Reviewer output completed the task: $formatCase"
  }

  $mismatchRoot = Join-Path $tempRoot 'codex-cycle-review-decision-mismatch'
  $mismatchReportRoot = Join-Path $tempRoot 'codex-cycle-review-decision-mismatch-reports'
  New-Item -ItemType Directory -Force (Join-Path $mismatchRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $mismatchRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $mismatchRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_REVIEW = 'changes_requested'
  $env:CREATECODE_FAKE_CODEX_REVIEW_FORMAT = $null
  $env:CREATECODE_FAKE_CODEX_DECISIONS = 'accept_stop'
  $env:CREATECODE_FAKE_CODEX_DECISION_FORMAT = $null
  $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot 'review-decision-mismatch-codex-log.jsonl'
  $mismatchOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'review-decision-mismatch' -Task 'reject acceptance of requested changes' -Root $mismatchRoot -CodexPath $fakeCodexPath -ReportRoot $mismatchReportRoot 2>&1
  Assert ($LASTEXITCODE -ne 0) 'Director accepted a Reviewer changes_requested verdict'
  $mismatchState = Get-Content (Join-Path $mismatchRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($mismatchState.cyclesCompleted -eq 0 -and $null -ne $mismatchState.currentCycle) 'Mismatched Director decision completed the task'

  $blockedReviewRoot = Join-Path $tempRoot 'codex-cycle-blocked-review'
  $blockedReviewReportRoot = Join-Path $tempRoot 'codex-cycle-blocked-review-reports'
  New-Item -ItemType Directory -Force (Join-Path $blockedReviewRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $blockedReviewRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $blockedReviewRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_REVIEW = 'blocked'
  $env:CREATECODE_FAKE_CODEX_DECISIONS = 'hold'
  $env:CREATECODE_FAKE_CODEX_DECISION_FORMAT = $null
  $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot 'blocked-review-codex-log.jsonl'
  $blockedReviewOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'blocked-review' -Task 'hold a blocked review for human attention' -Root $blockedReviewRoot -CodexPath $fakeCodexPath -ReportRoot $blockedReviewReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 0) "Blocked review hold failed: $($blockedReviewOutput -join "`n")"
  $blockedReviewReport = Get-ChildItem -LiteralPath $blockedReviewReportRoot -Filter '*.json' | Select-Object -First 1 | ForEach-Object { Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json }
  $blockedReviewState = Get-Content (Join-Path $blockedReviewRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($blockedReviewReport.status -eq 'held' -and $blockedReviewState.status -eq 'blocked' -and $blockedReviewState.cyclesCompleted -eq 0) 'Blocked Reviewer verdict was not held as incomplete'

  $blockedMismatchRoot = Join-Path $tempRoot 'codex-cycle-blocked-decision-mismatch'
  $blockedMismatchReportRoot = Join-Path $tempRoot 'codex-cycle-blocked-decision-mismatch-reports'
  New-Item -ItemType Directory -Force (Join-Path $blockedMismatchRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $blockedMismatchRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $blockedMismatchRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_REVIEW = 'blocked'
  $env:CREATECODE_FAKE_CODEX_DECISIONS = 'accept_stop'
  $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot 'blocked-decision-mismatch-codex-log.jsonl'
  $blockedMismatchOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'blocked-decision-mismatch' -Task 'reject acceptance of a blocked review' -Root $blockedMismatchRoot -CodexPath $fakeCodexPath -ReportRoot $blockedMismatchReportRoot 2>&1
  Assert ($LASTEXITCODE -ne 0) 'Director accepted a blocked Reviewer verdict'
  $blockedMismatchState = Get-Content (Join-Path $blockedMismatchRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($blockedMismatchState.cyclesCompleted -eq 0 -and $null -ne $blockedMismatchState.currentCycle) 'Mismatched blocked-review decision completed the task'

  foreach ($formatCase in @('wrong-reason-type','wrong-decision-type')) {
    $malformedDecisionRoot = Join-Path $tempRoot "codex-cycle-malformed-director-decision-$formatCase"
    $malformedDecisionReportRoot = Join-Path $tempRoot "codex-cycle-malformed-director-decision-$formatCase-reports"
    New-Item -ItemType Directory -Force (Join-Path $malformedDecisionRoot 'docs/autonomy') | Out-Null
    [System.IO.File]::WriteAllText((Join-Path $malformedDecisionRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
    [System.IO.File]::WriteAllText((Join-Path $malformedDecisionRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
    $env:CREATECODE_FAKE_CODEX_REVIEW = 'approved'
    $env:CREATECODE_FAKE_CODEX_DECISIONS = 'accept_stop'
    $env:CREATECODE_FAKE_CODEX_DECISION_FORMAT = $formatCase
    $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot "malformed-director-decision-$formatCase-codex-log.jsonl"
    $malformedDecisionOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId "malformed-decision-$formatCase" -Task 'reject malformed Director decision' -Root $malformedDecisionRoot -CodexPath $fakeCodexPath -ReportRoot $malformedDecisionReportRoot 2>&1
    Assert ($LASTEXITCODE -ne 0) "Malformed Director decision was accepted: $formatCase"
    $malformedDecisionState = Get-Content (Join-Path $malformedDecisionRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
    Assert ($malformedDecisionState.cyclesCompleted -eq 0 -and $null -ne $malformedDecisionState.currentCycle) "Malformed Director decision completed the task: $formatCase"
  }

  $authRoot = Join-Path $tempRoot 'codex-cycle-no-auth'
  New-Item -ItemType Directory -Force (Join-Path $authRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $authRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $authRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_AUTH = 'no'
  $authOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'no-auth' -Task 'must not launch without auth' -Root $authRoot -CodexPath $fakeCodexPath -ReportRoot $cycleReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 3) 'Unauthenticated Codex invocation did not stop in preflight'
  $authState = Get-Content (Join-Path $authRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($authState.cycleStarts -eq 0 -and $null -eq $authState.currentCycle -and $authState.status -eq 'waiting_auth') 'Unauthenticated preflight did not persist a safe wait state'
  Invoke-Director @('-Action','start','-TaskId','auth-blocked','-Task','must wait for login') $true $authRoot | Out-Null
  $authState = Get-Content (Join-Path $authRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($authState.cycleStarts -eq 0 -and $authState.status -eq 'waiting_auth') 'Cycle start bypassed the authentication stop state'

  $usageUnknownRoot = Join-Path $tempRoot 'codex-cycle-api-key-auth'
  New-Item -ItemType Directory -Force (Join-Path $usageUnknownRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $usageUnknownRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $usageUnknownRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_AUTH = 'api-key'
  $usageUnknownRoleLog = Join-Path $tempRoot 'api-key-role-log.jsonl'
  $env:CREATECODE_FAKE_CODEX_LOG = $usageUnknownRoleLog
  $usageUnknownOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'api-key-auth' -Task 'must not use API-key authentication' -Root $usageUnknownRoot -CodexPath $fakeCodexPath -ReportRoot $cycleReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 3) "API-key authentication was not rejected: $($usageUnknownOutput -join "`n")"
  $usageUnknownState = Get-Content (Join-Path $usageUnknownRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($usageUnknownState.cycleStarts -eq 0 -and $usageUnknownState.status -eq 'waiting_auth') 'API-key authentication started a cycle'
  Assert (-not (Test-Path $usageUnknownRoleLog)) 'API-key authentication launched a role'
  $env:CREATECODE_FAKE_CODEX_AUTH = 'yes'
  $env:OPENAI_API_KEY = 'test-only-non-secret-marker'
  $apiKeyUsage = & pwsh -NoProfile -File $scriptPath -Action usage-check -Root $usageUnknownRoot 2>&1
  Assert ($LASTEXITCODE -eq 0) 'API-key rejection usage check failed'
  $apiKeyUsageState = ($apiKeyUsage -join "`n") | ConvertFrom-Json -DateKind String
  Assert ($apiKeyUsageState.usagePreflight.status -eq 'unknown' -and $null -eq $apiKeyUsageState.usagePreflight.remainingPercent) 'An API key was accepted as ChatGPT plan usage'
  $env:OPENAI_API_KEY = $priorApiKey
  $env:CREATECODE_FAKE_CODEX_LOG = $fakeCodexLog

  $authInterruptedRoot = Join-Path $tempRoot 'codex-cycle-auth-interrupted'
  $env:CREATECODE_FAKE_CODEX_AUTH = 'no'
  New-Item -ItemType Directory -Force (Join-Path $authInterruptedRoot 'docs/autonomy') | Out-Null
  $authInterruptedFixture = $cycleFixture.Clone()
  $authInterruptedFixture.status = 'running'; $authInterruptedFixture.cycleStarts = 1; $authInterruptedFixture.currentCycle = @{ taskId = 'lost-auth-task'; task = 'started before auth loss' }
  [System.IO.File]::WriteAllText((Join-Path $authInterruptedRoot 'docs/autonomy/STATE.json'), ($authInterruptedFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $authInterruptedRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $authInterruptedOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'auth-lost' -Task 'checkpoint an active task when CLI auth is lost' -Root $authInterruptedRoot -CodexPath $fakeCodexPath -ReportRoot $cycleReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 3) 'Auth loss during an active task did not stop'
  $authInterruptedState = Get-Content (Join-Path $authInterruptedRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($authInterruptedState.status -eq 'waiting_auth' -and $null -eq $authInterruptedState.currentCycle) 'Auth loss left an active cycle instead of waiting safely'
  Assert (@($authInterruptedState.interruptedCycles | Where-Object { $_.taskId -eq 'lost-auth-task' }).Count -eq 1) 'Auth loss did not record the interrupted task without replay'

  $rateRoot = Join-Path $tempRoot 'codex-cycle-rate-limit'
  $rateReportRoot = Join-Path $tempRoot 'codex-cycle-rate-reports'
  New-Item -ItemType Directory -Force (Join-Path $rateRoot 'docs/autonomy') | Out-Null
  [System.IO.File]::WriteAllText((Join-Path $rateRoot 'docs/autonomy/STATE.json'), ($cycleFixture | ConvertTo-Json -Depth 10), $utf8)
  [System.IO.File]::WriteAllText((Join-Path $rateRoot 'docs/autonomy/EVENTS.jsonl'), '', $utf8)
  $env:CREATECODE_FAKE_CODEX_AUTH = 'yes'
  $env:CREATECODE_FAKE_CODEX_RATE = 'developer'
  $env:CREATECODE_FAKE_CODEX_LOG = Join-Path $tempRoot 'rate-codex-log.jsonl'
  $rateOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'rate-task' -Task 'verify rate limit safe stop' -Root $rateRoot -CodexPath $fakeCodexPath -ReportRoot $rateReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 4) "Rate-limited role did not stop safely: $($rateOutput -join "`n")"
  $rateReport = Get-ChildItem -LiteralPath $rateReportRoot -Filter '*.json' | Select-Object -First 1 | ForEach-Object { Get-Content -LiteralPath $_.FullName -Raw | ConvertFrom-Json }
  $rateState = Get-Content (Join-Path $rateRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($rateReport.status -eq 'waiting_rate_limit' -and $rateState.status -eq 'waiting_rate_limit') 'Rate limit was not persisted as a waiting state'
  Assert ($rateReport.developer.summary -eq '' -and $rateReport.developer.exitCode -eq 1 -and $rateReport.developer.diagnostics.stderrReason -eq 'rate_limit') 'Developer failure details were not persisted'
  Assert ($rateReport.developer.eventLines -eq 7 -and $rateReport.developer.diagnostics.events[-1].reason -eq 'rate_limit') 'Seven-event role failure reason was not persisted'
  Assert (($rateReport | ConvertTo-Json -Depth 20) -notmatch 'PRIVATE_MARKER') 'Private role event text leaked into run report'
  Assert ($null -eq $rateState.currentCycle -and @($rateState.interruptedCycles | Where-Object { $_.taskId -eq 'rate-task' }).Count -eq 1) 'Rate-limited task was not checkpointed as interrupted'
  $env:CREATECODE_FAKE_CODEX_AUTH = 'no'
  $authDuringRate = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'auth-during-rate' -Task 'preserve the stronger rate limit hold' -Root $rateRoot -CodexPath $fakeCodexPath -ReportRoot $rateReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 3) 'Unauthenticated preflight during a rate-limit hold did not stop'
  $rateState = Get-Content (Join-Path $rateRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($rateState.status -eq 'waiting_rate_limit' -and @($rateState.interruptedCycles | Where-Object { $_.taskId -eq 'rate-task' }).Count -eq 1) 'Authentication wait overwrote the existing rate-limit hold'
  $env:CREATECODE_FAKE_CODEX_AUTH = 'yes'
  $rateStillHeld = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'after-rate' -Task 'must wait for explicit usage verification' -Root $rateRoot -CodexPath $fakeCodexPath -ReportRoot $rateReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 9) 'A rate-limited Director resumed automatically without a usage check'
  $rateState = Get-Content (Join-Path $rateRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($rateState.status -eq 'waiting_rate_limit' -and $rateState.cycleStarts -eq 1) 'Automatic preflight changed the usage-limit hold'
  Invoke-Director @('-Action','resume') $false $rateRoot | Out-Null
  $replayOutput = & pwsh -NoProfile -File (Join-Path $PSScriptRoot 'codex-cycle.ps1') -TaskId 'rate-task' -Task 'must not replay interrupted task' -Root $rateRoot -CodexPath $fakeCodexPath -ReportRoot $rateReportRoot 2>&1
  Assert ($LASTEXITCODE -eq 8) 'Previously interrupted task ID was automatically replayed'
  $rateState = Get-Content (Join-Path $rateRoot 'docs/autonomy/STATE.json') -Raw | ConvertFrom-Json -DateKind String
  Assert ($rateState.cycleStarts -eq 1) 'Replay refusal incremented the cycle start count'
  $env:CREATECODE_FAKE_CODEX_RATE = $null
  $env:CREATECODE_FAKE_CODEX_REVIEW = $null
  $env:CREATECODE_FAKE_CODEX_REVIEW_FORMAT = $null
  $env:CREATECODE_FAKE_CODEX_DECISION_FORMAT = $null
  $env:CREATECODE_FAKE_CODEX_DECISIONS = $null
  $env:CREATECODE_FAKE_CODEX_LOG = $null
  $env:CREATECODE_FAKE_CODEX_AUTH = $null
  $env:PATH = $priorPath
  $env:OPENAI_API_KEY = $priorApiKey
  $env:OPENAI_BASE_URL = $priorBaseUrl
  $env:CREATECODE_FAKE_CODEX_LOGIN = $priorFakeCodexLogin
  $env:CREATECODE_COMMANDCODE_API_KEY = $priorCommandCodeKey
  'Director harness: PASS (continued beyond retired caps, legacy stop migration, separate Developer/Reviewer CLI contexts, auth preflight, safe state transitions, lock/journal/restart recovery)'
} finally {
  Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}
