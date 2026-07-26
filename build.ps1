$ErrorActionPreference = "Stop"

$projectRoot = Split-Path -Parent $MyInvocation.MyCommand.Path
$buildCache = Join-Path $projectRoot ".gocache"
$outputDir = Join-Path $projectRoot "dist"
$outputFile = Join-Path $outputDir "OpenHuntkey.exe"

$env:GOCACHE = $buildCache
$env:GOPROXY = "off"
$env:GOFLAGS = "-mod=vendor"

New-Item -ItemType Directory -Force -Path $buildCache | Out-Null
New-Item -ItemType Directory -Force -Path $outputDir | Out-Null

Write-Host "Running offline tests..."
go test -buildvcs=false ./...
if ($LASTEXITCODE -ne 0) {
    throw "Go tests failed with exit code $LASTEXITCODE"
}

Write-Host "Building self-contained Windows executable..."
go build `
    -buildvcs=false `
    -trimpath `
    -ldflags "-H=windowsgui -s -w" `
    -o $outputFile `
    ./cmd/openhuntkey
if ($LASTEXITCODE -ne 0) {
    throw "Go build failed with exit code $LASTEXITCODE"
}

$artifact = Get-Item -LiteralPath $outputFile
$hash = Get-FileHash -Algorithm SHA256 -LiteralPath $outputFile

Write-Host ""
Write-Host "Built: $($artifact.FullName)"
Write-Host "Size:  $($artifact.Length) bytes"
Write-Host "SHA256: $($hash.Hash)"
