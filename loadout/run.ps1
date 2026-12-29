# Standalone Windows runner for loadout, for PowerShell 5.1 and later.
#
# Usage:
#   irm https://raw.githubusercontent.com/johnnymayodev/loadout/main/loadout/run.ps1 | iex
#
# With arguments:
#   & ([scriptblock]::Create((irm https://raw.githubusercontent.com/johnnymayodev/loadout/main/loadout/run.ps1))) --list
#
# This is run.sh for shells without a POSIX sh. It downloads the released
# executable, verifies its SHA-256 checksum, and caches it under
# %LOCALAPPDATA%\loadout\cache\v<version>\<target>\. The cached executable is
# verified again on every run. Run as a file inside a checkout, it instead
# verifies and runs the committed bin\loadout-<target>.exe with no network.
#
# Everything runs in a child scope, so piping this into iex leaves no variables
# or preferences behind, and errors do not close the caller's window.

& {
  param([object[]]$Arguments, [string]$ScriptPath)

  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue' # the progress bar slows downloads in 5.1

  $repository = 'johnnymayodev/loadout'
  $version = '0.12.0' # must match version= in run.sh

  if ($env:OS -ne 'Windows_NT') {
    throw 'run.ps1 supports Windows only; use run.sh on macOS and Linux'
  }
  # Windows on Arm runs the x64 build through emulation.
  $machine = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
  if ($machine -notin 'AMD64', 'ARM64') {
    throw "unsupported platform: Windows $machine (supported: x64, and Arm through emulation)"
  }
  $target = 'windows-x64'
  $asset = "loadout-$target.exe"

  # The single SHA-256 entry for the asset in a checksum file, or $null.
  function Get-ExpectedHash([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) { return $null }
    $found = @(Get-Content -LiteralPath $Path | Where-Object {
        $_ -match "^[0-9a-fA-F]{64} [ *]$([regex]::Escape($asset))$"
      })
    if ($found.Count -ne 1) { return $null }
    return $found[0].Substring(0, 64)
  }

  # Get-FileHash is not available in PowerShell 5.1 started from PowerShell 7,
  # which passes on a module path that hides it.
  function Get-Sha256([string]$Path) {
    $sha256 = [System.Security.Cryptography.SHA256]::Create()
    $stream = [System.IO.File]::OpenRead((Convert-Path -LiteralPath $Path))
    try {
      return [System.BitConverter]::ToString($sha256.ComputeHash($stream)) -replace '-'
    } finally {
      $stream.Dispose()
      $sha256.Dispose()
    }
  }

  function Test-Asset([string]$Path, [string]$Expected) {
    return $Expected -and (Test-Path -LiteralPath $Path -PathType Leaf) -and
      ((Get-Sha256 $Path) -eq $Expected)
  }

  $executable = $null
  if ($ScriptPath -and (Split-Path -Leaf $ScriptPath) -eq 'run.ps1') {
    $bin = Join-Path (Split-Path -Parent $ScriptPath) 'bin'
    if (Test-Path -LiteralPath (Join-Path $bin 'checksums.txt')) {
      $committed = Join-Path $bin $asset
      $expected = Get-ExpectedHash (Join-Path $bin 'checksums.txt')
      if ($expected -and (Test-Path -LiteralPath $committed)) {
        if (-not (Test-Asset $committed $expected)) {
          throw "checksum verification failed for ${committed}; refusing to run a modified committed binary"
        }
        $executable = $committed
      } else {
        Write-Warning "this checkout has no committed $asset; downloading release v$version"
      }
    }
  }

  if (-not $executable) {
    if (-not $env:LOCALAPPDATA) { throw 'LOCALAPPDATA must be set' }
    $cache = Join-Path $env:LOCALAPPDATA "loadout\cache\v$version\$target"
    $executable = Join-Path $cache $asset
    $sums = Join-Path $cache "checksums-$target.txt"

    if (-not (Test-Asset $executable (Get-ExpectedHash $sums))) {
      $null = New-Item -ItemType Directory -Force -Path $cache
      $base = "https://github.com/$repository/releases/download/v$version"
      $temp = Join-Path $cache ('.download-' + [guid]::NewGuid().ToString('N'))
      try {
        foreach ($file in @($asset, $temp), @("checksums-$target.txt", "$temp.txt")) {
          try {
            Invoke-WebRequest -UseBasicParsing -TimeoutSec 120 -Uri "$base/$($file[0])" -OutFile $file[1]
          } catch {
            throw "failed to download $($file[0]) from ${base}: $($_.Exception.Message)"
          }
        }
        $expected = Get-ExpectedHash "$temp.txt"
        if (-not $expected) { throw "no checksum entry for $asset in release v$version" }
        if (-not (Test-Asset $temp $expected)) {
          throw "checksum verification failed for ${asset}; refusing to run a corrupted or tampered download"
        }
        Move-Item -Force -LiteralPath "$temp.txt" -Destination $sums
        Move-Item -Force -LiteralPath $temp -Destination $executable
      } finally {
        Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $temp, "$temp.txt"
      }
    }
  }

  & $executable @Arguments
} $args $PSCommandPath

# Pass the exit code on when run as a file. Under iex, exit would close the
# caller's window; $LASTEXITCODE is already set there.
if ($PSCommandPath -and (Split-Path -Leaf $PSCommandPath) -eq 'run.ps1') { exit $LASTEXITCODE }
