[CmdletBinding()]
param(
    [string]$Node = "",
    [string]$Entry = "",
    [int]$Port = 38472
)

$ErrorActionPreference = "Stop"
if ([string]::IsNullOrWhiteSpace($Node)) {
    $Node = (Get-Command node -ErrorAction Stop).Source
}
if ([string]::IsNullOrWhiteSpace($Entry)) {
    $Entry = Join-Path (Split-Path -Parent $PSScriptRoot) "bin\avn.mjs"
}

$process = Start-Process `
    -FilePath $Node `
    -ArgumentList @("`"$Entry`"", "daemon", "--port", "$Port") `
    -WorkingDirectory (Split-Path -Parent $PSScriptRoot) `
    -WindowStyle Hidden `
    -PassThru

$process.WaitForExit()
exit $process.ExitCode
