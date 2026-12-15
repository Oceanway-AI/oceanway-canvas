package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type dramaReleasePlan struct {
	Jobs                  []model.DramaJob
	PermitJobIDs          []string
	QueueCastIDs          []string
	ReleaseEpisodeIDs     []string
	StoryboardEpisodeIDs  []string
	PreparationEpisodeIDs []string
	QueueSegments         []model.DramaSegment
	ReleaseAssets         bool
	Skipped               []DramaActionDependency
}

func (plan *dramaReleasePlan) changed() bool {
	return len(plan.PermitJobIDs)+len(plan.QueueCastIDs)+len(plan.ReleaseEpisodeIDs)+len(plan.StoryboardEpisodeIDs)+len(plan.PreparationEpisodeIDs)+len(plan.QueueSegments) > 0 || plan.ReleaseAssets || slices.ContainsFunc(plan.Jobs, func(job model.DramaJob) bool { return job.ID == "" })
}

type dramaReleaseOptions struct {
	AllAssets       bool
	AssetsOnly      bool
	StoryboardsOnly bool
	Paused          bool
	RetryFailed     bool
}

// Preparation is read-only. Both preview and dispatch use this native scope;
// only the explicit apply phase creates IDs, changes slots, or permits jobs.
func prepareDramaReleasedScope(repo *repository.Repository, p *model.DramaProduction, episodeIDs []string, options dramaReleaseOptions) (*dramaReleasePlan, error) {
	plan := &dramaReleasePlan{Jobs: []model.DramaJob{}, PermitJobIDs: []string{}, QueueCastIDs: []string{}, ReleaseEpisodeIDs: []string{}, QueueSegments: []model.DramaSegment{}, Skipped: []DramaActionDependency{}}
	jobs, err := repo.DramaJobsByStatus(p.ProjectID, model.DramaJobQueued, model.DramaJobRunning)
	if err != nil {
		return nil, err
	}
	active := map[string]model.DramaJob{}
	for _, job := range jobs {
		active[dramaJobKey(job.Kind, job.EpisodeID, job.ShotID, job.CastID)] = job
	}
	planned := map[string]bool{}
	enqueue := func(job model.DramaJob) {
		key := dramaJobKey(job.Kind, job.EpisodeID, job.ShotID, job.CastID)
		if planned[key] {
			return
		}
		planned[key] = true
		if existing, ok := active[key]; ok {
			if options.Paused && !existing.RunWhilePaused && existing.Status == model.DramaJobQueued {
				plan.PermitJobIDs = append(plan.PermitJobIDs, existing.ID)
			}
			plan.Jobs = append(plan.Jobs, existing)
			return
		}
		job.ProjectID, job.Status, job.RunWhilePaused = p.ProjectID, model.DramaJobQueued, options.Paused
		plan.Jobs = append(plan.Jobs, job)
	}
	castIDs := map[string]bool{}
	pendingExtract := map[string]model.DramaJob{}
	for _, job := range jobs {
		if job.Kind != model.DramaJobCastExtract || !slices.Contains(episodeIDs, job.EpisodeID) {
			continue
		}
		var payload dramaCastExtractPayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			return nil, err
		}
		for _, id := range payload.CastIDs {
			pendingExtract[id] = job
		}
	}
	casts, err := repo.DramaCasts(p.ProjectID)
	if err != nil {
		return nil, err
	}
	castRows := map[string]model.DramaCast{}
	for _, cast := range casts {
		castRows[cast.ID] = cast
		if options.AllAssets {
			castIDs[cast.ID] = true
		}
	}
	episodes := []model.DramaEpisode{}
	for _, id := range episodeIDs {
		e, err := repo.DramaEpisode(p.ProjectID, id)
		if err != nil {
			return nil, err
		}
		if options.StoryboardsOnly {
			if err := requireDramaEpisodeAssets(repo, p.ProjectID, id); err != nil {
				return nil, err
			}
			if e.ShotCount > 0 || e.Stage == model.DramaEpisodePrompts || e.Stage == model.DramaEpisodeReview || e.Stage == model.DramaEpisodeVideo || e.Stage == model.DramaEpisodeRender || e.Stage == model.DramaEpisodeDone {
				segments, err := repo.DramaSegments(e.ID)
				if err != nil {
					return nil, err
				}
				for _, segment := range segments {
					if dramaPromptReady(segment) {
						continue
					}
					enqueue(model.DramaJob{Kind: model.DramaJobSegmentPrompt, EpisodeID: id, ShotID: segment.ID, PayloadJSON: encodeDramaRevision(segment.Revision), Priority: segmentPriority(dramaRankPrompt, e.Number, segment.SegmentIndex), Label: fmt.Sprintf("第 %d 集第 %d 段 视频提示词", e.Number, segment.SegmentIndex+1)})
				}
				plan.Skipped = append(plan.Skipped, DramaActionDependency{ObjectID: id, Reason: "storyboard_exists", Message: "保留已有分镜，只补齐待更新的提示词"})
				continue
			}
			if e.Stage != model.DramaEpisodeScript {
				plan.StoryboardEpisodeIDs = append(plan.StoryboardEpisodeIDs, id)
			}
			enqueue(model.DramaJob{Kind: model.DramaJobScript, EpisodeID: id, Priority: episodePriority(dramaRankScript, e.Number), Label: fmt.Sprintf("第 %d 集 分镜与提示词", e.Number)})
			continue
		}
		if !options.AssetsOnly && e.Stage == model.DramaEpisodeDone && !e.FinalStale {
			plan.Skipped = append(plan.Skipped, DramaActionDependency{ObjectID: id, Reason: "episode_complete", Message: "本集已有有效成片"})
			continue
		}
		if !options.AssetsOnly {
			if err := requireDramaEpisodeAssets(repo, p.ProjectID, id); err != nil {
				return nil, err
			}
		}
		if !options.AssetsOnly && (!e.MediaReleased || !e.Approved || e.RewriteReviewRequired) {
			plan.ReleaseEpisodeIDs = append(plan.ReleaseEpisodeIDs, e.ID)
		}
		segments, err := repo.DramaSegments(e.ID)
		if err != nil {
			return nil, err
		}
		if options.AssetsOnly {
			shots, err := repo.DramaShots(e.ID)
			if err != nil {
				return nil, err
			}
			if dramaEpisodeAssetPlanMissing(e, shots) {
				revision := e.Revision
				if e.Stage != model.DramaEpisodeAssets || e.Error != "" {
					plan.PreparationEpisodeIDs = append(plan.PreparationEpisodeIDs, e.ID)
					revision++
				}
				payload, _ := json.Marshal(dramaCastExtractPayload{Preparation: true, PrepareImages: true, EpisodeRevision: revision})
				enqueue(model.DramaJob{Kind: model.DramaJobCastExtract, EpisodeID: id, PayloadJSON: string(payload), Priority: episodePriority(dramaRankScript, e.Number), Label: fmt.Sprintf("第 %d 集 资产清单", e.Number)})
				continue
			}
			for _, ref := range dramaEpisodeAssetReferences(shots, segments, func(id string) (model.DramaCast, bool) { cast, ok := castRows[id]; return cast, ok }, e.AssetCastIDsJSON) {
				if ref.CastID != "" {
					castIDs[ref.CastID] = true
				}
			}
			continue
		}
		if len(segments) == 0 {
			return nil, BadAuthRequest("请先生成本集分镜与提示词")
		}
		for _, segment := range segments {
			if !dramaPromptReady(segment) {
				return nil, BadAuthRequest("本集还有未完成的视频提示词")
			}
		}
		// 已通过本集必备清单及显式引用校验。镜头里提及的可选道具不触发补图。
		episodes = append(episodes, *e)
	}
	seen, visiting := map[string]bool{}, map[string]bool{}
	var queueCast func(string) error
	queueCast = func(id string) error {
		if seen[id] {
			return nil
		}
		if visiting[id] {
			return BadAuthRequest("角色造型的基础图引用存在循环")
		}
		visiting[id] = true
		defer delete(visiting, id)
		cast, ok := castRows[id]
		if !ok {
			return NotFound("引用的角色、道具或场景不存在")
		}
		extract, hasExtract := pendingExtract[id]
		if cast.ImageStatus == model.DramaMediaReady && cast.ImageResourceID != "" {
			resource, err := repo.Resource(cast.ImageResourceID)
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			// 已绑定的原图临时不可读时，不能把它当作同意重新生成。
			if err != nil || resource.Status != model.ResourceStatusReady || resource.Kind != "image" {
				plan.Skipped = append(plan.Skipped, DramaActionDependency{ObjectID: id, Reason: "resource_unavailable", Message: cast.Name + "引用不可用，请检查原素材"})
			}
			seen[id] = true
			return nil
		}
		if cast.ImageStatus == model.DramaMediaRunning {
			seen[id] = true
			return nil
		}
		reason, detail := "", ""
		if cast.Locked {
			reason, detail = "asset_locked", cast.Name+"已锁定，请在资产库解锁或上传图片"
		} else if !dramaCastHasImageBrief(cast) && !hasExtract {
			reason, detail = "asset_description_missing", cast.Name+"缺少外观描述，请在资产库补充"
		} else if cast.ImageStatus == model.DramaMediaFailed && !options.RetryFailed {
			reason, detail = "asset_failed", cast.Name+"生成失败，可手动补齐资产重试"
		}
		if reason != "" {
			seen[id] = true
			plan.Skipped = append(plan.Skipped, DramaActionDependency{ObjectID: id, Reason: reason, Message: detail})
			return nil
		}
		if hasExtract {
			enqueue(extract)
		}
		if cast.ParentID != "" {
			if err := queueCast(cast.ParentID); err != nil {
				return err
			}
			base, ok := castRows[cast.ParentID]
			if !ok {
				return NotFound("角色基础图不存在")
			}
			if slices.ContainsFunc(plan.Skipped, func(item DramaActionDependency) bool { return item.ObjectID == base.ID }) ||
				base.ImageStatus != model.DramaMediaQueued && base.ImageStatus != model.DramaMediaRunning && (base.ImageStatus != model.DramaMediaReady || base.ImageResourceID == "") {
				seen[id] = true
				plan.Skipped = append(plan.Skipped, DramaActionDependency{ObjectID: id, Reason: "base_image_unavailable", Message: "角色基础图无法进入制作"})
				return nil
			}
		}
		if cast.ImageStatus != model.DramaMediaQueued {
			plan.QueueCastIDs = append(plan.QueueCastIDs, id)
			cast.ImageStatus = model.DramaMediaQueued
			castRows[id] = cast
		}
		enqueue(model.DramaJob{Kind: model.DramaJobCastImage, CastID: id, PayloadJSON: encodeDramaRevision(cast.Revision), Priority: castImagePriority(cast.Position), Label: truncateRunes("参考图："+cast.Name, 200)})
		seen[id] = true
		return nil
	}
	ordered := make([]string, 0, len(castIDs))
	for id := range castIDs {
		ordered = append(ordered, id)
	}
	slices.Sort(ordered)
	for _, id := range ordered {
		if err := queueCast(id); err != nil {
			return nil, err
		}
	}
	for _, episode := range episodes {
		if episode.Stage == model.DramaEpisodeQueued || episode.Stage == model.DramaEpisodeAssets || episode.Stage == model.DramaEpisodeScript {
			plan.Skipped = append(plan.Skipped, DramaActionDependency{ObjectID: episode.ID, Reason: "review_or_script_pending", Message: "保留原审阅与分镜前提，当前不派发本集视频"})
			continue
		}
		segments, err := repo.DramaSegments(episode.ID)
		if err != nil {
			return nil, err
		}
		for _, segment := range segments {
			if !dramaPromptReady(segment) || segment.VideoResourceID != "" || segment.VideoStatus != "" && segment.VideoStatus != model.DramaMediaQueued {
				continue
			}
			if segment.VideoStatus == "" {
				plan.QueueSegments = append(plan.QueueSegments, segment)
				segment.Revision++
			}
			payload, _ := json.Marshal(dramaRevisionPayload{Revision: segment.Revision})
			enqueue(model.DramaJob{Kind: model.DramaJobSegmentVideo, EpisodeID: episode.ID, ShotID: segment.ID, PayloadJSON: string(payload), Priority: segmentPriority(dramaRankVideo, episode.Number, segment.SegmentIndex), Label: fmt.Sprintf("第 %d 集 第 %d 段视频", episode.Number, segment.SegmentIndex+1)})
		}
	}
	plan.ReleaseAssets = options.AllAssets && !p.AssetsReleased && (plan.changed() || p.Status != model.DramaStatusCompleted)
	return plan, nil
}

