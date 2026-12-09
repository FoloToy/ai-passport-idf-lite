# AI Passport Cloud Build Service

面向 Android / iOS 移动端的 **AI Passport（ESP32-C3）极速云编译服务**，基于 `ai-passport-idf-lite` 构建：
- **控制面 Gateway**（Go 静态二进制，无外部依赖）：模板分发、安全校验、源码哈希缓存、任务队列、SSE 实时日志、固件直链下载（`200 OK` + 精确 `Content-Length`）、Worker 池调度与优雅排空。
- **执行面 Worker Pool**（预热 Docker 镜像）：内含只读 `esp-idf-c3`、`riscv32-esp-elf-c3` 与已完成首次冷编译的 `starter-base/build/`，增量编译 + `merge-bin` + `verify_firmware.py` 门禁仅需 **3–5 秒**。

## 区域部署规划
- **国内站（生产）**：`https://build-ai-passport.folotoy.cn`（配置模板：`.env.cn.example` + `deploy/nginx-build-cn.conf`）
- **国内测试站**：`https://dev-ai-passport.folotoy.cn/api/v1/cloud-build/*`（`deploy/nginx-dev-location.conf`）
- **美国/海外站**：`https://build-ai-passport.folotoy.com`（配置模板：`.env.com.example` + `deploy/nginx-build-com.conf`）

## 动态多 Worker 扩缩容
1. **同机动态扩缩**：
   ```bash
   docker compose up -d --scale worker=3   # 高峰扩容至 3 个 Worker
   docker compose up -d --scale worker=1   # 优雅排空缩回 1 个 Worker
   ```
2. **跨机挂载外部 Worker（任意 Linux 服务器即插即用）**：
   ```bash
   docker run -d --restart unless-stopped \
     --cap-drop=ALL --security-opt=no-new-privileges:true \
     -e GATEWAY_URL=https://build-ai-passport.folotoy.cn \
     -e WORKER_TOKEN="<your-worker-token>" \
     -e WORKER_SLOTS=2 \
     folotoy/ai-passport-cloud-worker:v5.5.3-c3-lite.1
   ```
3. **运维查看与优雅排空**：
   ```bash
   curl -H "X-Worker-Token: $WORKER_TOKEN" http://127.0.0.1:8795/internal/admin/workers
   curl -X POST -H "X-Worker-Token: $WORKER_TOKEN" http://127.0.0.1:8795/internal/admin/workers/<worker_id>/drain
   ```

## 本地测试
```bash
cd cloud-build
go vet ./...
go test -v -race ./...
```
