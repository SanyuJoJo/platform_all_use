// Package system_log 提供应用系统日志（platform_system_log）的查询接口。
//
// 与 audit_log 的分工：
//   - audit_log 回答"谁做了什么"（业务动作，必须完整、可追溯）；
//   - system_log 回答"系统为什么出错"（WARN/ERROR 诊断，按 request_id 关联）。
//
// 页面把它们放在同一个"日志管理"里，但数据源、保留策略、权限语义都不同，
// 因此后端保持两个独立模块，而不是硬塞进同一张表。
package system_log

import (
	"strings"
	"time"

	"gorm.io/gorm"

	"backend-go/internal/models"
)

// Query 应用日志查询条件。
type Query struct {
	Page      int
	PageSize  int
	Level     string
	Module    string
	Keyword   string
	RequestID string
	StartTime string
	EndTime   string
}

// Service 应用日志服务。
type Service struct {
	db *gorm.DB
}

// NewService 构造服务。
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// List 分页查询应用日志。
func (s *Service) List(q Query) (map[string]interface{}, error) {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 || q.PageSize > 200 {
		q.PageSize = 20
	}

	tx := s.db.Model(&models.SystemLog{})

	if lv := strings.ToLower(strings.TrimSpace(q.Level)); lv != "" {
		tx = tx.Where("level = ?", lv)
	}
	if m := strings.TrimSpace(q.Module); m != "" {
		tx = tx.Where("module = ?", m)
	}
	if rid := strings.TrimSpace(q.RequestID); rid != "" {
		tx = tx.Where("request_id = ?", rid)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		tx = tx.Where(
			"message LIKE ? OR error LIKE ? OR path LIKE ? OR detail LIKE ?",
			like, like, like, like,
		)
	}
	if ts, ok := parseTime(q.StartTime); ok {
		tx = tx.Where("created_at >= ?", ts)
	}
	if ts, ok := parseTime(q.EndTime); ok {
		tx = tx.Where("created_at <= ?", ts)
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, err
	}

	var items []models.SystemLog
	if err := tx.Order("id DESC").
		Offset((q.Page - 1) * q.PageSize).
		Limit(q.PageSize).
		Find(&items).Error; err != nil {
		return nil, err
	}

	// 返回空数组而不是 null：前端表格直接绑定，null 会多一次判空。
	out := make([]models.SystemLog, 0, len(items))
	out = append(out, items...)

	return map[string]interface{}{
		"items":     out,
		"total":     total,
		"page":      q.Page,
		"page_size": q.PageSize,
	}, nil
}

// Get 查询单条应用日志。
func (s *Service) Get(id uint) (*models.SystemLog, error) {
	var row models.SystemLog
	if err := s.db.First(&row, id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// Modules 返回出现过的模块列表，供前端筛选。
func (s *Service) Modules() ([]string, error) {
	var rows []string
	if err := s.db.Model(&models.SystemLog{}).
		Distinct("module").
		Where("module <> ''").
		Order("module").
		Pluck("module", &rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// parseTime 兼容前端日期组件与手输的常见时间格式。
func parseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, l := range layouts {
		if ts, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return ts, true
		}
	}
	return time.Time{}, false
}
