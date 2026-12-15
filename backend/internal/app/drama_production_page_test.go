package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestDramaProductionPageQueueAndRecovery(t *testing.T) {
	const project, first, other = "preview-project", "preview-episode-0", "preview-episode-1"
	s, db, _, provider, _ := newDramaPreviewFixture(t)
	settings := parseDramaSettings(mustDramaProduction(t, s, project).SettingsJSON)
	settings.VideoContinuity = DramaContinuityScene
	if err := db.Model(&model.DramaProduction{}).Where("project_id = ?", project).Update("settings_json", encodeDramaSettings(settings)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("episode_id = ?", first).Updates(map[string]any{
		"video_status": model.DramaMediaFailed, "video_resource_id": "existing", "video_error": "素材访问地址无效",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("episode_id = ?", other).Updates(map[string]any{"prompt_status": model.DramaMediaQueued, "video_prompt": ""}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Task{ID: "task", ProjectID: project, UserID: "1", Status: model.TaskStatusSucceeded, Provider: "platform", Type: "canvas_video", ResultJSON: `{"fundsState":"settled","settledPoints":"1097.0954"}`}).Error; err != nil {
		t.Fatal(err)
	}
	jobs := []model.DramaJob{{
		ID: "original", ProjectID: project, EpisodeID: first, ShotID: "preview-segment-0", Kind: model.DramaJobSegmentVideo,
		Status: model.DramaJobFailed, TaskID: "task", AttemptsJSON: `[{"taskId":"task","status":"succeeded"}]`,
	}}
	for index := 1; index <= 6; index++ {
		id := fmt.Sprintf("part-%d", index)
		if err := db.Create(&model.DramaSegment{ID: id, ProjectID: project, EpisodeID: first, SegmentIndex: index,
			PromptStatus: model.DramaMediaReady, VideoPrompt: "镜头", VideoStatus: model.DramaMediaQueued}).Error; err != nil {
			t.Fatal(err)
		}
		jobs = append(jobs, model.DramaJob{ID: "job-" + id, Kind: model.DramaJobSegmentVideo, ProjectID: project, EpisodeID: first, ShotID: id, RunWhilePaused: true, Status: model.DramaJobQueued})
	}
	for index := range 7 {
		id := "preview-segment-1"
		if index > 0 {
			id = fmt.Sprintf("next-part-%d", index)
			if err := db.Create(&model.DramaSegment{ID: id, ProjectID: project, EpisodeID: other, SegmentIndex: index}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&model.DramaShot{ID: "shot-" + id, ProjectID: project, EpisodeID: other, Position: index, SegmentIndex: index, DurationMs: 4000}).Error; err != nil {
				t.Fatal(err)
			}
		}
		if index < 5 {
			jobs = append(jobs, model.DramaJob{ID: fmt.Sprintf("held-%d", index), Kind: model.DramaJobSegmentPrompt, ProjectID: project, EpisodeID: other, ShotID: id, Status: model.DramaJobQueued})
		}
	}
	// 导入历史记录时保留五条旧任务的原始许可位，正常 CreateDramaJobs 会给新任务授权。
	if err := db.Create(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	summary, err := s.DramaSummary("1", project)
	if err != nil {
		t.Fatal(err)
	}
	action := summary.Episodes[0].NextAction
	if action.Action != DramaNextActionRetryFailed || action.NextSegmentID != "preview-segment-0" || action.NextSegmentIndex == nil || *action.NextSegmentIndex != 0 ||
		action.Reason != "第 1 段视频处理失败，后续 6 段等待尾帧" || summary.Episodes[1].NextAction.Action != DramaNextActionStoryboards {
		t.Fatalf("wrong source or scope: %+v %+v", action, summary.Episodes[1].NextAction)
	}
	if len(summary.Inbox) != 1 || summary.Inbox[0].SegmentID != action.NextSegmentID || !summary.Inbox[0].CanReprocess {
		t.Fatalf("missing recoverable target: %+v", summary.Inbox)
	}
	if counts := summary.JobCounts; counts["queued"] != 11 || counts["held"] != 5 || counts["dependency"] != 6 || summary.Workflow.QueuedJobs != 0 {
		t.Fatalf("misclassified queue: %+v", counts)
	}
	if estimate := summary.Production.RemainingEstimate; estimate == nil || estimate.Videos != 7 || estimate.Prompts != 7 || estimate.InProgress != 6 {
		t.Fatalf("existing output or held prompts mispriced: %+v", estimate)
	}
	p := mustDramaProduction(t, s, project)
	plan, err := prepareDramaReleasedScope(s.repo, p, []string{first}, dramaReleaseOptions{Paused: true})
	if err != nil || len(plan.QueueSegments) != 0 || len(plan.Jobs) != 6 {
		t.Fatalf("new work planned for existing video: %+v %v", plan, err)
	}
	actions, err := s.dramaRetryActions(s.repo, "1", p, "videos")
	if err != nil || len(actions) != 1 || actions[0].Mode != "reprocess_result" || actions[0].TaskID != "task" {
		t.Fatalf("existing paid result not recovered: %+v %v", actions, err)
	}
	orphan := jobs[0]
	orphan.TaskID = ""
	if _, mode, err := s.inspectOriginalDramaRetry(s.repo, "1", &orphan); err == nil || mode == "regenerate" {
		t.Fatal("paid result with lost task identity fell back to a new generation")
	}
	otherDetail, err := s.DramaEpisodeDetail("1", project, other)
	if err != nil || len(otherDetail.Segments) != 7 || otherDetail.Segments[0].PromptStatus != "none" || otherDetail.Segments[0].PromptJob == nil || otherDetail.Segments[0].PromptJob.QueueState != "held" {
		t.Fatalf("held prompt became busy: %+v %v", otherDetail.Segments, err)
	}
	// 测试事务回滚，验证旧排队记录不阻止手工保留提示词，也不触发调度通知。
	prompt, rollback := "手工稿", errors.New("rollback")
	err = s.updateDramaSegmentWithCommit("1", project, other, 0, UpdateDramaSegmentRequest{VideoPromptOverride: &prompt}, nil, func(seg model.DramaSegment, fields map[string]any, guard func(*repository.Repository) error) error {
		return s.repo.Transaction(func(tx *repository.Repository) error {
			if err := tx.SaveDramaSegmentEdits(seg, fields, guard); err != nil {
				return err
			}
			saved, err := tx.DramaSegment(project, seg.ID)
			if err != nil || saved.VideoPromptOverride != prompt || !dramaPromptReady(*saved) {
				t.Fatalf("failed to edit held slot: %+v %v", saved, err)
			}
			return rollback
		})
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		episode, state, wait string
		count                int
	}{{first, "dependency", "等待上一段", 6}, {other, "held", "未获", 5}} {
		page, err := s.DramaJobs("1", project, 30, "", "active", tc.episode)
		if err != nil || len(page.Jobs) != tc.count {
			t.Fatalf("episode jobs: %+v %v", page, err)
		}
		for _, job := range page.Jobs {
			if job.QueueState != tc.state || !job.Unattempted || !strings.Contains(job.Wait, tc.wait) || job.EpisodeID != tc.episode {
				t.Fatalf("job row: %+v", job)
			}
		}
		detail, err := s.DramaJobDetail("1", project, page.Jobs[0].ID)
		if err != nil || detail.Job.Wait != page.Jobs[0].Wait || detail.Job.QueueState != tc.state {
			t.Fatalf("job detail drift: %+v %v", detail.Job, err)
		}
	}
	if provider.otherWrites.Load() != 0 || provider.quotes.Load() != 0 {
		t.Fatal("read path dispatched work")
	}
}

func TestDramaProductionPageEpisodeAssetsAndTextGuards(t *testing.T) {
	const project, episode = "preview-project", "preview-episode-0"
	s, db, _, provider, req := newDramaPreviewFixture(t)
	if err := db.Model(&model.DramaEpisode{}).Where("id = ?", episode).Update("asset_cast_ids_json", `["preview-cast"]`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").Updates(map[string]any{"kind": "prop", "locked": true, "image_status": model.DramaMediaFailed}).Error; err != nil {
		t.Fatal(err)
	}
	for _, job := range []model.DramaJob{
		{ID: "shared", ProjectID: project, Kind: model.DramaJobCastImage, CastID: "preview-cast", Status: model.DramaJobFailed},
		{ID: "sibling", ProjectID: project, EpisodeID: "preview-episode-1", Kind: model.DramaJobCastImage, CastID: "preview-cast", Status: model.DramaJobFailed},
	} {
		if err := s.repo.CreateDramaJobs([]model.DramaJob{job}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.DramaJobs("1", project, 1, "", "all", episode)
	if err != nil || len(page.Jobs) != 1 || page.Jobs[0].ID != "shared" || page.NextCursor != "" {
		t.Fatalf("incorrect scope: %+v %v", page, err)
	}
	if _, err := s.DramaJobs("1", project, 1, "", "all", "foreign"); err == nil {
		t.Fatal("unknown selection fell back to all")
	}
	info, err := s.DramaJobDetail("1", project, "shared")
	if err != nil || info.Target != "道具 · 甲" {
		t.Fatalf("wrong target: %+v %v", info.Target, err)
	}
	summary, err := s.DramaSummary("1", project)
	if err != nil || summary.Episodes[0].NextAction.ReasonCode != "asset_edit_required" || summary.InboxRetryCounts.Images != 0 || summary.Episodes[0].AssetReadiness.Items != nil {
		t.Fatalf("locked asset summary: %+v %v", summary.Episodes, err)
	}
	detail, err := s.DramaEpisodeDetail("1", project, episode)
	if err != nil || len(detail.AssetReadiness.Items) != 1 || detail.AssetReadiness.Items[0].Status != "locked" {
		t.Fatalf("episode checklist: %+v %v", detail.AssetReadiness, err)
	}
	check := func(err error) {
		t.Helper()
		var app *AppError
		if !errors.As(err, &app) || app.Reason != dramaEpisodeAssetsNotReady {
			t.Fatalf("unexpected guard: %v", err)
		}
	}
	for _, operation := range []string{"segment.prompts", "episode.rewrite"} {
		req.Operation, req.Target, req.ExpectedEpisodeRevision = operation, DramaActionTarget{EpisodeID: episode}, &detail.Episode.Revision
		req.Input.OnlySelected = true
		_, err := s.prepareDramaTextAction(t.Context(), dramaCommandScope{Owner: "1", Product: "studio", Workspace: "personal-1"}, project, req)
		check(err)
	}
	p := mustDramaProduction(t, s, project)
	_, err = prepareDramaReleasedScope(s.repo, p, []string{episode}, dramaReleaseOptions{Paused: true})
	check(err)
	check(s.repo.Transaction(func(tx *repository.Repository) error {
		_, err := queueDramaSegmentWorkTransaction(tx, p, &detail.Episode, []int{0}, model.DramaJobSegmentPrompt, nil, false, DramaDispatchSelectedOnly, nil)
		return err
	}))
	check(s.repo.Transaction(func(tx *repository.Repository) error {
		_, err := queueDramaEpisodeRewriteTransaction(tx, &detail.Episode, &dramaRewriteSteps{}, true)
		return err
	}))
	var count int64
	if err := db.Model(&model.DramaJob{}).Count(&count).Error; err != nil || count != 2 || provider.otherWrites.Load() != 0 || provider.quotes.Load() != 0 {
		t.Fatalf("rejection changed jobs or called model: %d %v", count, err)
	}
	// 分镜提及原本未列为必备的配饰，即使其旧图片失败也不能在出片时自动补图。
	if err := db.Model(&model.DramaEpisode{}).Where("id = ?", episode).Update("asset_cast_ids_json", "[]").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaShot{}).Where("episode_id = ?", episode).Update("prop_ids_json", `["preview-cast"]`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").Update("locked", false).Error; err != nil {
		t.Fatal(err)
	}
	plan, err := prepareDramaReleasedScope(s.repo, p, []string{episode}, dramaReleaseOptions{Paused: true, RetryFailed: true})
	if err != nil || len(plan.QueueCastIDs) != 0 || len(plan.Jobs) != 1 || plan.Jobs[0].Kind != model.DramaJobSegmentVideo {
		t.Fatalf("unrequested reference images: %+v %v", plan, err)
	}
}

func TestDramaProductionPagePlanScope(t *testing.T) {
	s, db, _, provider, _ := newDramaPreviewFixture(t)
	const project = "preview-project"
	for _, cast := range []model.DramaCast{
		{ID: "locked", Kind: "prop", Locked: true},
		{ID: "description", Kind: "scene"},
		{ID: "offline", Kind: "scene", Description: "原图失效", ImageResourceID: "offline-resource", ImageStatus: model.DramaMediaReady},
		{ID: "unrelated", Kind: "prop", Description: "无关"},
	} {
		cast.ProjectID, cast.Name = project, cast.ID
		if err := s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.DramaEpisode{}).Where("project_id = ?", project).Update("asset_cast_ids_json", `["preview-cast","locked","description","offline"]`).Error; err != nil {
		t.Fatal(err)
	}
	summary, err := s.DramaSummary("1", project)
	if err != nil {
		t.Fatal(err)
	}
	p := mustDramaProduction(t, s, project)
	req := ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "assets"}, DispatchPolicy: DramaDispatchSelectedOnly}
	for _, episode := range summary.Episodes {
		if a := episode.NextAction; a.Action != DramaNextActionPrepareAssets || a.PrepareCount != 1 || !strings.Contains(a.Reason, "3 项需手动处理") {
			t.Fatalf("partial preparation unavailable: %+v", a)
		}
		req.EpisodeIDs = append(req.EpisodeIDs, episode.ID)
		req.ExpectedEpisodes = append(req.ExpectedEpisodes, DramaEpisodeVersion{ID: episode.ID, Revision: episode.Revision})
	}
	ids, _, err := prepareDramaReleaseTargets(s.repo, p, req)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := prepareDramaReleasedScope(s.repo, p, ids, dramaReleaseOptions{AssetsOnly: true, Paused: true, RetryFailed: true})
	if err != nil || len(plan.Skipped) != 3 || len(plan.QueueCastIDs) != 1 || plan.QueueCastIDs[0] != "preview-cast" || len(plan.Jobs) != 1 || provider.otherWrites.Load() != 0 {
		t.Fatalf("shared, locked, missing description and unrelated asset scope: %+v %v", plan, err)
	}
}

func TestDramaProductionPageSegmentBoundaries(t *testing.T) {
	episode := DramaEpisodeRow{ID: "ep", Number: 1, AssetReadiness: DramaEpisodeAssetReadiness{Ready: true}}
	p := DramaProductionView{Status: model.DramaStatusWaiting, Settings: DramaSettings{VideoContinuity: DramaContinuityScene}}
	state := &repository.DramaVideoWaitState{Segments: []model.DramaSegment{
		{ID: "failed", VideoStatus: model.DramaMediaFailed}, {ID: "second", SegmentIndex: 1}, {ID: "third", SegmentIndex: 2},
	}, Shots: []model.DramaShot{{Scene: "车站"}, {SegmentIndex: 1, Scene: "车站"}, {SegmentIndex: 2, Scene: "操场"}}}
	jobs := []model.DramaJob{}
	for _, id := range []string{"second", "third"} {
		jobs = append(jobs, model.DramaJob{Kind: model.DramaJobSegmentVideo, EpisodeID: "ep", ShotID: id, RunWhilePaused: true, Status: model.DramaJobQueued})
	}
	if a := dramaEpisodeNextAction(p, episode, jobs, state); !strings.Contains(a.Reason, "后续 1 段等待尾帧") {
		t.Fatalf("scene cut ignored: %+v", a)
	}
	p.Settings.VideoContinuity = DramaContinuityParallel
	if a := dramaEpisodeNextAction(p, episode, jobs, state); strings.Contains(a.Reason, "尾帧") {
		t.Fatalf("parallel job counted as dependent: %+v", a)
	}
	state.Segments[0].VideoStatus = ""
	state.Segments[2].PromptStatus = model.DramaPromptConflict
	if a := dramaEpisodeNextAction(p, episode, jobs, state); a.Action != DramaNextActionReview || a.NextSegmentID != "third" {
		t.Fatalf("lost prompt conflict: %+v", a)
	}
	episode.AssetReadiness = DramaEpisodeAssetReadiness{Missing: []DramaEpisodeAssetIssue{{Kind: "preparation"}}}
	if a := dramaEpisodeNextAction(p, episode, jobs, state); a.ReasonCode != "preparation" {
		t.Fatalf("missing plan hidden by video: %+v", a)
	}
}
