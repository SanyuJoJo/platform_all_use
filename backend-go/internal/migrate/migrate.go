// Package migrate 提供**可自动执行、幂等、版本化**的数据迁移。
//
// 与另外两套机制的分工：
//   - goose（migrations/*.sql）：建表、加列等 DDL，需运维手工 `make migrate-up`；
//   - GORM AutoMigrate：开发环境补表补列，只改结构、**不改数据**；
//   - 本包：结构就绪后的**数据回填/归一**，随服务启动自动执行。
//
// 之所以需要第三套：00012 这类迁移只改数据（`auth:*:list` → `auth:*:view`）。
// 旧库缺了它并不会有任何报错——表在、列在、服务能起，
// 但普通角色会持续 403ookie。这类问题必须能自愈，
// 不能依赖运维记得手工跑一次。
//
// 约定：
//   - 每个迁移有稳定的 ID，执行成功后在 platform_schema_migration 记录；
//   - 已记录的迁移不会重复执行，但实现**仍必须写成幂等**，
//     因为可能有人在记录表建立之前就手工跑过 SQL；
//   - 单个迁移失败不影响其它迁移，但会被记录并返回告警；
//   - 迁移只做数据修复，不做破坏性删除。
package migrate

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"gorm.io/gorm"
)

// Migration 一条数据迁移。
type Migration struct {
	// ID 稳定标识，一旦发布不可修改（改了会导致重复执行）。
	ID string
	// Description 人类可读说明，出现在日志中。
	Description string
	// Run 执行迁移。必须是幂等的。
	Run func(db *gorm.DB) error
}

// record 迁移执行记录（platform_schema_migration）。
type record struct {
	ID          string    `gorm:"primaryKey;size:100"`
	Description string    `gorm:"size:255;not null;default:''"`
	AppliedAt   time.Time `gorm:"not null;default:CURRENT_TIMESTAMP"`
}

// TableName 指定表名。
func (record) TableName() string { return "platform_schema_migration" }

// Result 单个迁移的执行结果。
type Result struct {
	ID          string
	Description string
	Applied     bool // true=本次执行；false=此前已执行，跳过
	Err         error
}

// Report 一次 Run 的汇总。
type Report struct {
	Results    []Result
	Applied    int
	Skipped    int
	FailCount  int
	DurationMS int64
}

// Failed 返回失败的迁移结果。
func (r *Report) Failed() []Result {
	out := make([]Result, 0)
	for _, item := range r.Results {
		if item.Err != nil {
			out = append(out, item)
		}
	}
	return out
}

// Run 按 ID 顺序执行给定迁移，跳过已执行过的。
//
// 返回 Report 而非 error：个别迁移失败时应继续跑其余迁移，
// 由调用方根据 Report.Failed() 决定是否降级启动。
// 只有"记录表本身不可用"这种全局性问题才返回 error。
func Run(db *gorm.DB, migrations []Migration) (*Report, error) {
	start := time.Now()

	if err := db.AutoMigrate(&record{}); err != nil {
		return nil, fmt.Errorf("创建迁移记录表失败: %w", err)
	}

	list := append([]Migration(nil), migrations...)
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })

	applied := make(map[string]struct{}, len(list))
	var done []record
	if err := db.Find(&done).Error; err != nil {
		return nil, fmt.Errorf("读取迁移记录失败: %w", err)
	}
	for _, r := range done {
		applied[r.ID] = struct{}{}
	}

	report := &Report{}
	for _, m := range list {
		if strings.TrimSpace(m.ID) == "" {
			report.Results = append(report.Results, Result{
				Description: m.Description,
				Err:         fmt.Errorf("迁移 ID 不能为空"),
			})
			report.FailCount++
			continue
		}

		if _, ok := applied[m.ID]; ok {
			report.Results = append(report.Results, Result{
				ID:          m.ID,
				Description: m.Description,
				Applied:     false,
			})
			report.Skipped++
			continue
		}

		err := m.Run(db)
		if err == nil {
			err = db.Create(&record{
				ID:          m.ID,
				Description: truncate(m.Description, 255),
				AppliedAt:   time.Now(),
			}).Error
		}

		if err != nil {
			log.Warn().
				Err(err).
				Str("migration_id", m.ID).
				Str("description", m.Description).
				Msg("数据迁移失败（已跳过，服务继续启动）")
			report.Results = append(report.Results, Result{
				ID:          m.ID,
				Description: m.Description,
				Err:         err,
			})
			report.FailCount++
			continue
		}

		log.Info().
			Str("migration_id", m.ID).
			Str("description", m.Description).
			Msg("数据迁移已执行")
		report.Results = append(report.Results, Result{
			ID:          m.ID,
			Description: m.Description,
			Applied:     true,
		})
		report.Applied++
	}

	report.DurationMS = time.Since(start).Milliseconds()
	return report, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
