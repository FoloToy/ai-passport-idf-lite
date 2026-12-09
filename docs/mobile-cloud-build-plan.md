# AI Passport 移动端云编译架构与实施规划（Android 优先，iOS 复用）

> **定位**：面向 FoloToy AI Passport（ESP32-C3）的移动端创作闭环方案——**移动端写代码（手写 / AI 辅助）→ 云端极速安全编译 → 手机内置模拟器即时试玩 → 一键烧录（OTG / 无线安装）**。  
> **实施优先级**：Phase 1 先在现有 Android App（`FoloToy/ai-passport-android`）落地完整闭环；Phase 2 由 iOS App（`FoloToy/ai-passport-ios`）复用同一套云编译 API 与无线安装链路。Windows ARM64 暂不纳入本期范围。

---

## 1. 背景与技术决策

### 1.1 为什么采用“端上写代码 + 云端编译”
1. **iOS 硬限制**：iOS 沙盒禁止未越狱 App 动态执行外部原生编译器进程（`gcc` / `ld` / `cmake` / `ninja` / `python`），且不向普通 App 开放通用 USB 串口刷机权限。
2. **Android 工程与体验权衡**：虽可借助 Termux + `linux-arm64` 折腾本地编译，但要集成进面向普通用户的原生 App 需绕过 Android 10+ W^X 限制并长期维护 NDK 交叉编译工具链，包体、发热与机型兼容成本过高。
3. **本仓库已具备云编译底座优势**：`ai-passport-idf-lite` 已将 ESP-IDF v5.5.3 + `riscv32-esp-elf` 压缩至 **~48 MB 压缩 / ~330 MB 解压**，并基于单入口槽位 `main/app_case.c` 与 `MINIMAL_BUILD=ON` 将增量构建 + `merge-bin` + `verify_firmware.py` 压到 **3.4–4.3 秒**，产物仅 **705–779 KB**，极其适合作为轻量化云端编译 Worker 底座。
4. **Android 端已具备“模拟试玩 + 双烧录”完整下游能力**：`FoloToy/ai-passport-android`（`cn.folotoy.aipassport`，Kotlin + Jetpack Compose，最新 `v0.1.2+`）现已完整实现：
   - **内置手机端 ESP-EMU 模拟器**（`ui/plays/SimulatorScreen.kt`）：基于 WebAssembly 版 ESP-EMU 与 FoloToy Passport Simulator 机身壳，只要将校验通过的固件存入 `cacheDir/firmware/<sha256>.bin`，即可离线在手机上直接预览画面与按键交互，无需连接实物硬件
   - **USB OTG 刷入**（`usb/UsbHub`、`usb/UsbJobs`、`usb/esp/` + `esp-flasher-stub`，含 `0x356000` 身份区保护）
   - **无线安装**（`ble/recovery/` Recovery v4 协议 `FFF0` + 固件预检 `firmware/` + `ui/plays/WirelessInstallScreen.kt`，手机校验后下发 HTTPS 直链供设备 Wi-Fi 拉取）
   - **账号与双语体系**（复用 `folo-ai-passport-landing-page` 的 `passport_session` Cookie + `X-CSRF-Token`，并内置 `core/Language.kt` 中英双语 `tr(...)`）

因此，只需补齐 **云编译服务** 与 **Android 端创作/编译界面**，即可在最短时间内跑通“写代码 → 4 秒出包 → 手机模拟器试玩 → 无线/OTG 刷真机”的完整闭环。

---

## 2. 总体架构

