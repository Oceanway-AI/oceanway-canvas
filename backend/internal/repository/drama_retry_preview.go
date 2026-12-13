package repository

import (
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// Hold original task and child receipts while the preview snapshot is checked
// and the retry intent is applied. Worker completion must win or wait atomically.
func (r *Repository) LockDramaRetryTasks(owner, projectID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	var tasks []model.Task
	if err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("user_id = ? AND project_id = ? AND id IN ?", owner, projectID, ids).Order("id").Find(&tasks).Error; err != nil {
		return err
	}
	var executions []model.StudioExecution
	return r.db.Clauses(clause.Locking{Strength: "UPDATE"}).Select("task_id").Where("user_id = ? AND task_id IN ?", owner, ids).Order("task_id").Find(&executions).Error
}
