[CmdletBinding()]
param(
    [switch]$Mac
)

$ErrorActionPreference = "Stop"
$repo = Split-Path -Parent $PSScriptRoot
$app = Join-Path $repo "goapp"
$go = "go"
$resolved = Get-Command go -ErrorAction SilentlyContinue
if ($resolved) {
    $go = $resolved.Source
} elseif (Test-Path "$env:LOCALAPPDATA\go-toolchain\go\bin\go.exe") {
    $go = "$env:LOCALAPPDATA\go-toolchain\go\bin\go.exe"
} else {
    throw "Go 1.27+ was not found. Install it from https://go.dev/dl/."
}

Push-Location $app
try {
    & $go build -ldflags "-H windowsgui" -o avn.exe .
    Write-Host "built $app\avn.exe"

    if ($Mac) {
        $dist = Join-Path $app "dist"
        New-Item -ItemType Directory -Force -Path $dist | Out-Null
        $env:GOOS = "darwin"
        $env:GOARCH = "arm64"
        & $go build -o (Join-Path $dist "avn-darwin-arm64") .
        $env:GOARCH = "amd64"
        & $go build -o (Join-Path $dist "avn-darwin-amd64") .
        Remove-Item Env:GOOS -ErrorAction SilentlyContinue
        Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
        Write-Host "built macOS binaries in $dist"
    }
} finally {
    Pop-Location
}
