#requires -Version 5.1
[CmdletBinding()]
param(
    [ValidatePattern('^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$')]
    [string]$Version
)

$ErrorActionPreference = 'Stop'
if ([Environment]::OSVersion.Platform -ne 'Win32NT' -or ![Environment]::Is64BitOperatingSystem) {
    throw 'Run this script on 64-bit Windows to test and build the Windows x64 release.'
}

$savedGoOS = $env:GOOS
$savedGoArch = $env:GOARCH
$savedCgo = $env:CGO_ENABLED
$asset = 'JinChuan-windows-amd64.exe'
$outputFolder = if ($Version) { $Version } else { 'local' }
$out = Join-Path $PSScriptRoot "dist/$outputFolder"
$buildId = [guid]::NewGuid().ToString('N')
$exe = Join-Path $out "$buildId.exe"
$checksum = Join-Path $out "$buildId.sha256"

Push-Location $PSScriptRoot
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    & go test -mod=readonly -count=1 ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go tests failed.' }
    & node --test preview-ui.test.mjs
    if ($LASTEXITCODE -ne 0) { throw 'Web tests failed.' }

    [void][IO.Directory]::CreateDirectory($out)
    & go build -mod=readonly -trimpath -ldflags '-H=windowsgui -s -w' -o $exe .
    if ($LASTEXITCODE -ne 0) { throw 'Release build failed.' }
    $sha = [Security.Cryptography.SHA256]::Create()
    $stream = [IO.File]::OpenRead($exe)
    try {
        $hash = [BitConverter]::ToString($sha.ComputeHash($stream)).Replace('-', '').ToLowerInvariant()
    } finally {
        $stream.Dispose()
        $sha.Dispose()
    }
    [IO.File]::WriteAllText($checksum, "$hash  $asset`n", [Text.Encoding]::ASCII)
    Move-Item -Force -LiteralPath $exe -Destination (Join-Path $out $asset)
    Move-Item -Force -LiteralPath $checksum -Destination (Join-Path $out 'SHA256SUMS.txt')
    Write-Host "Release files: $out"
} finally {
    Remove-Item -LiteralPath $exe,$checksum -Force -ErrorAction SilentlyContinue
    $env:GOOS = $savedGoOS
    $env:GOARCH = $savedGoArch
    $env:CGO_ENABLED = $savedCgo
    Pop-Location
}
