package repository

import "yingce/backend/internal/model"

func (r *Repository) UpdateRunningDramaVideoPayload(job *model.DramaJob, payload string) error {
	result := r.db.Model(&model.DramaJob{}).
		Where("project_id = ? AND id = ? AND task_id = ? AND status = ? AND kind = ? AND payload_json = ?",
			job.ProjectID, job.ID, job.TaskID, model.DramaJobRunning, model.DramaJobSegmentVideo, job.PayloadJSON).
		Update("payload_json", payload)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrDramaJobChanged
	}
	return nil
}

// Only explicitly accepted local reprocessing is eligible for the recovery
// loop that runs independently of new model-generation feature switches.
func (r *Repository) StudioDramaVideoReprocessingJobs() ([]model.DramaJob, error) {
	var jobs []model.DramaJob
	err := r.db.Model(&model.DramaJob{}).Where("kind = ? AND status = ? AND payload_json LIKE ?", model.DramaJobSegmentVideo, model.DramaJobRunning, `%"reprocessOnly":true%`).Order("updated_at").Limit(50).Find(&jobs).Error
	return jobs, err
}
