package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type DramaRewriteStep struct {
	Model DramaModelChoice `json:"model"`
	Skill *DramaSkillRef   `json:"skill,omitempty"`
}

type RewriteDramaEpisodeRequest struct {
	Scope    string            `json:"scope"`
	Revision *int64            `json:"revision"`
	Script   *DramaRewriteStep `json:"script,omitempty"`
	Prompt   *DramaRewriteStep `json:"prompt"`
}

type dramaRewriteSteps struct {
	Script         *DramaRewriteStep `json:"script,omitempty"`
	Prompt         *DramaRewriteStep `json:"prompt"`
	runWhilePaused bool
}

func (s *Service) prepareDramaRewriteSteps(userID string, req RewriteDramaEpisodeRequest, projects ...string) (*dramaRewriteSteps, error) {
	return s.prepareDramaRewriteStepsWithResolver(userID, req, func(choice DramaModelChoice) (DramaModelChoice, error) {
		if s.UsesPlatformIdentity() {
			if len(projects) != 1 {
				return choice, BadAuthRequest("缺少作品执行上下文")
			}
			return choice, s.extendStudioDramaModels(userID, projects[0], map[string][]DramaModelChoice{"text": {choice}})
		}
		option, err := s.lookupDramaModelOption(userID, "text", choice)
		return option.Choice, err
	})
}

func (s *Service) prepareDramaRewriteStepsWithResolver(userID string, req RewriteDramaEpisodeRequest, resolve func(DramaModelChoice) (DramaModelChoice, error)) (*dramaRewriteSteps, error) {
	if req.Revision == nil || *req.Revision < 0 {
		return nil, BadAuthRequest("需要本集当前版本")
	}
	if req.Scope != "prompts" && req.Scope != "storyboard_and_prompts" {
		return nil, BadAuthRequest("未知的本集重写范围")
	}
	if req.Prompt == nil || (req.Scope == "storyboard_and_prompts") != (req.Script != nil) {
		return nil, BadAuthRequest("请为所选范围的每个文字步骤指定模型")
	}
	clone := func(step *DramaRewriteStep) *DramaRewriteStep {
		if step == nil {
			return nil
		}
		value := *step
		if step.Skill != nil {
			skill := *step.Skill
			value.Skill = &skill
		}
		return &value
	}
	steps := &dramaRewriteSteps{Script: clone(req.Script), Prompt: clone(req.Prompt)}
	for _, step := range []*DramaRewriteStep{steps.Script, steps.Prompt} {
		if step == nil {
			continue
		}
		choice := step.Model
		if choice.Empty() || (choice.LogicalModelID != "" && (choice.ModelKey != "" || choice.ChannelID != "")) {
			return nil, BadAuthRequest("请选择一个平台文本模型或系统渠道文本模型")
		}
		resolved, err := resolve(choice)
		if err != nil {
			return nil, err
		}
		step.Model = resolved
		if step.Skill != nil && strings.TrimSpace(step.Skill.SkillID) == "" {
			return nil, BadAuthRequest("请选择有效的写作技能或使用内置写法")
		}
		step.Skill = normalizedDramaSkillRef(step.Skill)
		if err := s.validateDramaWritingSkill(userID, step.Skill, "本集重写"); err != nil {
			return nil, err
		}
	}
	return steps, nil
}

