[CmdletBinding()]
param()

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot
$source = Join-Path $repo "launcher\AgentVoiceNotify.cs"
$output = Join-Path $repo "agent-voice-notify.exe"
$icon = Join-Path $repo "assets\agent-voice-notify.ico"
$csc = Join-Path $env:WINDIR "Microsoft.NET\Framework64\v4.0.30319\csc.exe"

if (-not (Test-Path -LiteralPath $csc)) {
    throw "csc.exe was not found at $csc"
}
if (-not (Test-Path -LiteralPath $icon)) {
    & (Join-Path $PSScriptRoot "build-icon.ps1")
}

& $csc `
    /nologo `
    /target:winexe `
    /optimize+ `
    /out:"$output" `
    /win32icon:"$icon" `
    /r:System.dll `
    /r:System.Core.dll `
    /r:System.Drawing.dll `
    /r:System.Windows.Forms.dll `
    "$source"

if ($LASTEXITCODE -ne 0) {
    throw "launcher build failed with exit code $LASTEXITCODE"
}
Write-Host "built $output"
