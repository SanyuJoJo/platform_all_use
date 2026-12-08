package license

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"backend-go/internal/config"
)

// DefaultMachineFPVersion 新签发的机器指纹版本。
const DefaultMachineFPVersion = 3

// GetMachineCodeForVersion 按授权文件中的 machine_fp_version 计算机器码。
func GetMachineCodeForVersion(version int) string {
	if version >= 3 {
		return GetMachineCodeV3()
	}
	return GetMachineCode()
}

// GetMachineCodeV3 复合机器指纹：
//
//	SHA256("plats-fp-v3|smbios=..|board=..|disk=..|tpm=..|cpu=..|macs=..")
//
// 组件值先做 SHA256，再进入总指纹；不把原始序列号写入申请/授权。
func GetMachineCodeV3() string {
	if override := machineCodeOverride(); override != "" {
		return override
	}
	comps := collectMachineComponents()
	if comps["smbios"] == "" && comps["board"] == "" && comps["disk"] == "" {
		// 没有稳定的 DMI/磁盘信息时，退回旧算法，避免容器/精简系统指纹漂移。
		return GetMachineCode()
	}
	keys := []string{"smbios", "board", "disk", "tpm", "cpu", "macs"}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+sha256Short(comps[k]))
	}
	raw := "plats-fp-v3|" + strings.Join(parts, "|")
	sum := sha256.Sum256([]byte(raw))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func machineCodeOverride() string {
	if config.C == nil {
		return ""
	}
	return strings.TrimSpace(config.C.LicenseMachineCodeOverride)
}

func sha256Short(s string) string {
	if s == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func collectMachineComponents() map[string]string {
	out := map[string]string{
		"smbios": readFirst(
			"/sys/class/dmi/id/product_uuid",
			"/sys/class/dmi/id/product_serial",
		),
		"board": readFirst("/sys/class/dmi/id/board_serial"),
		"disk":  readDiskSerial(),
		"tpm":   "",
		"cpu":   cpuID(),
		"macs":  macSet(),
	}
	if runtime.GOOS == "windows" {
		out["smbios"] = firstNonEmpty(out["smbios"], wmicValue("csproduct", "uuid"))
		out["board"] = firstNonEmpty(out["board"], wmicValue("baseboard", "serialnumber"))
		out["disk"] = firstNonEmpty(out["disk"], wmicValue("diskdrive", "serialnumber"))
		out["cpu"] = firstNonEmpty(out["cpu"], wmicValue("cpu", "processorid"))
	}
	return out
}

func readFirst(paths ...string) string {
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil {
			if v := strings.TrimSpace(string(b)); v != "" {
				return v
			}
		}
	}
	return ""
}

func readDiskSerial() string {
	entries, err := os.ReadDir("/sys/block")
	if err != nil {
		return ""
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "loop") || strings.HasPrefix(name, "ram") {
			continue
		}
		if v := readFirst("/sys/block/" + name + "/device/serial"); v != "" {
			return v
		}
	}
	return ""
}

func cpuID() string {
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile("/proc/cpuinfo")
		if err != nil {
			return ""
		}
		var vendor, model string
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "vendor_id") && vendor == "" {
				vendor = strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
			}
			if strings.HasPrefix(line, "model name") && model == "" {
				model = strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
			}
		}
		return vendor + "|" + model
	}
	return ""
}

func macSet() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var macs []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || len(iface.HardwareAddr) < 6 {
			continue
		}
		macs = append(macs, strings.ToLower(iface.HardwareAddr.String()))
	}
	sort.Strings(macs)
	return strings.Join(macs, ",")
}

func wmicValue(alias, field string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "wmic", alias, "get", field, "/value").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(line), strings.ToLower(field)+"=") {
			return strings.TrimSpace(line[len(field)+1:])
		}
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
