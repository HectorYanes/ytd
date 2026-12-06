# Install ytd on Windows into its own application directory.
#
#   .\install.ps1                     from a checkout: build it
#   irm .../install.ps1 | iex         otherwise: install the prebuilt bundle
#   $env:YTD_HOME = "D:\apps\ytd"     choose the application directory
#
# ytd looks for yt-dlp and deno next to its own executable, so all three live
# in one directory:
#
#   %LOCALAPPDATA%\Programs\ytd\{ytd.exe,yt-dlp.exe,deno.exe}
#
# That directory goes on the user PATH, so `ytd` runs from any terminal. The
# bundle carries all three, so nothing is downloaded on the first run and Go is
# not needed. ffmpeg stays optional: MP4 video+audio merges without it, and
# Ajustes > Complementos downloads it for WebM/MKV.
$ErrorActionPreference = "Stop"

$repoDir = $PSScriptRoot
$tempDir = $null

# Get-BundleArch maps the machine to the bundle suffix, following the native
# architecture when this process runs under WOW64 or x64 emulation.
function Get-BundleArch {
    $arch = $env:PROCESSOR_ARCHITEW6432
    if (-not $arch) { $arch = $env:PROCESSOR_ARCHITECTURE }
    if (-not $arch) { throw "Could not detect the architecture. Download a bundle by hand from the releases page." }
    switch ($arch.ToUpperInvariant()) {
        "AMD64" { return "amd64" }
        "ARM64" { return "arm64" }
        default { throw "Unsupported architecture '$arch'. Download a bundle by hand from the releases page." }
    }
}

try {
    $appDir = if ($env:YTD_HOME) { $env:YTD_HOME } else { Join-Path $env:LOCALAPPDATA "Programs\ytd" }
    New-Item -ItemType Directory -Force -Path $appDir | Out-Null

    $hasSource = $false
    if ($repoDir) { $hasSource = Test-Path (Join-Path $repoDir "go.mod") }

    if ($hasSource) {
        if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
            throw "Go 1.26.5+ is required to build from a checkout (https://go.dev/dl/)."
        }
        Push-Location $repoDir
        try {
            $version = "dev"
            if (Get-Command git -ErrorAction SilentlyContinue) {
                $gitVersion = git describe --tags --always --dirty 2>$null
                if ($LASTEXITCODE -eq 0 -and $gitVersion) { $version = $gitVersion }
            }
            Write-Host "ytd: building $version for windows/$(Get-BundleArch)..."
            go build -trimpath -ldflags "-s -w -X main.version=$version" -o (Join-Path $appDir "ytd.exe") ./cmd/ytd
            if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE." }
        }
        finally {
            Pop-Location
        }
    }
    else {
        $arch = Get-BundleArch
        $asset = "ytd-windows-$arch-bundle.zip"
        $url = "https://github.com/HectorYanes/ytd/releases/latest/download/$asset"
        $tempDir = Join-Path ([IO.Path]::GetTempPath()) "ytd-install-$([guid]::NewGuid().ToString('N'))"
        New-Item -ItemType Directory -Force -Path $tempDir | Out-Null
        $archive = Join-Path $tempDir $asset
        Write-Host "ytd: downloading $asset..."
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        try {
            Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $archive
        }
        catch {
            throw "Could not download $url. If no release ships the bundle yet, build from a checkout with .\install.ps1 or grab the zip from the releases page. $($_.Exception.Message)"
        }
        Expand-Archive -LiteralPath $archive -DestinationPath $appDir -Force
        foreach ($name in @("ytd.exe", "yt-dlp.exe", "deno.exe")) {
            if (-not (Test-Path (Join-Path $appDir $name))) {
                throw "The downloaded bundle did not contain $name."
            }
        }
    }

    if (-not (Get-Command ffmpeg -ErrorAction SilentlyContinue)) {
        Write-Host "ytd: ffmpeg not found. MP4 video+audio still merges without it; for WebM/MKV open Ajustes > Complementos and download it."
    }

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $onPath = $false
    if ($userPath) {
        $onPath = ($userPath -split ";" | Where-Object { $_ -and ($_.TrimEnd('\') -ieq $appDir.TrimEnd('\')) }).Count -gt 0
    }
    if (-not $onPath) {
        $newPath = if ($userPath) { "$userPath;$appDir" } else { $appDir }
        [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
        Write-Host "ytd: added $appDir to the user PATH (open a new terminal)."
    }

    Write-Host "ytd: installed $appDir\ytd.exe"
    if ($hasSource) { & (Join-Path $appDir "ytd.exe") --update }
    & (Join-Path $appDir "ytd.exe") --check
}
finally {
    if ($tempDir -and (Test-Path $tempDir)) {
        Remove-Item -LiteralPath $tempDir -Recurse -Force
    }
}
