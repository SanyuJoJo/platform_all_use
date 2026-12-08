package license

import (
	"testing"

	"backend-go/internal/config"
)

// TestMachineCodeVersionOverride 显式覆盖时各版本返回同一机器码。
func TestMachineCodeVersionOverride(t *testing.T) {
	old := config.C
	config.C = &config.Config{LicenseMachineCodeOverride: "TEST-MACHINE-OVERRIDE"}
	t.Cleanup(func() { config.C = old })

	for _, v := range []int{1, 2, 3} {
		if got := GetMachineCodeForVersion(v); got != "TEST-MACHINE-OVERRIDE" {
			t.Fatalf("version %d: got %q", v, got)
		}
	}
	if got := GetMachineCodeV3(); got != "TEST-MACHINE-OVERRIDE" {
		t.Fatalf("v3 override: got %q", got)
	}
}

// TestMachineCodeV3Deterministic 同一台机器连续计算必须稳定。
func TestMachineCodeV3Deterministic(t *testing.T) {
	old := config.C
	config.C = nil
	t.Cleanup(func() { config.C = old })

	a := GetMachineCodeV3()
	b := GetMachineCodeV3()
	if a == "" {
		t.Fatal("machine code should not be empty")
	}
	if a != b {
		t.Fatalf("machine code not stable: %q != %q", a, b)
	}
}

// TestMachineCodeV3FallbackMatchesV1 无法采集 DMI/磁盘时退回 v1 算法，
// 保证容器等环境下 v3 不会产生飘移。
func TestMachineCodeV3FallbackMatchesV1(t *testing.T) {
	comps := collectMachineComponents()
	if comps["smbios"] != "" || comps["board"] != "" || comps["disk"] != "" {
		t.Skip("宿主机存在 DMI/磁盘信息，跳过回退分支")
	}
	if GetMachineCodeV3() != GetMachineCode() {
		t.Fatal("v3 fallback should equal v1")
	}
}
