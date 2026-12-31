package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type RetryFailedDramaCommandRequest struct {
	CommandID                  string `json:"commandId"`
	PreviewID                  string `json:"previewId,omitempty"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
	Scope                      string `json:"scope"`
	DispatchPolicy             string `json:"dispatchPolicy"`
}

func (s *Service) retryFailedDramaInRepository(repo *repository.Repository, p *model.DramaProduction, scope, jobKind string, eligible ...[]string) (segments, casts int, err error) {
	var timingEpisodes []string
	retryEpisodes := []string{}
	if scope == "all" {
		failed, loadErr := repo.DramaJobsByStatus(p.ProjectID, model.DramaJobFailed)
		if loadErr != nil {
			return 0, 0, loadErr
		}
		for _, job := range failed {
			if job.EpisodeID != "" && (len(eligible) == 0 || slices.Contains(eligible[0], job.ID)) && !slices.Contains(retryEpisodes, job.EpisodeID) {
				retryEpisodes = append(retryEpisodes, job.EpisodeID)
			}
		}
		timingEpisodes, err = retryDramaScriptTiming(repo, p.UserID, p.ProjectID)
		if err != nil {
			return
		}
		if err = retryInvalidDramaPlan(repo, p); err != nil {
			return
		}
		if err = retryEpisodeRewriteJobs(repo, p.ProjectID, timingEpisodes, eligible...); err != nil {
			return
		}
	}
	if err = repo.RetryDramaResultJobs(p.ProjectID, jobKind, timingEpisodes, eligible...); err != nil {
		return
	}
	if scope != "images" {
		segments, err = repo.RetryFailedDramaSegments(p.ProjectID, scope == "all")
		if err != nil {
			return
		}
	}
	if scope != "videos" {
		casts, err = s.retryFailedDramaCastImages(repo, p.ProjectID)
		if err != nil {
			return
		}
	}
	if scope == "all" {
		err = repo.ClearDramaEpisodeErrors(p.ProjectID, timingEpisodes, retryEpisodes)
	}
	return
}

func (s *Service) RetryFailedStudioDramaCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req RetryFailedDramaCommandRequest) (DramaCommandReceipt, error) {
	var preview *dramaActionPrepared
	return s.applyStudioDramaProductionCommand(ctx, session, owner, projectID, req.CommandID, "retry_failed", projectID, req, req.ExpectedProductionRevision, func(repo *repository.Repository, p *model.DramaProduction, root *model.StudioExecution, scope dramaCommandScope) (dramaProductionCommandResult, error) {
		result := dramaProductionCommandResult{Target: req.Scope, EpisodeIDs: []string{}, JobIDs: []string{}, DispatchPolicy: req.DispatchPolicy}
		if preview == nil {
			return result, dramaPreviewStale()
		}
		ids := []string{}
		for _, action := range preview.View.Scope["actions"].([]dramaRetryAction) {
			if action.TaskID != "" && !slices.Contains(ids, action.TaskID) {
				ids = append(ids, action.TaskID)
			}
		}
		if err := repo.LockDramaRetryTasks(owner, projectID, ids); err != nil {
			return result, err
		}
		freshHash, err := s.dramaRetrySnapshotHash(repo, owner, projectID, req.Scope)
		if err != nil {
			return result, err
		}
		if freshHash != preview.SourceHash {
			return result, dramaPreviewStale()
		}
		kind := ""
		switch req.Scope {
		case "all":
		case "images":
			kind = model.DramaJobCastImage
		case "videos":
			kind = model.DramaJobSegmentVideo
		default:
			return result, BadAuthRequest("未知的失败重试范围")
		}
		if req.DispatchPolicy != DramaDispatchSelectedOnly {
			return result, BadAuthRequest("重试仅处理当前失败项，不改变制作模式或范围")
		}
		failed, err := repo.DramaJobsByStatus(projectID, model.DramaJobFailed)
		if err != nil {
			return result, err
		}
		segments, err := repo.FailedDramaSegments(projectID, 0)
		if err != nil {
			return result, err
		}
		casts, err := repo.FailedDramaCastIDs(projectID)
		if err != nil {
			return result, err
		}
		unlocked := casts[:0]
		for _, id := range casts {
			cast, err := repo.DramaCast(projectID, id)
			if err != nil {
				return result, err
			}
			if !cast.Locked {
				unlocked = append(unlocked, id)
			}
		}
		casts = unlocked
		beforeEpisodes, err := repo.DramaEpisodes(projectID)
		if err != nil {
			return result, err
		}
		failed = currentDramaRetryJobs(p, failed, casts, segments, beforeEpisodes, kind)
		eligible := make([]string, 0, len(failed))
		for i := range failed {
			job := &failed[i]
			eligible = append(eligible, job.ID)
			recovered, err := s.recoverUnknownDramaRetry(repo, owner, job)
			if err != nil {
				return result, err
			}
			result.changed = result.changed || recovered
		}
		nseg, ncast, err := s.retryFailedDramaInRepository(repo, p, req.Scope, kind, eligible)
		if err != nil {
			return result, err
		}
		result.changed = result.changed || nseg+ncast > 0
		active, err := repo.DramaJobsByStatus(projectID, model.DramaJobQueued, model.DramaJobRunning)
		if err != nil {
			return result, err
		}
		byKey := map[string]model.DramaJob{}
		for _, job := range active {
			byKey[dramaJobKey(job.Kind, job.EpisodeID, job.ShotID, job.CastID)] = job
			for _, before := range failed {
				if job.ID == before.ID && (kind == "" || job.Kind == kind) {
					result.changed = true
					result.JobIDs = append(result.JobIDs, job.ID)
					if req.DispatchPolicy == DramaDispatchSelectedOnly && job.Status == model.DramaJobQueued {
						if err := repo.PermitQueuedDramaJobWhilePaused(projectID, job.ID); err != nil {
							return result, err
						}
					}
				}
			}
		}
		enqueue := func(job model.DramaJob) error {
			key := dramaJobKey(job.Kind, job.EpisodeID, job.ShotID, job.CastID)
			if _, ok := byKey[key]; ok {
				return nil
			}
			now := time.Now()
			job.ID, job.ProjectID, job.Status = newID(), projectID, model.DramaJobQueued
			job.CreatedAt, job.UpdatedAt = now, now
			job.RunWhilePaused = dramaScopedInactive(p.Status, req.DispatchPolicy)
			if binding, ok := preview.Bindings[firstNonEmpty(job.ShotID, job.CastID)]; ok {
				var payload dramaRevisionPayload
				if job.PayloadJSON != "" {
					if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
						return err
					}
				}
				payload.PreviewBinding = &binding
				encoded, err := json.Marshal(payload)
				if err != nil {
					return err
				}
				job.PayloadJSON = string(encoded)
			}
			if err := repo.CreateDramaJobs([]model.DramaJob{job}); err != nil {
				return err
			}
			byKey[key] = job
			result.JobIDs = append(result.JobIDs, job.ID)
			result.changed = true
			return nil
		}
		if req.Scope != "videos" {
			for _, id := range casts {
				cast, err := repo.DramaCast(projectID, id)
				if err != nil {
					return result, err
				}
				if cast.ImageStatus != model.DramaMediaQueued || cast.Locked {
					continue
				}
				if err := enqueue(model.DramaJob{Kind: model.DramaJobCastImage, CastID: id, PayloadJSON: encodeDramaRevision(cast.Revision), Priority: castImagePriority(cast.Position), Label: truncateRunes("重试参考图："+cast.Name, 200)}); err != nil {
					return result, err
				}
			}
		}
		if req.Scope != "images" {
			for _, before := range segments {
				segment, err := repo.DramaSegment(projectID, before.ID)
				if err != nil {
					return result, err
				}
				episode, err := repo.DramaEpisode(projectID, segment.EpisodeID)
				if err != nil {
					return result, err
				}
				if !slices.Contains(result.EpisodeIDs, episode.ID) {
					result.EpisodeIDs = append(result.EpisodeIDs, episode.ID)
				}
				payload, _ := json.Marshal(dramaRevisionPayload{Revision: segment.Revision})
				if before.VideoStatus == model.DramaMediaFailed {
					key := dramaJobKey(model.DramaJobSegmentVideo, episode.ID, segment.ID, "")
					if _, restoring := byKey[key]; !restoring {
						if err := repo.UpdateDramaSegmentFields(segment.ID, map[string]any{"video_status": model.DramaMediaQueued, "video_error": ""}); err != nil {
							return result, err
						}
					}
					if err := enqueue(model.DramaJob{Kind: model.DramaJobSegmentVideo, EpisodeID: episode.ID, ShotID: segment.ID, PayloadJSON: string(payload), Priority: segmentPriority(dramaRankVideo, episode.Number, segment.SegmentIndex), Label: fmt.Sprintf("第 %d 集第 %d 段 重试视频", episode.Number, segment.SegmentIndex+1)}); err != nil {
						return result, err
					}
				}
				if req.Scope == "all" && before.PromptStatus == model.DramaMediaFailed {
					if err := enqueue(model.DramaJob{Kind: model.DramaJobSegmentPrompt, EpisodeID: episode.ID, ShotID: segment.ID, PayloadJSON: string(payload), Priority: segmentPriority(dramaRankPrompt, episode.Number, segment.SegmentIndex), Label: fmt.Sprintf("第 %d 集第 %d 段 重试提示词", episode.Number, segment.SegmentIndex+1)}); err != nil {
						return result, err
					}
				}
			}
		}
		if req.Scope == "all" {
			for _, before := range beforeEpisodes {
				after, err := repo.DramaEpisode(projectID, before.ID)
				if err != nil {
					return result, err
				}
				result.changed = result.changed || before.Error != after.Error
			}
		}
		if !result.changed {
			return result, nil
		}
		if preview.View.Effects["submitsNewModels"] == true {
			if err := s.requireDramaCommandBudget(root, scope, p); err != nil {
				return result, err
			}
		}
		if p.Status == model.DramaStatusCompleted {
			return result, repo.UpdateDramaProduction(projectID, map[string]any{"status": model.DramaStatusWaiting, "stage": model.DramaStageProduce, "pause_reason": dramaLocalEditPauseReason})
		}
		return result, nil
	}, func(scope dramaCommandScope) error {
		request := retryCommandPreviewRequest(req)
		var err error
		preview, err = s.prepareStudioDramaRetryPreview(ctx, session, scope, projectID, request)
		if err != nil {
			return err
		}
		return s.validateDramaRetryPreview(scope, projectID, req.PreviewID, request, preview)
	})
}

func currentDramaRetryJobs(p *model.DramaProduction, jobs []model.DramaJob, casts []string, segments []model.DramaSegment, episodes []model.DramaEpisode, kind string) []model.DramaJob {
	latest := map[string]model.DramaJob{}
	for _, job := range jobs {
		if kind != "" && job.Kind != kind {
			continue
		}
		current := false
		switch job.Kind {
		case model.DramaJobCastImage:
			current = slices.Contains(casts, job.CastID)
		case model.DramaJobSegmentVideo, model.DramaJobSegmentPrompt:
			for _, segment := range segments {
				if segment.ID == job.ShotID {
					current = job.Kind == model.DramaJobSegmentVideo && segment.VideoStatus == model.DramaMediaFailed || job.Kind == model.DramaJobSegmentPrompt && segment.PromptStatus == model.DramaMediaFailed
				}
			}
		case model.DramaJobScript:
			for _, episode := range episodes {
				if episode.ID == job.EpisodeID && episode.Stage == model.DramaEpisodeScript && episode.Error != "" {
					current = true
				}
			}
		case model.DramaJobBible:
			current = p.Stage == model.DramaStageBible
		case model.DramaJobPlan:
			current = !p.PlanDone
		}
		if !current {
			continue
		}
		key := dramaJobKey(job.Kind, job.EpisodeID, job.ShotID, job.CastID)
		if previous, ok := latest[key]; !ok || job.CreatedAt.After(previous.CreatedAt) {
			latest[key] = job
		}
	}
	result := make([]model.DramaJob, 0, len(latest))
	for _, job := range latest {
		result = append(result, job)
	}
	slices.SortFunc(result, func(a, b model.DramaJob) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return result
}

func (s *Service) recoverUnknownDramaRetry(repo *repository.Repository, owner string, job *model.DramaJob) (bool, error) {
	task, mode, err := s.inspectOriginalDramaRetry(repo, owner, job)
	if err != nil {
		return false, err
	}
	if task == nil || mode == "regenerate" || task.Status == model.TaskStatusSucceeded {
		return false, nil
	}
	if task.MediaRecoveryJSON != "" && task.Status == model.TaskStatusFailed {
		if err := repo.RequeueTaskMediaRecovery(task, task.MediaRecoveryJSON); err != nil {
			return false, err
		}
		task.Status = model.TaskStatusQueued
	}
	return true, repo.RecoverOriginalDramaTask(job, task)
}

func (s *Service) inspectOriginalDramaRetry(repo *repository.Repository, owner string, job *model.DramaJob) (*model.Task, string, error) {
	if job.TaskID == "" {
		if job.Kind == model.DramaJobSegmentVideo {
			var attempts []DramaJobAttempt
			_ = json.Unmarshal([]byte(job.AttemptsJSON), &attempts)
			if slices.ContainsFunc(attempts, func(attempt DramaJobAttempt) bool { return attempt.Status == string(model.TaskStatusSucceeded) }) {
				return nil, "", NewAppError(409, "原视频已生成，原任务标识缺失，请先核对结果，不能重复生成")
			}
		}
		return nil, "regenerate", nil
	}
	task, err := repo.Task(job.TaskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, "", NewAppError(409, "原任务记录缺失，请先核对原请求，不能重新生成")
	}
	if err != nil {
		return nil, "", err
	}
	if task.UserID != owner || task.ProjectID != job.ProjectID {
		return nil, "", Forbidden("原任务与当前作品归属不符")
	}
	if task.Status == model.TaskStatusSucceeded {
		if job.Kind == model.DramaJobPlan {
			var payload dramaPlanPayload
			if json.Unmarshal([]byte(job.PayloadJSON), &payload) == nil && payload.InvalidOutput != "" {
				return task, "regenerate", nil
			}
		}
		return task, "reprocess_result", nil
	}
	unknown := task.Status == model.TaskStatusQueued || task.Status == model.TaskStatusRunning
	if diagnostic := taskExecutionDiagnostic(task); diagnostic != nil && (diagnostic.RetryClass == "recover_original" || diagnostic.SubmissionOutcome == "unknown") {
		unknown = true
	}
	if task.Provider == "platform" && task.Type == "canvas_text" {
		execution, err := repo.StudioExecution(task.UserID, task.ID)
		if err != nil {
			return nil, "", err
		}
		if execution.ResponseEncrypted != "" {
			return task, "reprocess_result", nil
		}
		if execution.State == "completed" && studioTextReleasedTimeoutTask(task) {
			return task, "regenerate", nil
		}
		if execution.State == "submitted" {
			unknown = true
		}
	}
	if task.PlatformGenerationRequest != "" {
		var result struct {
			ExecutionState string `json:"executionState"`
		}
		_ = json.Unmarshal([]byte(task.ResultJSON), &result)
		if result.ExecutionState == "succeeded" {
			return task, "reprocess_result", nil
		}
		if studioMediaFailureAllowsNewRequest(task) || dramaAdmissionAllowsManualRetry(task) {
			return task, "regenerate", nil
		}
		// A durable refusal has no native execution for recovery. Do not put
		// the original back into polling or infer permission to replace it.
		if code := dramaAdmissionRefusalCode(task); code != "" {
			if code == "run_budget_exhausted" {
				return nil, "", dramaRunBudgetExhaustedError()
			}
			return nil, "", NewAppError(409, "平台已拒绝原请求，请核对失败原因，不能恢复或重试该请求")
		}
		unknown = true
	}
	if task.MediaRecoveryJSON != "" {
		return task, "reprocess_result", nil
	}
	if !unknown {
		return task, "regenerate", nil
	}
	if task.Provider != "platform" || task.ProjectID != job.ProjectID {
		return nil, "", NewAppError(409, "原任务恢复身份不匹配，不能重新生成")
	}
	if task.Type == "canvas_text" {
		execution, err := repo.StudioExecution(task.UserID, task.ID)
		if err != nil {
			return nil, "", err
		}
		if execution.State == "prepared" || execution.State == "authorizing" {
			return nil, "", NewAppError(409, "原文字任务尚未确认派发，请先核对原任务")
		}
	} else if task.PlatformGenerationRequest == "" {
		return nil, "", NewAppError(409, "原媒体请求号缺失，请先核对原任务")
	}
	return task, "recover_original", nil
}
