[CmdletBinding()]
param(
    [switch]$Mac
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot
$app = Join-Path $repo "goapp"

Stop-Process -Name avn -Force -ErrorAction SilentlyContinue
Start-Sleep -Milliseconds 500
& (Join-Path $PSScriptRoot "build-go.ps1") -Mac:$Mac
Start-Process -FilePath (Join-Path $app "avn.exe")
Write-Host "updated and restarted; autostart still points at $app\avn.exe"
