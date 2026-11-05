[CmdletBinding()]
param(
    [int]$Port = 38472,
    [string]$Node = "",
    [string]$Entry = ""
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot
if ([string]::IsNullOrWhiteSpace($Node)) {
    $Node = (Get-Command node -ErrorAction Stop).Source
}
if ([string]::IsNullOrWhiteSpace($Entry)) {
    $Entry = Join-Path $repo "bin\avn.mjs"
}

$taskName = "Agent Voice Notify"
$identity = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name
$powershell = Join-Path $env:SystemRoot "System32\WindowsPowerShell\v1.0\powershell.exe"
$launcher = Join-Path $PSScriptRoot "start-daemon.ps1"
$arguments = "-NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File `"$launcher`" -Node `"$Node`" -Entry `"$Entry`" -Port $Port"

$action = New-ScheduledTaskAction -Execute $powershell -Argument $arguments -WorkingDirectory $repo
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $identity
$principal = New-ScheduledTaskPrincipal -UserId $identity -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet `
    -StartWhenAvailable `
    -RestartCount 3 `
    -RestartInterval (New-TimeSpan -Minutes 1) `
    -ExecutionTimeLimit ([TimeSpan]::Zero) `
    -AllowStartIfOnBatteries `
    -DontStopIfGoingOnBatteries `
    -DontStopOnIdleEnd

Register-ScheduledTask `
    -TaskName $taskName `
    -Action $action `
    -Trigger $trigger `
    -Principal $principal `
    -Settings $settings `
    -Description "Local voice notifications when coding agents finish a turn." `
    -Force | Out-Null

$running = $false
try {
    $health = Invoke-RestMethod -Uri "http://127.0.0.1:$Port/health" -TimeoutSec 1
    $running = $health.ok -eq $true
} catch {
    $running = $false
}

if (-not $running) {
    Start-ScheduledTask -TaskName $taskName
    Start-Sleep -Milliseconds 800
}

Write-Host "autostart registered: $taskName (port $Port)"
