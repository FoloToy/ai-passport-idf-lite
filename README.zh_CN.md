<p align="right">
  <strong>简体中文</strong> · <a href="README.md">English</a>
</p>

# FoloToy AI Passport — ESP-IDF v5.5.3 C3 精简编译环境与极速构建工具包

面向 [FoloToy AI Passport](https://github.com/FoloToy/ai-passport)（ESP32-C3、8 MB Flash、无 PSRAM）的 **ESP-IDF v5.5.3 + `riscv32-esp-elf` C3 精简版环境** 与 **3–5 秒增量构建工具包**。

> **100% 原生 ESP-IDF v5.5.3 兼容**——零修改 IDF 源码、零修改项目代码。完整保留 ESP32-C3 硬件与网络能力（ST7789P3/LVGL、ES8311 I2S/I2C 音频、ADC 三键、CW2017 电量计、USB-Serial-JTAG、Wi-Fi、BLE NimBLE、HTTP/HTTPS、MQTT、NVS/SPIFFS/FatFS、OTA、低功耗），同时将环境下载与磁盘体积压缩约 **90%**。

---

## 一、实测体积与编译速度对比

在 Apple Silicon macOS 上基于真实 AI Passport 工程完成 `idf.py build` → `merge-bin` → `verify_firmware.py`（强制校验 `cardid@0x356000` 与 `recovery@0x700000` 保护分区）实测结果：

| 组件 | 原版 ESP-IDF v5.5.3 | C3 精简版（解压） | C3 精简版（`.tar.xz`） | 缩减幅度 |
| :--- | ---: | ---: | ---: | ---: |
| ESP-IDF v5.5.3 源码 | 1,093 MB | **69 MB** | **10 MB** | **↓ 93%** |
| `riscv32-esp-elf` 工具链 | 2,339 MB | **222 MB** | **33 MB** | **↓ 90%** |
| `managed_components`（LVGL 9.5） | 183 MB | **39 MB** | **~5 MB** | **↓ 79%** |
| **核心环境合计** | **~3.6 GB** | **~330 MB** | **~48 MB** | **↓ 91%** |

三个离线 CodeLabs 案例（工卡 / 电子宠物 / 离线番茄钟）及二次迭代的增量编译实测（`./tools/fast-build.sh`）：

| 场景 | 端到端耗时 | `merged.bin` 大小 | `verify_firmware.py` |
| :--- | ---: | ---: | :--- |
| 首次冷编译（`MINIMAL_BUILD=ON`，目标数 1,954 → 1,167） | 35.0s | 683.2 KB | PASS |
| 案例 01 R1（工卡：`ALEX LEE`） | **4.3s** | 761.9 KB | PASS |
| 案例 01 R2（工卡：`MIA CHEN`） | **3.4s** | 761.9 KB | PASS |
| 案例 02 R1（电子宠物：`Momo` 跳） | **3.4s** | 705.4 KB | PASS |
| 案例 02 R2（电子宠物：`Pip` 眨眼） | **3.6s** | 705.4 KB | PASS |
| 案例 03 R1（番茄钟：`01:00`） | **3.4s** | 778.7 KB | PASS |
| 案例 03 R2（番茄钟：`25:00`） | **3.6s** | 778.7 KB | PASS |

---

## 二、快速安装（支持自定义镜像与按需回退完整 IDF）

### macOS / Linux

```bash
curl -fsSL https://raw.githubusercontent.com/FoloToy/ai-passport-idf-lite/main/tools/install.sh | bash
source ~/.ai-passport-sdk/v5.5.3/activate.sh
```

指定区域加速镜像（如新加坡华为云服务器）并一并拉取离线三案例模板工程：

```bash
./tools/install.sh \
  --mirror-url https://<新加坡镜像地址>/ai-passport-sdk/v5.5.3 \
  --with-starter ~/ai-passport-codelabs
```

后续若遇到裁剪包未包含的组件（如 `bluedroid`、`openthread` 或其他芯片），可随时一键回退完整官方 ESP-IDF v5.5.3：

```bash
./tools/install.sh --full
```

### Windows PowerShell

```powershell
.\tools\install.ps1 -WithStarter C:\ai-passport
# Windows 强烈建议添加 Defender 目录白名单（编译提速 2–3 倍）：
Add-MpPreference -ExclusionPath "C:\ai-passport-sdk", "C:\ai-passport"
```

---

## 三、仓库结构与 Releases 产物

- `tools/pack_c3_sdk.py`：跨平台自动化裁剪脚本（从标准官方 ESP-IDF + `riscv32-esp-elf` 一键产出精简包）。
- `tools/install.sh` / `tools/install.ps1`：跨平台一键安装脚本（支持 `--mirror-url` 镜像与 `--full` 回退）。
- `tools/fast-build.sh` / `tools/fast-build.ps1`：单命令增量编译 + `merge-bin` + 受保护布局校验 + 打印 `build/merged.bin` 绝对路径、字节数与 SHA-256。
- `codelabs-overlay/`：面向三案例极速开发的精简覆盖配置（`MINIMAL_BUILD` + 预开 6 档 LVGL 字号 + 单一入口 `main/app_case.c`）。
- `cases/`：工卡、电子宠物、离线番茄钟参考实现。
- `prompts/codearts-fast-prompt.md`：配套国际版 CodeArts（码道）极速提示词。
- `.github/workflows/build-release.yml`：GitHub Actions 四平台（`linux-x64`、`macos-arm64`、`macos-x64`、`win64`）全自动构建发布流水线。

## 许可说明

本仓库脚本、模板与示例源码采用 [MIT License](LICENSE)。GitHub Releases 中分发的裁剪版 ESP-IDF、GCC 工具链与 LVGL 遵循各自上游开源许可，详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
