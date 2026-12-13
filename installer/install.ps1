# HostDeck installer for Windows.
#
#   Run in an elevated PowerShell:
#   irm https://raw.githubusercontent.com/SAIFontop/HostDeck/main/installer/install.ps1 | iex
#
# Optional environment variables: HOSTDECK_VERSION (default latest), HOSTDECK_PORT (default 8420),
# HOSTDECK_NO_FIREWALL=1.

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$ReleaseBase = if ($env:HOSTDECK_RELEASE_BASE) { $env:HOSTDECK_RELEASE_BASE } else { 'https://github.com/SAIFontop/HostDeck/releases' }
$Version     = if ($env:HOSTDECK_VERSION) { $env:HOSTDECK_VERSION } else { 'latest' }
$Port        = if ($env:HOSTDECK_PORT) { [int]$env:HOSTDECK_PORT } else { 8420 }
$InstallDir  = Join-Path $env:ProgramFiles 'HostDeck'
$DataDir     = Join-Path $env:ProgramData 'HostDeck'
$Exe         = Join-Path $InstallDir 'hostdeck.exe'
$ServiceName = 'HostDeck'

function Say($m)  { Write-Host "==> $m" -ForegroundColor Magenta }
function Warn($m) { Write-Host "!!  $m" -ForegroundColor Yellow }
# throw instead of exit: with "irm | iex" an exit would close the user's PowerShell window.
function Die($m)  { Write-Host "xx  $m" -ForegroundColor Red; throw "HostDeck install failed: $m" }

$principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Die 'Run this in an elevated PowerShell (right-click PowerShell > Run as administrator).'
}
if (-not [Environment]::Is64BitOperatingSystem) { Die 'HostDeck needs 64-bit Windows.' }
if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { Warn 'ARM64 Windows: the x64 build runs under emulation.' }

[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

$File = 'hostdeck-windows-amd64.exe'
$Tmp = Join-Path ([IO.Path]::GetTempPath()) ("hostdeck-" + [guid]::NewGuid())
New-Item -ItemType Directory -Force $Tmp | Out-Null
try {
    Say "Downloading HostDeck ($Version, windows/amd64)"
    $Dl = if ($Version -eq 'latest') { "$ReleaseBase/latest/download" } else { "$ReleaseBase/download/v$($Version.TrimStart('v'))" }
    Invoke-WebRequest -UseBasicParsing -Uri "$Dl/$File" -OutFile (Join-Path $Tmp $File)
    Invoke-WebRequest -UseBasicParsing -Uri "$Dl/SHA256SUMS" -OutFile (Join-Path $Tmp 'SHA256SUMS')

    Say 'Verifying SHA256'
    $expected = $null
    foreach ($line in Get-Content (Join-Path $Tmp 'SHA256SUMS')) {
        $parts = $line.Trim() -split '\s+', 2
        if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq $File) { $expected = $parts[0].ToLower() }
    }
    if (-not $expected) { Die "$File is not listed in SHA256SUMS" }
    $actual = (Get-FileHash -Algorithm SHA256 (Join-Path $Tmp $File)).Hash.ToLower()
    if ($expected -ne $actual) { Die "Checksum mismatch for $File (expected $expected, got $actual)" }

    $wasInstalled = $false
    $svc = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
    $task = Get-ScheduledTask -TaskName $ServiceName -ErrorAction SilentlyContinue
    if ($svc) {
        $wasInstalled = $true
        if ($svc.Status -ne 'Stopped') { Say 'Stopping the running HostDeck service'; Stop-Service $ServiceName -Force }
    }
    if ($task) {
        $wasInstalled = $true
        Stop-ScheduledTask -TaskName $ServiceName -ErrorAction SilentlyContinue
        Get-Process hostdeck -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    }

    New-Item -ItemType Directory -Force $InstallDir, $DataDir | Out-Null
    Copy-Item -Force (Join-Path $Tmp $File) $Exe
    Say "Installed to $Exe"
} finally {
    Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}

# Register a Windows service. Use the binary's own service support when it has it, otherwise run it
# at boot as SYSTEM through Task Scheduler (works for any console program, restarts on failure).
$runArgs = "run --data `"$DataDir`" --addr :$Port"
$help = ''
try {
    $ErrorActionPreference = 'Continue'
    $help = (& $Exe help 2>&1 | Out-String)
} catch {} finally { $ErrorActionPreference = 'Stop' }
if ($help -match 'install-service') {
    Say 'Registering the HostDeck Windows service'
    & $Exe install-service --data "$DataDir" --addr ":$Port"
    if ($LASTEXITCODE -ne 0) { Die 'hostdeck install-service failed.' }
    Start-Service $ServiceName -ErrorAction SilentlyContinue
} else {
    Say 'Registering HostDeck to start at boot (Task Scheduler, runs as SYSTEM)'
    $action    = New-ScheduledTaskAction -Execute $Exe -Argument $runArgs -WorkingDirectory $DataDir
    $trigger   = New-ScheduledTaskTrigger -AtStartup
    $principal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest
    $settings  = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable `
                 -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1) -MultipleInstances IgnoreNew
    Register-ScheduledTask -TaskName $ServiceName -Action $action -Trigger $trigger -Principal $principal -Settings $settings `
        -Description 'HostDeck game server manager' -Force | Out-Null
    Start-ScheduledTask -TaskName $ServiceName
}

if ($env:HOSTDECK_NO_FIREWALL -ne '1') {
    Say "Allowing inbound TCP $Port in Windows Firewall"
    Get-NetFirewallRule -DisplayName 'HostDeck Panel' -ErrorAction SilentlyContinue | Remove-NetFirewallRule
    New-NetFirewallRule -DisplayName 'HostDeck Panel' -Direction Inbound -Action Allow -Protocol TCP -LocalPort $Port -Profile Any | Out-Null
    # Game servers HostDeck starts need inbound access too; allow the program (ports are per server).
    Get-NetFirewallRule -DisplayName 'HostDeck (game servers)' -ErrorAction SilentlyContinue | Remove-NetFirewallRule
    New-NetFirewallRule -DisplayName 'HostDeck (game servers)' -Direction Inbound -Action Allow -Program $Exe -Profile Any | Out-Null
}

Start-Sleep -Seconds 3
$ok = $false
try { $ok = (Test-NetConnection -ComputerName 127.0.0.1 -Port $Port -WarningAction SilentlyContinue).TcpTestSucceeded } catch {}

Write-Host ''
if ($ok) { Say 'HostDeck is installed and running.' } else { Warn "HostDeck is installed but not answering on port $Port yet. Check: Get-ScheduledTask HostDeck / Get-Service HostDeck" }
Write-Host ''
Write-Host '  Open the panel:'
Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue |
    Where-Object { $_.IPAddress -notlike '127.*' -and $_.IPAddress -notlike '169.254.*' } |
    ForEach-Object { Write-Host "    http://$($_.IPAddress):$Port" }
Write-Host "    http://localhost:$Port  (on this machine)"
Write-Host ''
Write-Host "  Program: $Exe"
Write-Host "  Data:    $DataDir"
Write-Host ''
