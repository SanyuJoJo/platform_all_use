#!/usr/bin/env bash
# ============================================================
# 透明代理 iptables 辅助脚本（不会自动执行）
#
# 用法：
#   sudo ./transparent-proxy-iptables.sh status   [port] [dports] [OUTPUT|PREROUTING]
#   sudo ./transparent-proxy-iptables.sh enable   18081 80,443 OUTPUT
#   sudo ./transparent-proxy-iptables.sh disable  18081 80,443 OUTPUT
#
# 说明：
#   - OUTPUT 用于本机进程流量；PREROUTING 用于经过本机的转发流量。
#   - 规则仅在当前运行期生效；重启后需重新添加，或自行持久化。
#   - 请先在平台创建 mode=transparent 策略并启动代理，再执行 enable。
# ============================================================
set -euo pipefail

ACTION="${1:-}"
PORT="${2:-18081}"
DPORTS="${3:-80,443}"
CHAIN="${4:-OUTPUT}"

if [ "$(id -u)" -ne 0 ]; then
  echo "需要 root 权限" >&2
  exit 1
fi

case "$CHAIN" in
  OUTPUT|PREROUTING) ;;
  *) echo "CHAIN 必须是 OUTPUT 或 PREROUTING" >&2; exit 2 ;;
esac

command -v iptables >/dev/null 2>&1 || { echo "未找到 iptables" >&2; exit 2; }
RULE=(-p tcp -m multiport --dports "$DPORTS" -j REDIRECT --to-ports "$PORT")

case "$ACTION" in
  enable)
    if iptables -t nat -C "$CHAIN" "${RULE[@]}" 2>/dev/null; then
      echo "规则已存在：$CHAIN $PORT $DPORTS"
    else
      iptables -t nat -A "$CHAIN" "${RULE[@]}"
      echo "已添加：iptables -t nat -A $CHAIN ${RULE[*]}"
    fi
    echo "提示：如需本机回环流量也经过代理，请确认路由/权限允许。"
    ;;
  disable)
    if iptables -t nat -C "$CHAIN" "${RULE[@]}" 2>/dev/null; then
      iptables -t nat -D "$CHAIN" "${RULE[@]}"
      echo "已删除：$CHAIN $PORT $DPORTS"
    else
      echo "规则不存在，无需删除"
    fi
    ;;
  status)
    echo "--- nat $CHAIN REDIRECT 规则 ---"
    iptables -t nat -S "$CHAIN" | grep -E "REDIRECT|$PORT" || echo "（无）"
    ;;
  *)
    sed -n '2,20p' "$0"
    exit 2
    ;;
esac
