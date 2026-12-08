package license

import (
	"encoding/json"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"

	"backend-go/internal/models"
)

type sequenceState struct {
	LicenseID string    `json:"license_id"`
	Sequence  int64     `json:"sequence"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Service) sequenceFilePath() string {
	if s == nil || s.cfg == nil {
		return ""
	}
	p := strings.TrimSpace(s.cfg.LicenseClockFile)
	if p == "" {
		return ""
	}
	return p + ".seq"
}

func (s *Service) loadSequenceState() sequenceState {
	var st sequenceState
	if s == nil || s.db == nil {
		return st
	}
	var dbState models.LicenseState
	if err := s.db.First(&dbState, "id = 1").Error; err == nil {
		st = sequenceState{
			LicenseID: dbState.LicenseID, Sequence: dbState.Sequence,
			UpdatedAt: dbState.UpdatedAt,
		}
	}
	path := s.sequenceFilePath()
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			var fileState sequenceState
			if json.Unmarshal(b, &fileState) == nil && fileState.LicenseID != "" {
				if fileState.LicenseID == st.LicenseID && fileState.Sequence > st.Sequence {
					st = fileState
				}
				if st.LicenseID == "" {
					st = fileState
				}
			}
		}
	}
	return st
}

func (s *Service) saveSequenceState(licenseID string, sequence int64) {
	if s == nil || licenseID == "" || sequence <= 0 {
		return
	}
	now := time.Now().UTC()
	if s.db != nil {
		st := models.LicenseState{ID: 1, LicenseID: licenseID, Sequence: sequence, UpdatedAt: now}
		var existing models.LicenseState
		err := s.db.Select("id").Where("id = 1").First(&existing).Error
		if err == gorm.ErrRecordNotFound {
			_ = s.db.Create(&st).Error
		} else if err == nil {
			_ = s.db.Model(&models.LicenseState{}).Where("id = 1").Updates(map[string]interface{}{
				"license_id": licenseID, "sequence": sequence, "updated_at": now,
			}).Error
		}
	}
	path := s.sequenceFilePath()
	if path != "" {
		b, _ := json.Marshal(sequenceState{
			LicenseID: licenseID, Sequence: sequence, UpdatedAt: now,
		})
		_ = os.WriteFile(path, b, 0o600)
	}
}
