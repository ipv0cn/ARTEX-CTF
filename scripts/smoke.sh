#!/usr/bin/env bash
# 对运行中的 ARTEX 做健康检查。
# 用法: scripts/smoke.sh [BASE_URL]
# 环境变量: ARTEX_URL（默认 http://127.0.0.1:8787）、ARTEX_USER / ARTEX_PASS（可选登录）、TIMEOUT（秒，默认 10）
set -euo pipefail
source "$(dirname "$0")/lib.sh"

BASE="${1:-${ARTEX_URL:-http://127.0.0.1:8787}}"
BASE="${BASE%/}"
TMO="${TIMEOUT:-10}"
tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT
fail=0

fetch() { # fetch <path> <expected_code> <label> [token]
  local path="$1" expect="$2" label="$3" token="${4:-}" code
  local -a hdr=()
  [ -n "$token" ] && hdr=(-H "Authorization: Bearer $token")
  code="$(curl -sS -m "$TMO" -o "$tmp" -w '%{http_code}' "${hdr[@]}" "$BASE$path" || true)"
  if [ "$code" = "$expect" ]; then
    printf '  ok    %-20s HTTP %s  %s\n' "$label" "$code" "$(head -c 160 "$tmp" | tr '\n' ' ')"
  else
    printf '  FAIL  %-20s HTTP %s (期望 %s)  %s\n' "$label" "${code:-000}" "$expect" "$(head -c 160 "$tmp" | tr '\n' ' ')"
    fail=1
  fi
}

echo "== $BASE =="
fetch /api/health 200 health
fetch /api/auth/status 200 auth-status

if [ -n "${ARTEX_USER:-}" ] && [ -n "${ARTEX_PASS:-}" ]; then
  echo "== 登录后接口 =="
  code="$(curl -sS -m "$TMO" -o "$tmp" -w '%{http_code}' -H 'Content-Type: application/json' -d "{\"username\":\"$ARTEX_USER\",\"password\":\"$ARTEX_PASS\"}" "$BASE/api/auth/login" || true)"
  if [ "$code" != "200" ]; then
    echo "  FAIL  登录 HTTP $code: $(head -c 200 "$tmp")"
    fail=1
  else
    token="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["token"])' "$tmp")"
    echo "  ok    登录"
    fetch /api/stats 200 stats "$token"
    fetch /api/tasks 200 tasks "$token"
  fi
else
  echo "提示: 未设置 ARTEX_USER / ARTEX_PASS，跳过登录相关检查"
fi

if [ "$fail" -ne 0 ]; then
  echo "结果: 冒烟失败"
  exit 1
fi
echo "结果: 冒烟通过"
