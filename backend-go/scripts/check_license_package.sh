#!/usr/bin/env bash
# ============================================================================
# 客户包离线授权检查
#
# 目的：验证 Stage 2 的“客户零安装、私钥不出服务端”在发行包层面成立。
#
# 检查项：
#   1. license_core 可执行文件存在（客户端自带校验能力）；
#   2. 签名公钥 license_pub.pem 存在；
#   3. 厂商加密公钥 license_enc_pub.pem 存在（生成申请文件）；
#   4. 不存在厂商私钥 license_priv.pem / license_enc_priv.pem；
#   5. license_core 动态库依赖可解析（ldd 无 "not found"）；
#   6. 不包含 CRL/NTP/NTS 运行所需的外部组件目录（仅提示）。
#
# 用法：
#   ./scripts/check_license_package.sh [install_root]
#   PLATS_INSTALL_ROOT=/opt/plats_tool ./scripts/check_license_package.sh
#
# 退出码：0 = 通过；1 = 存在必须修复的问题
# ============================================================================
set -euo pipefail

ROOT="${1:-${PLATS_INSTALL_ROOT:-/opt/plats_tool}}"
CORE_BIN="$ROOT/core/bin/license_core"
CORE_LIB="$ROOT/core/libs"
FAILED=0

ok()   { echo "OK   $*"; }
warn() { echo "WARN $*"; }
fail() { echo "FAIL $*" >&2; FAILED=1; }

if [ ! -d "$ROOT" ]; then
    echo "FAIL 安装根目录不存在：$ROOT" >&2
    exit 1
fi

# 1-3. 必需文件
for f in \
    "core/bin/license_core" \
    "core/conf/license_pub.pem" \
    "core/conf/license_enc_pub.pem"
do
    if [ -f "$ROOT/$f" ]; then
        ok "存在 $f"
    else
        fail "缺少 $f"
    fi
done

if [ -f "$CORE_BIN" ] && [ ! -x "$CORE_BIN" ]; then
    fail "license_core 不可执行：$CORE_BIN"
fi

# 4. 厂商私钥绝不能进入客户包（客户自己的 install_priv.pem 在 data 目录，允许）
FORBIDDEN=$(find "$ROOT" -type f \
    \( -name 'license_priv.pem' -o -name 'license_enc_priv.pem' \) \
    -not -path "$ROOT/data/license/install/*" 2>/dev/null || true)
if [ -n "$FORBIDDEN" ]; then
    fail "发现厂商私钥："
    echo "$FORBIDDEN" | sed 's/^/     /' >&2
else
    ok "未发现厂商私钥"
fi

# 5. 动态库依赖
if [ -f "$CORE_BIN" ] && command -v ldd >/dev/null 2>&1; then
    LDD_OUT=$(LD_LIBRARY_PATH="$CORE_LIB:$CORE_LIB/tongsuo/libs:$CORE_LIB/bin/tongsuo/libs:${LD_LIBRARY_PATH:-}" \
        ldd "$CORE_BIN" 2>&1 || true)
    if echo "$LDD_OUT" | grep -q 'not found'; then
        fail "license_core 存在未解析的动态库："
        echo "$LDD_OUT" | grep 'not found' | sed 's/^/     /' >&2
    else
        ok "license_core 动态库依赖可解析"
    fi
elif [ -f "$CORE_BIN" ]; then
    warn "缺少 ldd，跳过动态库依赖检查"
fi

# 6. 历史组件提示（不影响离线授权，但客户包不应要求）
for d in "core/ntp" "core/nts" "core/crl"; do
    if [ -e "$ROOT/$d" ]; then
        warn "发现历史目录 $d（Stage 2 客户端不需要）"
    fi
done

if [ "$FAILED" -ne 0 ]; then
    echo "RESULT: FAIL（$ROOT）" >&2
    exit 1
fi
echo "RESULT: PASS（$ROOT）"
exit 0
