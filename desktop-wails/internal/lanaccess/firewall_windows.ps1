$ErrorActionPreference = 'Stop'
$env:PSModulePath = [IO.Path]::Combine($PSHOME, 'Modules')
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$request = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('__XCSAVE_DATA__')) | ConvertFrom-Json
$events = @{}
$mapping = $null
$view = $null
$app = $null
$created = @()
$stage = 'open-channel'
$failed = $false

function Write-Diagnostic($phase, $record) {
    if (!$view) { return }
    $text = $record.Exception.Message
    if ($text.Length -gt 700) { $text = $text.Substring(0, 700) }
    $json = @{ stage = $phase; message = $text; code = [long]$record.Exception.HResult } | ConvertTo-Json -Compress
    $bytes = [Text.Encoding]::UTF8.GetBytes($json)
    if ($bytes.Length -le 4092) {
        $view.WriteArray(4, $bytes, 0, $bytes.Length)
        $view.Write(0, [int]$bytes.Length)
        $view.Flush()
    }
}

function Test-OwnerAlive($ownerId, $started) {
    $owner = $null
    try {
        $owner = [Diagnostics.Process]::GetProcessById([int]$ownerId)
        return !$owner.HasExited -and $owner.StartTime.ToFileTimeUtc() -eq [long]$started
    } catch [ArgumentException] { return $false }
    catch { return $true }
    finally { if ($owner) { $owner.Dispose() } }
}

try {
    foreach ($label in @('ready', 'stop', 'done', 'failed')) {
        $events[$label] = [Threading.EventWaitHandle]::OpenExisting($request.channel + '.' + $label)
    }
    $mapping = [IO.MemoryMappedFiles.MemoryMappedFile]::OpenExisting($request.channel + '.result')
    $view = $mapping.CreateViewAccessor(0, 4096, [IO.MemoryMappedFiles.MemoryMappedFileAccess]::ReadWrite)
    $stage = 'verify-app'
    $app = [Diagnostics.Process]::GetProcessById([int]$request.pid)
    if ($app.StartTime.ToFileTimeUtc() -ne [long]$request.started -or
        ![String]::Equals($app.MainModule.FileName, $request.program, [StringComparison]::OrdinalIgnoreCase)) {
        throw 'The xcsave process changed or exited. Reopen xcsave and try again.'
    }
    Write-Host 'xcsave - allow local network access'
    Write-Host ('Application: ' + $request.program)
    Write-Host 'This window stays open while xcsave runs. Its temporary rules are removed on exit.'
    $stage = 'load-netsecurity'
    Import-Module NetSecurity -ErrorAction Stop
    $stage = 'cleanup-interrupted-session'
    $oldRules = @(Get-NetFirewallRule -PolicyStore PersistentStore -Name 'xcsave.LAN.v*' -ErrorAction SilentlyContinue)
    foreach ($rule in $oldRules) {
        if ($rule.Group -ne $request.group -or $rule.Name -notmatch '^xcsave\.LAN\.v[12]\.(\d+)\.(\d+)\.([a-f0-9]{32})\.(TCP|UDP)$') { continue }
        $ownerId = $Matches[1]
        $ownerStart = $Matches[2]
        $filter = $rule | Get-NetFirewallApplicationFilter -ErrorAction Stop
        if (![String]::Equals($filter.Program, $request.program, [StringComparison]::OrdinalIgnoreCase)) { continue }
        if (!(Test-OwnerAlive $ownerId $ownerStart)) { $rule | Remove-NetFirewallRule -ErrorAction Stop }
    }
    $workerStart = [Diagnostics.Process]::GetCurrentProcess().StartTime.ToFileTimeUtc()
    $token = ($request.channel -split '\.')[-1]
    foreach ($protocol in @('TCP', 'UDP')) {
        $stage = 'add-' + $protocol.ToLowerInvariant()
        $name = 'xcsave.LAN.v2.' + $PID + '.' + $workerStart + '.' + $token + '.' + $protocol
        $created += $name
        $ports = if ($protocol -eq 'TCP') { @('1004', '1005') } else { @('1006') }
        New-NetFirewallRule -PolicyStore PersistentStore -Name $name -Group $request.group -DisplayName ('xcsave temporary LAN (' + $protocol + ')') -Program $request.program -Protocol $protocol -LocalPort $ports -RemoteAddress LocalSubnet -Direction Inbound -Action Allow -Profile Any -Enabled True -EdgeTraversalPolicy Block -ErrorAction Stop | Out-Null
    }
    $stage = 'verify-rules'
    foreach ($name in $created) {
        $rule = Get-NetFirewallRule -PolicyStore PersistentStore -Name $name -ErrorAction Stop
        $application = $rule | Get-NetFirewallApplicationFilter -ErrorAction Stop
        if ($rule.Enabled -ne 'True' -or $rule.Direction -ne 'Inbound' -or $rule.Action -ne 'Allow' -or
            ![String]::Equals($application.Program, $request.program, [StringComparison]::OrdinalIgnoreCase)) {
            throw 'Windows did not retain the requested xcsave rule.'
        }
    }
    $stage = 'ready'
    [void]$events.ready.Set()
    Write-Host 'READY: TCP 1004/1005, UDP 1006; current application, LocalSubnet only.' -ForegroundColor Green
    while (!$events.stop.WaitOne(500) -and !$app.HasExited) {}
} catch {
    $failed = $true
    Write-Diagnostic $stage $_
    Write-Host ('FAILED [' + $stage + ']: ' + $_.Exception.Message) -ForegroundColor Red
} finally {
    foreach ($name in $created) {
        try {
            $existing = Get-NetFirewallRule -PolicyStore PersistentStore -Name $name -ErrorAction SilentlyContinue
            if ($existing) { $existing | Remove-NetFirewallRule -ErrorAction Stop }
        }
        catch {
            $failed = $true
            Write-Diagnostic 'cleanup' $_
            Write-Host ('CLEANUP FAILED: ' + $_.Exception.Message) -ForegroundColor Red
        }
    }
    if ($failed -and $events.failed) { [void]$events.failed.Set() }
    if ($events.done) { [void]$events.done.Set() }
    if ($view) { $view.Dispose() }
    if ($mapping) { $mapping.Dispose() }
    if ($app) { $app.Dispose() }
    foreach ($event in $events.Values) { $event.Dispose() }
}
if ($failed) { Start-Sleep -Seconds 2; exit 1 }
Write-Host 'Temporary xcsave rules removed.'
