package repository

import (
	"encoding/json"
	"time"

	"yingce/backend/internal/model"
)

// Reconnect a known Job to its original uncertain Task. This never changes the
// provider request, execution envelope, authorization or task identity.
func (r *Repository) RecoverOriginalDramaTask(job *model.DramaJob, task *model.Task) error {
	if task.Status == model.TaskStatusFailed || task.Status == model.TaskStatusCancelled {
		updated := r.db.Model(&model.Task{}).Where("id = ? AND project_id = ? AND status = ?", task.ID, job.ProjectID, task.Status).
			Updates(map[string]any{"status": model.TaskStatusRunning, "error": "", "completed_at": nil, "next_poll_at": nil, "lease_owner": "", "lease_expires_at": nil, "updated_at": time.Now()})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrTaskStateConflict
		}
	}
	job.Status, job.Error, job.FinishedAt = model.DramaJobRunning, "", nil
	if err := r.SaveDramaJob(job); err != nil {
		return err
	}
	var payload struct {
		Revision int64 `json:"revision"`
	}
	if job.PayloadJSON != "" {
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return err
		}
	}
	switch job.Kind {
	case model.DramaJobCastImage:
		_, err := r.UpdateDramaCastIf(job.CastID, []string{model.DramaMediaFailed}, map[string]any{"image_status": model.DramaMediaRunning})
		return err
	case model.DramaJobSegmentVideo:
		_, err := r.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"video_status": model.DramaMediaRunning, "video_error": ""})
		return err
	case model.DramaJobSegmentPrompt:
		_, err := r.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"prompt_status": model.DramaMediaRunning, "prompt_error": ""})
		return err
	}
	return nil
}
