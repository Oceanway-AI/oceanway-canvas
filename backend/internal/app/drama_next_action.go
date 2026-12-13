package app

import (
	"fmt"

	"yingce/backend/internal/model"
)

// 制作页、画布和 Agent 读取同一集级动作，不从页面选择器猜执行范围。
func dramaEpisodeNextAction(p DramaProductionView, episode DramaEpisodeRow, jobs []model.DramaJob) DramaNextAction {
	a := DramaNextAction{NextEpisodeID: episode.ID, NextEpisodeNumber: episode.Number}
	set := func(action, reason string) DramaNextAction { a.Action, a.Reason = action, reason; return a }
	if p.Status == model.DramaStatusDraft {
		return set(DramaNextActionStart, "开始整理原文、分集与资产清单")
	}
	if p.PauseReason == dramaBudgetPauseReason || p.PauseReason == "run_budget_exhausted" {
		return set(DramaNextActionBlocked, "当前预算不足或授权不可用，已有内容已保留；原预算上限不会自动提高")
	}
	for _, job := range jobs {
		if job.Kind == model.DramaJobSegmentPrompt && job.Status == model.DramaJobQueued && !episode.AssetReadiness.Ready {
			continue // 新发现的缺项应回到资产操作，不能显示为无法操作的“制作中”。
		}
		if job.Status != model.DramaJobRunning && (job.Status != model.DramaJobQueued || !job.RunWhilePaused) {
			continue
		}
		relevant := job.EpisodeID == episode.ID
		for _, missing := range episode.AssetReadiness.Missing {
			relevant = relevant || job.CastID != "" && job.CastID == missing.CastID
		}
		if relevant {
			return set(DramaNextActionWait, firstNonEmpty(job.Label, "正在制作本集"))
		}
	}
	if episode.Error != "" {
		return set(DramaNextActionRetryFailed, episode.Error)
	}
	for _, missing := range episode.AssetReadiness.Missing {
		if missing.Kind == "preparation" {
			return set(DramaNextActionPrepareAssets, "继续整理本集资产清单")
		}
	}
	if !episode.AssetReadiness.Ready {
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