```mermaid
flowchart LR
    subgraph Mobile["移动端 (Phase 1: Android / Phase 2: iOS)"]
        Editor["代码编辑器 & 模板选择<br/>(main/app_case.c)"]
        AIAssist["AI 辅助改代码<br/>(可选 / M3)"]
        BuildUI["编译状态 / 实时日志 / 报错定位"]
        Sim["复用内置 ESP-EMU 模拟器<br/>(手机端无硬件即时试玩)"]
        Flasher["复用现有烧录模块<br/>Android: OTG + 无线安装<br/>iOS: 无线安装"]
    end

    subgraph Control["云编译控制面 (Build API Gateway)"]
        Auth["鉴权 & 限流<br/>(复用账号体系)"]
        Cache["源码哈希缓存<br/>(命中秒返)"]
        Queue["构建任务队列<br/>(Redis / 内存队列)"]
        Storage["固件产物存储<br/>(HTTPS 200 直链 + Content-Length)"]
    end

    subgraph Worker["云编译执行面 (Warm Worker Pool)"]
        Sandbox["无网只读沙盒容器<br/>(基于 ai-passport-idf-lite Linux x64)"]
        WarmSlot["预热工作区池<br/>(已含冷编译 build/ 缓存)"]
        Verify["verify_firmware.py 强制门禁<br/>(保护 cardid@0x356000 & recovery@0x700000)"]
    end

    Editor --> BuildUI
    AIAssist --> Editor
    BuildUI -- "POST /jobs (提交源码)" --> Auth
    Auth --> Cache
    Cache -- "未命中" --> Queue
    Queue --> Sandbox
    Sandbox --> WarmSlot --> Verify
    Verify -- "PASS: 上传 merged.bin" --> Storage
    Verify -- "日志/错误/状态 (SSE)" --> BuildUI
    Cache -- "命中直接返回 artifact" --> BuildUI
    Storage -- "merged.bin (700-780 KB)" --> Sim
    Storage -- "merged.bin (700-780 KB)" --> Flasher
    Flasher -- "USB OTG 或 BLE+Wi-Fi OTA" --> Device["AI Passport (ESP32-C3)"]
```

### 核心时序（单次编辑到模拟试玩 / 真机运行）

```mermaid
sequenceDiagram
    participant U as 用户 (Android App)
    participant API as Cloud Build API
    participant W as Warm Build Worker
    participant OSS as Artifact HTTP(S)
    participant D as AI Passport (C3)

    U->>API: POST /api/v1/cloud-build/jobs (template_id + app_case.c)
    API-->>U: 202 Accepted { job_id } (或命中缓存直接返回 succeeded)
    U->>API: GET /jobs/{job_id}/logs (SSE 实时日志)
    API->>W: 分配空闲预热工作区
    W->>W: 安全校验 -> 覆写 main/app_case.c -> idf.py merge-bin (~3.5s)
    W->>W: verify_firmware.py 校验分区与保护区
    W->>OSS: 上传 merged.bin (SHA-256 命名)
    W-->>API: 上报 succeeded + artifact metadata
    API-->>U: SSE 推送完成事件 { download_url, sha256, size_bytes }
    alt 手机模拟器试玩 (无需真机)
        U->>OSS: 下载 merged.bin 至 cacheDir/firmware/{sha256}.bin 并校验
        U->>U: 打开内置 SimulatorScreen (ESP-EMU) 立即预览画面与按键
    else 无线安装 (Recovery v4)
        U->>OSS: 下载并本地预检固件 (大小/芯片/分区表/SHA-256)
        U->>D: BLE FFF0 下发 HTTPS download_url
        D->>OSS: 设备 Wi-Fi 拉取 merged.bin 并重启运行
    else USB OTG 刷入
        U->>OSS: 下载 merged.bin 到本地缓存
        U->>D: UsbJobs 保护 0x356000 并写入 0x0 镜像
    end
```

---

## 3. 云编译服务设计

### 3.1 预热工作区池（Warm Workspace Pool）—— 保证 4–6 秒出包
本仓库首次冷编译耗时 ~35s，增量编译仅 **3.4–4.3s**。为让手机端获得“秒级”体验，Worker 必须使用预热池而非每次冷启动：

1. **构建基础镜像（Docker）**：
   - 基于 Debian/Ubuntu 轻量镜像，预装 `cmake`、`ninja`、`ccache`、`python3` 与 `ai-passport-idf-lite` 的 `esp-idf-v5.5.3-c3-lite` + `riscv32-esp-elf-14.2.0-c3-linux-x64` + `ai-passport-codelabs-starter-v5.5.3`。
   - 镜像构建阶段（`docker build`）即完成一次 `fast-build.sh` 冷编译，将预热好的 `starter-base/`（含完整 `build/` 和 `managed_components/`）固化为**只读基线层**。
