# Builds the panel UI, then the HostDeck binaries and SHA256SUMS into ./dist
#   ./scripts/build.ps1 [-Version 0.1.0]
param([string]$Version = "0.1.0-dev")
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location (Join-Path $root "web")
if (-not (Test-Path node_modules)) { npm ci }
npm run build
if ($LASTEXITCODE -ne 0) { throw "web build failed" }
Pop-Location
$dist = Join-Path $root "dist"
New-Item -ItemType Directory -Force $dist | Out-Null
Push-Location $root
$env:CGO_ENABLED = "0"
$ld = "-s -w -X github.com/hostdeck/hostdeck/internal/config.Version=$Version"
$files = @()
foreach ($t in @(@("windows","amd64",".exe"), @("linux","amd64",""), @("linux","arm64",""))) {
  $env:GOOS = $t[0]; $env:GOARCH = $t[1]
  $name = "hostdeck-$($t[0])-$($t[1])$($t[2])"
  go build -trimpath -ldflags $ld -o "dist/$name" ./cmd/hostdeck
  if ($LASTEXITCODE -ne 0) { throw "go build failed for $name" }
  $files += $name
}
Remove-Item Env:GOOS, Env:GOARCH
$sums = foreach ($f in $files) { "{0}  {1}" -f (Get-FileHash -Algorithm SHA256 (Join-Path $dist $f)).Hash.ToLower(), $f }
[IO.File]::WriteAllText((Join-Path $dist "SHA256SUMS"), (($sums -join "`n") + "`n"))
Pop-Location
