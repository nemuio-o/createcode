param(
  [Parameter(Mandatory=$true)]
  [ValidateSet('start','finish','resume','stop','wait','status','usage-check','attach-runner','ack-stop')]
  [string]$Action,
  [string]$TaskId,
  [string]$Task,
  [string]$Outcome,
  [string]$Reason,
  [ValidateSet('waiting_auth','waiting_rate_limit','waiting_usage','blocked')]
  [string]$WaitStatus,
  [int]$RunnerProcessId,
  [string]$RunnerStartedAtUtc,
  [string]$Root = (Resolve-Path (Join-Path $PSScriptRoot '../..')).Path
)

$ErrorActionPreference = 'Stop'
$Root = [System.IO.Path]::GetFullPath($Root)
if ([System.OperatingSystem]::IsWindows()) { $Root = $Root.ToUpperInvariant() }
$statePath = Join-Path $Root 'docs/autonomy/STATE.json'
$eventsPath = Join-Path $Root 'docs/autonomy/EVENTS.jsonl'
$transactionPath = Join-Path $Root 'docs/autonomy/STATE.transaction.json'
$repoKey = [BitConverter]::ToString([System.Security.Cryptography.SHA256]::HashData([System.Text.Encoding]::UTF8.GetBytes($Root))).Replace('-', '').ToLowerInvariant()
$lockPath = Join-Path $env:TEMP ("createcode-director-$repoKey.lock")
$pendingEvents = [System.Collections.Generic.List[object]]::new()

function Add-Event($State, $Type, $Data) {
  $State.lastEventId = [int]$State.lastEventId + 1
  $event = [ordered]@{
    id = $State.lastEventId
    atUtc = [DateTime]::UtcNow.ToString('o')
    type = $Type
    cycleStarts = [int]$State.cycleStarts
    taskId = $Data.taskId
    detail = $Data.detail
  }
  $pendingEvents.Add($event)
}

function Write-JsonAtomically($Path, $Value, $Depth = 20) {
  $tmp = "$Path.$PID.tmp"
  $json = $Value | ConvertTo-Json -Depth $Depth
  [System.IO.File]::WriteAllText($tmp, $json + "`n", [System.Text.UTF8Encoding]::new($false))
  [System.IO.File]::Move($tmp, $Path, $true)
}

function Get-JsonHash($Value) {
  $json = $Value | ConvertTo-Json -Compress -Depth 30
  $bytes = [System.Text.Encoding]::UTF8.GetBytes($json)
  return [BitConverter]::ToString([System.Security.Cryptography.SHA256]::HashData($bytes)).Replace('-', '').ToLowerInvariant()
}

function Read-EventLog {
  if (-not (Test-Path -LiteralPath $eventsPath)) { throw "Event log not found: $eventsPath" }
  $lines = @(Get-Content -LiteralPath $eventsPath | Where-Object { -not [string]::IsNullOrWhiteSpace($_) })
  $records = [System.Collections.Generic.List[object]]::new()
  $expectedId = 1
  foreach ($line in $lines) {
    $event = $line | ConvertFrom-Json
    if ([int]$event.id -ne $expectedId) { throw "Event log is inconsistent at id $expectedId; refusing state transition" }
    $records.Add($event)
    $expectedId++
  }
  return ,$records
}

