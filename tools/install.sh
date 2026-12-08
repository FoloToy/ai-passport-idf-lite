#!/usr/bin/env bash
# One-line installer for AI Passport ESP32-C3 Lite SDK (ESP-IDF v5.5.3).
# Supports custom mirror (e.g. Huawei Cloud Singapore) and --full fallback to official ESP-IDF.
set -euo pipefail

RELEASE_TAG="${AI_PASSPORT_SDK_TAG:-v5.5.3-c3-lite.1}"
DEFAULT_BASE_URL="https://github.com/FoloToy/ai-passport-idf-lite/releases/download/${RELEASE_TAG}"
BASE_URL="${AI_PASSPORT_SDK_BASE_URL:-${DEFAULT_BASE_URL}}"
INSTALL_ROOT="${AI_PASSPORT_SDK_ROOT:-${HOME}/.ai-passport-sdk/v5.5.3}"
FULL_FALLBACK=0
WITH_STARTER=0
STARTER_DIR=""

usage() {
    cat << EOF
Usage: $0 [options]
  --mirror-url <url>   Override base download URL (e.g. Singapore Huawei Cloud mirror)
  --dir <path>         Install directory (default: ~/.ai-passport-sdk/v5.5.3)
  --with-starter <dir> Also download & extract the offline CodeLabs starter project
  --full               Fall back to installing full official ESP-IDF v5.5.3 (esp32c3)
  -h, --help           Show this help
EOF
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --mirror-url) BASE_URL="$2"; shift 2 ;;
        --dir) INSTALL_ROOT="$2"; shift 2 ;;
        --with-starter) WITH_STARTER=1; STARTER_DIR="$2"; shift 2 ;;
        --full) FULL_FALLBACK=1; shift ;;
        -h|--help) usage; exit 0 ;;
        *) echo "Unknown option: $1" >&2; usage; exit 2 ;;
    esac
done

if [[ "${FULL_FALLBACK}" -eq 1 ]]; then
    FULL_DIR="${HOME}/esp/esp-idf-v5.5.3"
    echo "[ai-passport-sdk] Installing full official ESP-IDF v5.5.3 (esp32c3) -> ${FULL_DIR}"
    mkdir -p "$(dirname "${FULL_DIR}")"
    if [[ ! -d "${FULL_DIR}" ]]; then
        git clone --depth 1 --branch v5.5.3 --recursive --shallow-submodules \
            https://github.com/espressif/esp-idf.git "${FULL_DIR}"
    fi
    "${FULL_DIR}/install.sh" esp32c3
    echo "[ai-passport-sdk] Full ESP-IDF v5.5.3 ready: source ${FULL_DIR}/export.sh"
    exit 0
fi

OS="$(uname -s)"
ARCH="$(uname -m)"
case "${OS}:${ARCH}" in
    Darwin:arm64) PLATFORM="macos-arm64" ;;
    Darwin:x86_64) PLATFORM="macos-x64" ;;
    Linux:x86_64) PLATFORM="linux-x64" ;;
    *)
        echo "Unsupported platform ${OS}/${ARCH}. Use --full to install official ESP-IDF v5.5.3." >&2
        exit 1
        ;;
esac

echo "[ai-passport-sdk] Platform: ${PLATFORM}"
echo "[ai-passport-sdk] Source:   ${BASE_URL}"
echo "[ai-passport-sdk] Target:   ${INSTALL_ROOT}"

mkdir -p "${INSTALL_ROOT}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf -- "${TMP_DIR}"' EXIT

download_and_extract() {
    local filename="$1"
    local dest="$2"
    local url="${BASE_URL%/}/${filename}"
    echo "[ai-passport-sdk] Downloading ${filename} ..."
    curl -fL --progress-bar -o "${TMP_DIR}/${filename}" "${url}"
    echo "[ai-passport-sdk] Extracting ${filename} -> ${dest}"
    tar -C "${dest}" -xJf "${TMP_DIR}/${filename}"
}

download_and_extract "esp-idf-v5.5.3-c3-lite.tar.xz" "${INSTALL_ROOT}"
download_and_extract "riscv32-esp-elf-14.2.0-c3-${PLATFORM}.tar.xz" "${INSTALL_ROOT}"

# Set up lightweight Python virtual environment for IDF build & merge-bin
PY_ENV="${INSTALL_ROOT}/python_env"
if [[ ! -x "${PY_ENV}/bin/python3" ]]; then
    echo "[ai-passport-sdk] Creating Python virtual environment -> ${PY_ENV}"
    python3 -m venv "${PY_ENV}"
fi

REQ_FILE="${TMP_DIR}/requirements.c3-lite.txt"
cat > "${REQ_FILE}" << 'REQ'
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
REQ

echo "[ai-passport-sdk] Installing lean ESP-IDF Python build dependencies ..."
if command -v uv >/dev/null 2>&1; then
    uv pip install --python "${PY_ENV}/bin/python3" -r "${REQ_FILE}"
else
    "${PY_ENV}/bin/pip" install --quiet --upgrade pip
    "${PY_ENV}/bin/pip" install --quiet -r "${REQ_FILE}"
fi

# Generate activate.sh
cat > "${INSTALL_ROOT}/activate.sh" << ACT
#!/usr/bin/env bash
export IDF_PATH="${INSTALL_ROOT}/esp-idf-c3"
export IDF_PYTHON_ENV_PATH="${PY_ENV}"
export IDF_TARGET="esp32c3"
export PATH="${INSTALL_ROOT}/riscv32-esp-elf-c3/bin:${PY_ENV}/bin:\${PATH}"
if command -v ccache >/dev/null 2>&1; then
    export IDF_CCACHE_ENABLE=1
fi
ACT
chmod +x "${INSTALL_ROOT}/activate.sh"

if [[ "${WITH_STARTER}" -eq 1 ]]; then
    mkdir -p "${STARTER_DIR}"
    download_and_extract "ai-passport-codelabs-starter-v5.5.3.tar.xz" "${STARTER_DIR}"
    echo "[ai-passport-sdk] Starter project extracted to ${STARTER_DIR}"
fi

echo ""
echo "[ai-passport-sdk] Installation complete!"
echo "  Activate: source \"${INSTALL_ROOT}/activate.sh\""
echo "  Verify:   python3 \"${INSTALL_ROOT}/esp-idf-c3/tools/idf.py\" --version"
echo "  Need full ESP-IDF later? Run: $0 --full"