func applyDramaReleasedScope(repo *repository.Repository, p *model.DramaProduction, plan *dramaReleasePlan) ([]string, bool, error) {
	for _, id := range plan.PreparationEpisodeIDs {
		if err := repo.UpdateDramaEpisodeUser(id, map[string]any{"stage": model.DramaEpisodeAssets, "error": ""}); err != nil {
			return nil, false, err
		}
	}
	for _, id := range plan.StoryboardEpisodeIDs {
		if err := repo.UpdateDramaEpisodeUser(id, map[string]any{"stage": model.DramaEpisodeScript, "error": ""}); err != nil {
			return nil, false, err
		}
	}
	for _, id := range plan.ReleaseEpisodeIDs {
		if err := repo.UpdateDramaEpisodeUser(id, map[string]any{"media_released": true, "approved": true, "rewrite_review_required": false}); err != nil {
			return nil, false, err
		}
	}
	for _, id := range plan.QueueCastIDs {
		applied, err := repo.UpdateDramaCastIf(id, []string{"", model.DramaMediaDraft, model.DramaMediaFailed, model.DramaMediaStale, model.DramaMediaReady}, map[string]any{"image_status": model.DramaMediaQueued})
		if err != nil {
			return nil, false, err
		}
		if !applied {
			return nil, false, dramaPreviewStale()
		}
	}
	for _, segment := range plan.QueueSegments {
		applied, err := repo.UpdateDramaSegmentRevision(segment.ID, segment.Revision, map[string]any{"video_status": model.DramaMediaQueued, "revision": segment.Revision + 1})
		if err != nil {
			return nil, false, err
		}
		if !applied {
			return nil, false, dramaPreviewStale()
		}
	}
	for _, id := range plan.PermitJobIDs {
		if err := repo.PermitQueuedDramaJobWhilePaused(p.ProjectID, id); err != nil {
			return nil, false, err
		}
	}
	accepted := make([]string, 0, len(plan.Jobs))
	for _, job := range plan.Jobs {
		if job.ID == "" {
			now := time.Now()
			job.ID, job.CreatedAt, job.UpdatedAt = newID(), now, now
			if err := repo.CreateDramaJobs([]model.DramaJob{job}); err != nil {
				return nil, false, err
			}
		}
		accepted = append(accepted, job.ID)
	}
	if plan.ReleaseAssets {
		if err := repo.UpdateDramaProduction(p.ProjectID, map[string]any{"assets_released": true}); err != nil {
			return nil, false, err
		}
	}
	return accepted, plan.changed(), nil
}

func queueDramaReleasedScope(repo *repository.Repository, p *model.DramaProduction, episodeIDs []string, allAssets, paused bool) ([]string, bool, error) {
	plan, err := prepareDramaReleasedScope(repo, p, episodeIDs, dramaReleaseOptions{AllAssets: allAssets, Paused: paused})
	if err != nil {
		return nil, false, err
	}
	return applyDramaReleasedScope(repo, p, plan)
}
