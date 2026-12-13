package repository

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

// The database lease covers every reader, including other API processes and
// restarted workers. A GET never authorizes another generation POST.
func (r *Repository) ClaimStudioGenerationRead(task *model.Task, now time.Time) (bool, error) {
	claimed := false
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var current model.Task
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id=? AND user_id=? AND platform_generation_request=?", task.ID, task.UserID, task.PlatformGenerationRequest).Error; err != nil {
			return err
		}
		*task = current
		var diagnostic model.TaskExecutionDiagnostic
		_ = json.Unmarshal([]byte(current.ExecutionDiagnosticJSON), &diagnostic)
		if current.Status != model.TaskStatusRunning || diagnostic.OriginalQueryPaused || current.NextPollAt != nil && current.NextPollAt.After(now) {
			return nil
		}
		until := now.Add(30 * time.Second).UTC().Truncate(time.Microsecond)
		if err := tx.Model(&current).Update("next_poll_at", until).Error; err != nil {
			return err
		}
		task.NextPollAt = &until
		claimed = true
		return nil
	})
	return claimed, err
}

// Match the observed revision and lease: a late failed read cannot overwrite a
// newer receipt, a completed task, or a subsequent reader's observation.
func (r *Repository) FinishStudioGenerationRead(task *model.Task, diagnostic, stage string, next *time.Time) error {
	values := map[string]any{"execution_diagnostic_json": diagnostic, "next_poll_at": next}
	if stage != "" {
		values["stage"] = stage
	}
	w := r.db.Model(&model.Task{}).Where("id=? AND user_id=? AND status=? AND platform_generation_request=? AND platform_revision=? AND next_poll_at=?", task.ID, task.UserID, model.TaskStatusRunning, task.PlatformGenerationRequest, task.PlatformRevision, task.NextPollAt).Updates(values)
	if w.Error == nil && w.RowsAffected == 1 {
		task.ExecutionDiagnosticJSON, task.NextPollAt = diagnostic, next
		if stage != "" {
			task.Stage = stage
		}
	}
	return w.Error
}
