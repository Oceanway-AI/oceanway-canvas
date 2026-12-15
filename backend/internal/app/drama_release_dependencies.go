package app

import (
	"encoding/json"
	"slices"

	"yingce/backend/internal/model"
)

func (s *Service) scopedDramaCastExtractPending(projectID, castID string) (bool, error) {
	jobs, err := s.repo.DramaJobsByStatus(projectID, model.DramaJobQueued, model.DramaJobRunning)
	if err != nil {
		return false, err
	}
	return dramaCastExtractPending(jobs, castID)
}

func dramaCastExtractPending(jobs []model.DramaJob, castID string) (bool, error) {
	for _, job := range jobs {
		if job.Kind != model.DramaJobCastExtract {
			continue
		}
		var payload dramaCastExtractPayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return false, err
		}
		if slices.Contains(payload.CastIDs, castID) {
			return true, nil
		}
	}
	return false, nil
}

func dramaSelectedReferenceShots(segment model.DramaSegment, shots []model.DramaShot) []model.DramaShot {
	if segment.ReferenceCastIDsJSON == "" {
		return shots
	}
	return []model.DramaShot{{SegmentIndex: segment.SegmentIndex, CastIDsJSON: segment.ReferenceCastIDsJSON}}
}

func (r *dramaRun) queuedCastWaits(queued []model.DramaJob, waits map[string]string) error {
	for _, job := range queued {
		if job.Kind != model.DramaJobCastImage || !job.RunWhilePaused {
			continue
		}
		cast, err := r.s.repo.DramaCast(r.production.ProjectID, job.CastID)
		if err != nil {
			return err
		}
		var base *model.DramaCast
		if cast.ParentID != "" {
			base, err = r.s.repo.DramaCast(r.production.ProjectID, cast.ParentID)
			if err != nil {
				return err
			}
		}
		var pending bool
		if !dramaCastHasImageBrief(*cast) {
			pending, err = r.s.scopedDramaCastExtractPending(r.production.ProjectID, cast.ID)
			if err != nil {
				return err
			}
		}
		if wait := dramaCastWaitReason(base, pending); wait != "" {
			waits[job.ID] = wait
		}
	}
	return nil
}

func dramaCastWaitReason(base *model.DramaCast, pending bool) string {
	if pending {
		return "等待本集新增设定的外貌描述补全"
	}
	if base != nil && !base.Locked && (base.ImageStatus == model.DramaMediaQueued || base.ImageStatus == model.DramaMediaRunning) {
		return "等待角色基础参考图生成"
	}
	return ""
}
