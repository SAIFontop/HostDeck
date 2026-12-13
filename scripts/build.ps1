# Builds the panel UI, then the HostDeck binary into ./dist
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location (Join-Path $root "web")
if (-not (Test-Path node_modules)) { npm ci }
npm run build
Pop-Location
New-Item -ItemType Directory -Force (Join-Path $root "dist") | Out-Null
Push-Location $root
$env:CGO_ENABLED = "0"
foreach ($t in @(@("windows","amd64",".exe"), @("linux","amd64",""), @("linux","arm64",""))) {
  $env:GOOS = $t[0]; $env:GOARCH = $t[1]
  go build -trimpath -ldflags "-s -w" -o "dist/hostdeck-$($t[0])-$($t[1])$($t[2])" ./cmd/hostdeck
}
Pop-Location
