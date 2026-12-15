package app

import (
	"fmt"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// 制作页、画布和 Agent 读取同一集级动作，不从页面选择器猜执行范围。
func dramaEpisodeNextAction(p DramaProductionView, episode DramaEpisodeRow, jobs []model.DramaJob, state *repository.DramaVideoWaitState) DramaNextAction {
	a := DramaNextAction{NextEpisodeID: episode.ID, NextEpisodeNumber: episode.Number}
	set := func(action, reason string) DramaNextAction { a.Action, a.Reason = action, reason; return a }
	if p.Status == model.DramaStatusDraft {
		return set(DramaNextActionStart, "开始整理原文、分集与资产清单")
	}
	if p.PauseReason == dramaBudgetPauseReason || p.PauseReason == "run_budget_exhausted" {
		a.ReasonCode = "budget"
		return set(DramaNextActionBlocked, "当前预算不足或授权不可用，已有内容已保留；原预算上限不会自动提高")
	}
	if episode.Error != "" {
		return set(DramaNextActionRetryFailed, episode.Error)
	}
	var waiting, running string
	active := map[string]string{}
	for _, job := range jobs {
		if job.Status != model.DramaJobRunning && (job.Status != model.DramaJobQueued || !job.RunWhilePaused) {
			continue
		}
		relevant := job.EpisodeID == episode.ID && (episode.AssetReadiness.Ready || job.Kind != model.DramaJobSegmentPrompt && job.Kind != model.DramaJobSegmentVideo)
		for _, missing := range episode.AssetReadiness.Missing {
			relevant = relevant || job.EpisodeID == "" && job.CastID != "" && job.CastID == missing.CastID
		}
		if relevant {
			active[dramaJobKey(job.Kind, job.EpisodeID, job.ShotID, job.CastID)] = job.Status
			if job.Status == model.DramaJobRunning {
				running = firstNonEmpty(running, job.Label, "正在制作本集")
			} else {
				waiting = firstNonEmpty(waiting, job.Label, "本集任务")
			}
		}
	}
	if episode.AssetReadiness.Ready && state != nil {
		// 只认当前剧情段的状态，历史作业失败不能覆盖已修复的内容。
		for i, segment := range state.Segments {
			video := active[dramaJobKey(model.DramaJobSegmentVideo, episode.ID, segment.ID, "")]
			prompt := active[dramaJobKey(model.DramaJobSegmentPrompt, episode.ID, segment.ID, "")]
			action := DramaNextActionRetryFailed
			var reason string
			switch {
			case prompt == "" && segment.PromptStatus == model.DramaMediaFailed:
				reason = "提示词生成失败"
			case prompt == "" && (segment.PromptStatus == model.DramaPromptConflict || segment.PromptStatus == model.DramaPromptReview && !dramaPromptReady(segment)):
				action, reason = DramaNextActionReview, "提示词待核对"
			case video == "" && segment.VideoStatus == model.DramaMediaFailed:
				reason = "视频生成失败"
				if segment.VideoResourceID != "" {
					reason = "视频处理失败"
				}
				blocked := 0
				for _, next := range state.Segments[i+1:] {
					if active[dramaJobKey(model.DramaJobSegmentVideo, episode.ID, next.ID, "")] != model.DramaJobQueued ||
						dramaSegmentVideoDone(next) || !dramaSegmentNeedsTail(p.Settings, state.Shots, next.SegmentIndex) {
						break
					}
					blocked++
				}
				if blocked > 0 {
					reason += fmt.Sprintf("，后续 %d 段等待尾帧", blocked)
				}
			default:
				continue
			}
			a.NextSegmentID, a.NextSegmentIndex = segment.ID, &segment.SegmentIndex
			return set(action, fmt.Sprintf("第 %d 段%s", segment.SegmentIndex+1, reason))
		}
	}
	manualCount := 0
	editReason := ""
	for _, missing := range episode.AssetReadiness.Missing {
		var reason string
		switch missing.Status {
		case "locked":
			reason = "已锁定，请解锁或选择已有素材"
		case "description_missing":
			reason = "缺少描述，请先补充设定"
		case "missing", "invalid_references":
			a.ReasonCode = "asset_edit_required"
			return set(DramaNextActionBlocked, missing.Name+"引用不可用，请检查本集素材")
		case "resource_unavailable":
			reason = "引用不可用，请检查本集素材"
		default:
			if missing.CastID != "" && missing.Status != model.DramaMediaRunning && active[dramaJobKey(model.DramaJobCastImage, "", "", missing.CastID)] == "" {
				a.PrepareCount++
			}
			continue
		}
		editReason = firstNonEmpty(editReason, missing.Name+reason)
		manualCount++
	}
	if manualCount > 0 && a.PrepareCount == 0 {
		a.ReasonCode = "asset_edit_required"
		return set(DramaNextActionBlocked, editReason)
	}
	if running != "" {
		return set(DramaNextActionWait, "执行中 · "+running)
	}
	if waiting != "" {
		return set(DramaNextActionWait, "等待执行 · "+waiting)
	}
	for _, missing := range episode.AssetReadiness.Missing {
		if missing.Kind == "preparation" {
			a.ReasonCode = "preparation"
			return set(DramaNextActionPrepareAssets, "继续整理本集资产清单")
		}
	}
	if !episode.AssetReadiness.Ready {
		if manualCount > 0 {
			return set(DramaNextActionPrepareAssets, fmt.Sprintf("可补齐 %d 项素材，另有 %d 项需手动处理", a.PrepareCount, manualCount))
		}
		return set(DramaNextActionPrepareAssets, episode.AssetReadiness.message())
	}
	if episode.Stats.Segments == 0 {
		return set(DramaNextActionStoryboards, "本集资产已就绪，可以生成分镜与提示词")
	}
	if episode.Stats.PromptReady < episode.Stats.Segments {
		return set(DramaNextActionStoryboards, fmt.Sprintf("本集已有 %d 个镜头，%d/%d 段提示词已就绪", episode.ShotCount, episode.Stats.PromptReady, episode.Stats.Segments))
	}
	if episode.Stats.VideoReady < episode.Stats.Segments {
		return set(DramaNextActionReleaseMedia, "分镜与提示词已就绪，生成本集视频")
	}
	return set(DramaNextActionEditFinal, "视频已就绪，可整理或查看本集成片")
}

const (
	DramaNextActionStart         = "start"
	DramaNextActionResume        = "resume"
	DramaNextActionReleaseMedia  = "release_media"
	DramaNextActionPrepareAssets = "prepare_assets"
	DramaNextActionStoryboards   = "storyboards"
	DramaNextActionReview        = "review"
	DramaNextActionEditFinal     = "edit_final"
	DramaNextActionRetryFailed   = "retry_failed"
	DramaNextActionWait          = "wait"
	DramaNextActionComplete      = "complete"
	DramaNextActionBlocked       = "blocked"
)

func dramaNextAction(summary DramaSummary) DramaNextAction {
	if summary.Production.Status == model.DramaStatusDraft {
		return DramaNextAction{Action: DramaNextActionStart, Reason: "整理原文、分集与资产清单"}
	}
	// 项目摘要只定位需要操作的分集，不用作品暂停覆盖各集的具体下一步。
	for _, episode := range summary.Episodes {
		a := episode.NextAction
		if a.Action != "" && a.Action != DramaNextActionWait && a.Action != DramaNextActionEditFinal {
			return a
		}
	}
	for _, episode := range summary.Episodes {
		if episode.NextAction.Action != "" {
			return episode.NextAction
		}
	}
	if summary.Production.Status == model.DramaStatusCompleted {
		return DramaNextAction{Action: DramaNextActionComplete, Reason: "全部集已完成"}
	}
	if summary.InboxFailureCount > 0 {
		return DramaNextAction{Action: DramaNextActionRetryFailed, Reason: "当前步骤存在失败项，请查看具体原因"}
	}
	if summary.Production.Status == model.DramaStatusWaiting {
		return DramaNextAction{Action: DramaNextActionWait, Reason: "当前步骤已结束，等待选择下一步"}
	}
	return DramaNextAction{Action: DramaNextActionWait, Reason: "正在整理原文、分集与资产清单"}
}
func countAwaitingDramaMedia(episodes []DramaEpisodeRow) int {
	count := 0
	for _, episode := range episodes {
		if episode.AwaitingMedia {
			count++
		}
	}
	return count
}

func firstDramaAwaitingEpisode(episodes []DramaEpisodeRow) (DramaEpisodeRow, bool) {
	for _, episode := range episodes {
		if episode.AwaitingMedia {
			return episode, true
		}
	}
	return DramaEpisodeRow{}, false
}

func firstDramaInboxItem(items []DramaInboxItem, kind string) (DramaInboxItem, bool) {
	for _, item := range items {
		if item.Kind == kind {
			return item, true
		}
	}
	return DramaInboxItem{}, false
}

func dramaEpisodeByID(episodes []DramaEpisodeRow, id string) (DramaEpisodeRow, bool) {
	for _, episode := range episodes {
		if episode.ID == id {
			return episode, true
		}
	}
	return DramaEpisodeRow{}, false
}
