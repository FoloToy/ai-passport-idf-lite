# Fast incremental build + merge-bin + protected layout verification for AI Passport (Windows PowerShell).
# Designed for CodeArts Agent (International) & CodeLabs Windows stations.
# Reuses .\build\ and offline .\managed_components\ for fast incremental builds.
# Keeps Continue so PS 5.1 does not abort on benign native stderr (e.g. git rev-parse).
$ErrorActionPreference = "Continue"

$sw = [System.Diagnostics.Stopwatch]::StartNew()
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
Set-Location $RepoRoot

# 1. Auto-activate ESP-IDF v5.5.3 if not already active
if (-not (Get-Command idf.py -ErrorAction SilentlyContinue) -or -not $env:IDF_PATH) {
    $candidates = @(
        "C:\ai-passport-sdk\v5.5.3\activate.ps1",
        "C:\Espressif\frameworks\esp-idf-v5.5.3\export.ps1",
        "$env:USERPROFILE\esp\esp-idf-v5.5.3\export.ps1",
        "$env:USERPROFILE\.espressif\v5.5.3\esp-idf\export.ps1"
    )
    $activated = $false
    foreach ($script in $candidates) {
        if (Test-Path $script) {
            Write-Host "[fast-build] Activating ESP-IDF via $script"
            . $script
            $activated = $true
            break
        }
    }
    if (-not $activated) {
        Write-Error "ESP-IDF v5.5.3 not found. Please install C:\ai-passport-sdk\v5.5.3 or official ESP-IDF v5.5.3."
        exit 1
    }
}

# 2. Enable ccache if available & skip slow online checks when managed_components exists
if (Get-Command ccache -ErrorAction SilentlyContinue) {
    $env:IDF_CCACHE_ENABLE = "1"
}
if (Test-Path (Join-Path $RepoRoot "managed_components")) {
    $env:IDF_COMPONENT_CHECK_NEW_VERSION = "0"
    $env:IDF_COMPONENT_STRICT_CHECKSUM = "0"
}

$BuildDir = Join-Path $RepoRoot "build"
$FullBin = Join-Path $BuildDir "FoloToy-AI-Passport-full.bin"
$MergedBin = Join-Path $BuildDir "merged.bin"
$SdkConfig = Join-Path $RepoRoot "sdkconfig"
$IdfPy = Join-Path $env:IDF_PATH "tools\idf.py"

# 3. Configure target on first run only
if (-not (Test-Path $SdkConfig)) {
    $env:SDKCONFIG_DEFAULTS = Join-Path $RepoRoot "sdkconfig.defaults"
    & python $IdfPy -B $BuildDir set-target esp32c3
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

# 4. On cold builds under corporate Windows EDR/AV (e.g. TQDefender/iDesk), use ninja -k 0 sweeps
#    so a single transient sharing violation (0xC0000043) doesn't stop the other 1000+ compiles.
if ((Test-Path (Join-Path $BuildDir "build.ninja")) -and -not (Test-Path (Join-Path $BuildDir "FoloToy-AI-Passport.elf"))) {
    for ($pass = 1; $pass -le 4; $pass++) {
        & ninja -C $BuildDir -k 0
        if ($LASTEXITCODE -eq 0) { break }
        Start-Sleep -Milliseconds 300
    }
}

# 5. Single-shot incremental build + merge-bin (with transient EDR lock retry)
$rc = 1
for ($attempt = 1; $attempt -le 3; $attempt++) {
    & python $IdfPy -B $BuildDir merge-bin -o $FullBin
    $rc = $LASTEXITCODE
    if ($rc -eq 0) { break }
    Start-Sleep -Milliseconds 300
}
if ($rc -ne 0) { exit $rc }

# 6. Enforce protected flash layout (cardid@0x356000, recovery@0x700000, <=3MB app)
& python (Join-Path $RepoRoot "tools\verify_firmware.py") $BuildDir
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

# 7. Copy identical verified bytes to build\merged.bin
Copy-Item -Force $FullBin $MergedBin

$sw.Stop()
$info = Get-Item $MergedBin
$hash = (Get-FileHash -Algorithm SHA256 $MergedBin).Hash.ToLower()

Write-Host ""
Write-Host "=== AI PASSPORT FAST-BUILD RECEIPT ==="
Write-Host "Target:   esp32c3"
Write-Host "File:     $($info.FullName)"
Write-Host ("Size:     {0} bytes ({1:N1} KB)" -f $info.Length, ($info.Length / 1024))
Write-Host "SHA-256:  $hash"
Write-Host ("Elapsed:  {0:N1}s" -f $sw.Elapsed.TotalSeconds)
Write-Host "Verify:   PASS (protected layout + 0x0 merged image)"
