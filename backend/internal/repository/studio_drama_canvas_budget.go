package repository

import (
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// The caller supplies the server-validated project bound to the admitted run.
// A canvas, when present, must still belong to that project. Keep the budget
// root lock until the child/agent record is visible to cleanup.
func (r *Repository) WithStudioDramaCanvasBudget(owner, canvasID, projectID string, fn func(*Repository) error) error {
	return r.WithStudioDramaBudget(owner, projectID, func(repo *Repository) error {
		if err := repo.LockStudioDramaCanvasAssociation(owner, canvasID, projectID); err != nil {
			return err
		}
		return fn(repo)
	})
}

func (r *Repository) WithStudioDramaBudget(owner, projectID string, fn func(*Repository) error) error {
	return r.Transaction(func(repo *Repository) error {
		if err := repo.LockStudioDramaBudget(owner, projectID); err != nil {
			return err
		}
		return fn(repo)
	})
}

// Agent callers take their run lock before this canvas lock, matching existing
// Agent mutations. Ordinary tasks call it directly under the budget-root lock.
func (repo *Repository) LockStudioDramaCanvasAssociation(owner, canvasID, projectID string) error {
	if canvasID != "" {
		var canvas model.CanvasProject
		if err := repo.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&canvas, "id = ? AND user_id = ?", canvasID, owner).Error; err != nil {
			return err
		}
		if canvas.ProjectID != projectID || canvas.PlatformWorkspaceID != "" {
			return ErrTaskStateConflict
		}
	}
	var project model.Project
	if err := repo.db.Select("id").First(&project, "id = ? AND user_id = ?", projectID, owner).Error; err != nil {
		return err
	}
	var production model.DramaProduction
	if err := repo.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&production, "project_id = ? AND user_id = ?", projectID, owner).Error; err != nil {
		return err
	}
	if production.Status == model.DramaStatusDraft || production.PauseReason == "run_budget_exhausted" {
		return ErrTaskStateConflict
	}
	return nil
}

func (r *Repository) ActiveStudioDramaCanvasChildren(projectID string) (int64, error) {
	var count int64
	err := r.db.Model(&model.StudioExecution{}).Where("drama_project_id = ?", projectID).
		Where("state IN ? OR EXISTS (SELECT 1 FROM tasks t WHERE t.id = studio_executions.task_id AND t.status IN ?)", []string{"authorizing", "agent", "prepared", "submitted"}, []model.TaskStatus{model.TaskStatusQueued, model.TaskStatusRunning}).Count(&count).Error
	return count, err
}

func (r *Repository) StudioDramaCanvasMediaPending() ([]model.Task, error) {
	var tasks []model.Task
	err := r.db.Model(&model.Task{}).Joins("JOIN studio_executions s ON s.task_id = tasks.id").Where("s.drama_project_id <> '' AND tasks.platform_generation_request <> '' AND tasks.status = ?", model.TaskStatusRunning).Order("tasks.updated_at").Limit(50).Find(&tasks).Error
	return tasks, err
}
