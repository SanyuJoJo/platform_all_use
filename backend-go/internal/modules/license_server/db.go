package license_server

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// OpenDB 打开签发中心的独立数据库。
//
// 为什么用独立库：签发记录是厂商数据（客户名、机器码、授权额度），
// 与客户业务库混在一起既不该被客户导出，也不该跟着客户库一起被回滚。
func OpenDB(path string) (*gorm.DB, error) {
	if path == "" {
		return nil, fmt.Errorf("未配置签发中心数据库路径")
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("创建签发库目录失败: %w", err)
		}
	}

	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("打开签发库失败: %w", err)
	}
	if sqlDB, e := db.DB(); e == nil {
		// SQLite 写是文件级排他锁，单连接足够且能避免 "database is locked"。
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
	}
	return db, nil
}