2. **任务级工作区复用与重置**：
   - 每个 Worker 维护固定数量（例如 `N = CPU 核数 / 2`）的工作区槽位，或基于 **OverlayFS** 将只读 `starter-base/` 挂载为 `lowerdir`、每次任务分配独立临时 `upperdir`（任务结束后直接丢弃 `upperdir`，毫秒级恢复干净状态，彻底杜绝跨用户状态污染！）。
   - 写入用户提交的 `main/app_case.c`（和可选 `main/app_case.h`），调用精简增量编译与 `merge-bin`，再运行 `tools/verify_firmware.py`。
3. **内容哈希缓存**：
   - 计算 `cache_key = sha256(sdk_version + template_id + sorted(files))`。
   - 相同源码（如课堂/活动中多人编译同一个案例或反复重编）直接命中缓存，**< 200 ms** 返回已有 `artifact`。

### 3.2 安全隔离与防注入（关键红线）
云端编译用户提交的 C 代码存在典型安全风险（预处理指令读宿主机文件、构造编译炸弹消耗 CPU/内存、篡改构建脚本 RCE）。必须实施以下 5 层防线：

| 层级 | 防护措施 |
| :--- | :--- |
| **1. 文件白名单** | Phase 1 仅接受 `main/app_case.c` 与可选 `main/app_case.h`；单文件大小上限 256 KB；严禁修改 `CMakeLists.txt`、`sdkconfig*`、`partitions.csv`、`main/main.c`、`components/`、`tools/`。 |
| **2. 源码静态预检** | 拒绝含绝对路径或路径穿越的 `#include`（如 `#include "/..."`、`#include ".."`）、拒绝 `#embed`、拒绝非 UTF-8 二进制内容。 |
| **3. 进程/容器强沙盒** | 编译子进程在无网络（`--network=none`）、非 root 用户、只读 SDK/IDF 挂载、无额外 Linux capabilities 的沙盒中运行（Docker + seccomp 或 `bubblewrap` / gVisor）。 |
| **4. 严格资源配额** | 单任务限制：超时 **30 秒**、内存 **≤ 2 GB**、CPU **≤ 2 核**、进程数 **≤ 128**、输出日志 **≤ 512 KB**、临时磁盘 **≤ 256 MB**。 |
| **5. 固件门禁校验** | 强制执行 `verify_firmware.py` 校验 `0x0` 合并镜像、8 MB Flash 边界、≤ 3 MB 应用上限、以及 `cardid@0x356000` 与 `recovery@0x700000` 保护分区，不通过则拒绝生成产物。 |

### 3.3 产物分发要求（适配现有无线安装协议）
根据 `FoloToy/ai-passport-android` 现有无线安装机制（Recovery v4）：
- 产物下载接口必须直接返回 **`HTTP 200 OK`** 与准确的 **`Content-Length`**，避免多跳 302 重定向（ESP32-C3 Recovery 下载器对直链兼容性最佳）。
- 产物默认保留期可设为 **24 小时**（或 7 天），过期自动清理；同时返回 `sha256`、`size_bytes` 与 `verify_status` 供 App 预检。

### 3.4 弹性多 Worker 与动态扩缩容设计
为支持日常低成本常驻与活动高峰（如 CodeLabs / 黑客松百人并发）秒级扩容，执行面采用**完全无状态、Pull 模式**的水平弹性架构：
1. **秒级动态扩容（Scale-out）**：
   - 将 `esp-idf-c3`、`riscv32-esp-elf-c3` 与已完成冷编译的 `starter-base/build/` 打包进同一个基础 Docker 镜像。
   - 任意新主机（按量 ECS / 弹性容器 ECI/CCI / K8s Pod / 内网闲置 Linux）只需配置队列地址与 Worker Token 启动容器，**2–3 秒即可接入队列开始 4 秒级增量编译**，无需静态注册 IP，也无需重新冷编译。
2. **无损优雅缩容（Scale-in / Graceful Drain）**：
   - 收到 `SIGTERM` 或控制面 `draining` 指令后，Worker 立即停止拉取新任务，等待手中正在执行的 1–2 个任务（≤ 5 秒）完成并上传产物后安全退出；正在编译的客户端零中断。
   - 队列任务带租约超时（如 45 秒未 `ACK` 自动重投），防止抢占式节点意外宕机丢单。
