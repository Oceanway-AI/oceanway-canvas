package app

import (
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	DramaDispatchSelectedOnly  = "selected_only"
	DramaDispatchResumeProject = "resume_project"
	dramaLocalEditPauseReason  = "local_edit"
)

func validateDramaDispatchPolicy(policy string) error {
	switch policy {
	case "", DramaDispatchSelectedOnly:
		return nil
	default:
		return BadAuthRequest("未知的制作派发范围")
	}
}

func dramaScopedInactive(status, policy string) bool {
	return policy == DramaDispatchSelectedOnly
}

func dramaRunBudgetExhaustedError() error {
	err := NewAppError(409, "整剧预算剩余额度不足，已保留原任务与结果")
	err.Reason = "run_budget_exhausted"
	return err
}

func (s *Service) regenerateSelectedDramaCast(userID, projectID, castID string, restyle bool) (map[string]any, error) {
	_, row, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return nil, err
	}
	if exhausted, err := s.dramaBudgetExhausted(row); err != nil {
		return nil, err
	} else if exhausted {
		return nil, dramaRunBudgetExhaustedError()
	}
	release, err := s.lockDramaSchedule(projectID)
	if err != nil {
		return nil, err
	}
	defer release()
	affected := 0
	var job model.DramaJob
	err = s.repo.Transaction(func(repo *repository.Repository) error {
		job, affected, err = queueDramaSelectedCast(repo, projectID, castID, restyle, false)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.wakeDramaScheduler()
	return map[string]any{"queued": 1, "affectedSegments": affected, "jobId": job.ID, "dispatchPolicy": DramaDispatchSelectedOnly}, nil
}

func queueDramaSelectedCast(repo *repository.Repository, projectID, castID string, restyle, allowBasePending bool) (job model.DramaJob, affected int, err error) {
	err = func() error {
		status, err := repo.DramaProductionStatusForUpdate(projectID)
		if err != nil {
			return err
		}
		if status == model.DramaStatusDraft {
			return BadAuthRequest("请先开始制作")
		}
		casts, err := repo.DramaCastsForUpdate(projectID)
		if err != nil {
			return err
		}
		var cast *model.DramaCast
		for i := range casts {
			if casts[i].ID == castID {
				cast = &casts[i]
				break
			}
		}
		if cast == nil {
			return NotFound("设定不存在")
		}
		if cast.Locked || mediaBusyStatus(cast.ImageStatus) {
			return NewAppError(409, "设定已锁定或正在生成，请读取当前状态")
		}
		if !dramaCastHasImageBrief(*cast) {
			return BadAuthRequest("请先填写外貌或外形描述，再生成参考图")
		}
		if cast.ParentID != "" {
			parent, err := repo.DramaCast(projectID, cast.ParentID)
			if err != nil {
				return err
			}
			pendingAllowed := allowBasePending && (parent.ImageStatus == model.DramaMediaQueued || parent.ImageStatus == model.DramaMediaRunning)
			if !pendingAllowed && (parent.ImageStatus != model.DramaMediaReady || parent.ImageResourceID == "") {
				return BadAuthRequest("请先完成角色基础参考图")
			}
		}
		if err := repo.UpdateDramaCastFields(cast.ID, map[string]any{"image_status": model.DramaMediaQueued}); err != nil {
			return err
		}
		if restyle {
			affected, err = restyleDramaCastSegments(repo, projectID, castID)
			if err != nil {
				return err
			}
		}
		now := time.Now()
		job = model.DramaJob{ID: newID(), ProjectID: projectID, CastID: castID, Kind: model.DramaJobCastImage,
			PayloadJSON: encodeDramaRevision(cast.Revision + 1),
			Status:      model.DramaJobQueued, RunWhilePaused: dramaScopedInactive(status, DramaDispatchSelectedOnly),
			Priority: castImagePriority(cast.Position), Label: truncateRunes("参考图："+cast.Name, 200), CreatedAt: now, UpdatedAt: now}
		if err := repo.CreateDramaJobs([]model.DramaJob{job}); err != nil {
			return err
		}
		if status == model.DramaStatusCompleted {
			return repo.UpdateDramaProduction(projectID, map[string]any{"status": model.DramaStatusWaiting, "stage": model.DramaStageProduce, "pause_reason": dramaLocalEditPauseReason})
		}
		return nil
	}()
	return
}
