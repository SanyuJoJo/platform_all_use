//go:build ignore

// seed_drift.go 种子差异报告（E-01）。
//
// 用法（在 backend-go 目录，**服务停机时**执行最准确）：
//
//	go run scripts/seed_drift.go                 # 默认读 ./app.db
//	go run scripts/seed_drift.go -db /path/app.db
//	go run scripts/seed_drift.go -fail-on-diff   # 有差异则退出码 1（可接 CI）
//
// 只读：本脚本**绝不写库**，只报告"下次启动会自动改什么"。
//
// 为什么需要它：种子现在会自动 upsert，运维在升级前想知道
// "这次升级会把哪些菜单/路由清单改掉"，而不是升级完才发现界面变了。
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"backend-go/internal/modules/menu"
	"backend-go/internal/modules/route_perm"
)

func main() {
	dbPath := flag.String("db", "./app.db", "SQLite 数据库文件路径")
	failOnDiff := flag.Bool("fail-on-diff", false, "存在差异时退出码为 1")
	flag.Parse()

	if _, err := os.Stat(*dbPath); err != nil {
		fmt.Fprintf(os.Stderr, "数据库不可读：%s（%v）\n", *dbPath, err)
		os.Exit(2)
	}

	dsn := "file:" + *dbPath + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "打开数据库失败：%v\n", err)
		os.Exit(2)
	}
	if sqlDB, e := db.DB(); e == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	fmt.Printf("种子差异报告（只读，不写库）\n数据库：%s\n", *dbPath)

	// 历史库在跑 00018 之前没有 seed_source 列，此时无法区分
	// "代码删掉的种子行"与"运维手工加的映射"，因此不报告清理项。
	if !route_perm.HasSeedSource(db) {
		fmt.Println("注意：该库缺 seed_source 列（迁移 00018 未执行），" +
			"本次不报告陈旧行清理；服务启动时会按需补列。")
	}
	fmt.Println()

	menuDiffs, err := menu.DryRunMenuSeed(db)
	if err != nil {
		fmt.Fprintf(os.Stderr, "菜单种子比对失败：%v\n", err)
		os.Exit(2)
	}
	rpDiffs, err := route_perm.DryRunSeedData(db)
	if err != nil {
		fmt.Fprintf(os.Stderr, "路由清单比对失败：%v\n", err)
		os.Exit(2)
	}

	mCreated, mUpdated := 0, 0
	for _, d := range menuDiffs {
		if d.Action == menu.SeedCreated {
			mCreated++
		} else {
			mUpdated++
		}
	}
	rCreated, rUpdated, rRemoved := 0, 0, 0
	for _, d := range rpDiffs {
		switch d.Action {
		case route_perm.SeedCreated:
			rCreated++
		case route_perm.SeedRemoved:
			rRemoved++
		default:
			rUpdated++
		}
	}

	fmt.Printf("【菜单】待新建 %d / 待更新 %d\n", mCreated, mUpdated)
	for _, d := range menuDiffs {
		switch d.Action {
		case menu.SeedCreated:
			fmt.Printf("  [新建] %s（path=%s）\n", d.MenuName, d.Path)
		default:
			fmt.Printf("  [更新] %s（path=%s）字段：%s\n",
				d.MenuName, d.Path, strings.Join(d.Fields, ", "))
		}
	}
	if len(menuDiffs) == 0 {
		fmt.Println("  （无差异）")
	}

	fmt.Printf("\n【路由清单】待新建 %d / 待更新 %d / 待清理 %d\n",
		rCreated, rUpdated, rRemoved)
	for _, d := range rpDiffs {
		switch d.Action {
		case route_perm.SeedCreated:
			fmt.Printf("  [新建] %s %s -> %s\n", d.Method, d.Pattern, d.Code)
		case route_perm.SeedRemoved:
			fmt.Printf("  [清理] %s %s -> %s（代码中已不存在）\n", d.Method, d.Pattern, d.Code)
		default:
			fmt.Printf("  [更新] %s %s -> %s 字段：%s\n",
				d.Method, d.Pattern, d.Code, strings.Join(d.Fields, ", "))
		}
	}
	if len(rpDiffs) == 0 {
		fmt.Println("  （无差异）")
	}

	total := len(menuDiffs) + len(rpDiffs)
	fmt.Printf("\n合计差异：%d 条\n", total)
	if total == 0 {
		fmt.Println("库中种子与代码一致。")
	} else {
		fmt.Println("以上变更将在下次服务启动时自动应用（运维字段如 visible/status/order_num 不受影响）。")
	}

	if *failOnDiff && total > 0 {
		os.Exit(1)
	}
}
