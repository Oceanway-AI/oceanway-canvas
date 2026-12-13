package repository

import (
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// Freeze cleanup of a grant only after the project write failed. The original
// admission lock and this row lock prevent revoking an accepted production.
func (r *Repository) PrepareStudioDramaAdmissionRejection(owner, id, hash, envelope, auth, rejection string) error {
	return r.Transaction(func(repo *Repository) error {
		var root model.StudioExecution
		if err := repo.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&root, "user_id = ? AND task_id = ?", owner, id).Error; err != nil {
			return err
		}
		if root.State != "drama_admitting" || root.Released || root.IntentHash != hash {
			return ErrTaskStateConflict
		}
		var projects int64
		if err := repo.db.Model(&model.Project{}).Where("id = ?", id).Count(&projects).Error; err != nil {
			return err
		}
		if projects != 0 {
			return ErrTaskStateConflict
		}
		return repo.db.Model(&model.StudioExecution{}).Where("task_id = ? AND user_id = ?", id, owner).Updates(map[string]any{"state": "drama_rejecting", "envelope_encrypted": envelope, "authorization_encrypted": auth, "response_encrypted": rejection}).Error
	})
}

func (r *Repository) CompleteStudioDramaAdmissionRejection(owner, id, hash string) error {
	var root model.StudioExecution
	if err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&root, "user_id = ? AND task_id = ?", owner, id).Error; err != nil {
		return err
	}
	if root.IntentHash != hash || root.State != "drama_rejecting" || root.Released {
		return ErrTaskStateConflict
	}
	var projects int64
	if err := r.db.Model(&model.Project{}).Where("id = ?", id).Count(&projects).Error; err != nil {
		return err
	}
	if projects != 0 {
		return ErrTaskStateConflict
	}
	return r.db.Model(&model.StudioExecution{}).Where("user_id = ? AND task_id = ?", owner, id).Updates(map[string]any{"state": "drama_rejected", "released": true}).Error
}
