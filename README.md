<p align="right">
  <a href="README.zh_CN.md">简体中文</a> · <strong>English</strong>
</p>

# FoloToy AI Passport — ESP-IDF v5.5.3 C3 Lite SDK & Fast-Build Kit

A trimmed, ESP32-C3-only **ESP-IDF v5.5.3 + `riscv32-esp-elf` toolchain** distribution and **~3–5s incremental build kit** tailored for [FoloToy AI Passport](https://github.com/FoloToy/ai-passport) (ESP32-C3, 8 MB Flash, no PSRAM).

> **100% native ESP-IDF v5.5.3 compatibility** — zero source patches to ESP-IDF or AI Passport. Keeps full ESP32-C3 capabilities (ST7789P3/LVGL, ES8311 I2S/I2C audio, ADC buttons, CW2017 battery, USB-Serial-JTAG, Wi-Fi, BLE NimBLE, HTTP/HTTPS, MQTT, NVS/SPIFFS/FatFS, OTA, low power) while cutting ~90% of download and disk overhead.

---

## Measured Size & Speed Benchmarks

Measured locally on Apple Silicon macOS with full end-to-end `idf.py build` → `merge-bin` → `verify_firmware.py` (enforcing `cardid@0x356000` and `recovery@0x700000`):

| Component | Standard ESP-IDF v5.5.3 | C3 Lite (Unpacked) | C3 Lite (`.tar.xz`) | Reduction |
| :--- | ---: | ---: | ---: | ---: |
| ESP-IDF v5.5.3 source | 1,093 MB | **69 MB** | **10 MB** | **-93%** |
| `riscv32-esp-elf` toolchain | 2,339 MB | **222 MB** | **33 MB** | **-90%** |
| `managed_components` (LVGL 9.5) | 183 MB | **39 MB** | **~5 MB** | **-79%** |
| **Core SDK Total** | **~3.6 GB** | **~330 MB** | **~48 MB** | **-91%** |

Incremental build benchmarks across the three offline CodeLabs cases (`./tools/fast-build.sh`):

| Scenario | End-to-End Time | `merged.bin` Size | `verify_firmware.py` |
| :--- | ---: | ---: | :--- |
| Cold build (`MINIMAL_BUILD=ON`, 1,167 targets vs 1,954) | 35.0s | 683.2 KB | PASS |
| Case 01 R1 (Name Badge: `ALEX LEE`) | **4.3s** | 761.9 KB | PASS |
| Case 01 R2 (Name Badge: `MIA CHEN`) | **3.4s** | 761.9 KB | PASS |
| Case 02 R1 (Pixel Pet: `Momo` jump) | **3.4s** | 705.4 KB | PASS |
| Case 02 R2 (Pixel Pet: `Pip` blink) | **3.6s** | 705.4 KB | PASS |
| Case 03 R1 (Pomodoro: `01:00`) | **3.4s** | 778.7 KB | PASS |
| Case 03 R2 (Pomodoro: `25:00`) | **3.6s** | 778.7 KB | PASS |

---

## Quick Install

### macOS / Linux

```bash
curl -fsSL https://raw.githubusercontent.com/FoloToy/ai-passport-idf-lite/main/tools/install.sh | bash
source ~/.ai-passport-sdk/v5.5.3/activate.sh
```

Use a regional mirror (e.g. Huawei Cloud Singapore) and download the offline CodeLabs starter project in one command:

```bash
./tools/install.sh \
  --mirror-url https://<your-singapore-mirror>/ai-passport-sdk/v5.5.3 \
  --with-starter ~/ai-passport-codelabs
```

Need components excluded from the lite pack (e.g. `bluedroid`, `openthread`, or another ESP32 chip)? Fall back anytime:

```bash
./tools/install.sh --full
```

### Windows PowerShell

```powershell
.\tools\install.ps1 -WithStarter C:\ai-passport
# Strongly recommended on Windows (2-3x faster builds):
Add-MpPreference -ExclusionPath "C:\ai-passport-sdk", "C:\ai-passport"
```

---

## Repository Contents

- `tools/pack_c3_sdk.py` — Reproducible C3 trimming script (works on macOS, Linux, and Windows).
- `tools/install.sh` & `tools/install.ps1` — Cross-platform installers with custom mirror support and `--full` fallback.
- `tools/fast-build.sh` & `tools/fast-build.ps1` — Single-command incremental build + `merge-bin` + protected layout check + SHA-256 receipt.
- `codelabs-overlay/` — Drop-in `MINIMAL_BUILD` + single-entry `main/app_case.c` overlay for `FoloToy/ai-passport`.
- `cases/` — Verified reference implementations for Case 01 (Name Badge), Case 02 (Pixel Pet), and Case 03 (Offline Pomodoro).
- `prompts/codearts-fast-prompt.md` — Ready-to-copy CodeArts Agent prompts.
- `.github/workflows/build-release.yml` — Automated multi-platform (Linux / macOS arm64 & x64 / Windows x64) release builder.

## License

Scripts, overlays, and sample apps are MIT licensed ([LICENSE](LICENSE)). Redistributed ESP-IDF, GCC toolchain, and LVGL archives in Releases retain their upstream licenses ([THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)).
