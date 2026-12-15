package repository

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

func (r *Repository) RecreationRecord(user, kind, key string) (model.StudioRecreation, error) {
	var out model.StudioRecreation
	err := r.db.Where("user_id=? AND kind=? AND key=?", user, kind, key).First(&out).Error
	return out, err
}

func (r *Repository) RecreationRecords(user, kind string) ([]model.StudioRecreation, error) {
	var rows []model.StudioRecreation
	err := r.db.Where("user_id=? AND kind=?", user, kind).Order("created_at DESC, key").Find(&rows).Error
	return rows, err
}

// CAS prevents a stale tab or a second process from replacing the original
// intent. A zero revision means create only.
func (r *Repository) SaveRecreation(row *model.StudioRecreation, revision int64) (bool, error) {
	var result *gorm.DB
	if revision == 0 {
		row.Revision = 1
		result = r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(row)
	} else {
		result = r.db.Model(row).Where("revision=? AND intent=?", revision, row.Intent).
			Updates(map[string]any{"payload": row.Payload, "revision": revision + 1})
		if result.RowsAffected == 1 {
			row.Revision = revision + 1
		}
	}
	return result.RowsAffected == 1, result.Error
}

func (r *Repository) DeleteRecreationStyle(user, key string, version int64) (bool, error) {
	res := r.db.Where("user_id=? AND kind='style' AND key=? AND revision=?", user, key, version).Delete(&model.StudioRecreation{})
	return res.RowsAffected == 1, res.Error
}
