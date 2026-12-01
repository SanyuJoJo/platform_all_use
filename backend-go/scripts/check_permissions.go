//go:build ignore

// check_permissions.go 权限码一致性检查（E-02）。
//
// 用法（在 backend-go 目录）：
//
//	go run scripts/check_permissions.go
//
// 检查三方差集：
//  1. Handler  ：`middleware.RequirePermission("code")` —— 真正的执行点；
//  2. 菜单种子 ：menu/seed.go 中 `Perms: "code"` —— 管理员能勾选到的权限；
//  3. 路由清单 ：route_perm/seed.go 中 `PermissionCode: "code"` —— 接口文档清单。
//
// 判定规则：
//   - Handler 使用的权限码 必须在菜单种子中出现，否则永远无法授权（致命）；
//   - 路由清单出现但 Handler 未使用的码 → 清单过期（致命）；
//   - 菜单种子出现但 Handler 未使用的码 → 由 allowlist 显式声明（如服务端前置校验、
//     仅前端按钮）；未声明则告警，防止拼写错误悄悄生效。
//
// 任一致命问题存在时进程以非 0 退出，可直接接入 CI。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// menuOnlyAllowed 只在菜单里出现、Handler 不直接使用的权限码。
//
// 每一项都要写明原因，新增条目时应同步确认“真的不会 403”。
var menuOnlyAllowed = map[string]string{
	// 仅由前端按钮控制，实际写操作走 /crypto/operations（crypto_console:operation:execute）。
	"crypto_console:crl:create": "前端按钮，写操作走 crypto_console:operation:execute",
	"crypto_console:key:manage": "前端按钮，写操作走 crypto_console:operation:execute",
	// 模块管理菜单自身的可见性控制；具体安装/卸载使用 create/delete。
	"module_manager:module:view": "菜单可见性，接口由 view/create/edit/delete 组合",
}

// routeOnlyAllowed 只在路由清单中出现、Handler 未使用的码。
var routeOnlyAllowed = map[string]string{}

var (
	reHandlerPerm = regexp.MustCompile(`RequirePermission\("([^"]+)"\)`)
	reMenuPerm    = regexp.MustCompile(`Perms:\s*"([^"]+)"`)
	reRoutePerm   = regexp.MustCompile(`PermissionCode:\s*"([^"]+)"`)
)

func main() {
	root, err := moduleRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "定位模块根目录失败: %v\n", err)
		os.Exit(2)
	}

	handler, err := scanAdd(root, ".go", reHandlerPerm)
	if err != nil {
		fmt.Fprintf(os.Stderr, "扫描 Handler 失败: %v\n", err)
		os.Exit(2)
	}
	menu, err := scanFile(filepath.Join(root, "internal", "modules", "menu", "seed.go"), reMenuPerm)
	if err != nil {
		fmt.Fprintf(os.Stderr, "扫描菜单种子失败: %v\n", err)
		os.Exit(2)
	}
	route, err := scanFile(filepath.Join(root, "internal", "modules", "route_perm", "seed.go"), reRoutePerm)
	if err != nil {
		fmt.Fprintf(os.Stderr, "扫描路由清单失败: %v\n", err)
		os.Exit(2)
	}

	failed := false

	// 1. Handler ⊆ 菜单（否则永远 403）
	if missing := diff(handler, menu); len(missing) > 0 {
		failed = true
		fmt.Println("[FATAL] Handler 使用了菜单中不存在的权限码（用户永远无法授权）:")
		for _, c := range missing {
			fmt.Printf("  - %s\n", c)
		}
	}

	// 2. 路由清单 ⊆ Handler（否则清单过期，误导排障）
	if stale := diff(route, handler); len(stale) > 0 {
		failed = true
		fmt.Println("[FATAL] 路由清单里有 Handler 未校验的权限码（清单过期）:")
		for _, c := range stale {
			if _, ok := routeOnlyAllowed[c]; ok {
				fmt.Printf("  - %s（已声明例外: %s）\n", c, routeOnlyAllowed[c])
				continue
			}
			fmt.Printf("  - %s\n", c)
		}
	}

	// 3. Handler ⊆ 路由清单（漏登记清单）
	if missing := diff(handler, route); len(missing) > 0 {
		failed = true
		fmt.Println("[FATAL] Handler 校验了但路由清单未登记的权限码:")
		for _, c := range missing {
			fmt.Printf("  - %s\n", c)
		}
	}

	// 4. 菜单多余项：告警
	if extra := diff(menu, handler); len(extra) > 0 {
		var undeclared []string
		for _, c := range extra {
			if _, ok := menuOnlyAllowed[c]; !ok {
				undeclared = append(undeclared, c)
			}
		}
		if len(undeclared) > 0 {
			fmt.Println("[WARN] 菜单中存在但 Handler 未使用的权限码（若为拼写错误请修正）:")
			for _, c := range undeclared {
				fmt.Printf("  - %s\n", c)
			}
		}
	}

	fmt.Printf("\n统计: handler=%d menu=%d route=%d\n",
		len(handler), len(menu), len(route))
	if failed {
		fmt.Println("结果: FAIL")
		os.Exit(1)
	}
	fmt.Println("结果: PASS")
}

// scanAdd 执行前会先剔除注释行，避免把文档示例误当真实注册。
var reCommentLine = regexp.MustCompile(`(?m)^\s*//.*$`)

// moduleRoot 向上查找 go.mod，定位 backend-go 模块根目录。
func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("未找到 go.mod")
		}
		dir = parent
	}
}

// scanAdd 递归扫描目录下所有 .go 文件（测试文件除外）。
func scanAdd(root, ext string, re *regexp.Regexp) (map[string]struct{}, error) {
	result := make(map[string]struct{})
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			base := filepath.Base(path)
			if base == "vendor" || base == "node_modules" || base == "migrations" || strings.HasPrefix(base, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ext) || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		content = reCommentLine.ReplaceAll(content, nil)
		for _, m := range re.FindAllSubmatch(content, -1) {
			result[string(m[1])] = struct{}{}
		}
		return nil
	})
	return result, err
}

// scanFile 扫描单个文件。
func scanFile(path string, re *regexp.Regexp) (map[string]struct{}, error) {
	result := make(map[string]struct{})
	content, err := os.ReadFile(path)
	if err != nil {
		return result, err
	}
	for _, m := range re.FindAllSubmatch(content, -1) {
		result[string(m[1])] = struct{}{}
	}
	return result, nil
}

func diff(a, b map[string]struct{}) []string {
	var out []string
	for k := range a {
		if _, ok := b[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
