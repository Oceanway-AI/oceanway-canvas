package app

import (
	"fmt"

	"yingce/backend/internal/model"
)

const (
	dramaWorkflowSetup   = "setup"
	dramaWorkflowWriting = "writing"
	dramaWorkflowReview  = "review"
	dramaWorkflowMedia   = "media"
	dramaWorkflowFinal   = "final"
	dramaWorkflowBlocked = "blocked"
)

var dramaWorkflowStageRank = map[string]int{
	model.DramaEpisodeQueued:  0,
	model.DramaEpisodeAssets:  0,
	model.DramaEpisodeScript:  1,
	model.DramaEpisodePrompts: 2,
	model.DramaEpisodeReview:  3,
	model.DramaEpisodeVideo:   4,
	model.DramaEpisodeRender:  5,
	model.DramaEpisodeDone:    6,
}

// dramaWorkflowSnapshot 把已有的作品、分集、收件箱和队列状态聚合成项目级读模型。
// 它不改变调度策略，只统一页面对当前工作流的解释。
func dramaWorkflowSnapshot(summary DramaSummary) DramaWorkflowSnapshot {
	total := len(summary.Episodes)
	completed := 0
	for _, episode := range summary.Episodes {
		if episode.Stage == model.DramaEpisodeDone && !episode.FinalStale {
			completed++
		}
	}

	runningJobs := summary.JobCounts[model.DramaJobRunning]
	queuedJobs := max(0, summary.JobCounts[model.DramaJobQueued]-summary.JobCounts[dramaQueueHeld]-summary.JobCounts[dramaQueueDependency])
	reviewItems := 0
	for _, item := range summary.Inbox {
		if item.Kind == "review" {
			reviewItems++
		}
	}

	steps := []DramaWorkflowStep{
		dramaWorkflowStep("assets", "资产", summary.Episodes, func(episode DramaEpisodeRow) bool {
			return episode.AssetReadiness.Ready
		}),
		dramaWorkflowStep("prompts", "分镜与提示词", summary.Episodes, func(episode DramaEpisodeRow) bool {
			return episode.Stats.Segments > 0 && episode.Stats.PromptReady >= episode.Stats.Segments
		}),
		dramaWorkflowStep("media", "视频", summary.Episodes, func(episode DramaEpisodeRow) bool {
			return episode.Stats.Segments > 0 && episode.Stats.VideoReady >= episode.Stats.Segments
		}),
		dramaWorkflowStep("final", "成片", summary.Episodes, func(episode DramaEpisodeRow) bool {
			return episode.Stage == model.DramaEpisodeDone && !episode.FinalStale
		}),
	}

	progress := 0
	if total > 0 {
		for _, step := range steps {
			progress += step.Done
		}
		progress = progress * 100 / (total * len(steps))
	}

	phase, phaseLabel := dramaWorkflowPhase(summary.Production.NextAction.Action, runningJobs+queuedJobs)
	if phase == dramaWorkflowWriting || phase == dramaWorkflowReview || phase == dramaWorkflowMedia {
		preferred := map[string]string{dramaWorkflowMedia: "media", dramaWorkflowReview: "prompts"}[phase]
		for index := range steps {
			if preferred != "" && steps[index].Key == preferred || preferred == "" && steps[index].State != "done" {
				steps[index].State = "active"
				break
			}
		}
	}
	markDramaWorkflowStepBlocked(steps, summary)
	return DramaWorkflowSnapshot{
		Phase:              phase,
		PhaseLabel:         phaseLabel,
		Progress:           progress,
		CompletedEpisodes:  completed,
		TotalEpisodes:      total,
		RunningJobs:        runningJobs,
		QueuedJobs:         queuedJobs,
		FailedItems:        summary.InboxFailureCount,
		ReviewItems:        reviewItems,
		AwaitingMediaCount: summary.Production.NextAction.AwaitingMediaCount,
		Steps:              steps,
		PrimaryAction:      summary.Production.NextAction,
	}
}

func dramaWorkflowStep(key, label string, episodes []DramaEpisodeRow, doneWhen func(DramaEpisodeRow) bool) DramaWorkflowStep {
	done := 0
	for _, episode := range episodes {
		if doneWhen(episode) {
			done++
		}
	}

	state := "todo"
	if len(episodes) > 0 && done == len(episodes) {
		state = "done"
	}
	return DramaWorkflowStep{Key: key, Label: label, State: state, Done: done, Total: len(episodes), Detail: fmt.Sprintf("%d/%d 集", done, len(episodes))}
}

func markDramaWorkflowStepBlocked(steps []DramaWorkflowStep, summary DramaSummary) {
	counts := map[string]int{}
	for _, item := range summary.Inbox {
		if item.Severity != "error" {
			continue
		}
		key := "media"
		if item.Kind == "cast_failed" {
			key = "assets"
		} else if item.Kind == "segment_failed" && item.Media == "prompt" {
			key = "prompts"
		} else if item.Kind == "episode_error" {
			key = "prompts"
			if episode, found := dramaEpisodeByID(summary.Episodes, item.EpisodeID); found && (episode.Stage == model.DramaEpisodeRender || episode.Stage == model.DramaEpisodeDone) {
				key = "final"
			}
		}
		counts[key]++
	}
	for index := range steps {
		count := counts[steps[index].Key]
		if count == 0 {
			continue
		}
		steps[index].State = "blocked"
		steps[index].Detail = fmt.Sprintf("%d 项待处理", count)
	}
	if len(counts) > 0 || summary.Production.NextAction.Action != DramaNextActionBlocked {
		return
	}
	for index := range steps {
		if steps[index].State == "done" {
			continue
		}
		steps[index].State = "blocked"
		steps[index].Detail = firstNonEmpty(summary.Production.NextAction.Reason, summary.Production.PauseReason)
		return
	}
}

func dramaWorkflowPhase(action string, activeJobs int64) (string, string) {
	switch action {
	case DramaNextActionStart:
		return dramaWorkflowSetup, "准备开始"
	case DramaNextActionComplete:
		return dramaWorkflowFinal, "全部完成"
	case DramaNextActionEditFinal:
		return dramaWorkflowFinal, "待本机合成"
	case DramaNextActionBlocked, DramaNextActionRetryFailed:
		return dramaWorkflowBlocked, "需要处理"
	case DramaNextActionReview:
		return dramaWorkflowReview, "可编辑与继续"
	case DramaNextActionReleaseMedia:
		return dramaWorkflowMedia, "可生成视频"
	case DramaNextActionPrepareAssets:
		return "assets", "准备本集资产"
	case DramaNextActionStoryboards:
		return dramaWorkflowWriting, "可生成分镜与提示词"
	}
	if activeJobs > 0 {
		return dramaWorkflowWriting, "正在执行当前步骤"
	}
	return dramaWorkflowWriting, "等待下一步"
}