3. **自动扩缩容策略**：
   - 常驻 `min_workers = 1` 保证日常随时 4 秒出包；当队列积压 `queue_depth > 3` 持续 10 秒时自动扩充 Worker（`docker compose up --scale worker=N` / K8s KEDA / 云弹性伸缩）；空闲超过 10 分钟自动缩回 `min_workers = 1`。
4. **多 Worker 无状态前提**：
   - 产物由 Worker 编完立刻上传共享对象存储（OSS/OBS/S3 或中心文件服务），Worker 销毁不影响固件下载。
   - 编译日志写入 Redis Stream / PubSub，网关统一转 SSE 推给客户端，不绑定具体 Worker 节点。

### 3.5 双区域独立部署（国内优先，美国独立）
- **国内站（优先上线）**：`https://build-ai-passport.folotoy.cn`（独立部署控制面 + 国内对象存储 + 国内弹性 Worker 池，保障国内手机及设备 Wi-Fi 无线下载低延迟）。
- **美国/海外站（独立部署）**：`https://build-ai-passport.folotoy.com`（复用完全相同的代码、镜像与编排，独立队列/存储与海外 Worker 池，面向海外用户与国际活动）。
- **客户端路由**：App 通过编译配置/区域设置切换 `CLOUD_BUILD_ORIGIN`（国内版默认 `https://build-ai-passport.folotoy.cn`，海外环境可切 `https://build-ai-passport.folotoy.com`）。

---

## 4. 统一云编译 API 契约（Android / iOS 共用）

服务独立部署于 **`https://build-ai-passport.folotoy.cn`**（国内优先）与 **`https://build-ai-passport.folotoy.com`**（美国/海外独立部署），API 路径前缀统一为 `/api/v1/cloud-build`，复用现有账号会话或 Bearer Token 鉴权。

### 4.1 获取模板列表
`GET /api/v1/cloud-build/templates`

返回预设模板（对应本仓库 `cases/`：`starter`、`case01_badge`、`case02_pet`、`case03_pomodoro`）：
```json
{
  "sdk_version": "v5.5.3-c3-lite.1",
  "templates": [
    {
      "id": "badge",
      "name": "电子工卡",
      "description": "离线竖屏工卡，短按 OK 切换详情页",
      "editable_files": ["main/app_case.c", "main/app_case.h"],
      "files": [
        { "path": "main/app_case.c", "content": "..." },
        { "path": "main/app_case.h", "content": "..." }
      ]
    }
  ]
}
```

### 4.2 提交构建任务
`POST /api/v1/cloud-build/jobs`

请求体：
```json
{
  "template_id": "badge",
  "sdk_version": "v5.5.3-c3-lite.1",
  "files": [
    {
      "path": "main/app_case.c",
      "content": "// user C code..."
    }
  ],
  "client": {
    "platform": "android",
    "app_version": "1.2.0"
  }
}
```

响应体（`202 Accepted` 或命中缓存时 `200 OK`）：
```json
{
  "job_id": "bld_01JXYZ...",
  "status": "queued",
  "cache_hit": false,
  "queue_position": 1
}
```

### 4.3 查询任务状态与结果
`GET /api/v1/cloud-build/jobs/{job_id}`

成功示例：
```json
{
  "job_id": "bld_01JXYZ...",
  "status": "succeeded",
  "stage": "done",
  "elapsed_ms": 4120,
  "cache_hit": false,
  "diagnostics": [],
  "artifact": {
    "artifact_id": "art_01JXYZ...",
    "filename": "merged.bin",
    "download_url": "https://build-ai-passport.folotoy.cn/api/v1/cloud-build/artifacts/art_01JXYZ.../merged.bin",
    "size_bytes": 780185,
    "sha256": "e3b0c442...",
    "target": "esp32c3",
    "verify_status": "PASS",
    "expires_at": "2026-12-10T02:00:00Z"
  }
}
```

编译失败示例（结构化解析 GCC 报错，便于手机编辑器直接标红跳转）：
```json
{
  "job_id": "bld_01JXYZ...",
  "status": "failed",
  "stage": "compiling",
  "elapsed_ms": 1850,
  "error_code": "COMPILE_ERROR",
  "diagnostics": [
    {
      "file": "main/app_case.c",
      "line": 42,
      "column": 15,
      "severity": "error",
      "message": "expected ';' before 'lv_label_set_text'"
    }
  ],
  "log_tail": "..."
}
```

