package licenseclient

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// MachineCodeFingerprintLen 指纹长度（hex 字符数，128 bit）。
const MachineCodeFingerprintLen = 32

// Fingerprint 返回机器码的可读指纹（大写 hex，前 32 位）。
//
// 报错信息、日志与运维工单应展示该短指纹，而不是完整机器码：
// 完整机器码属于设备标识，不应随手外泄到截图与聊天记录里。
func Fingerprint(machineCode string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(machineCode)))
	out := strings.ToUpper(hex.EncodeToString(sum[:]))
	if len(out) > MachineCodeFingerprintLen {
		out = out[:MachineCodeFingerprintLen]
	}
	return out
}

// MachineCodeMatches License 是否绑定当前机器。
//
// 语义（放行必须显式写在 License 里，不能是"校验代码忘了写"）：
//   - License 未填 machine_code → 不校验机器，视为匹配；
//   - 填了 → 必须与当前机器码完全一致。
func MachineCodeMatches(licensed, current string) bool {
	licensed = strings.TrimSpace(licensed)
	if licensed == "" {
		return true
	}
	return licensed == strings.TrimSpace(current)
}
