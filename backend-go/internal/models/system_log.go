// backend-go/internal/models/system_log.go
package models

import (
	"time"

	"gorm.io/gorm"
)

// SystemLog 应用系统日志（platform_system_log）。
//
// 与审计日志的区别：
//   - 审计日志回答“谁在什么时候做了什么”（业务动作，必须完整）；
//   - 系统日志回答“系统为什么出错”（WARN/ERROR 诊断，按 request_id 关联）。
//
// 写入策略：
//   - 仅 WARN / ERROR 入库，避免高频 INFO 撑爆数据库；
//   - 由 loghub 异步批量写入，不阻塞业务请求；
//   - 超过保留天数的数据由 loghub 定期清理。
type SystemLog struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	Level     string    `gorm:"size:10;not null;index" json:"level"`
	Module    string    `gorm:"size:50;index" json:"module"`
	Message   string    `gorm:"type:text" json:"message"`
	RequestID string    `gorm:"size:36;index" json:"request_id"`
	UserID    *uint     `gorm:"index" json:"user_id"`
	Method    string    `gorm:"size:10" json:"method"`
	Path      string    `gorm:"size:255" json:"path"`
	ClientIP  string    `gorm:"size:45" json:"client_ip"`
	Status    int       `json:"status"`
	Error     string    `gorm:"type:text" json:"error"`
	Detail    string    `gorm:"type:text" json:"detail"`
	CreatedAt time.Time `gorm:"not null;default:CURRENT_TIMESTAMP;index" json:"created_at"`
}

// TableName 指定表名。
func (SystemLog) TableName() string { return "platform_system_log" }

// EnsureSystemLogTable 确保系统日志表存在（开发/生产兜底）。
func EnsureSystemLogTable(db *gorm.DB) error {
	return db.AutoMigrate(&SystemLog{})
}