### 4.4 流式构建日志（SSE）
`GET /api/v1/cloud-build/jobs/{job_id}/logs`

- `Content-Type: text/event-stream`
- 事件类型：`stage`（阶段切换）、`log`（编译输出行）、`result`（最终成功/失败 JSON，与 `GET /jobs/{job_id}` 一致）。

### 4.5 固件直链下载
`GET /api/v1/cloud-build/artifacts/{artifact_id}/merged.bin`

- 返回 `200 OK`、`Content-Type: application/octet-stream`、`Content-Length: <exact_bytes>`、`ETag: "<sha256>"`。
- 校验短时签名 token（放 query 参数或不可预测的高熵 `artifact_id`），确保 ESP32-C3 设备在无 Cookie 条件下也能直接通过 Wi-Fi 下载。

---

## 5. Phase 1：Android 端实施规划（`FoloToy/ai-passport-android`）

基于现有 Kotlin + Jetpack Compose 架构，新增「**创作（Studio）**」模块，最大程度复用现有模块：

### 5.1 新增模块与目录规划
```text
app/src/main/java/cn/folotoy/aipassport/
  studio/
    data/
      CloudBuildApi.kt          # 对接 /api/v1/cloud-build/*（复用 ApiClient 会话与 CSRF）
      CloudBuildModels.kt       # Template / Job / Diagnostic / Artifact 模型
      ProjectStore.kt           # 本地草稿项目持久化（Room 或本地 JSON + 源文件目录）
    domain/
      CloudBuildUseCase.kt      # 提交构建、SSE 订阅、超时/重试、缓存下载
    ui/
      StudioProjectListScreen.kt # 我的创作列表 + 从官方模板新建（工卡/宠物/番茄钟/空白）
      CodeEditorScreen.kt        # 代码编辑页（语法高亮 + 快捷符号栏 + 报错行高亮 + 编译按钮）
      BuildConsoleSheet.kt       # 底部抽屉：实时日志、阶段进度、结构化错误点击跳转、产物信息
      DeployActionSheet.kt       # 编译成功后一键选择：「模拟器试玩」「无线安装」「USB OTG 刷入」
```

### 5.2 移动端编码体验关键设计
1. **代码编辑器选型**：优先采用成熟的 Android 开源代码编辑器组件（如 `Rosemoe/sora-editor`，支持 Compose 封装、C 语法高亮、行号、报错波浪线、撤销/重做），界面文案遵循现有 `core/Language.kt` 中英双语 `tr(...)` 规范。
2. **手机输入优化**：在软键盘上方提供**编程快捷工具栏**（`Tab`、`{}`、`()`、`[]`、`;`、`"`、`->`、`#`、`//`、撤销/重做），降低手机改代码门槛。
3. **编辑范围引导**：默认直接打开 `main/app_case.c`，顶部展示可折叠的 API 速查卡片（按键事件 `bsp_btn_t`、预开 6 档 LVGL 字体、常用 `lv_label` / `lv_timer` 示例）。
4. **“先试玩、后刷机”无缝衔接**：
   - 点击 **模拟器试玩（默认推荐，零硬件依赖）**：下载 `merged.bin` 到 `context.cacheDir/firmware/<sha256>.bin` 并完成 `FirmwareImage` 校验后，直接跳转复用现有 `ui/plays/SimulatorScreen.kt`（通过 `Simulator.url(sha256)` 加载离线 ESP-EMU），立刻在手机里看到 AI Passport 真实屏幕渲染并测试 OK 键等交互。
   - 点击 **无线安装**：将 `artifact.download_url` 与 `sha256` 直接传入现有 `device/` + `ble/recovery/` + `WirelessInstallScreen` 无线安装流程（先预检再通知设备 Wi-Fi 下载）。
   - 点击 **USB OTG 刷入**：直接复用已缓存并校验好的 `merged.bin` 文件，调用现有 `usb/UsbJobs` + `UsbJobScreen` 本地 `.bin` 刷入流程（自动保留 `0x356000` 身份区保护）。