func (s *Service) RewriteDramaEpisode(userID, projectID, episodeID string, req RewriteDramaEpisodeRequest) (DramaEpisodeDetail, error) {
	project, row, err := s.dramaForUser(userID, projectID)
	if err != nil {
		return DramaEpisodeDetail{}, err
	}
	episode, err := s.repo.DramaEpisode(project.ID, episodeID)
	if err != nil {
		return DramaEpisodeDetail{}, err
	}
	if err := requireDramaEpisodeAssets(s.repo, project.ID, episode.ID); err != nil {
		return DramaEpisodeDetail{}, err
	}
	steps, err := s.prepareDramaRewriteSteps(userID, req, projectID)
	if err != nil {
		return DramaEpisodeDetail{}, err
	}
	if exhausted, err := s.dramaBudgetExhausted(row); err != nil {
		return DramaEpisodeDetail{}, err
	} else if exhausted {
		return DramaEpisodeDetail{}, BadAuthRequest("已达到制作预算，请先提高预算")
	}
	err = s.repo.WithDramaEpisodeRevision(project.ID, episode.ID, *req.Revision, func(repo *repository.Repository) error {
		_, err := queueDramaEpisodeRewriteTransaction(repo, episode, steps, false)
		return err
	})
	if errors.Is(err, repository.ErrDramaEpisodeRevisionConflict) {
		return DramaEpisodeDetail{}, &AppError{Status: 409, Code: 409, Reason: "drama_episode_revision_conflict", Message: "本集已变化，请刷新后重新发起"}
	}
	if err != nil {
		return DramaEpisodeDetail{}, err
	}
	s.wakeDramaScheduler()
	return s.DramaEpisodeDetail(userID, projectID, episode.ID)
}

func queueDramaEpisodeRewriteTransaction(repo *repository.Repository, episode *model.DramaEpisode, steps *dramaRewriteSteps, selectedOnly bool) ([]model.DramaJob, error) {
	status, err := repo.DramaProductionStatusForUpdate(episode.ProjectID)
	if err != nil {
		return nil, err
	}
	if status == model.DramaStatusDraft {
		return nil, BadAuthRequest("请先开始制作")
	}
	current, err := repo.DramaEpisode(episode.ProjectID, episode.ID)
	if err != nil {
		return nil, err
	}
	episode = current
	if err := requireDramaEpisodeAssets(repo, episode.ProjectID, episode.ID); err != nil {
		return nil, err
	}
	steps.runWhilePaused = status == model.DramaStatusWaiting || status == model.DramaStatusCompleted
	if err := prepareEpisodeRewriteQueue(repo, episode, steps.runWhilePaused); err != nil {
		return nil, err
	}
	segments, err := repo.DramaSegments(episode.ID)
	if err != nil {
		return nil, err
	}
	if err := validateEpisodeRewriteSlots(episode, segments, steps.Script != nil, steps.runWhilePaused); err != nil {
		return nil, err
	}
	fields := map[string]any{"stage": model.DramaEpisodePrompts, "approved": false, "rewrite_review_required": true, "error": ""}
	var jobs []model.DramaJob
	if steps.Script != nil {
		if steps.runWhilePaused {
			if err := withdrawEpisodeSegmentQueue(repo, segments); err != nil {
				return nil, err
			}
		}
		fields["stage"] = model.DramaEpisodeScript
		jobs = []model.DramaJob{episodeRewriteJob(episode, model.DramaJobScript, "", episode.Revision+1, steps, episodePriority(dramaRankScript, episode.Number), fmt.Sprintf("第 %d 集 重新设计分镜", episode.Number))}
		if err := repo.CreateDramaJobs(jobs); err != nil {
			return nil, err
		}
	} else {
		jobs, err = queueEpisodeRewritePromptJobs(repo, episode, segments, steps)
		if err != nil {
			return nil, err
		}
		fields["final_stale"] = episode.FinalResourceID != ""
	}
	if err := repo.UpdateDramaEpisodeUser(episode.ID, fields); err != nil {
		return nil, err
	}
	if selectedOnly && status == model.DramaStatusCompleted {
		if err := repo.UpdateDramaProduction(episode.ProjectID, map[string]any{"status": model.DramaStatusWaiting, "stage": model.DramaStageProduce, "pause_reason": dramaLocalEditPauseReason}); err != nil {
			return nil, err
		}
	}
	return jobs, nil
}

func dramaEpisodeRewriteBusy() error {
	return &AppError{Status: 409, Code: 409, Reason: "drama_episode_busy", Message: "本集已有作业排队或运行，请在结束后重写"}
}