function Apply-Transaction($Transaction) {
  if ([int]$Transaction.schemaVersion -ne 1) { throw 'Unsupported transaction journal; manual recovery required' }
  $targetId = [int]$Transaction.state.lastEventId
  if (@($Transaction.targetEvents).Count -ne $targetId) { throw 'Pending transaction snapshot is invalid; manual recovery required' }
  $baseId = [int]$Transaction.baseLastEventId
  if ($baseId -lt 0 -or $baseId -gt $targetId -or [int]$Transaction.baseState.lastEventId -ne $baseId) { throw 'Pending transaction base is invalid; manual recovery required' }
  if ((Get-JsonHash $Transaction.state) -ne [string]$Transaction.targetStateHash) { throw 'Pending transaction state checksum failed; manual recovery required' }
  if ((Get-JsonHash $Transaction.baseState) -ne [string]$Transaction.baseStateHash) { throw 'Pending transaction base checksum failed; manual recovery required' }
  for ($i = 0; $i -lt $Transaction.targetEvents.Count; $i++) {
    if ([int]$Transaction.targetEvents[$i].id -ne ($i + 1)) { throw 'Pending transaction event sequence is invalid; manual recovery required' }
  }
  if (@($Transaction.events).Count -ne ($targetId - $baseId)) { throw 'Pending transaction event tail is invalid; manual recovery required' }
  for ($i = 0; $i -lt $Transaction.events.Count; $i++) {
    $expectedId = $baseId + $i + 1
    $tail = $Transaction.targetEvents[$baseId + $i] | ConvertTo-Json -Compress -Depth 10
    $event = $Transaction.events[$i]
    if ([int]$event.id -ne $expectedId -or $tail -ne ($event | ConvertTo-Json -Compress -Depth 10)) { throw 'Pending transaction event tail does not match its snapshot; manual recovery required' }
  }
  $currentState = Get-Content -LiteralPath $statePath -Raw | ConvertFrom-Json -DateKind String
  $currentHash = Get-JsonHash $currentState
  if ($currentHash -ne [string]$Transaction.baseStateHash -and $currentHash -ne [string]$Transaction.targetStateHash) { throw 'Pending transaction does not match current state; manual recovery required' }
  $lines = @($Transaction.targetEvents | ForEach-Object { $_ | ConvertTo-Json -Compress -Depth 10 })
  [System.IO.File]::WriteAllLines($eventsPath, $lines, [System.Text.UTF8Encoding]::new($false))
  Write-JsonAtomically $statePath $Transaction.state
}

function Recover-Transaction {
  if (-not (Test-Path -LiteralPath $transactionPath)) { return }
  $transaction = Get-Content -LiteralPath $transactionPath -Raw | ConvertFrom-Json -DateKind String
  Apply-Transaction $transaction
  Remove-Item -LiteralPath $transactionPath -Force
}

function Commit-Transition($State) {
  if ($pendingEvents.Count -eq 0) { return }
  $current = Get-Content -LiteralPath $statePath -Raw | ConvertFrom-Json -DateKind String
  $currentEvents = Read-EventLog
  if ([int]$current.lastEventId -ne $currentEvents.Count) { throw 'State/event log mismatch before transition; refusing to write' }
  if ($State.PSObject.Properties.Name -contains 'updatedAtUtc') {
    $State.updatedAtUtc = [DateTime]::UtcNow.ToString('o')
  } else {
    $State | Add-Member -NotePropertyName updatedAtUtc -NotePropertyValue ([DateTime]::UtcNow.ToString('o'))
  }
  $targetEvents = @($currentEvents.ToArray()) + @($pendingEvents.ToArray())
  $transaction = [ordered]@{
    schemaVersion = 1
    baseLastEventId = [int]$current.lastEventId
    baseState = $current
    baseStateHash = Get-JsonHash $current
    state = $State
    targetStateHash = Get-JsonHash $State
    events = @($pendingEvents.ToArray())
    targetEvents = $targetEvents
  }
  Write-JsonAtomically $transactionPath $transaction
  Apply-Transaction $transaction
  Remove-Item -LiteralPath $transactionPath -Force
}

function Read-State {
  if (-not (Test-Path -LiteralPath $statePath)) { throw "State file not found: $statePath" }
  $state = Get-Content -LiteralPath $statePath -Raw | ConvertFrom-Json -DateKind String
  $events = Read-EventLog
  if ([int]$state.lastEventId -ne $events.Count) { throw "State/event log mismatch; refusing state transition" }
  return $state
}

function Get-ParentProcessId($ProcessId) {
  if ([System.OperatingSystem]::IsWindows()) {
    $processRow = Get-CimInstance -ClassName Win32_Process -Filter "ProcessId = $ProcessId" -ErrorAction Stop
    return [int]$processRow.ParentProcessId
  }
  $parentId = & ps -o ppid= -p $ProcessId 2>$null
  if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace(($parentId -join '').Trim())) { return $null }
  return [int](($parentId -join '').Trim())
}

