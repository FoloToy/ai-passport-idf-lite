#!/usr/bin/env bash
# Fast incremental build + merge-bin + protected layout verification for AI Passport.
# Reuses ./build/ and offline managed_components/ for ~5s incremental builds.
set -euo pipefail

repo_root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${repo_root}"

t_start="$(python3 -c 'import time; print(time.time())')"

# 1. Auto-activate local trimmed C3 SDK or standard ESP-IDF v5.5.3
if ! command -v idf.py >/dev/null 2>&1; then
    if [[ -f "${HOME}/.ai-passport-sdk/v5.5.3/activate.sh" ]]; then
        # shellcheck disable=SC1091
        source "${HOME}/.ai-passport-sdk/v5.5.3/activate.sh"
    elif [[ -f "${HOME}/.espressif/tools/activate_idf_v5.5.3.sh" ]]; then
        # shellcheck disable=SC1091
        source "${HOME}/.espressif/tools/activate_idf_v5.5.3.sh"
    elif [[ -f "${HOME}/esp/esp-idf-v5.5.3/export.sh" ]]; then
        # shellcheck disable=SC1091
        source "${HOME}/esp/esp-idf-v5.5.3/export.sh" >/dev/null
    elif [[ -f "${HOME}/.espressif/v5.5.3/esp-idf/export.sh" ]]; then
        # shellcheck disable=SC1091
        source "${HOME}/.espressif/v5.5.3/esp-idf/export.sh" >/dev/null
    else
        echo "ERROR: ESP-IDF v5.5.3 not found. Activate it or install ~/.ai-passport-sdk/v5.5.3." >&2
        exit 1
    fi
fi

# 2. Enable ccache when installed & avoid slow online checks when managed_components exists
if command -v ccache >/dev/null 2>&1; then
    export IDF_CCACHE_ENABLE=1
fi
if [[ -d "${repo_root}/managed_components" ]]; then
    export IDF_COMPONENT_CHECK_NEW_VERSION=0
    export IDF_COMPONENT_STRICT_CHECKSUM=0
fi

# 3. Incremental build + merge-bin (reuses ./build/)
idf_cmd=(python3 "${IDF_PATH}/tools/idf.py")
build_dir="${repo_root}/build"
full_bin="${build_dir}/FoloToy-AI-Passport-full.bin"
merged_bin="${build_dir}/merged.bin"

if [[ ! -f "${repo_root}/sdkconfig" ]]; then
    SDKCONFIG_DEFAULTS="${repo_root}/sdkconfig.defaults" \
        "${idf_cmd[@]}" -B "${build_dir}" set-target esp32c3
fi

"${idf_cmd[@]}" -B "${build_dir}" merge-bin -o "${full_bin}"

# 4. Enforce protected flash layout (cardid@0x356000, recovery@0x700000, <=3MB app)
python3 "${repo_root}/tools/verify_firmware.py" "${build_dir}"

# 5. Deliver identical verified bytes as build/merged.bin
cp -f "${full_bin}" "${merged_bin}"

# 6. Print structured delivery summary
python3 - "${merged_bin}" "${t_start}" << 'PY'
import hashlib, sys, time
from pathlib import Path

p = Path(sys.argv[1]).resolve()
t0 = float(sys.argv[2])
data = p.read_bytes()
sha = hashlib.sha256(data).hexdigest()
elapsed = time.time() - t0
print("")
print("=== AI PASSPORT FAST-BUILD RECEIPT ===")
print(f"Target:   esp32c3")
print(f"File:     {p}")
print(f"Size:     {len(data)} bytes ({len(data)/1024:.1f} KB)")
print(f"SHA-256:  {sha}")
print(f"Elapsed:  {elapsed:.1f}s")
print("Verify:   PASS (protected layout + 0x0 merged image)")
PY