func validateEpisodeRewriteSlots(episode *model.DramaEpisode, segments []model.DramaSegment, script, held bool) error {
	if !held && episode.Stage == model.DramaEpisodeScript && episode.Error == "" && !episode.RewriteReviewRequired {
		return dramaEpisodeRewriteBusy()
	}
	for _, segment := range segments {
		for _, slot := range []string{segment.PromptStatus, segment.VideoStatus} {
			if slot == model.DramaMediaRunning || slot == model.DramaMediaQueued && !held {
				return dramaEpisodeRewriteBusy()
			}
		}
	}
	if script && len(decodeStringList(episode.ChapterIDsJSON)) == 0 {
		return BadAuthRequest("本集没有可重新拆镜的原文")
	}
	if !script && len(segments) == 0 {
		return BadAuthRequest("请先完成本集分镜")
	}
	return nil
}

func prepareEpisodeRewriteQueue(repo *repository.Repository, episode *model.DramaEpisode, held bool) error {
	jobs, err := inspectEpisodeRewriteQueue(repo, episode, held)
	if err != nil {
		return err
	}
	for index := range jobs {
		job := &jobs[index]
		now := time.Now()
		job.Status, job.FinishedAt = model.DramaJobCanceled, &now
		if err := repo.BindDramaJobTask(job, model.DramaJobQueued, ""); err != nil {
			if errors.Is(err, repository.ErrDramaJobChanged) {
				return dramaEpisodeRewriteBusy()
			}
			return err
		}
	}
	return nil
}

func inspectEpisodeRewriteQueue(repo *repository.Repository, episode *model.DramaEpisode, held bool) ([]model.DramaJob, error) {
	jobs, err := repo.ActiveDramaEpisodeJobs(episode.ProjectID, episode.ID, -1)
	if err != nil {
		return nil, err
	}
	withdrawn := make([]model.DramaJob, 0, len(jobs))
	for index := range jobs {
		job := &jobs[index]
		if !held || job.Status != model.DramaJobQueued || job.TaskID != "" || job.RunWhilePaused {
			return nil, dramaEpisodeRewriteBusy()
		}
		switch job.Kind {
		case model.DramaJobScript, model.DramaJobSegmentPrompt:
			var payload dramaRevisionPayload
			if job.PayloadJSON != "" {
				if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
					return nil, err
				}
			}
			if payload.Rewrite != nil {
				return nil, dramaEpisodeRewriteBusy()
			}
		case model.DramaJobSegmentVideo, model.DramaJobRender, model.DramaJobCompose:
		default:
			continue
		}
		withdrawn = append(withdrawn, *job)
	}
	return withdrawn, nil
}

func withdrawEpisodeSegmentQueue(repo *repository.Repository, segments []model.DramaSegment) error {
	for _, segment := range segments {
		fields := map[string]any{}
		if segment.VideoStatus == model.DramaMediaQueued {
			fields["video_status"], fields["video_error"] = videoStatusAfterEpisodeRewrite(segment), ""
		}
		if segment.PromptStatus == model.DramaMediaQueued {
			fields["prompt_status"], fields["prompt_error"] = "", ""
			if segment.VideoPrompt != "" || segment.VideoPromptOverride != "" {
				fields["prompt_status"] = model.DramaMediaStale
			}
		}
		if len(fields) == 0 {
			continue
		}
		fields["revision"] = segment.Revision + 1
		applied, err := repo.UpdateDramaSegmentRevision(segment.ID, segment.Revision, fields)
		if err != nil {
			return err
		}
		if !applied {
			return repository.ErrDramaEpisodeRevisionConflict
		}
	}
	return nil
}

func videoStatusAfterEpisodeRewrite(segment model.DramaSegment) string {
	if segment.VideoResourceID != "" {
		return model.DramaMediaStale
	}
	return ""
}

func (s *Service) approveEpisodeRewrite(episode *model.DramaEpisode, req ApproveDramaEpisodeRequest) error {
	return approveEpisodeRewriteWithRepository(s.repo, episode, req)
}

