package repository

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

var ErrSuiteIntentConflict = errors.New("原命令不能更换目标、版本或媒体")

func (r *Repository) SuiteCandidate(env, user, id string, version int64) (*model.SuiteCandidate, error) {
	var row model.SuiteCandidate
	err := r.db.Where("environment = ? AND user_id = ? AND id = ? AND version = ?", env, user, id, version).First(&row).Error
	return &row, err
}
func (r *Repository) SuiteCandidateCommand(env, user, command string) (*model.SuiteCandidate, error) {
	var row model.SuiteCandidate
	err := r.db.Where("environment = ? AND user_id = ? AND command_id = ?", env, user, command).First(&row).Error
	return &row, err
}
func (r *Repository) SaveSuiteCandidate(row model.SuiteCandidate, expected int64, admit func(*Repository) error) (*model.SuiteCandidate, error) {
	var out *model.SuiteCandidate
	err := r.Transaction(func(tx *Repository) error {
		if row.Received || row.Version != expected+1 || expected < 0 {
			return ErrSuiteIntentConflict
		}
		if err := tx.db.Exec("SELECT pg_advisory_xact_lock(hashtext(?)::bigint)", "suite-candidate-command:"+row.Environment+":"+row.UserID+":"+row.CommandID).Error; err != nil {
			return err
		}
		if err := tx.db.Exec("SELECT pg_advisory_xact_lock(hashtext(?)::bigint)", "suite-candidate:"+row.Environment+":"+row.UserID+":"+row.ID).Error; err != nil {
			return err
		}
		old, err := tx.SuiteCandidateCommand(row.Environment, row.UserID, row.CommandID)
		if err == nil {
			if old.PayloadDigest != row.PayloadDigest || old.ID != row.ID || old.Version != row.Version {
				return ErrSuiteIntentConflict
			}
			out = old
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var last model.SuiteCandidate
		err = tx.db.Where("environment = ? AND id = ?", row.Environment, row.ID).Order("version DESC").First(&last).Error
		if expected == 0 {
			if err == nil {
				return ErrSuiteSlotConflict
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		} else {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSuiteSlotConflict
			}
			if err != nil {
				return err
			}
			if last.UserID != row.UserID || last.CanvasID != row.CanvasID || last.WorkspaceID != row.WorkspaceID || last.ProjectID != row.ProjectID || last.OwnerProduct != row.OwnerProduct || last.Received {
				return ErrSuiteIntentConflict
			}
			if last.Version != expected {
				return ErrSuiteSlotConflict
			}
		}
		if admit != nil {
			if err := admit(tx); err != nil {
				return err
			}
		}
		if err := tx.db.Create(&row).Error; err != nil {
			return err
		}
		out = &row
		return nil
	})
	return out, err
}
func (r *Repository) SuiteCandidateList(env, user, product, workspace, project string) ([]model.SuiteCandidate, error) {
	rows := []model.SuiteCandidate{}
	err := r.db.Where("environment = ? AND user_id = ? AND owner_product = ? AND workspace_id = ? AND project_id = ?", env, user, product, workspace, project).Order("created_at DESC, version DESC").Limit(101).Find(&rows).Error
	return rows, err
}
func (r *Repository) SuiteProjectAdoptions(env, user, project string) ([]model.SuiteAdoption, error) {
	rows := []model.SuiteAdoption{}
	err := r.db.Where("environment = ? AND user_id = ? AND project_id = ?", env, user, project).Order("created_at DESC, id DESC").Limit(101).Find(&rows).Error
	return rows, err
}
