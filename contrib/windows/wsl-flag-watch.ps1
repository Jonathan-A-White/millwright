# millwright: keep the desktop's WSL up by itself, and restart or compact it
# without a visit to the desk (mw-gq6.1039, mw-6ww.185.3). WSL on the desktop is
# sealed from Windows (interop and /mnt/c off), so nothing inside it can start a
# Windows program. This runs OUTSIDE it, as ONE scheduled task of the Windows user
# that owns the distro, at startup and every 2 minutes, WITH NOBODY SIGNED IN (a
# task of logon type S4U: no password stored). It replaces the tasks
# millwright-wsl-keeper, millwright-wsl-watchdog and the logon task that started WSL.
# Everything of WSL's it reads or writes goes through wsl.exe, never the per-user WSL share
# (a task with no session has no per-user share).
#
# Each tick, BEFORE it looks at the flag, it first sweeps what WSL leaves in the owner's
# %TEMP% (below), then keeps WSL up, and does at most ONE act:
#   down until T      (see 'down' below) nothing is asked of WSL, nothing started;
#                     once T has passed WSL is started again: 'down: started again'
#   not running       a distro 'wsl.exe -l --running' does not list is started:
#                     'not running: started'
#   hung              a distro that fails, or does not answer 'wsl.exe -d <distro>
#                     --exec true' in 40 seconds, on two ticks in a row is shut down
#                     and started again: 'hung: restarted'
#   drive full        when WSL still will not start after that and the vhdx's drive has
#                     under 2 GB free, nothing inside can trim, so the task frees the
#                     drive itself (mw-6ww.185.4): detach the vhdx if it is attached,
#                     diskpart compact it, start WSL, fstrim -av as root, shut WSL down,
#                     compact again, start WSL. At most once in 6 hours (the stamp
#                     drive-freed-at beside the log), and never when WSL answers. One
#                     act, 'drive full: freed (vhdx A GB -> B GB; D: free X GB -> Y GB)'
#                     or 'drive full: failed: ...'; `mw doctor windows-state` is faulty
#                     for 24 hours after it: a filled drive is never healed in silence.
# To start the distro it runs 'wsl.exe -d <distro> --exec sleep infinity' as a
# process of its own (Win32_Process.Create, so that the task's job object does not
# end it with the tick): that process holds the distro up.
# Every act is one line, '<UTC time> <what>: <outcome>', written into the file
# windows-acts beside the flag once WSL answers (until then it waits in a file
# beside the log); `mw doctor windows-state` names the newest act of the last 24
# hours. After a good tick the task writes last-good-tick beside the log: the
# install line waits for it, then removes the keeper and the watchdog.
#
#   wsl-flag content   action
#   restart            wsl --shutdown, then start the distro as above
#   compact            fstrim -av inside, wsl --shutdown, diskpart compact of the
#                      vhdx (attach readonly / compact / detach), then start it
#   inventory          read only: write windows-inventory.txt beside the flag (the
#                      state lines, the sleeps, wakes and shutdowns of the last 7
#                      days from the System log in UTC, each physical disk, the
#                      last 40 lines of this task's log); nothing is changed
#   down <seconds>     300 to 86400 only: shut WSL down, start nothing until that
#                      long has passed ('down until T' in the log), then start it
#                      again and write the act; the end is kept in a file beside
#                      the log, so a restart of Windows does not forget it
#   shrink             once: make the Linux disk smaller than its Windows drive, so the
#                      vhdx can never outgrow it (mw-6ww.185.5). The size N is the one the
#                      install line kept in shrink-gb beside the log (mw host wsl-flag
#                      --install-line --shrink-gb N): never from inside WSL. It refuses,
#                      leaving WSL as it is, unless WSL is 2.5 or later, N GB is under 80% of
#                      the drive's size and the Linux root's used bytes are under 70% of N GB;
#                      then 'wsl --shutdown', 'wsl --manage <distro> --resize <N>GB', start;
#                      the result holds the tool's last lines and df's size of / before and
#                      after. A failure starts WSL again and says 'failed: ...'.
#   anything else      ignored and logged
#
# The sweep (mw-6ww.185.41), first thing in every tick, even when WSL will not answer (a full
# C: is what keeps it from starting): WSL makes a swap.vhdx of 8 GB or so in a GUID folder of
# %TEMP% at each start and a killed WSL leaves the old one, and every crash of a Linux
# program leaves a dump in %TEMP%\wsl-crashes. A swap.vhdx that no running WSL holds open (it
# is opened with no sharing: a file that is in use cannot be) is removed, and its GUID folder
# when that is empty, and so is a wsl-crashes\*.dmp over 7 days old. When it freed anything
# it writes ONE act, 'temp swept: freed <N> bytes (...)', as an act of its own beside the
# tick's one. Nothing else is touched: the distro's own folder (ext4.vhdx) is never in it.
# After a good tick it also unregisters the tasks it replaces: millwright-wsl-keeper,
# millwright-wsl-watchdog, millwright-restart-wsl and the old logon task (Remove-OldTasks).
#
# The flag is deleted BEFORE acting. After WSL is back the outcome and the time
# are written to wsl-flag.result beside it: '<UTC time> <action> ok|failed: ...'.
# `mw host wsl-flag restart|compact|inventory|down --for D` writes the flag (the
# first three then wait for that file, the inventory for windows-inventory.txt) and
# `mw host wsl-flag --install-line` prints the one admin-PowerShell line that
# installs this file and registers the task. Every tick, before it looks at the
# flag, it also writes two files beside it. windows-drive-free is one line,
# '<drive> <free bytes> <unix seconds>': the free space of the vhdx's drive,
# which nothing inside WSL can read; the wsl-drive-free check of `mw doctor`
# alarms under 5 GB (mw-gq6.1366). windows-state is one 'key value' line each of
# what is true of the Windows side (the time, this script's SHA-256, the boot
# time, a restart pending, the vhdx's drive and size, C: free, memory, the AC
# standby timeout, the WSL version, every 'millwright' task, each disk's health,
# .wslconfig); the windows-state check of `mw doctor` reads it and names what is
# wrong (mw-6ww.185.2). Log and the files of its own: %ProgramData%\millwright\
# Way back: Unregister-ScheduledTask -TaskName millwright-wsl-flag-watch -Confirm:$false;
#           Remove-Item "$env:ProgramData\millwright\wsl-flag-watch.ps1"   (no WSL change)
#
# -TempRoot is the folder the sweep reads (the owner's %TEMP% by default; a dry run sweeps
# only the folder it is given, and then really removes from that folder).
#
# -StateDryRun prints the state lines and does nothing else: no file is written
# and no directory made. -DryRun runs -Ticks ticks (default 1) against a stand-in
# for wsl.exe and diskpart and prints what each would do, writing nothing: -Assume
# running (WSL answers), stopped (not running), hung (listed, never answers), down
# (the flag holds 'down' -DownFor seconds on the first tick) or full (WSL will not
# start until the vhdx is compacted; -DriveFreeGB is the drive's free space, default
# 100, -FreedHoursAgo that many hours since the drive was last freed, -AssumeAttached
# a vhdx left attached). A drive it does not free prints 'not freeing: <why>'. For the
# shrink, -FlagWord shrink puts that word in the flag on the first tick, -ShrinkGB N is the
# installed size (none by default), -WslVersion, -DriveSizeGB, -RootSizeGB and -RootUsedGB
# are what the stand-ins say, and -ResizeFails makes the resize fail. -ShowVhdx prints the
# vhdx path resolved from the registry key -LxssRoot (the user's Lxss key by default) and
# stops. The tests run both
# under Windows PowerShell 5.1.

