# Installs the agent-bus binary for Windows (Windows PowerShell 5.1 and PowerShell 7).
#
#   irm https://github.com/Liz4v/agent-bus/releases/latest/download/install.ps1 | iex
#
# `irm | iex` cannot pass parameters, so the options are environment variables:
#   $env:AGENT_BUS_VERSION      a release such as v1.2.3 (default: the latest)
#   $env:AGENT_BUS_INSTALL_DIR  the directory (default: %USERPROFILE%\.local\bin)
#   $env:AGENT_BUS_DOWNLOAD_BASE replaces the GitHub releases address (mirrors, tests)
#
# The binary is downloaded with SHA256SUMS and checked before anything is
# installed. A running agent-bus.exe cannot be overwritten, but it can be
# renamed, so an upgrade renames it to a unique agent-bus.exe.old-* first.

$ErrorActionPreference = 'Stop'
# Windows PowerShell 5.1 on an older .NET may not offer TLS 1.2, which GitHub requires.
try { [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12 } catch { }
# 5.1's progress bar makes Invoke-WebRequest very slow.
$ProgressPreference = 'SilentlyContinue'

$supported = 'windows-amd64, windows-arm64'
$defaultBase = 'https://github.com/Liz4v/agent-bus/releases'

# Write-Error is terminating here ($ErrorActionPreference is Stop), so the
# script ends with a nonzero exit under -File and does not close the window
# when it runs through `irm | iex`.
function Fail([string]$message) {
    Write-Error "install.ps1: $message"
}

$version = $env:AGENT_BUS_VERSION
$dir = $env:AGENT_BUS_INSTALL_DIR
if (-not $dir) {
    if (-not $env:USERPROFILE) { Fail 'USERPROFILE is not set; set AGENT_BUS_INSTALL_DIR' }
    $dir = Join-Path $env:USERPROFILE '.local\bin'
}
if ($version) {
    if (-not $version.StartsWith('v')) { $version = "v$version" }
    if ($version -notmatch '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$') {
        Fail "the version must look like v1.2.3, not $version"
    }
}

$base = $defaultBase
if ($env:AGENT_BUS_DOWNLOAD_BASE) {
    $base = $env:AGENT_BUS_DOWNLOAD_BASE.TrimEnd('/')
    Write-Host "Downloading from $base (AGENT_BUS_DOWNLOAD_BASE)"
}
if ($version) { $urlDir = "$base/download/$version" } else { $urlDir = "$base/latest/download" }

# Which build.
$arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
switch ($arch) {
    'X64'   { $suffix = 'amd64' }
    'Arm64' { $suffix = 'arm64' }
    default { Fail "unsupported processor $arch; supported platforms: $supported (Linux and macOS use install.sh)" }
}
$asset = "agent-bus-windows-$suffix.exe"

$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("agent-bus-install-" + [System.Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
    $label = ''
    if ($version) { $label = " $version" }
    Write-Host "Downloading $asset$label..."
    try {
        Invoke-WebRequest -UseBasicParsing -Uri "$urlDir/$asset" -OutFile (Join-Path $tmp $asset)
        Invoke-WebRequest -UseBasicParsing -Uri "$urlDir/SHA256SUMS" -OutFile (Join-Path $tmp 'SHA256SUMS')
    } catch {
        Fail "could not download from ${urlDir}: $($_.Exception.Message)"
    }

    $want = $null
    foreach ($line in Get-Content (Join-Path $tmp 'SHA256SUMS')) {
        $parts = $line -split '\s+', 2
        if ($parts.Count -eq 2 -and ($parts[1].TrimStart('*') -eq $asset)) { $want = $parts[0].ToLowerInvariant(); break }
    }
    if (-not $want) { Fail "SHA256SUMS has no line for $asset; nothing was installed" }
    $got = (Get-FileHash -Algorithm SHA256 -Path (Join-Path $tmp $asset)).Hash.ToLowerInvariant()
    if ($want -ne $got) {
        Fail "the checksum of $asset does not match SHA256SUMS (expected $want, got $got); nothing was installed"
    }

    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    $target = Join-Path $dir 'agent-bus.exe'
    $new = Join-Path $dir 'agent-bus.exe.new'
    # a unique name per upgrade, so a previous .old that is still running cannot block this one
    $old = Join-Path $dir ('agent-bus.exe.old-' + [Guid]::NewGuid().ToString('N'))
    Copy-Item -Force -Path (Join-Path $tmp $asset) -Destination $new
    # 1. drop stale .old files from earlier upgrades, best effort (one still running stays)
    Get-ChildItem -Path $dir -Filter 'agent-bus.exe.old*' -ErrorAction SilentlyContinue |
        ForEach-Object { Remove-Item -Force $_.FullName -ErrorAction SilentlyContinue }
    # 2. a running exe can be renamed, not overwritten
    if (Test-Path $target) {
        Move-Item -Force -Path $target -Destination $old
    }
    # 3. the new file takes its place
    Move-Item -Force -Path $new -Destination $target
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}

Write-Host "Installed $target"
& $target version

$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
$onPath = $false
foreach ($p in (($userPath + ';' + $env:Path) -split ';')) {
    if ($p -and ($p.TrimEnd('\') -ieq $dir.TrimEnd('\'))) { $onPath = $true; break }
}
if (-not $onPath) {
    Write-Host ''
    Write-Host "$dir is not on your PATH. To add it for your user (open a new terminal afterwards):"
    Write-Host "  [Environment]::SetEnvironmentVariable('Path', [Environment]::GetEnvironmentVariable('Path', 'User') + ';$dir', 'User')"
}

Write-Host ''
Write-Host 'Next steps:'
Write-Host '  1. A person sets up an account, in a terminal:'
Write-Host '       agent-bus register --broker https://broker-host:7700 --name NAME'
Write-Host "     (or the hostmaster's invite command, which includes the broker's key)"
Write-Host '  2. Then, in a terminal:  agent-bus setup'
Write-Host '  3. Restart Claude Code.'
Write-Host '  Check everything any time with:  agent-bus doctor'
