# One-line Windows PowerShell installer for AI Passport ESP32-C3 Lite SDK (ESP-IDF v5.5.3).
# Supports custom mirror (e.g. Huawei Cloud Singapore) and -Full fallback instructions.
param(
    [string]$MirrorUrl = $env:AI_PASSPORT_SDK_BASE_URL,
    [string]$ReleaseTag = "v5.5.3-c3-lite.1",
    [string]$InstallRoot = "C:\ai-passport-sdk\v5.5.3",
    [string]$WithStarter = "",
    [switch]$Full
)

$ErrorActionPreference = "Stop"

if ($Full) {
    Write-Host "[ai-passport-sdk] Full official ESP-IDF v5.5.3 fallback:"
    Write-Host "  Download the official Espressif ESP-IDF Tools Installer (v5.5.3, select esp32c3):"
    Write-Host "  https://docs.espressif.com/projects/esp-idf/en/release-v5.5/esp32c3/get-started/windows-setup.html"
    exit 0
}

if ([string]::IsNullOrWhiteSpace($MirrorUrl)) {
    $BaseUrl = "https://github.com/FoloToy/ai-passport-idf-lite/releases/download/$ReleaseTag"
} else {
    $BaseUrl = $MirrorUrl.TrimEnd("/")
}

Write-Host "[ai-passport-sdk] Platform: win64"
Write-Host "[ai-passport-sdk] Source:   $BaseUrl"
Write-Host "[ai-passport-sdk] Target:   $InstallRoot"

New-Item -ItemType Directory -Force -Path $InstallRoot | Out-Null
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("ai-passport-sdk-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $TmpDir | Out-Null

function Get-And-Extract {
    param([string]$FileName, [string]$DestDir)
    $Url = "$BaseUrl/$FileName"
    $OutFile = Join-Path $TmpDir $FileName
    Write-Host "[ai-passport-sdk] Downloading $FileName ..."
    Invoke-WebRequest -Uri $Url -OutFile $OutFile -UseBasicParsing
    Write-Host "[ai-passport-sdk] Extracting $FileName -> $DestDir"
    if ($FileName.EndsWith(".zip")) {
        Expand-Archive -Path $OutFile -DestinationPath $DestDir -Force
    } else {
        tar -C $DestDir -xf $OutFile
    }
}

try {
    Get-And-Extract "esp-idf-v5.5.3-c3-lite.tar.xz" $InstallRoot
    Get-And-Extract "riscv32-esp-elf-14.2.0-c3-win64.zip" $InstallRoot

    $PyEnv = Join-Path $InstallRoot "python_env"
    if (-not (Test-Path (Join-Path $PyEnv "Scripts\python.exe"))) {
        Write-Host "[ai-passport-sdk] Creating Python virtual environment -> $PyEnv"
        python -m venv $PyEnv
    }

    $ReqPath = Join-Path $TmpDir "requirements.c3-lite.txt"
    @"
setuptools
packaging
click
pyserial
cryptography
pyparsing
pyelftools
idf-component-manager~=2.2
esptool
esp-idf-kconfig
esp-idf-monitor
esp-idf-nvs-partition-gen
esp-idf-size
construct
rich
psutil
"@ | Set-Content -Encoding UTF8 $ReqPath

    $PyBin = Join-Path $PyEnv "Scripts\python.exe"
    Write-Host "[ai-passport-sdk] Installing lean ESP-IDF Python build dependencies ..."
    & $PyBin -m pip install --quiet --upgrade pip
    & $PyBin -m pip install --quiet -r $ReqPath

    $ActivatePs1 = Join-Path $InstallRoot "activate.ps1"
    @"
`$env:IDF_PATH = "$InstallRoot\esp-idf-c3"
`$env:IDF_PYTHON_ENV_PATH = "$PyEnv"
`$env:IDF_TARGET = "esp32c3"
`$env:PATH = "$InstallRoot\riscv32-esp-elf-c3\bin;$PyEnv\Scripts;`$env:PATH"
if (Get-Command ccache -ErrorAction SilentlyContinue) {
    `$env:IDF_CCACHE_ENABLE = "1"
}
"@ | Set-Content -Encoding UTF8 $ActivatePs1

    if (-not [string]::IsNullOrWhiteSpace($WithStarter)) {
        New-Item -ItemType Directory -Force -Path $WithStarter | Out-Null
        Get-And-Extract "ai-passport-codelabs-starter-v5.5.3.tar.xz" $WithStarter
        Write-Host "[ai-passport-sdk] Starter project extracted to $WithStarter"
    }

    Write-Host ""
    Write-Host "[ai-passport-sdk] Installation complete!"
    Write-Host "  Activate: . `"$ActivatePs1`""
    Write-Host "  Tip (Windows speed): run as Admin to exclude SDK & workspace from Windows Defender:"
    Write-Host "    Add-MpPreference -ExclusionPath `"$InstallRoot`", `"C:\ai-passport`""
} finally {
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $TmpDir
}