param([switch]$StateDryRun,
      [switch]$DryRun,
      [ValidateSet('running', 'stopped', 'hung', 'down', 'full')][string]$Assume = 'running',
      [ValidateRange(1, 20)][int]$Ticks = 1,
      [int]$DownFor = 600,
      [double]$DriveFreeGB = 100,
      [double]$FreedHoursAgo = 0,
      [switch]$AssumeAttached,
      [string]$FlagWord = '',
      [int]$ShrinkGB = 0,
      [string]$WslVersion = '3.0.3.0',
      [double]$DriveSizeGB = 286,
      [double]$RootSizeGB = 1007,
      [double]$RootUsedGB = 150,
      [switch]$ResizeFails,
      [switch]$ShowVhdx,
      [string]$LxssRoot = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Lxss',
      [string]$TempRoot = '')
$env:WSL_UTF8 = '1'
$distro    = 'Ubuntu-24.04'
$wslUser   = 'jwhite'
$wslDir    = '/home/jwhite/.local/state/mw'
$flag      = "$wslDir/wsl-flag"
$driveFree = "$wslDir/windows-drive-free"
$stateFile = "$wslDir/windows-state"
$inventory = "$wslDir/windows-inventory.txt"
$result    = "$wslDir/wsl-flag.result"
$actsFile  = "$wslDir/windows-acts"
$installed = "$env:ProgramData\millwright\wsl-flag-watch.ps1"
# the folder the sweep reads: the one it was given, else the owner's %TEMP% (none in a dry run)
$sweepRoot = if ($TempRoot) { $TempRoot } elseif ($DryRun) { '' } elseif ($env:TEMP) { $env:TEMP } else { "$env:LOCALAPPDATA\Temp" }
# The vhdx is where the registry says the distro lives: the Lxss key of this user whose
# DistributionName is the distro, its BasePath + '\ext4.vhdx' (a '\\?\' prefix cut); the
# desktop's own path is only the fallback when no key matches (mw-gq6.1819).
function Resolve-Vhdx([string]$Root, [string]$Name, [string]$Fallback) {
    try {
        foreach ($key in @(Get-ChildItem -LiteralPath $Root -ErrorAction Stop)) {
            try {
                $props = Get-ItemProperty -LiteralPath $key.PSPath -ErrorAction Stop
                $base = [string]$props.BasePath
                if ($props.DistributionName -eq $Name -and $base) {
                    if ($base.StartsWith('\\?\')) { $base = $base.Substring(4) }
                    return ($base.TrimEnd('\') + '\ext4.vhdx')
                }
            } catch { }
        }
    } catch { }
    return $Fallback
}
$vhdx      = Resolve-Vhdx $LxssRoot $distro 'D:\wsl\Ubuntu-24.04\ext4.vhdx'
if ($ShowVhdx) { $vhdx; return }
$logDir    = "$env:ProgramData\millwright"
$log       = "$logDir\wsl-flag-watch.log"
$script:skew = 0
function Now-Utc { (Get-Date).ToUniversalTime().AddSeconds($script:skew) }
function Now { (Now-Utc).ToString('yyyy-MM-ddTHH:mm:ss') + 'Z' }

# Run a native command (wsl.exe) with a time limit, so a frozen WSL cannot hold this task:
# $cmd is the program and its arguments as one command line, $stdin its input when given.
# A command still running at the limit is killed. Returns Done (it ended in time), Code
# (its exit code) and Out (what it printed, with no NUL: wsl.exe may print UTF-16).
function Run-Native([string]$cmd, [int]$seconds, [string]$stdin) {
    if ($DryRun) { return (Wsl-StandIn $cmd) }
    $exe, $arguments = $cmd -split ' ', 2
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $exe
    $psi.Arguments = "$arguments"
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardInput = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.StandardOutputEncoding = [Text.Encoding]::UTF8
    $p = $null
    try { $p = [Diagnostics.Process]::Start($psi) } catch { return @{ Done = $true; Code = -1; Out = "$($_.Exception.Message)" } }
    $out = $p.StandardOutput.ReadToEndAsync()
    $err = $p.StandardError.ReadToEndAsync()
    $ms = $seconds * 1000
    try {
        if ($stdin) {
            $bytes = (New-Object Text.UTF8Encoding $false).GetBytes($stdin)
            $w = $p.StandardInput.BaseStream.WriteAsync($bytes, 0, $bytes.Length)
            if (-not $w.Wait($ms)) { throw 'the input was not taken in time' }
        }
        $p.StandardInput.Close()
    } catch { try { $p.Kill() } catch { }; return @{ Done = $false; Code = -1; Out = '' } }
    if (-not $p.WaitForExit($ms)) { try { $p.Kill() } catch { }; return @{ Done = $false; Code = -1; Out = '' } }
    $p.WaitForExit()
    return @{ Done = $true; Code = $p.ExitCode; Out = ("$($out.Result)" -replace "`0", '') }
}

# One value of the state: what the block prints, or 'unknown' when it fails or prints nothing.
function Value($block) {
    try { $v = & $block; if ($null -eq $v -or "$v".Trim() -eq '') { return 'unknown' }; return "$v".Trim() } catch { return 'unknown' }
}

function Restart-Pending {
    foreach ($k in @('HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired',
                     'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending')) {
        if (Test-Path -LiteralPath $k) { return $true }
    }
    return $false
}

# The state of the Windows side, one 'key value' line each. With $persist it keeps
# when a restart was first seen pending in a file of its own beside the log; with
# none (the dry run) it writes nothing.
function Get-WindowsStateLines($persist) {
    $lines = New-Object System.Collections.Generic.List[string]
    $lines.Add("time $(Now)")
    $self = if ($PSCommandPath) { $PSCommandPath } else { $installed }
    $hash = Value { if (Test-Path -LiteralPath $self) { (Get-FileHash -Algorithm SHA256 -LiteralPath $self).Hash } else { 'none' } }
    $lines.Add("script_sha256 $hash")
    $boot = Value { (Get-CimInstance Win32_OperatingSystem).LastBootUpTime.ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ss') + 'Z' }
    $lines.Add("boot_time $boot")
    $pending = $false
    try { $pending = Restart-Pending } catch { }
    $sinceFile = "$logDir\restart-pending-since.txt"
    $since = 'none'
    if ($pending) {
        $first = $null
        try { if (Test-Path -LiteralPath $sinceFile) { $first = ([IO.File]::ReadAllText($sinceFile)).Trim() } } catch { }
        # a file older than the last boot is from a restart that has since happened
        if (-not $first -or ($boot -ne 'unknown' -and $first -lt $boot)) {
            $first = Now
            if ($persist) { try { [IO.File]::WriteAllText($sinceFile, $first) } catch { } }
        }
        $since = $first
    } elseif ($persist) {
        try { [IO.File]::Delete($sinceFile) } catch { }
    }
    $lines.Add("restart_pending $(if ($pending) { 'yes' } else { 'no' })")
    $lines.Add("restart_pending_since $since")
    $letter = (Split-Path -Qualifier $vhdx).TrimEnd(':')
    $vd = Value { $d = Get-PSDrive $letter -ErrorAction Stop; $letter + ' ' + ($d.Used + $d.Free) + ' ' + $d.Free }
    $lines.Add("vhdx_drive $vd")
    $cfree = Value { $sys = if ($env:SystemDrive) { $env:SystemDrive.TrimEnd(':') } else { 'C' }; (Get-PSDrive $sys -ErrorAction Stop).Free }
    $lines.Add("c_free $cfree")
    $vsize = Value { if (Test-Path -LiteralPath $vhdx) { (Get-Item -LiteralPath $vhdx).Length } else { 'missing' } }
    $lines.Add("vhdx_size $vsize")
    $mtotal = Value { [int64](Get-CimInstance Win32_OperatingSystem).TotalVisibleMemorySize * 1024 }
    $lines.Add("memory_total $mtotal")
    $mfree = Value { [int64](Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory * 1024 }
    $lines.Add("memory_free $mfree")
    # the last two 0x values of the query are the AC and DC setting, in seconds
    $standby = Value {
        $q = powercfg /q SCHEME_CURRENT SUB_SLEEP STANDBYIDLE | Out-String
        $hex = @([regex]::Matches($q, '0x[0-9a-fA-F]+') | ForEach-Object { $_.Value })
        [Convert]::ToInt64($hex[$hex.Count - 2].Substring(2), 16)
    }
    $lines.Add("ac_standby_timeout $standby")
    $wslv = Value {
        $r = Run-Native 'wsl.exe --version' 20 $null
        $first = ("$($r.Out)" -split "[\r\n]+" | Where-Object { $_.Trim() } | Select-Object -First 1)
        if ($r.Done -and "$first" -match '(\d+(\.\d+)+)') { $Matches[1] }
    }
    $lines.Add("wsl_version $wslv")
    try {
        foreach ($t in @(Get-ScheduledTask -ErrorAction Stop | Where-Object { $_.TaskName -like '*millwright*' })) {
            $i = Get-ScheduledTaskInfo -TaskName $t.TaskName -TaskPath $t.TaskPath -ErrorAction SilentlyContinue
            $lines.Add("task $($t.TaskName)|$($t.State)|$($i.LastTaskResult)|$($t.Principal.LogonType)")
        }
    } catch { $lines.Add("task unknown|unknown|unknown|unknown") }
    try {
        foreach ($d in @(Get-PhysicalDisk -ErrorAction Stop)) { $lines.Add("disk $($d.FriendlyName)|$($d.MediaType)|$($d.HealthStatus)") }
    } catch { }
    $cfg = @{}
    try {
        $prof = if ($env:USERPROFILE) { $env:USERPROFILE } else { "$env:SystemDrive\Users\$env:USERNAME" }
        $cfgPath = Join-Path $prof '.wslconfig'
        if (Test-Path -LiteralPath $cfgPath) {
            foreach ($l in [IO.File]::ReadAllLines($cfgPath)) {
                if ($l -match '^\s*(memory|processors|swap)\s*=\s*(.+?)\s*(#.*)?$') { $cfg[$Matches[1].ToLower()] = $Matches[2] }
            }
        }
    } catch { }
    $lines.Add("wslconfig_memory $(if ($cfg.memory) { $cfg.memory } else { 'unset' })")
    $lines.Add("wslconfig_processors $(if ($cfg.processors) { $cfg.processors } else { 'unset' })")
    $lines.Add("wslconfig_swap $(if ($cfg.swap) { $cfg.swap } else { 'unset' })")
    return $lines.ToArray()
}

if ($StateDryRun) { Get-WindowsStateLines $false | ForEach-Object { $_ }; return }

# What kind of power event a System log event is, or $null when it is none of them.
function Event-Kind($e) {
    $p = "$($e.ProviderName)"
    if ($e.Id -eq 42 -and $p -like '*Kernel-Power*') { return 'sleep' }
    if ($e.Id -eq 1 -and $p -like '*Power-Troubleshooter*') { return 'wake' }
    if ($e.Id -eq 1074 -or $e.Id -eq 6006) { return 'shutdown' }
    if (($e.Id -eq 41 -and $p -like '*Kernel-Power*') -or $e.Id -eq 6008) { return 'unexpected-shutdown' }
    return $null
}

# The long, read-only form of the state: the state lines, the sleeps, wakes,
# shutdowns and unexpected shutdowns of the last 7 days in UTC, each physical
# disk, and the last 40 lines of this task's log.
function Get-Inventory {
    $o = New-Object System.Collections.Generic.List[string]
    $o.Add('== state ==')
    foreach ($l in @(Get-WindowsStateLines $true)) { $o.Add($l) }
    $o.Add('== sleeps, wakes, shutdowns and unexpected shutdowns of the last 7 days (UTC) ==')
    try {
        $events = @(Get-WinEvent -FilterHashtable @{ LogName = 'System'; Id = 1, 42, 41, 1074, 6006, 6008; StartTime = (Get-Date).AddDays(-7) } -ErrorAction Stop | Sort-Object TimeCreated)
        foreach ($e in $events) {
            $kind = Event-Kind $e
            if (-not $kind) { continue }
            $msg = ("$($e.Message)" -split "[\r\n]+")[0]
            if ($msg.Length -gt 120) { $msg = $msg.Substring(0, 120) }
            $o.Add("$($e.TimeCreated.ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ss'))Z $kind id=$($e.Id) $msg")
        }
    } catch { $o.Add("none found, or the System log could not be read: $($_.Exception.Message)") }
    $o.Add('== physical disks ==')
    try {
        foreach ($d in @(Get-PhysicalDisk -ErrorAction Stop)) {
            $o.Add("$($d.FriendlyName) MediaType=$($d.MediaType) HealthStatus=$($d.HealthStatus) OperationalStatus=$($d.OperationalStatus -join ',') Size=$($d.Size)")
        }
    } catch { $o.Add("the disks could not be read: $($_.Exception.Message)") }
    $o.Add('== the last 40 lines of this task''s log ==')
    try { if (Test-Path -LiteralPath $log) { foreach ($l in @(Get-Content -LiteralPath $log -Tail 40)) { $o.Add("$l") } } } catch { }
    return $o.ToArray()
}

if ($DryRun) {
    $script:dryUp = ($Assume -ne 'stopped' -and $Assume -ne 'full'); $script:dryCured = $false; $script:tick = 0
    $script:dryCompacted = $false; $script:dryVhdx = [int64](300GB); $script:dryFree = [int64]($DriveFreeGB * 1GB)
    $script:dryRootSize = [int64]($RootSizeGB * 1GB)
}
$script:mem = @{}
if ($DryRun -and $ShrinkGB -gt 0) { $script:mem['shrink-gb'] = "$ShrinkGB" }
if ($DryRun -and $FreedHoursAgo -gt 0) { $script:mem['drive-freed-at'] = (Now-Utc).AddHours(-$FreedHoursAgo).ToString('yyyy-MM-dd''T''HH:mm:ss') + 'Z' }

function Say([string]$m) { if ($DryRun) { Write-Host $m } }
function Pause([int]$seconds) { if (-not $DryRun) { Start-Sleep $seconds } }

function Log($m) {
    if ($DryRun) { Write-Host "log $m"; return }
    try { "$(Now) $m" | Add-Content -LiteralPath $log } catch { }
}

# The stand-in for wsl.exe of a dry run: what a distro that is stopped, answering or hung
# would reply to the commands the tick sends; it prints each command it is sent.
function Wsl-StandIn([string]$cmd) {
    Write-Host "DRYRUN $cmd"
    if ($cmd -match '--shutdown') { $script:dryUp = $false; $script:dryCured = $true; return @{ Done = $true; Code = 0; Out = '' } }
    if ($cmd -match '-l --running') { return @{ Done = $true; Code = 0; Out = $(if ($script:dryUp) { $distro } else { '' }) } }
    if ($cmd -match '--exec true') {
        $ok = $script:dryUp -and ($Assume -ne 'hung' -or $script:dryCured)
        return @{ Done = $true; Code = $(if ($ok) { 0 } else { 1 }); Out = '' }
    }
    if ($cmd -match '--version') { return @{ Done = $true; Code = 0; Out = "WSL version: $WslVersion`nKernel version: 6.6.87.2-1" } }
    if ($cmd -match 'df -B1') {
        return @{ Done = $true; Code = 0; Out = "1B-blocks         Used`n$([int64]$script:dryRootSize) $([int64]($RootUsedGB * 1GB))" }
    }
    if ($cmd -match '--manage .* --resize (\d+)GB') {
        if ($ResizeFails) { return @{ Done = $true; Code = 1; Out = "Resizing the disk...`nError code: Wsl/Service/E_FAIL" } }
        $script:dryRootSize = [int64]([int]$Matches[1] * 1GB)
        return @{ Done = $true; Code = 0; Out = "Resizing the disk...`nThe operation completed successfully." }
    }
    return @{ Done = $true; Code = 0; Out = '' }
}

# The files of this task's own, beside its log (on Windows): what it keeps between ticks.
function Store-Get([string]$name) {
    if ($DryRun) { return $script:mem[$name] }
    try { $f = Join-Path $logDir $name; if (Test-Path -LiteralPath $f) { return [IO.File]::ReadAllText($f) } } catch { }
    return $null
}
function Store-Set([string]$name, [string]$text) {
    if ($DryRun) { $script:mem[$name] = $text; return }
    try { [IO.File]::WriteAllText((Join-Path $logDir $name), $text) } catch { }
}
function Store-Del([string]$name) {
    if ($DryRun) { $script:mem.Remove($name); return }
    try { [IO.File]::Delete((Join-Path $logDir $name)) } catch { }
}

# A UTC time of the form the files hold, or $null.
function ConvertTo-Utc($text) {
    try { return [DateTime]::ParseExact("$text".Trim(), "yyyy-MM-dd'T'HH:mm:ss'Z'", [Globalization.CultureInfo]::InvariantCulture, [Globalization.DateTimeStyles]::AssumeUniversal -bor [Globalization.DateTimeStyles]::AdjustToUniversal) } catch { return $null }
}

# Files inside WSL, through wsl.exe: the script runs in 'sh -s' as the WSL user and the text
# goes in as base64, so no quoting can break it. A write is whole (a temporary file, then mv).
function B64([string]$text) { return [Convert]::ToBase64String((New-Object Text.UTF8Encoding $false).GetBytes($text)) }
function Wsl-Sh([string]$body, [int]$seconds) { return (Run-Native "wsl.exe -d $distro -u $wslUser --exec sh -s" $seconds $body) }
function Wsl-Write([string]$path, [string]$text) {
    if ($DryRun) { Write-Host "DRYRUN write $path"; return $true }
    $r = Wsl-Sh "set -e`nmkdir -p '$wslDir'`nbase64 -d > '$path.tmp' <<'MW_EOF'`n$(B64 $text)`nMW_EOF`nmv -f '$path.tmp' '$path'`n" 60
    return ($r.Done -and $r.Code -eq 0)
}
function Wsl-Append([string]$path, [string]$text) {
    if ($DryRun) { Write-Host "DRYRUN append $path"; return $true }
    $r = Wsl-Sh "set -e`nmkdir -p '$wslDir'`nbase64 -d >> '$path' <<'MW_EOF'`n$(B64 $text)`nMW_EOF`ntail -n 500 '$path' > '$path.tmp'`nmv -f '$path.tmp' '$path'`n" 60
    return ($r.Done -and $r.Code -eq 0)
}
# The text of a file inside WSL, or $null when it is not there or WSL did not answer.
function Wsl-Read([string]$path) {
    if ($DryRun) {
        if ($path -eq $flag -and $Assume -eq 'down' -and $script:tick -eq 1) { return "down $DownFor" }
        if ($path -eq $flag -and $FlagWord -and $script:tick -eq 1) { return $FlagWord }
        return $null
    }
    $r = Wsl-Sh "if [ -f '$path' ]; then cat '$path'; fi`n" 60
    if (-not $r.Done -or $r.Code -ne 0 -or "$($r.Out)" -eq '') { return $null }
    return "$($r.Out)"
}
function Wsl-Delete([string]$path) {
    if ($DryRun) { Write-Host "DRYRUN delete $path"; return $true }
    $r = Wsl-Sh "rm -f '$path'`n" 30
    return ($r.Done -and $r.Code -eq 0)
}

# One act: a line '<UTC time> <what>: <outcome>'. WSL may be down, so it waits in a file of
# its own until Flush-Acts can write it into windows-acts.
function Act([string]$what, [string]$outcome) {
    $line = "$(Now) ${what}: $outcome"
    if ($DryRun) { Write-Host "act $line"; return }
    Log "act: $line"
    Store-Set 'windows-acts-pending' ("$(Store-Get 'windows-acts-pending')$line`n")
}
function Flush-Acts {
    if ($DryRun) { return }
    $pending = Store-Get 'windows-acts-pending'
    if (-not $pending) { return }
    if (Wsl-Append $actsFile $pending) { Store-Del 'windows-acts-pending' } else { Log 'the acts could not be written into WSL yet; kept for the next tick' }
}

# Remove a file when nothing holds it open: it is opened with no sharing, which a file in use
# cannot be. Returns the bytes it freed, or -1 when the file is held (or could not be removed).
function Remove-IfClosed([string]$path) {
    try {
        $len = [int64](Get-Item -LiteralPath $path -Force -ErrorAction Stop).Length
        $fs = [IO.File]::Open($path, 'Open', 'Read', 'None')
        $fs.Close()
        [IO.File]::Delete($path)
        return $len
    } catch { return [int64]-1 }
}

# The sweep of %TEMP% (mw-6ww.185.41): a swap.vhdx that no running WSL holds open, with its GUID
# folder when empty, and a wsl-crashes dump over 7 days old. One act when it freed anything.
function Sweep-Temp {
    if (-not $sweepRoot) { return }
    $freed = [int64]0; $swaps = 0; $dumps = 0; $held = 0
    try {
        $guid = '^\{?[0-9a-fA-F]{8}-([0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}\}?$'
        foreach ($dir in @(Get-ChildItem -LiteralPath $sweepRoot -Directory -Force -ErrorAction Stop | Where-Object { $_.Name -match $guid })) {
            $f = Join-Path $dir.FullName 'swap.vhdx'
            if (-not (Test-Path -LiteralPath $f -PathType Leaf)) { continue }
            $n = Remove-IfClosed $f
            if ($n -lt 0) { $held++; continue }
            $freed += $n; $swaps++
            try { if (@(Get-ChildItem -LiteralPath $dir.FullName -Force -ErrorAction Stop).Count -eq 0) { [IO.Directory]::Delete($dir.FullName) } } catch { }
        }
        $crashes = Join-Path $sweepRoot 'wsl-crashes'
        if (Test-Path -LiteralPath $crashes -PathType Container) {
            $limit = (Get-Date).ToUniversalTime().AddDays(-7)
            foreach ($d in @(Get-ChildItem -LiteralPath $crashes -Filter '*.dmp' -File -Force -ErrorAction Stop | Where-Object { $_.LastWriteTimeUtc -lt $limit })) {
                $n = Remove-IfClosed $d.FullName
                if ($n -ge 0) { $freed += $n; $dumps++ }
            }
        }
    } catch { Log "the sweep of $sweepRoot failed: $($_.Exception.Message)" }
    if ($freed -gt 0 -or $swaps -gt 0 -or $dumps -gt 0) {
        Act 'temp swept' "freed $freed bytes ($swaps swap files, $dumps crash dumps; $held swap files held open kept)"
    }
}

# The tasks this one replaces, taken away after its first good tick (the install line does the
# keeper and the watchdog too, but a first tick slower than its 3 minutes leaves them).
function Remove-OldTasks {
    foreach ($name in @('millwright-wsl-keeper', 'millwright-wsl-watchdog', 'millwright-restart-wsl', 'Start WSL (millwright)')) {
        if ($DryRun) { Write-Host "DRYRUN unregister task $name"; continue }
        try {
            if (Get-ScheduledTask -TaskName $name -ErrorAction SilentlyContinue) {
                Unregister-ScheduledTask -TaskName $name -Confirm:$false -ErrorAction Stop
                Log "old task unregistered: $name"
            }
        } catch { Log "old task $name could not be unregistered: $($_.Exception.Message)" }
    }
}

# Does the distro answer 'wsl.exe -d <distro> --exec true' within 40 seconds?
function Wsl-Answers {
    $r = Run-Native "wsl.exe -d $distro --exec true" 40 $null
    return ($r.Done -and $r.Code -eq 0)
}
function Wait-WslAnswers([int]$seconds) {
    $until = (Get-Date).AddSeconds($seconds)
    while ($true) {
        if (Wsl-Answers) { return $true }
        if ($DryRun -or (Get-Date) -ge $until) { return $false }
        Pause 5
    }
}
# $true when 'wsl.exe -l --running' lists the distro, $false when it does not, $null when it did not say.
function Wsl-Listed {
    $r = Run-Native 'wsl.exe -l --running -q' 20 $null
    if (-not $r.Done) { return $null }
    foreach ($l in ("$($r.Out)" -split "[\r\n]+")) { if ($l.Trim() -eq $distro) { return $true } }
    return $false
}

# Start the distro and leave a process of it running that holds it up: 'sleep infinity' inside.
# Win32_Process.Create makes it a process of WMI's, so the task's job object does not end it
# when the tick ends; -Plain starts it as a child of this script instead.
function Start-Wsl([switch]$Plain) {
    if ($DryRun) { Write-Host "DRYRUN wsl.exe -d $distro --exec sleep infinity"; if ($Assume -ne 'full' -or $script:dryCompacted) { $script:dryUp = $true }; return }
    if (-not $Plain) {
        try {
            $r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = "`"$env:SystemRoot\System32\wsl.exe`" -d $distro --exec sleep infinity" } -ErrorAction Stop
            if ($r.ReturnValue -eq 0) { return }
            Log "Win32_Process.Create returned $($r.ReturnValue)"
        } catch { Log "Win32_Process.Create failed: $($_.Exception.Message)" }
    }
    try { Start-Process -FilePath wsl.exe -ArgumentList '-d', $distro, '--exec', 'sleep', 'infinity' -WindowStyle Hidden } catch { Log "starting WSL failed: $($_.Exception.Message)" }
}
# Start it and wait for it to answer; if it does not, start it the other way once more.
function Bring-Up {
    Start-Wsl
    if (Wait-WslAnswers 45) { return $true }
    Log 'WSL did not answer 45 seconds after it was started; starting it again as a child of this task'
    Start-Wsl -Plain
    return (Wait-WslAnswers 45)
}

function Gb([double]$bytes) { return [math]::Round($bytes / 1GB, 1) }
function Vhdx-Size {
    if ($DryRun) { return $script:dryVhdx }
    if (Test-Path -LiteralPath $vhdx) { return (Get-Item -LiteralPath $vhdx).Length }
    return 0
}
function Drive-Free {
    if ($DryRun) { return $script:dryFree }
    try { return [int64](Get-PSDrive (Split-Path -Qualifier $vhdx).TrimEnd(':') -ErrorAction Stop).Free } catch { return [int64]::MaxValue }
}

# Run diskpart over the given lines. Returns Code and Out.
function Run-Diskpart([string[]]$lines) {
    $sc = Join-Path $env:TEMP 'mw-wsl-compact.txt'
    $lines | Set-Content -Encoding ASCII $sc
    $o = (diskpart.exe /s $sc 2>&1) -join ' '
    $code = $LASTEXITCODE
    Remove-Item $sc -ErrorAction SilentlyContinue
    return @{ Code = $code; Out = $o }
}

# Release the vhdx when it is left attached (by a hand line that stopped at an error): WSL
# cannot start on an attached disk. Not attached, nothing is run.
function Detach-Vhdx {
    $attached = $true
    if ($DryRun) { $attached = $AssumeAttached.IsPresent }
    else { try { $attached = [bool](Get-DiskImage -ImagePath $vhdx -ErrorAction Stop).Attached } catch { $attached = $true } }
    if (-not $attached) { return }
    if ($DryRun) { Write-Host 'DRYRUN diskpart detach'; return }
    $r = Run-Diskpart @(('select vdisk file="' + $vhdx + '"'), 'detach vdisk', 'exit')
    Log "diskpart detach exit $($r.Code) : $($r.Out)"
}

# Compact the vhdx with WSL shut down: attach readonly, compact, detach. Returns $null when it
# worked, else what failed; after an error it detaches again, as an error stops diskpart's
# script before its own detach.
function Compact-Vhdx {
    if ($DryRun) {
        Write-Host 'DRYRUN diskpart compact'
        $script:dryCompacted = $true
        $script:dryFree += [int64]($script:dryVhdx / 2); $script:dryVhdx = [int64]($script:dryVhdx / 2)
        return $null
    }
    if (-not (Test-Path -LiteralPath $vhdx)) { return "$vhdx not found" }
    $r = Run-Diskpart @(('select vdisk file="' + $vhdx + '"'), 'attach vdisk readonly', 'compact vdisk', 'detach vdisk', 'exit')
    Log "diskpart exit $($r.Code) : $($r.Out)"
    if ($r.Code -ne 0 -or $r.Out -match 'DiskPart has encountered an error') {
        [void](Run-Diskpart @(('select vdisk file="' + $vhdx + '"'), 'detach vdisk', 'exit'))
        return "diskpart exit $($r.Code)"
    }
    return $null
}

# WSL will not start. When the vhdx's drive is full (under 2 GB free) nothing inside can trim, so
# free it from here: detach if attached, compact, start, fstrim as root, shut down, compact, start.
# Never when WSL answers (the caller has just seen it not), and once in 6 hours at most. Returns
# $true when WSL answers at the end.
function Free-FullDrive {
    $letter = (Split-Path -Qualifier $vhdx).TrimEnd(':')
    $free = Drive-Free
    $why = $null
    if ($free -ge 2GB) { $why = "the drive has $(Gb $free) GB free, 2 GB or more" }
    else {
        $last = ConvertTo-Utc (Store-Get 'drive-freed-at')
        if ($last -and ((Now-Utc) - $last).TotalHours -lt 6) { $why = "it was done less than 6 hours ago (at $(Store-Get 'drive-freed-at'))" }
    }
    if ($why) { if ($DryRun) { Say "not freeing: $why" } else { Log "not freeing: $why" }; return $false }

    Log "drive full: $letter has $(Gb $free) GB free and WSL will not start; freeing it"
    # the stamp first, so that a freeing that fails is not tried again every 2 minutes
    Store-Set 'drive-freed-at' (Now)
    $sizeBefore = Vhdx-Size
    Detach-Vhdx
    $failure = Compact-Vhdx
    $up = Bring-Up
    if ($up) {
        $t = Run-Native "wsl.exe -d $distro -u root --exec fstrim -av" 600 $null
        $trim = if ($t.Done) { ("$($t.Out)" -split "[\r\n]+" | Where-Object { $_.Trim() }) -join ' ' } else { 'did not finish in 10 minutes' }
        Log "fstrim exit $($t.Code) : $trim"
        [void](Run-Native 'wsl.exe --shutdown' 60 $null)
        Pause 15
        $second = Compact-Vhdx
        if ($second -and -not $failure) { $failure = $second }
        $up = Bring-Up
    } elseif (-not $failure) { $failure = 'WSL did not start after the compact' }
    $sizes = "vhdx $(Gb $sizeBefore) GB -> $(Gb (Vhdx-Size)) GB; ${letter}: free $(Gb $free) GB -> $(Gb (Drive-Free)) GB"
    if ($failure) { Act 'drive full' "failed: $failure ($sizes)" } else { Act 'drive full' "freed ($sizes)" }
    return $up
}

# Keep WSL up: at most ONE act a tick, before the flag is looked at. Returns $true when WSL
# answers and the rest of the tick may use it.
function Keep-WslUp {
    $acted = $false
    $untilText = "$(Store-Get 'down-until')".Trim()
    if ($untilText) {
        $until = ConvertTo-Utc $untilText
        if ($until -and (Now-Utc) -lt $until) { Say "down: still down until $untilText; nothing is started and WSL is not asked"; return $false }
        Store-Del 'down-until'
        Log "down: over (until $untilText); starting WSL again"
        Say 'down: started again'
        Start-Wsl
        Act 'down' "started again (was down until $untilText)"
        $acted = $true
    }
    if (-not $acted) {
        $listed = Wsl-Listed
        if ($listed -eq $false) {
            Store-Del 'hung-since'
            Start-Wsl
            Act 'not running' 'started'
            $acted = $true
        } elseif (Wsl-Answers) {
            Store-Del 'hung-since'
            Say 'not freeing: the distro answers'
            return $true
        } else {
            $first = ConvertTo-Utc (Store-Get 'hung-since')
            if ($first -and ((Now-Utc) - $first).TotalMinutes -lt 10) {
                Store-Del 'hung-since'
                Log 'hung: no answer on two ticks in a row; wsl.exe --shutdown, then started again'
                [void](Run-Native 'wsl.exe --shutdown' 60 $null)
                Pause 15
                Start-Wsl
                Act 'hung' 'restarted'
                $acted = $true
            } else {
                Store-Set 'hung-since' (Now)
                Log 'hung: WSL did not answer in 40 seconds; looking again next tick'
                return $false
            }
        }
    }
    if (Wait-WslAnswers 45) { return $true }
    Log 'WSL did not answer 45 seconds after it was started; starting it again as a child of this task'
    Start-Wsl -Plain
    if (Wait-WslAnswers 45) { return $true }
    return (Free-FullDrive)
}

# Wait up to 5 minutes for WSL to answer, then write the act and the result file into it.
function Finish($action, $outcome) {
    $line = "$(Now) $action $outcome"
    Act $action $outcome
    if ($DryRun) { Write-Host "result $line" }
    if (-not (Wait-WslAnswers 300)) { Log "$line (WSL did not come back in 5 minutes; result not written)"; return }
    Flush-Acts
    if (Wsl-Write $result "$line`n") { Log $line } else { Log "$line (the result could not be written)" }
}

# One decimal, always: '1007.0'.
function Gb1([double]$bytes) { return ([math]::Round($bytes / 1GB, 1)).ToString('0.0', [Globalization.CultureInfo]::InvariantCulture) }

# The drive's size, in bytes, that holds the vhdx; 0 when it could not be read.
function Drive-Size {
    if ($DryRun) { return [int64]($DriveSizeGB * 1GB) }
    try { $d = Get-PSDrive (Split-Path -Qualifier $vhdx).TrimEnd(':') -ErrorAction Stop; return [int64]($d.Used + $d.Free) } catch { return [int64]0 }
}

# df's size and used bytes of the Linux root, as @{ Size; Used }, or $null when WSL did not say.
function Root-Df {
    $r = Run-Native "wsl.exe -d $distro -u root --exec df -B1 --output=size,used /" 60 $null
    if (-not $r.Done -or $r.Code -ne 0) { return $null }
    $last = ("$($r.Out)" -split "[\r\n]+" | Where-Object { $_.Trim() } | Select-Object -Last 1)
    if ("$last".Trim() -match '^(\d+)\s+(\d+)$') { return @{ Size = [int64]$Matches[1]; Used = [int64]$Matches[2] } }
    return $null
}

# WSL's version as text ('3.0.3.0'), or $null when it did not say.
function Wsl-Version {
    $r = Run-Native 'wsl.exe --version' 20 $null
    $first = ("$($r.Out)" -split "[\r\n]+" | Where-Object { $_.Trim() } | Select-Object -First 1)
    if ($r.Done -and "$first" -match '(\d+(\.\d+)+)') { return $Matches[1] }
    return $null
}

# The flag word shrink (mw-6ww.185.5): refuse, leaving WSL as it is, unless the size was installed
# and WSL, the drive and the root allow it; then shut down, resize, start, and say df's size of /
# before and after. Every outcome goes through Finish, so that the result file answers the flag.
function Invoke-Shrink {
    $nText = "$(Store-Get 'shrink-gb')".Trim()
    if (-not $nText) { Log 'shrink: no size was installed'; Finish 'shrink' 'failed: no size was installed'; return }
    if ($nText -notmatch '^[0-9]{1,5}$' -or [int]$nText -lt 20 -or [int]$nText -gt 16384) {
        Log "shrink: the installed size '$nText' is not a whole number of GB from 20 to 16384"
        Finish 'shrink' "failed: the installed size '$nText' is not a whole number of GB from 20 to 16384"
        return
    }
    $n = [int]$nText
    $why = New-Object System.Collections.Generic.List[string]
    $v = Wsl-Version
    $parsed = $null
    if ($v) { try { $parsed = [version]$v } catch { } }
    if (-not $parsed) { $why.Add("WSL's version could not be read") }
    elseif ($parsed -lt [version]'2.5') { $why.Add("WSL $v is older than 2.5") }
    $driveBytes = Drive-Size
    if ($driveBytes -le 0) { $why.Add("the drive's size could not be read") }
    elseif ($n * 1GB -ge 0.8 * $driveBytes) { $why.Add("$n GB is not under 80% of the drive's $(Gb $driveBytes) GB") }
    $df = Root-Df
    if (-not $df) { $why.Add("df of / could not be read") }
    elseif ($df.Used -ge 0.7 * $n * 1GB) { $why.Add("the Linux root uses $(Gb1 $df.Used) GB, which is not under 70% of $n GB") }
    if ($why.Count -gt 0) {
        $said = $why -join '; '
        Log "shrink: refused: $said"
        Finish 'shrink' "failed: $said; WSL left as it is"
        return
    }
    $before = $df.Size
    Log "shrink: to $n GB (df / $(Gb1 $before) GB, the drive $(Gb $driveBytes) GB)"
    [void](Run-Native 'wsl.exe --shutdown' 60 $null)
    Pause 15
    $r = Run-Native "wsl.exe --manage $distro --resize ${n}GB" 3600 $null
    $tail = if ($r.Done) { ("$($r.Out)" -split "[\r\n]+" | Where-Object { $_.Trim() } | Select-Object -Last 3) -join ' ' } else { 'did not finish in 60 minutes' }
    Log "shrink: resize exit $($r.Code) : $tail"
    $failure = $null
    if (-not $r.Done) { $failure = 'the resize did not finish in 60 minutes' } elseif ($r.Code -ne 0) { $failure = "the resize exit $($r.Code)" }
    $up = Bring-Up
    $after = $null
    if ($up) { $after = Root-Df }
    if ($failure) {
        $started = if ($up) { 'WSL started again' } else { 'WSL did not start again' }
        Finish 'shrink' "failed: ${failure}: $tail; $started"
    } elseif (-not $after) {
        Finish 'shrink' "failed: the resize ended well ($tail) but df of / could not be read after it; WSL did not answer"
    } else {
        Finish 'shrink' "ok: df / $(Gb1 $before) GB -> $(Gb1 $after.Size) GB: $tail"
    }
}

function Invoke-Tick {
    if ($DryRun) { Write-Host "tick $($script:tick)" } else { New-Item -ItemType Directory -Force $logDir | Out-Null }
    Sweep-Temp
    $kept = Keep-WslUp
    if (-not $kept) { return 0 }
    Flush-Acts

    # Report the vhdx drive's free space into WSL (a failure is logged, never fatal).
    if ($DryRun) { Write-Host 'DRYRUN report windows-drive-free and windows-state into WSL'; Remove-OldTasks }
    else {
        try {
            $letter = (Split-Path -Qualifier $vhdx).TrimEnd(':')
            $report = "$($letter): $((Get-PSDrive $letter -ErrorAction Stop).Free) $([DateTimeOffset]::UtcNow.ToUnixTimeSeconds())"
            if (-not (Wsl-Write $driveFree "$report`n")) { Log 'the drive-free report did not get written' }
        } catch { Log "the drive-free report failed: $($_.Exception.Message)" }

        # Report the Windows side's state into WSL (a failure is logged, never fatal).
        try {
            $windowsState = (@(Get-WindowsStateLines $true) -join "`n") + "`n"
            if (Wsl-Write $stateFile $windowsState) { Store-Set 'last-good-tick' (Now); Remove-OldTasks } else { Log 'the state report did not get written' }
        } catch { Log "the state report failed: $($_.Exception.Message)" }
    }

    $want = Wsl-Read $flag
    if ($null -eq $want) { return 0 }
    $want = $want.Trim()

    # Delete the flag first, so that one request is one action.
    if (-not (Wsl-Delete $flag)) { Log 'could not delete the flag; not acting'; return 1 }

    $downSeconds = 0
    if ($want -match '^down ([0-9]{1,6})$') { $downSeconds = [int]$Matches[1] }
    $isDown = ($downSeconds -ge 300 -and $downSeconds -le 86400)
    if (-not $isDown -and $want -ne 'restart' -and $want -ne 'compact' -and $want -ne 'inventory' -and $want -ne 'shrink') {
        $shown = if ($want.Length -gt 40) { $want.Substring(0, 40) } else { $want }
        Log "ignored flag content: '$shown'"
        [void](Wsl-Write $result "$(Now) ignored: the flag held '$shown'`n")
        return 0
    }

    if ($want -eq 'inventory') {
        Log 'inventory: begin'
        try {
            $text = (@(Get-Inventory) -join "`n") + "`n"
            if (-not (Wsl-Write $inventory $text)) { throw 'the write into WSL did not finish' }
            Log 'inventory: written'
            [void](Wsl-Write $result "$(Now) inventory ok`n")
            return 0
        } catch {
            Log "inventory failed: $($_.Exception.Message)"
            [void](Wsl-Write $result "$(Now) inventory failed: $($_.Exception.Message)`n")
            return 1
        }
    }

    if ($isDown) {
        # shut WSL down and start nothing until the end, which a file of this task's own keeps
        $untilText = (Now-Utc).AddSeconds($downSeconds).ToString('yyyy-MM-ddTHH:mm:ss') + 'Z'
        Store-Set 'down-until' $untilText
        Log "down: taken, down until $untilText"
        [void](Run-Native 'wsl.exe --shutdown' 60 $null)
        return 0
    }

    if ($want -eq 'shrink') {
        Log 'shrink: begin'
        Invoke-Shrink
        return 0
    }

    Log "${want}: begin"
    if ($want -eq 'restart') {
        [void](Run-Native 'wsl.exe --shutdown' 60 $null)
        Pause 15
        [void](Bring-Up)
        Finish 'restart' 'ok'
        return 0
    }

    # compact
    $before = Vhdx-Size
    $t = Run-Native "wsl.exe -d $distro -u root --exec fstrim -av" 600 $null
    $trim = if ($t.Done) { ("$($t.Out)" -split "[\r\n]+" | Where-Object { $_.Trim() }) -join ' ' } else { 'did not finish in 10 minutes' }
    $trimExit = $t.Code
    Log "fstrim exit $trimExit : $trim"
    [void](Run-Native 'wsl.exe --shutdown' 60 $null)
    Pause 15
    $failure = Compact-Vhdx
    $after = if (Test-Path -LiteralPath $vhdx) { (Get-Item -LiteralPath $vhdx).Length } else { 0 }
    [void](Bring-Up)
    $gb = { param($b) [math]::Round($b / 1GB, 1) }
    $sizes = "vhdx $(& $gb $before) GB -> $(& $gb $after) GB, fstrim exit $trimExit"
    if ($failure) { Finish 'compact' "failed: $failure ($sizes); WSL started again" } else { Finish 'compact' "ok: $sizes" }
    return 0
}

if ($DryRun) {
    for ($i = 1; $i -le $Ticks; $i++) {
        # the clock of a dry run moves 2 minutes a tick, and past the down's end for the third
        if ($i -gt 1) { $script:skew += 120 }
        if ($i -eq 3 -and $Assume -eq 'down') { $script:skew += $DownFor }
        $script:tick = $i
        [void](Invoke-Tick)
    }
    return
}
# the last thing the tick returns is its exit code
$rc = @(Invoke-Tick)
exit [int]$rc[-1]