func approveEpisodeRewriteWithRepository(repo *repository.Repository, episode *model.DramaEpisode, req ApproveDramaEpisodeRequest) error {
	revision := episode.Revision
	if req.UseExistingPrompts {
		revision = *req.Revision
	}
	err := repo.WithDramaEpisodeRevision(episode.ProjectID, episode.ID, revision, func(repo *repository.Repository) error {
		current, err := repo.DramaEpisode(episode.ProjectID, episode.ID)
		if err != nil {
			return err
		}
		if !current.RewriteReviewRequired {
			return repository.ErrDramaEpisodeRevisionConflict
		}
		if req.UseExistingPrompts {
			if err := requireFailedStoryboardRewrite(repo, current); err != nil {
				return err
			}
		} else if current.Stage != model.DramaEpisodeReview && current.Stage != model.DramaEpisodePrompts {
			return BadAuthRequest("本集文字重写完成后才能确认")
		}
		segments, err := repo.DramaSegments(current.ID)
		if err != nil {
			return err
		}
		if len(segments) == 0 {
			return BadAuthRequest("本集尚无视频提示词")
		}
		for _, segment := range segments {
			if !dramaPromptReady(segment) {
				return BadAuthRequest("请先完成并核对全部剧情段提示词")
			}
			if !req.UseExistingPrompts && segment.VideoStatus == model.DramaMediaStale {
				if err := repo.UpdateDramaSegmentFields(segment.ID, map[string]any{"video_status": "", "video_error": ""}); err != nil {
					return err
				}
			}
		}
		if req.UseExistingPrompts {
			return repo.UpdateDramaEpisodeUser(current.ID, map[string]any{"approved": true, "rewrite_review_required": false, "stage": model.DramaEpisodeReview, "error": ""})
		}
		if err := repo.UpdateDramaEpisodeUser(current.ID, map[string]any{"approved": true, "rewrite_review_required": false, "media_released": true, "stage": model.DramaEpisodeVideo}); err != nil {
			return err
		}
		return releaseDramaEpisodes(repo, current.ProjectID, []string{current.ID})
	})
	if errors.Is(err, repository.ErrDramaEpisodeRevisionConflict) {
		return NewAppError(409, "本集已变化，请刷新后重新确认")
	}
	return err
}

func requireFailedStoryboardRewrite(repo *repository.Repository, episode *model.DramaEpisode) error {
	unavailable := BadAuthRequest("只有分镜重写失败且保留原稿时才能沿用现有提示词")
	if episode.Stage != model.DramaEpisodeScript || episode.ShotCount == 0 {
		return unavailable
	}
	job, err := repo.LatestDramaJob(episode.ProjectID, model.DramaJobScript, episode.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return unavailable
	}
	if err != nil {
		return err
	}
	if job.Status != model.DramaJobFailed || job.PayloadJSON == "" {
		return unavailable
	}
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return err
	}
	if payload.Rewrite == nil || payload.Rewrite.Script == nil {
		return unavailable
	}
	jobs, err := repo.ActiveDramaEpisodeJobs(episode.ProjectID, episode.ID, -1)
	if err != nil {
		return err
	}
	for _, active := range jobs {
		if active.Kind == model.DramaJobScript || active.Kind == model.DramaJobSegmentPrompt {
			return BadAuthRequest("请等待本集文字作业结束后再确认")
		}
	}
	return nil
}

func episodeRewriteJob(episode *model.DramaEpisode, kind, segmentID string, revision int64, steps *dramaRewriteSteps, priority int, label string) model.DramaJob {
	payload, _ := json.Marshal(dramaRevisionPayload{Revision: revision, Rewrite: steps})
	now := time.Now()
	return model.DramaJob{ID: newID(), ProjectID: episode.ProjectID, EpisodeID: episode.ID, Kind: kind, ShotID: segmentID, Status: model.DramaJobQueued, RunWhilePaused: steps.runWhilePaused, PayloadJSON: string(payload), Label: label, Priority: priority, CreatedAt: now, UpdatedAt: now}
}

