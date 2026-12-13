package repository

import (
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// Lock the historical root as well as an active one: pause and completed no-op
// commands must remain available after the root has been released.
func (r *Repository) LockDramaCommandBudgetRoot(owner, projectID string) (*model.StudioExecution, error) {
	var row model.StudioExecution
	err := r.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "user_id = ? AND task_id = ?", owner, projectID).Error
	return &row, err
}

func (r *Repository) PermitQueuedDramaJobWhilePaused(projectID, jobID string) error {
	return r.db.Model(&model.DramaJob{}).Where("project_id = ? AND id = ? AND status = ?", projectID, jobID, model.DramaJobQueued).
		Update("run_while_paused", true).Error
}

func (r *Repository) PermitQueuedDramaEpisodeJobs(projectID string, episodeIDs []string) error {
	return r.db.Model(&model.DramaJob{}).Where("project_id = ? AND episode_id IN ? AND status = ?", projectID, episodeIDs, model.DramaJobQueued).
		Update("run_while_paused", true).Error
}
