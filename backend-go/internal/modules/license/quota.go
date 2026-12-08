package license

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"backend-go/internal/exception"
	"backend-go/internal/models"
)

// 配额维度。
const (
	QuotaDimensionUsers = "users"

	QuotaServicePrefix = "service:"
)

// serviceQuotaTables 服务维度对应的业务表。
//
// license 包不反向 import 业务包，因此用表名映射；新增服务时在此登记。
var serviceQuotaTables = map[string]string{
	QuotaServiceSSLProxy:  "platform_ssl_proxy",
	QuotaServiceTCPSProxy: "platform_tcps_proxy",
	QuotaServiceLive:      "media_live_room",
}

// ServiceQuotaDimension 返回服务维度键。
func ServiceQuotaDimension(service string) string {
	return QuotaServicePrefix + service
}

// SyncQuotaUsage 按当前 active License 初始化/更新计数器。
//
// 只在导入/启动/续期时调用；创建/删除走 Reserve/Release。
func (s *Service) SyncQuotaUsage(lic *models.License) error {
	if s == nil || s.db == nil || lic == nil {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		return syncQuotaUsage(tx, lic)
	})
}

func syncQuotaUsage(tx *gorm.DB, lic *models.License) error {
	if tx == nil || lic == nil {
		return nil
	}
	now := time.Now().UTC()

	// 用户维度。
	userLimit := int64(-1)
	if lic.MaxUsers != nil && *lic.MaxUsers > 0 {
		userLimit = int64(*lic.MaxUsers)
	}
	var userCount int64
	if err := tx.Model(&models.User{}).Count(&userCount).Error; err != nil {
		return err
	}
	if err := upsertQuota(tx, QuotaDimensionUsers, userLimit, userCount, now); err != nil {
		return err
	}

	// 服务维度。
	for service, limit := range lic.ServiceQuotas {
		table, ok := serviceQuotaTables[service]
		if !ok {
			continue
		}
		var count int64
		if err := tx.Table(table).Count(&count).Error; err != nil {
			return err
		}
		if err := upsertQuota(tx, ServiceQuotaDimension(service), int64(limit), count, now); err != nil {
			return err
		}
	}
	return nil
}

func upsertQuota(tx *gorm.DB, dimension string, limit, used int64, now time.Time) error {
	var existing models.LicenseQuotaUsage
	err := tx.Where("dimension = ?", dimension).First(&existing).Error
	if err == gorm.ErrRecordNotFound {
		return tx.Create(&models.LicenseQuotaUsage{
			Dimension: dimension, Used: used, Limit: limit, UpdatedAt: now,
		}).Error
	}
	if err != nil {
		return err
	}
	return tx.Model(&models.LicenseQuotaUsage{}).
		Where("dimension = ?", dimension).
		Updates(map[string]interface{}{
			"limit":      limit,
			"used":       used,
			"updated_at": now,
		}).Error
}

// ReserveQuota 在事务内原子占位。
//
//   - 维度不存在：返回 nil（未启用计数器，兼容旧库）；
//   - limit < 0：不限，直接成功；
//   - limit = 0：禁用，拒绝；
//   - used >= limit：拒绝。
func ReserveQuota(tx *gorm.DB, dimension string, now time.Time) error {
	if tx == nil || strings.TrimSpace(dimension) == "" {
		return nil
	}
	res := tx.Exec(`
		UPDATE license_quota_usage
		   SET used = used + 1, updated_at = ?
		 WHERE dimension = ? AND ("limit" < 0 OR used < "limit")`,
		now, dimension)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		return nil
	}

	var row models.LicenseQuotaUsage
	err := tx.Where("dimension = ?", dimension).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		// 旧库未初始化计数器：不阻断。
		return nil
	}
	if err != nil {
		return err
	}
	if strings.HasPrefix(dimension, QuotaServicePrefix) {
		return exception.New(
			exception.CodeLicenseServiceQuota,
			fmt.Sprintf("服务实例数已达上限：%s (%d/%d)", dimension, row.Used, row.Limit),
			403, nil)
	}
	return exception.New(
		exception.CodeLicenseUserQuotaExceed,
		fmt.Sprintf("用户数已达上限：%d/%d", row.Used, row.Limit),
		403, nil)
}

// ReleaseQuota 在事务内释放一个占位。
func ReleaseQuota(tx *gorm.DB, dimension string, now time.Time) error {
	if tx == nil || strings.TrimSpace(dimension) == "" {
		return nil
	}
	return tx.Exec(`
		UPDATE license_quota_usage
		   SET used = CASE WHEN used > 0 THEN used - 1 ELSE 0 END,
		       updated_at = ?
		 WHERE dimension = ?`, now, dimension).Error
}

// QuotaUsageOut 配额使用情况。
type QuotaUsageOut struct {
	Dimension string `json:"dimension"`
	Used      int64  `json:"used"`
	Limit     int64  `json:"limit"`
	Unlimited bool   `json:"unlimited"`
	Percent   int    `json:"percent"`
}

// QuotaUsages 返回所有配额维度使用情况。
func (s *Service) QuotaUsages() ([]QuotaUsageOut, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	var rows []models.LicenseQuotaUsage
	if err := s.db.Order("dimension ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]QuotaUsageOut, 0, len(rows))
	for _, r := range rows {
		item := QuotaUsageOut{
			Dimension: r.Dimension, Used: r.Used, Limit: r.Limit,
			Unlimited: r.Limit < 0,
		}
		if r.Limit > 0 {
			item.Percent = int(r.Used * 100 / r.Limit)
			if item.Percent > 100 {
				item.Percent = 100
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// ReserveUserQuota 用户创建占位。
func (s *Service) ReserveUserQuota(tx *gorm.DB) error {
	return ReserveQuota(tx, QuotaDimensionUsers, s.now().Now)
}

// ReleaseUserQuota 用户删除释放。
func (s *Service) ReleaseUserQuota(tx *gorm.DB) error {
	return ReleaseQuota(tx, QuotaDimensionUsers, s.now().Now)
}

// ReserveServiceQuota 服务实例创建占位。
func (s *Service) ReserveServiceQuota(tx *gorm.DB, service string) error {
	return ReserveQuota(tx, ServiceQuotaDimension(service), s.now().Now)
}

// ReleaseServiceQuota 服务实例删除释放。
func (s *Service) ReleaseServiceQuota(tx *gorm.DB, service string) error {
	return ReleaseQuota(tx, ServiceQuotaDimension(service), s.now().Now)
}