### 5.3 AI 辅助写代码（M3 增强项）
- 在 `CodeEditorScreen` 增加「AI 助手」浮窗/抽屉，直接复用本仓库 [prompts/codearts-fast-prompt.md](../prompts/codearts-fast-prompt.md) 的安全约束规则。
- 支持两种高频场景：
  1. **自然语言生成/修改**：例如“把工卡名字改成 MIA CHEN，背景换成深蓝” → 后端 LLM 返回更新后的 `app_case.c` → 手机端展示 Diff 一键采纳并自动触发云编译。
  2. **编译报错一键修复**：编译失败时自动把 `diagnostics` + 当前源码发给 AI，生成修复补丁，形成手机端自愈循环。

---

## 6. Phase 2：iOS 端复用规划（`FoloToy/ai-passport-ios`）

待 Android 端跑通并稳定后，iOS 端仅需实现 UI 层与网络层：
- **100% 复用** 云编译 API、模板定义、源码缓存与 AI 辅助接口。
- **烧录路径**：仅开放 **无线安装（Recovery v4 BLE `FFF0` + Wi-Fi 下载）**，不引入任何 USB 刷机依赖，完全符合 App Store 审核规范。

---

## 7. 里程碑与验收标准

| 阶段 | 预计周期 | 交付物 | 验收标准 |
| :--- | :---: | :--- | :--- |
| **M0：云编译容器底座** | 1–2 天 | 本仓库新增 `cloud-build/Dockerfile`、预热脚本、OverlayFS 沙盒执行器与 GCC 错误解析器 | 本地 Docker 内增量编译 `case01`/`02`/`03` 均 **≤ 5s**，且通过 `verify_firmware.py`；恶意 `#include "/etc/passwd"` 被拦截 |
| **M1：云编译服务 MVP** | 3–5 天 | Build API Gateway + Warm Worker Pool + 产物直链服务 + 部署上线（含限流/清理定时任务） | 5 并发压测下 P95 编译耗时 **< 10s**；产物直链返回 `200 OK` + 精确 `Content-Length`；相同源码命中缓存 **< 200ms** |
| **M2：Android 创作+编译+试玩/烧录闭环** | 5–7 天 | `ai-passport-android` 接入模板管理、代码编辑器、云编译日志/错误跳转，以及内置模拟器试玩 + OTG + 无线安装联动 | 实机验证：手机改完 `case01` 名字 → 点击编译（≤ 8s 端到端）→ 先在内置 `SimulatorScreen` 直接预览并测按键通过，再分别通过 **OTG** 与 **无线安装** 刷入 AI Passport 并正常显示新名字；编译出错可定位到具体行号 |
| **M3：AI 辅助与社区联动** | 3–5 天 | AI 自然语言改代码、报错一键修复、可选“一键投稿为社区玩法” | 手机全程不动键盘、纯语音/文字描述即可完成一次二创并无线刷机成功 |
| **M4：iOS 复用落地** | 3–5 天 | `ai-passport-ios` 接入创作页 + 云编译 + 无线安装 | iPhone 上完成改代码 → 云编译 → Recovery v4 无线刷入实机验证 |

---

## 8. 实施前待确认事项

- ~~**云编译服务部署与域名**~~：**已确认**——国内优先部署 `https://build-ai-passport.folotoy.cn`，美国独立部署 `https://build-ai-passport.folotoy.com`（同构双套独立运行，支持多 Worker 动态扩缩容）。
1. **云编译后端代码归属**：直接放在 `FoloToy/ai-passport-idf-lite/cloud-build/` 下，还是单独新建仓库（如 `FoloToy/ai-passport-cloud-build`）？
2. **账号鉴权复用**：云编译 API 是否直接复用 `folo-ai-passport-landing-page` 的 `passport_session` Cookie + `X-CSRF-Token`（跨子域 `.folotoy.cn` 共享 Cookie 或通过主站换取短时 JWT）？
3. **设备无线下载约束**：确认 `ai-passport-miniapp-installer`（Recovery v4）拉取 `build-ai-passport.folotoy.cn` 产物直链时对 HTTPS 根证书 / 域名白名单是否有特殊要求。
4. **M2 范围确认**：Android 首个内测版是否先交付「模板 + 手动代码编辑 + 云编译 + 模拟试玩 + OTG/无线安装」闭环，下一迭代再叠加 AI 辅助写代码，还是 M2 同步带入基础 AI 改代码？