function Test-ProcessIdentity($ProcessId, $StartedAtUtc) {
  if (-not $ProcessId -or [string]::IsNullOrWhiteSpace([string]$StartedAtUtc)) { return $false }
  try {
    $process = Get-Process -Id ([int]$ProcessId) -ErrorAction Stop
    $expectedStart = [DateTime]::MinValue
    return [DateTime]::TryParse([string]$StartedAtUtc, [ref]$expectedStart) -and [Math]::Abs(($process.StartTime.ToUniversalTime() - $expectedStart.ToUniversalTime()).TotalSeconds) -lt 2
  } catch { return $false }
}

function Test-RunnerOwnsTransition($Runner) {
  if ($null -eq $Runner -or -not (Test-ProcessIdentity $Runner.processId $Runner.startedAtUtc)) { return $false }
  try { return (Get-ParentProcessId $PID) -eq [int]$Runner.processId } catch { return $false }
}

function Get-CodexUsageSnapshot {
  $observedAtUtc = [DateTime]::UtcNow.ToString('o')
  if (-not [string]::IsNullOrWhiteSpace($env:OPENAI_API_KEY) -or -not [string]::IsNullOrWhiteSpace($env:OPENAI_BASE_URL)) {
    return [ordered]@{ status = 'unknown'; remainingPercent = $null; observedAtUtc = $observedAtUtc; source = 'API credentials or endpoint overrides are not allowed for this Director' }
  }
  try {
    $codex = Get-Command codex -ErrorAction Stop | Select-Object -First 1
    $codexPath = [string]$codex.Source
    $extension = [System.IO.Path]::GetExtension($codexPath)
    if ($extension -ieq '.ps1') {
      $executable = (Get-Command pwsh -ErrorAction Stop).Source
      $arguments = @('-NoProfile','-File',$codexPath,'login','status')
    } elseif ($extension -ieq '.exe') {
      $executable = $codexPath
      $arguments = @('login','status')
    } else {
      throw 'Codex command must resolve to a PowerShell shim or executable'
    }
    $startInfo = [System.Diagnostics.ProcessStartInfo]::new($executable)
    $startInfo.UseShellExecute = $false
    $startInfo.RedirectStandardOutput = $true
    $startInfo.RedirectStandardError = $true
    foreach ($argument in $arguments) { $startInfo.ArgumentList.Add($argument) }
    $process = [System.Diagnostics.Process]::Start($startInfo)
    $stdout = $process.StandardOutput.ReadToEndAsync()
    $stderr = $process.StandardError.ReadToEndAsync()
    if (-not $process.WaitForExit(5000)) {
      try { $process.Kill($true) } catch { }
      $process.WaitForExit()
      return [ordered]@{ status = 'unknown'; remainingPercent = $null; observedAtUtc = $observedAtUtc; source = 'Codex authentication check timed out' }
    }
    $output = [string]$stdout.GetAwaiter().GetResult() + "`n" + [string]$stderr.GetAwaiter().GetResult()
    if ($process.ExitCode -ne 0 -or $output -notmatch '(?i)logged in (?:using|with) (?:a )?ChatGPT(?: account)?') { throw 'Codex is not authenticated with a ChatGPT account' }
    return [ordered]@{ status = 'account_managed'; remainingPercent = $null; observedAtUtc = $observedAtUtc; source = 'ChatGPT plan; Codex service enforces current account usage limits' }
  } catch {
    return [ordered]@{ status = 'unknown'; remainingPercent = $null; observedAtUtc = $observedAtUtc; source = 'ChatGPT CLI authentication could not be verified' }
  }
}

function Set-UsagePreflight($State, $Usage, $CheckedAtUtc) {
  $record = [ordered]@{ status = $Usage.status; remainingPercent = $Usage.remainingPercent; checkedAtUtc = $CheckedAtUtc; observedAtUtc = $Usage.observedAtUtc; source = $Usage.source }
  if ($State.PSObject.Properties.Name -contains 'usagePreflight') {
    $State.usagePreflight = $record
  } else {
    $State | Add-Member -NotePropertyName usagePreflight -NotePropertyValue $record
  }
}

$usageSnapshot = $null
if ($Action -in @('start','usage-check')) { $usageSnapshot = Get-CodexUsageSnapshot }

