[CmdletBinding()]
param()

$ErrorActionPreference = "SilentlyContinue"
$taskName = "Agent Voice Notify"
$task = Get-ScheduledTask -TaskName $taskName
if ($task) {
    Stop-ScheduledTask -TaskName $taskName
    Unregister-ScheduledTask -TaskName $taskName -Confirm:$false
    Write-Host "autostart removed: $taskName"
} else {
    Write-Host "autostart not present: $taskName"
}
