package migrate

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"backend-go/internal/models"
)

// pentestProjectMemberBackfill 把历史项目 owner/created_by 回填为项目成员。
// 幂等：唯一键冲突时跳过；owner 优先，created_by 若不是 owner 则记 admin。
func pentestProjectMemberBackfill(db *gorm.DB) error {
	if !db.Migrator().HasTable("pentest_project") || !db.Migrator().HasTable("pentest_project_member") {
		return nil
	}
	var projects []models.PentestProject
	if err := db.Find(&projects).Error; err != nil {
		return fmt.Errorf("查询历史项目失败: %w", err)
	}
	for _, project := range projects {
		owner := strings.TrimSpace(project.Owner)
		if owner == "" {
			owner = strings.TrimSpace(project.CreatedBy)
		}
		if owner != "" {
			if err := upsertBackfillMember(db, project.ID, owner, "owner"); err != nil {
				return err
			}
		}
		createdBy := strings.TrimSpace(project.CreatedBy)
		if createdBy != "" && createdBy != owner {
			if err := upsertBackfillMember(db, project.ID, createdBy, "admin"); err != nil {
				return err
			}
		}
	}
	return nil
}

func upsertBackfillMember(db *gorm.DB, projectID, username, role string) error {
	sum := sha256.Sum256([]byte(projectID + ":" + username))
	now := time.Now().UTC()
	item := models.PentestProjectMember{
		ID:        "pmb_" + hex.EncodeToString(sum[:12]),
		ProjectID: projectID,
		Username:  username,
		Role:      role,
		CreatedBy: "migrate",
		CreatedAt: now,
		UpdatedAt: now,
	}
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "project_id"}, {Name: "username"}},
		DoNothing: true,
	}).Create(&item).Error
}