$lock = $null
try {
  for ($attempt = 0; $attempt -lt 20 -and $null -eq $lock; $attempt++) {
    try { $lock = [System.IO.File]::Open($lockPath, [System.IO.FileMode]::OpenOrCreate, [System.IO.FileAccess]::ReadWrite, [System.IO.FileShare]::None) }
    catch [System.IO.IOException] { if ($attempt -eq 19) { throw }; Start-Sleep -Milliseconds 25 }
  }
  Recover-Transaction
  if ($Action -eq 'status') {
    Read-State | ConvertTo-Json -Depth 20
    exit 0
  }
  $state = Read-State
  $now = [DateTime]::UtcNow

  switch ($Action) {
    'start' {
      if ([string]::IsNullOrWhiteSpace($TaskId) -or [string]::IsNullOrWhiteSpace($Task)) { throw 'Task ID and task are required' }
      if ([string]$state.status -ne 'ready') { throw "Director is not ready to start a cycle: status=$($state.status), reason=$($state.stopReason)" }
      if ($null -ne $state.currentCycle) { throw "A cycle is already active: $($state.currentCycle.taskId)" }
      if ($null -ne $state.activeRunner) {
        if (Test-ProcessIdentity $state.activeRunner.processId $state.activeRunner.startedAtUtc) {
          if (-not (Test-RunnerOwnsTransition $state.activeRunner)) { throw 'A Director cycle runner is still active; a second runner cannot start' }
        } else { $state.activeRunner = $null }
      }
      $usage = $usageSnapshot
      if ($usage.status -ne 'account_managed') { throw "A verified ChatGPT Codex login is required to start a cycle: $($usage.status)" }
      Set-UsagePreflight $state $usage ($now.ToString('o'))
      if (@($state.completedTaskIds) -contains $TaskId) { throw "Task was already completed: $TaskId" }
      if (@($state.interruptedCycles | ForEach-Object { [string]$_.taskId }) -contains $TaskId) { throw "Task was already interrupted and cannot be replayed: $TaskId" }
      if (-not $state.startedAtUtc) {
        $state.startedAtUtc = $now.ToString('o')
      }
      $state.cycleStarts = [int]$state.cycleStarts + 1
      $state.status = 'running'
      $state.currentCycle = [ordered]@{ taskId = $TaskId; task = $Task; startedAtUtc = $now.ToString('o') }
      $state.nextTask = $Task
      Add-Event $state 'cycle_started' @{ taskId = $TaskId; detail = $Task }
    }
    'finish' {
      if ($null -eq $state.currentCycle) { throw 'No cycle is active' }
      if ([string]$state.status -ne 'running' -or $state.currentCycle.stopRequested) { throw 'The cycle cannot finish after a stop was requested' }
      if ($TaskId -and $TaskId -ne $state.currentCycle.taskId) { throw 'Task ID does not match the active cycle' }
      if ($null -ne $state.activeRunner -and -not (Test-RunnerOwnsTransition $state.activeRunner)) { throw 'Only the attached cycle runner can finish the active cycle' }
      if ([string]::IsNullOrWhiteSpace($Outcome)) { throw 'Outcome is required' }
      $finishedId = [string]$state.currentCycle.taskId
      $state.cyclesCompleted = [int]$state.cyclesCompleted + 1
      $state.completedTaskIds = @($state.completedTaskIds) + @($finishedId)
      $state.currentCycle = $null
      $state.nextTask = $null
      $state.status = 'ready'
      Add-Event $state 'cycle_finished' @{ taskId = $finishedId; detail = $Outcome }
      Add-Event $state 'result_recorded' @{ taskId = $finishedId; detail = $Outcome }
    }
    'resume' {
      $pendingStop = [string]$state.status -eq 'stopping' -or ($null -ne $state.currentCycle -and $state.currentCycle.stopRequested)
      $runnerIsAlive = $null -ne $state.activeRunner -and (Test-ProcessIdentity $state.activeRunner.processId $state.activeRunner.startedAtUtc)
      if ($null -ne $state.activeRunner -and -not $runnerIsAlive) { $state.activeRunner = $null }
      if ($pendingStop -and $runnerIsAlive) { throw 'A stop is pending; wait for the attached runner to cancel its child or exit before resuming' }
      if (-not $pendingStop -and $runnerIsAlive -and -not (Test-RunnerOwnsTransition $state.activeRunner)) { throw 'The previous Director cycle process is still active; wait for its cancellation or termination before resuming' }
      if ($null -ne $state.currentCycle) {
        $old = $state.currentCycle
        $state.interruptedCycles = @($state.interruptedCycles) + @([ordered]@{ taskId = $old.taskId; interruptedAtUtc = $now.ToString('o') })
        $state.currentCycle = $null
        $state.status = 'ready'
        $state.nextTask = 'Select a new task; the interrupted task is not replayed automatically.'
        Add-Event $state 'cycle_interrupted' @{ taskId = $old.taskId; detail = if ($pendingStop) { 'runner exited before stop acknowledgement; task was checkpointed and not replayed' } else { 'state recovered; task was not replayed' } }
      } elseif ([string]$state.status -in @('stopped','waiting_auth','waiting_rate_limit','waiting_usage','blocked')) {
        $priorStopReason = $state.stopReason
        if ($null -eq $state.resumeHistory) { $state | Add-Member -NotePropertyName resumeHistory -NotePropertyValue @() }
        if ($null -eq $state.retiredLimitProfiles) { $state | Add-Member -NotePropertyName retiredLimitProfiles -NotePropertyValue @() }
        $state.resumeHistory = @($state.resumeHistory) + @([ordered]@{
          resumedAtUtc = $now.ToString('o'); priorStatus = [string]$state.status; priorStopReason = $priorStopReason
          cycleStarts = [int]$state.cycleStarts; cyclesCompleted = [int]$state.cyclesCompleted
        })
        if ($state.limits.maxCycleStarts -or $state.limits.maxRuntimeMinutes -or $state.limits.maxTokens -or $state.limits.maxTaskTokens) {
          $priorLimits = $state.limits | ConvertTo-Json -Depth 10 | ConvertFrom-Json -DateKind String
          $state.retiredLimitProfiles = @($state.retiredLimitProfiles) + @([ordered]@{ retiredAtUtc = $now.ToString('o'); values = $priorLimits; startedAtUtc = $state.startedAtUtc; deadlineUtc = $state.deadlineUtc })
        }
        $state.limits.maxCycleStarts = $null
        $state.limits.maxRuntimeMinutes = $null
        $state.limits.maxTokens = $null
        $state.limits.maxTaskTokens = $null
        $state.limits.strictTokenEnforcementAvailable = $false
        $fallbackPolicy = 'No fixed cycle, runtime, or token cap. Stop on authentication or usage limits, safety blockers, no safe task, or explicit request.'
        if ($state.limits.PSObject.Properties.Name -contains 'fallbackPolicy') {
          $state.limits.fallbackPolicy = $fallbackPolicy
        } else {
          $state.limits | Add-Member -NotePropertyName fallbackPolicy -NotePropertyValue $fallbackPolicy
        }
        $executionPolicy = [ordered]@{
          cycleLimitEnforced = $false; runtimeLimitEnforced = $false; tokenLimitEnforced = $false
          stopWhen = @('Codex authentication is unavailable','Codex usage limit is reached','an unsafe or unverified action is required','no safe roadmap task is ready','an explicit stop is requested')
          resumeMode = 'recorded continuation; do not replay interrupted work automatically'
        }
        if ($state.PSObject.Properties.Name -contains 'executionPolicy') {
          $state.executionPolicy = $executionPolicy
        } else {
          $state | Add-Member -NotePropertyName executionPolicy -NotePropertyValue $executionPolicy
        }
        $state.currentCycle = $null
        $state.status = 'ready'
        $state.startedAtUtc = $now.ToString('o')
        $state.deadlineUtc = $null
        $state.stopReason = $null
        $state.nextTask = 'Choose the next unblocked roadmap task after verifying Codex authentication and available usage.'
        Add-Event $state 'director_resumed' @{ taskId = $null; detail = "continued prior state; prior stop reason: $priorStopReason" }
      } else {
        throw 'There is no interrupted, stopped, or blocked run to resume'
      }
    }
    'stop' {
      if ([string]::IsNullOrWhiteSpace($Reason)) { throw 'A stop reason is required' }
      $activeTaskId = if ($null -ne $state.currentCycle) { $state.currentCycle.taskId } else { $null }
      $state.stopReason = $Reason
      if ($null -ne $state.currentCycle -and $state.currentCycle.runnerProcessId) {
        $state.status = 'stopping'
        $state.currentCycle | Add-Member -NotePropertyName stopRequested -NotePropertyValue $true -Force
        $state.currentCycle | Add-Member -NotePropertyName stopReason -NotePropertyValue $Reason -Force
        Add-Event $state 'stop_requested' @{ taskId = $activeTaskId; detail = $Reason }
      } else {
        if ($null -ne $state.currentCycle) {
          $state.interruptedCycles = @($state.interruptedCycles) + @([ordered]@{ taskId = $activeTaskId; interruptedAtUtc = $now.ToString('o') })
          $state.currentCycle = $null
          Add-Event $state 'cycle_interrupted' @{ taskId = $activeTaskId; detail = 'stopped before a runner process was attached; task will not be replayed' }
        }
        $state.status = 'stopped'
        Add-Event $state 'stopped' @{ taskId = $activeTaskId; detail = $Reason }
      }
    }
    'wait' {
      if ([string]::IsNullOrWhiteSpace($WaitStatus) -or [string]::IsNullOrWhiteSpace($Reason)) { throw 'Wait status and reason are required' }
      if ([string]$state.status -in @('stopped','stopping')) { throw 'An explicit stop takes precedence over an automatic wait transition' }
      if ($null -ne $state.currentCycle) { throw 'An active cycle must be resumed and marked interrupted before waiting' }
      if ($null -eq $state.waitHistory) { $state | Add-Member -NotePropertyName waitHistory -NotePropertyValue @() }
      $state.waitHistory = @($state.waitHistory) + @([ordered]@{ atUtc = $now.ToString('o'); priorStatus = [string]$state.status; priorReason = $state.stopReason })
      $state.status = $WaitStatus
      $state.stopReason = $Reason
      Add-Event $state 'waiting' @{ taskId = $null; detail = "$WaitStatus`: $Reason" }
    }
    'usage-check' {
      $usage = $usageSnapshot
      Set-UsagePreflight $state $usage ($now.ToString('o'))
      Add-Event $state 'usage_checked' @{ taskId = $null; detail = "$($usage.status); source=$($usage.source)" }
    }
    'attach-runner' {
      if ($RunnerProcessId -le 0 -or [string]::IsNullOrWhiteSpace($RunnerStartedAtUtc)) { throw 'Runner process identity is required' }
      if ($null -eq $state.currentCycle -or [string]$state.currentCycle.taskId -ne $TaskId) { throw 'Runner does not match the active task' }
      if (-not (Test-ProcessIdentity $RunnerProcessId $RunnerStartedAtUtc) -or (Get-ParentProcessId $PID) -ne $RunnerProcessId) { throw 'Runner identity does not match the calling cycle process' }
      $state.currentCycle | Add-Member -NotePropertyName runnerProcessId -NotePropertyValue $RunnerProcessId -Force
      $state.currentCycle | Add-Member -NotePropertyName runnerStartedAtUtc -NotePropertyValue $RunnerStartedAtUtc -Force
      $state | Add-Member -NotePropertyName activeRunner -NotePropertyValue ([ordered]@{ processId = $RunnerProcessId; startedAtUtc = $RunnerStartedAtUtc }) -Force
      Add-Event $state 'cycle_runner_attached' @{ taskId = $TaskId; detail = "runner=$RunnerProcessId" }
    }
    'ack-stop' {
      if ($null -eq $state.currentCycle -or [string]$state.currentCycle.taskId -ne $TaskId -or -not $state.currentCycle.stopRequested) { throw 'No matching stop request is awaiting acknowledgement' }
      if (-not (Test-RunnerOwnsTransition $state.activeRunner)) { throw 'Only the attached cycle runner can acknowledge its stop' }
      $state.interruptedCycles = @($state.interruptedCycles) + @([ordered]@{ taskId = $TaskId; interruptedAtUtc = $now.ToString('o') })
      $detail = [string]$state.currentCycle.stopReason
      $state.currentCycle = $null
      $state.status = 'stopped'
      Add-Event $state 'cycle_interrupted' @{ taskId = $TaskId; detail = 'runner acknowledged stop; task will not be replayed' }
      Add-Event $state 'stopped' @{ taskId = $TaskId; detail = $detail }
    }
  }
  Commit-Transition $state
  Read-State | ConvertTo-Json -Depth 20
} finally {
  if ($null -ne $lock) { $lock.Dispose() }
}