func queueEpisodeRewritePrompts(repo *repository.Repository, episode *model.DramaEpisode, segments []model.DramaSegment, steps *dramaRewriteSteps) error {
	_, err := queueEpisodeRewritePromptJobs(repo, episode, segments, steps)
	return err
}

func queueEpisodeRewritePromptJobs(repo *repository.Repository, episode *model.DramaEpisode, segments []model.DramaSegment, steps *dramaRewriteSteps) ([]model.DramaJob, error) {
	jobs := make([]model.DramaJob, 0, len(segments))
	promptSteps := &dramaRewriteSteps{Prompt: steps.Prompt, runWhilePaused: steps.runWhilePaused}
	for _, segment := range segments {
		fields := map[string]any{
			"prompt_status": model.DramaMediaQueued, "prompt_error": "", "revision": segment.Revision + 1,
			"video_status": videoStatusAfterEpisodeRewrite(segment), "video_error": "",
		}
		applied, err := repo.UpdateDramaSegmentRevision(segment.ID, segment.Revision, fields)
		if err != nil {
			return nil, err
		}
		if !applied {
			return nil, repository.ErrDramaEpisodeRevisionConflict
		}
		jobs = append(jobs, episodeRewriteJob(episode, model.DramaJobSegmentPrompt, segment.ID, segment.Revision+1, promptSteps, segmentPriority(dramaRankPrompt, episode.Number, segment.SegmentIndex), fmt.Sprintf("第 %d 集第 %d 段 重写视频提示词", episode.Number, segment.SegmentIndex+1)))
	}
	return jobs, repo.CreateDramaJobs(jobs)
}

func retryEpisodeRewriteJobs(repo *repository.Repository, projectID string, timingEpisodes []string, eligible ...[]string) error {
	jobs, err := repo.FailedDramaRewriteTextJobs(projectID)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if len(eligible) > 0 && !slices.Contains(eligible[0], job.ID) {
			continue
		}
		if job.Kind == model.DramaJobScript && slices.Contains(timingEpisodes, job.EpisodeID) {
			continue
		}
		if job.PayloadJSON == "" {
			continue
		}
		var payload dramaRevisionPayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return err
		}
		if payload.Rewrite == nil {
			continue
		}
		if job.Kind == model.DramaJobScript {
			episode, err := repo.DramaEpisode(projectID, job.EpisodeID)
			if err != nil {
				return err
			}
			if episode.Revision != payload.Revision || episode.Stage != model.DramaEpisodeScript || episode.Error == "" {
				continue
			}
		} else {
			segment, err := repo.DramaSegment(projectID, job.ShotID)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if segment.Revision != payload.Revision || segment.PromptStatus != model.DramaMediaFailed {
				continue
			}
		}
		previousTaskID := job.TaskID
		reuse := false
		if job.TaskID != "" {
			task, err := repo.Task(job.TaskID)
			if err != nil {
				return err
			}
			reuse = task.Status == model.TaskStatusSucceeded
		}
		job.Status, job.Error, job.FinishedAt = model.DramaJobRunning, "", nil
		promptStatus := model.DramaMediaRunning
		if !reuse {
			job.TaskID, job.Status, job.StartedAt, job.Attempt = "", model.DramaJobQueued, nil, 0
			promptStatus = model.DramaMediaQueued
		}
		if err := repo.BindDramaJobTask(&job, model.DramaJobFailed, previousTaskID); err != nil {
			return err
		}
		var applied bool
		if job.Kind == model.DramaJobScript {
			applied, err = repo.UpdateDramaEpisodeIfRevision(job.EpisodeID, payload.Revision, map[string]any{"error": ""})
		} else {
			applied, err = repo.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"prompt_status": promptStatus, "prompt_error": ""})
		}
		if err != nil {
			return err
		}
		if !applied {
			return repository.ErrDramaEpisodeRevisionConflict
		}
	}
	return nil
}
