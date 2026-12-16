# irm https://raw.githubusercontent.com/TechnoRed2026/herodl/main/scripts/get.ps1 | iex
function Install-HeroDL {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  $target = if ($env:HERODL_BIN) { $env:HERODL_BIN } else { Join-Path $env:LOCALAPPDATA 'Programs\HeroDL\herodl.exe' }
  $tag = $env:HERODL_TAG
  if ($tag -and $tag -cnotmatch '^v[0-9]+\.[0-9]+\.[0-9]+$') { throw 'Expected HERODL_TAG=vX.Y.Z' }
  if (Test-Path -LiteralPath $target -PathType Leaf) {
    if ($tag) { & $target update --tag $tag @args }
    elseif ($env:HERODL_RELEASE -eq '1') { & $target update --release @args }
    else { & $target update @args }
    if ($LASTEXITCODE) { throw 'HeroDL update failed.' }
    return
  }
  $canBuild = $false
  if (!$tag -and $env:HERODL_RELEASE -ne '1' -and (Get-Command go.exe -ErrorAction SilentlyContinue) -and (Get-Command git.exe -ErrorAction SilentlyContinue)) {
    $canBuild = ((& go.exe version) -match 'go1\.(\d+)\.') -and ([int]$Matches[1] -ge 26)
  }
  if ($canBuild) {
    $src = if ($env:HERODL_SRC) { $env:HERODL_SRC } else { Join-Path $env:LOCALAPPDATA 'HeroDL\src' }
    $repo = if ($env:HERODL_REPO) { $env:HERODL_REPO } else { 'https://github.com/TechnoRed2026/herodl.git' }
    if ($repo -notmatch '^(https://[^@?#]+|[a-z]:[\\/].*|file:///[^@?#]+)$') { throw 'Use an HTTPS URL without credentials or an absolute local path.' }
    $saved = $env:HERODL_SRC, $env:GIT_TERMINAL_PROMPT, $env:CGO_ENABLED, $env:GOWORK
    try {
      $env:GIT_TERMINAL_PROMPT = '0'
      $env:CGO_ENABLED = '0'
      $env:GOWORK = 'off'
      if (!(Test-Path -LiteralPath (Join-Path $src '.git'))) {
        Write-Host '  [*] Cloning HeroDL...' -ForegroundColor Magenta
        New-Item -ItemType Directory -Force -Path $src | Out-Null
        & git.exe -c http.lowSpeedLimit=1 -c http.lowSpeedTime=60 clone --quiet --single-branch --branch main -- $repo $src 2>$null
        if ($LASTEXITCODE) { throw 'Could not clone HeroDL. Check the connection and source folder.' }
      }
      Push-Location -LiteralPath $src
      try {
        $env:HERODL_SRC = $PWD.Path
        if ((& git.exe config --get remote.origin.url) -ne $repo) { throw 'Unexpected origin in HERODL_SRC.' }
        if ((& git.exe status --porcelain) -or $LASTEXITCODE) { throw 'Check the checkout and stash local changes first.' }
        & go.exe run -mod=readonly ./scripts/bootstrap.go @args
        if ($LASTEXITCODE) { throw 'HeroDL source install failed.' }
      } finally { Pop-Location }
    } finally {
      $env:HERODL_SRC, $env:GIT_TERMINAL_PROMPT, $env:CGO_ENABLED, $env:GOWORK = $saved
    }
    return
  }

  $cpu = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
  if ($cpu -notin 'AMD64','ARM64') { throw 'No prebuilt release for this CPU. Install Git and Go.' }
  $asset = "herodl_windows_$($cpu.ToLowerInvariant()).zip"
  $base = 'https://github.com/TechnoRed2026/herodl/releases'
  $base = if ($tag) { "$base/download/$tag" } else { "$base/latest/download" }
  $tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString())
  New-Item -ItemType Directory -Path $tmp | Out-Null
  try {
    Write-Host "  [*] Downloading $asset and verifying SHA-256..." -ForegroundColor Magenta
    $sums = Join-Path $tmp 'checksums.txt'
    $zip = Join-Path $tmp $asset
    Invoke-WebRequest -UseBasicParsing -TimeoutSec 30 -Uri "$base/checksums.txt" -OutFile $sums
    $pattern = '^([0-9a-f]{64})\s+' + [regex]::Escape($asset) + '$'
    $lines = @(Get-Content -LiteralPath $sums | Where-Object { $_ -match $pattern })
    if ($lines.Count -ne 1 -or $lines[0] -notmatch $pattern) { throw 'Missing or invalid checksum.' }
    $expected = $Matches[1]
    Invoke-WebRequest -UseBasicParsing -TimeoutSec 300 -Uri "$base/$asset" -OutFile $zip
    if ((Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne $expected) { throw 'SHA-256 mismatch; refusing to install.' }
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [IO.Compression.ZipFile]::OpenRead($zip)
    $exe = Join-Path $tmp 'herodl.exe'
    try {
      $entry = $archive.GetEntry('herodl.exe')
      if (!$entry -or $entry.Length -gt 256MB) { throw 'Invalid release archive.' }
      [IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $exe)
    } finally { $archive.Dispose() }
    & $exe install @args
    if ($LASTEXITCODE) { throw 'HeroDL install failed.' }
  } finally { Remove-Item -LiteralPath $tmp -Recurse -Force }
}
Install-HeroDL @args
