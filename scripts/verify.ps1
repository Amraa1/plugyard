#Requires -Version 7.0
<#
.SYNOPSIS
Verify the current worktree and rebuild its executable.
.EXAMPLE
./scripts/verify.ps1 -UI
.EXAMPLE
./scripts/verify.ps1 -Go -Docker
.EXAMPLE
./scripts/verify.ps1 -All
#>
[CmdletBinding()]
param([switch]$UI, [switch]$Go, [switch]$All, [switch]$Docker)

$ErrorActionPreference = 'Stop'
if (!$UI -and !$Go -and !$All) { throw 'Choose -UI, -Go or -All.' }

function Invoke-CheckedCommand($Program, [string[]]$Arguments) {
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Program $($Arguments -join ' ') failed ($LASTEXITCODE)" }
}

Push-Location (Join-Path $PSScriptRoot '..')
try {
    $npm = if ($IsWindows) { 'npm.cmd' } else { 'npm' }
    if ($UI -or $All) {
        Invoke-CheckedCommand $npm @('ci', '--prefix', 'ui', '--no-audit', '--no-fund')
        Invoke-CheckedCommand $npm @('run', 'build', '--prefix', 'ui')
    }

    $exe = if ($IsWindows) { 'plugyard.exe' } else { 'plugyard' }
    $container = $Docker -or !(Get-Command go -CommandType Application -ErrorAction SilentlyContinue)
    if ($container) {
        $platform = if ($IsWindows) { 'windows' } elseif ($IsMacOS) { 'darwin' } else { 'linux' }
        $arch = switch ([Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()) {
            'X64' { 'amd64' }
            'Arm64' { 'arm64' }
            default { throw 'Use native Go on this architecture.' }
        }
        $version = (Select-String -Path go.mod -Pattern '^go (\d+\.\d+)').Matches.Groups[1].Value
        $command = "GOOS=$platform GOARCH=$arch go build -o $exe ."
        if ($Go -or $All) { $command = "go vet ./... && go test ./... && $command" }
        Write-Host "Using Linux Docker for Go, building $platform/$arch"
        Invoke-CheckedCommand docker @('run', '--rm', '-v', "${PWD}:/src", '-w', '/src',
            '-v', 'plugyard-go-mod:/go/pkg/mod', '-v', 'plugyard-go-build:/root/.cache/go-build',
            "golang:$version", 'sh', '-ec', $command)
    } else {
        if ($Go -or $All) {
            Invoke-CheckedCommand go @('vet', './...')
            Invoke-CheckedCommand go @('test', './...')
        }
        Invoke-CheckedCommand go @('build', '-o', $exe, '.')
    }
    Invoke-CheckedCommand (Join-Path $PWD $exe) @('version')
    if ($UI -or $All) {
        if (!$env:PLAYWRIGHT_CHANNEL) {
            Invoke-CheckedCommand $npm @('exec', '--prefix', 'ui', '--', 'playwright', 'install', 'chromium')
        }
        Invoke-CheckedCommand $npm @('test', '--prefix', 'ui')
    }
    if ($All) { Invoke-CheckedCommand node @('scripts/check-doc-links.mjs') }
} finally {
    Pop-Location
}
