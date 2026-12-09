#!/usr/bin/env bash
# Dynamically scale AI Passport Cloud Build workers up or down using plain Docker (no compose plugin required).
# Usage:
#   ./scale-workers.sh <desired_count>   # e.g. ./scale-workers.sh 3  or  ./scale-workers.sh 1
#   ./scale-workers.sh status            # list active worker containers and gateway status
set -euo pipefail

NET_NAME="${NET_NAME:-ai-passport-cloud-net}"
WORKER_IMAGE="${WORKER_IMAGE:-folotoy/ai-passport-cloud-worker:v5.5.3-c3-lite.1}"
GATEWAY_URL="${GATEWAY_URL:-http://ai-passport-cloud-gateway:8795}"
REGION="${REGION:-cn}"
WORKER_SLOTS="${WORKER_SLOTS:-1}"
BUILD_TIMEOUT_SEC="${BUILD_TIMEOUT_SEC:-40}"
ENV_FILE="${ENV_FILE:-/opt/ai-passport-cloud-build/.env.live}"

if [[ -f "${ENV_FILE}" ]]; then
    # shellcheck disable=SC1090
    source "${ENV_FILE}"
fi

WORKER_TOKEN="${WORKER_TOKEN:?WORKER_TOKEN must be set (or in ${ENV_FILE})}"

if [[ "${1:-}" == "status" ]]; then
    echo "=== Docker Worker Containers ==="
    docker ps --filter "name=^ai-passport-cloud-worker-" --format "table {{.Names}}\t{{.Status}}\t{{.Image}}"
    echo "=== Gateway Registered Workers ==="
    curl -fsS -H "X-Worker-Token: ${WORKER_TOKEN}" http://127.0.0.1:8795/internal/admin/workers
    echo ""
    exit 0
fi

DESIRED="${1:?Usage: $0 <desired_count|status>}"
if ! [[ "${DESIRED}" =~ ^[0-9]+$ ]]; then
    echo "ERROR: desired_count must be a non-negative integer" >&2
    exit 2
fi

docker network inspect "${NET_NAME}" >/dev/null 2>&1 || docker network create "${NET_NAME}"

# Scale up: start workers 1..DESIRED if missing
for ((i = 1; i <= DESIRED; i++)); do
    name="ai-passport-cloud-worker-${i}"
    if docker ps -q --filter "name=^/${name}$" | grep -q .; then
        echo "[scale] ${name} already running"
        continue
    fi
    docker rm -f "${name}" >/dev/null 2>&1 || true
    echo "[scale] starting ${name} (slots=${WORKER_SLOTS}) ..."
    docker run -d \
        --name "${name}" \
        --network "${NET_NAME}" \
        --restart unless-stopped \
        --cap-drop=ALL \
        --security-opt=no-new-privileges:true \
        --memory=1800m \
        --pids-limit=256 \
        -e GATEWAY_URL="${GATEWAY_URL}" \
        -e WORKER_TOKEN="${WORKER_TOKEN}" \
        -e WORKER_ID="${name}" \
        -e REGION="${REGION}" \
        -e WORKER_SLOTS="${WORKER_SLOTS}" \
        -e BUILD_TIMEOUT_SEC="${BUILD_TIMEOUT_SEC}" \
        "${WORKER_IMAGE}" >/dev/null
done

# Scale down: gracefully drain (SIGTERM with 45s grace) workers > DESIRED
mapfile -t existing < <(docker ps -a --filter "name=^ai-passport-cloud-worker-" --format '{{.Names}}' | sort)
for name in "${existing[@]}"; do
    idx="${name#ai-passport-cloud-worker-}"
    if [[ "${idx}" =~ ^[0-9]+$ ]] && (( idx > DESIRED )); then
        echo "[scale] gracefully draining and removing ${name} ..."
        curl -fsS -X POST -H "X-Worker-Token: ${WORKER_TOKEN}" "http://127.0.0.1:8795/internal/admin/workers/${name}/drain" >/dev/null 2>&1 || true
        docker stop -t 45 "${name}" >/dev/null 2>&1 || true
        docker rm -f "${name}" >/dev/null 2>&1 || true
    fi
done

echo "[scale] done. Current workers:"
docker ps --filter "name=^ai-passport-cloud-worker-" --format "table {{.Names}}\t{{.Status}}"
