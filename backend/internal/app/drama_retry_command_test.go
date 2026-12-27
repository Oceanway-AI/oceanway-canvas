package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func mustDramaRetryPreview(t *testing.T, s *Service, session platformclient.SessionContext, projectID string, req RetryFailedDramaCommandRequest) RetryFailedDramaCommandRequest {
	t.Helper()
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", projectID, retryCommandPreviewRequest(req))
	if err != nil || !preview.Allowed || preview.PreviewID == "" {
		t.Fatalf("retry preview=%+v %v", preview, err)
	}
	req.PreviewID = preview.PreviewID
	return req
}

func TestStudioDramaRetryTerminalMediaRequiresReleasedFundsAndNoRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, execution, funds, action, availability, outcome, want string
		projection                                                  bool
		status                                                      model.TaskStatus
	}{
		{"legacy_terminal", "failed", "released", "none", "unavailable", "submitted", "regenerate", false, model.TaskStatusFailed},
		{"held", "failed", "reserved", "none", "unavailable", "submitted", "recover_original", false, model.TaskStatusFailed},
		{"unknown_funds", "failed", "", "none", "unavailable", "submitted", "recover_original", false, model.TaskStatusFailed},
		{"can_recover", "failed", "released", "query_original", "available", "submitted", "recover_original", false, model.TaskStatusFailed},
		{"missing_capability", "failed", "released", "", "", "submitted", "recover_original", false, model.TaskStatusFailed},
		{"unknown_outcome", "failed", "released", "none", "unavailable", "unknown", "recover_original", false, model.TaskStatusFailed},
		{"projection_pending", "failed", "released", "none", "unavailable", "submitted", "recover_original", true, model.TaskStatusFailed},
		{"still_running", "failed", "released", "none", "unavailable", "submitted", "recover_original", false, model.TaskStatusRunning},
		{"saved_result", "succeeded", "settled", "none", "unavailable", "submitted", "reprocess_result", false, model.TaskStatusFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db, _, _, _ := newDramaPreviewFixture(t)
			diagnostic, _ := json.Marshal(model.TaskExecutionDiagnostic{RetryClass: "recover_original", SubmissionOutcome: tc.outcome, RecoveryAction: tc.action, RecoveryAvailability: tc.availability, Phase: "generation"})
			result, _ := json.Marshal(map[string]string{"executionState": tc.execution, "fundsState": tc.funds})
			task := model.Task{ID: "terminal-media", UserID: "1", ProjectID: "preview-project", Provider: "platform", Type: "canvas_image", Status: tc.status, PlatformGenerationRequest: "original-request", PlatformProjectionPending: tc.projection, ResultJSON: string(result), ExecutionDiagnosticJSON: string(diagnostic)}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			_, mode, err := s.inspectOriginalDramaRetry(s.repo, "1", &model.DramaJob{ProjectID: "preview-project", TaskID: task.ID, Kind: model.DramaJobCastImage})
			if err != nil || mode != tc.want {
				t.Fatalf("mode=%q want=%q err=%v", mode, tc.want, err)
			}
		})
	}
}

func TestStudioDramaRetrySelectedFailurePreservesOtherScopeAndReplays(t *testing.T) {
	for _, scope := range []string{"images", "videos", "all"} {
		t.Run(scope, func(t *testing.T) {
			s, db, session, provider, input := newDramaProductionCommandFixture(t)
			before := mustDramaProduction(t, s, "preview-project")
			if err := db.Model(&model.DramaEpisode{}).Where("id = ?", "preview-episode-1").Update("error", "unrelated input conflict").Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&model.DramaJob{ID: "unrelated-queue", ProjectID: "preview-project", Kind: model.DramaJobBible, Status: model.DramaJobQueued}).Error; err != nil {
				t.Fatal(err)
			}
			if err := s.repo.UpdateDramaCastFields("preview-cast", map[string]any{"image_status": model.DramaMediaFailed, "image_resource_id": "old-image"}); err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Updates(map[string]any{"video_status": model.DramaMediaFailed, "video_resource_id": "old-video"}).Error; err != nil {
				t.Fatal(err)
			}
			req := RetryFailedDramaCommandRequest{CommandID: "retry-" + scope, ExpectedProductionRevision: input.ExpectedProductionRevision, Scope: scope, DispatchPolicy: DramaDispatchSelectedOnly}
			req = mustDramaRetryPreview(t, s, session, "preview-project", req)
			receipt, err := s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req)
			if err != nil {
				t.Fatal(err)
			}
			result := productionCommandResult(t, receipt)
			want := 1
			if scope == "all" {
				want = 2
			}
			if result.ResumesProject || result.NoOp || len(result.JobIDs) != want || result.Status != model.DramaStatusWaiting {
				t.Fatalf("retry scope=%+v", result)
			}
			job, _ := s.repo.DramaJob("preview-project", result.JobIDs[0])
			if !job.RunWhilePaused {
				t.Fatal("paused retry has no durable permit")
			}
			var payload dramaRevisionPayload
			if json.Unmarshal([]byte(job.PayloadJSON), &payload) != nil || payload.PreviewBinding == nil || payload.PreviewBinding.QuotedPoints != "400" {
				t.Fatal("retry job lost exact preview binding")
			}
			cast, _ := s.repo.DramaCast("preview-project", "preview-cast")
			if job.Kind == model.DramaJobCastImage && payload.Revision != cast.Revision {
				t.Fatalf("quoted image revision %d != %d", payload.Revision, cast.Revision)
			}
			segment, _ := s.repo.DramaSegment("preview-project", "preview-segment-0")
			if cast.ImageResourceID != "old-image" || segment.VideoResourceID != "old-video" || scope == "images" && segment.VideoStatus != model.DramaMediaFailed || scope == "videos" && cast.ImageStatus != model.DramaMediaFailed {
				t.Fatal("retry lost old result or changed other scope")
			}
			replay, err := s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req)
			if err != nil || !replay.Replayed {
				t.Fatalf("retry replay=%+v %v", replay, err)
			}
			if provider.quotes.Load() != int64(2*want) {
				t.Fatal("command replay requoted instead of returning the original receipt")
			}
			jobs, _ := s.repo.DramaJobsByStatus("preview-project", model.DramaJobQueued)
			if len(jobs) != want+1 {
				t.Fatal("retry replay duplicated execution")
			}
			unrelated, _ := s.repo.DramaJob("preview-project", "unrelated-queue")
			after := mustDramaProduction(t, s, "preview-project")
			if unrelated.RunWhilePaused || unrelated.TaskID != "" || before.SettingsJSON != after.SettingsJSON || before.Status != after.Status {
				t.Fatal("retry revived unrelated work or changed mode")
			}
			otherEpisode, _ := s.repo.DramaEpisode("preview-project", "preview-episode-1")
			if otherEpisode.Error != "unrelated input conflict" {
				t.Fatal("retry cleared unrelated episode error")
			}
		})
	}
}

func TestStudioDramaRetryRestoresSuccessfulOriginalTaskWithoutNewJob(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Update("video_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{
		&model.Task{ID: "paid-original", UserID: "1", ProjectID: "preview-project", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusSucceeded, ResultJSON: `{"video":{"resourceId":"old-video"}}`},
		&model.DramaJob{ID: "result-original", ProjectID: "preview-project", EpisodeID: "preview-episode-0", ShotID: "preview-segment-0", Kind: model.DramaJobSegmentVideo, TaskID: "paid-original", Status: model.DramaJobFailed, PayloadJSON: `{"revision":7}`, Error: "writeback failed"},
	} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	req := RetryFailedDramaCommandRequest{CommandID: "retry-paid-result", ExpectedProductionRevision: input.ExpectedProductionRevision, Scope: "videos", DispatchPolicy: DramaDispatchSelectedOnly}
	req = mustDramaRetryPreview(t, s, session, "preview-project", req)
	receipt, err := s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	result := productionCommandResult(t, receipt)
	if len(result.JobIDs) != 1 || result.JobIDs[0] != "result-original" {
		t.Fatalf("original result job replaced=%+v", result)
	}
	job, _ := s.repo.DramaJob("preview-project", "result-original")
	if job.Status != model.DramaJobRunning || job.TaskID != "paid-original" {
		t.Fatalf("original task not restored=%+v", job)
	}
}

func TestStudioDramaRetryUnknownMediaOnlyReadsOriginalRequest(t *testing.T) {
	s, db, _, _, input := newDramaProductionCommandFixture(t)
	providerService, _, session, provider := newDramaCommandTestService(t)
	s.studioPlatform = providerService.studioPlatform
	provider.mediaKind.Store("video")
	provider.mediaCommand.Store(platformclient.MediaCommand{RequestID: "original-request", ProductTaskID: "preview-project"})
	provider.budget.Store(platformclient.RunBudgetBalance{ID: "pool-original", ObjectID: "preview-project", StartCommandID: "start-original", MaxPoints: "1000", RemainingPoints: "600", SpentPoints: "300", HeldPoints: "100"})
	for _, value := range []any{
		&model.Task{ID: "unknown-original", UserID: "1", ProjectID: "preview-project", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusFailed, PlatformGenerationRequest: "original-request", ResultJSON: `{"executionState":"accepted","fundsState":"reserved"}`},
		&model.DramaJob{ID: "unknown-job", ProjectID: "preview-project", EpisodeID: "preview-episode-0", ShotID: "preview-segment-0", Kind: model.DramaJobSegmentVideo, TaskID: "unknown-original", Status: model.DramaJobFailed, PayloadJSON: `{"revision":7}`},
	} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Update("video_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	req := RetryFailedDramaCommandRequest{CommandID: "recover-unknown", ExpectedProductionRevision: input.ExpectedProductionRevision, Scope: "videos", DispatchPolicy: DramaDispatchSelectedOnly}
	req = mustDramaRetryPreview(t, s, session, "preview-project", req)
	if _, err := s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req); err != nil {
		t.Fatal(err)
	}
	if err := s.tickDrama(mustDramaProduction(t, s, "preview-project")); err != nil {
		t.Fatal(err)
	}
	job, _ := s.repo.DramaJob("preview-project", "unknown-job")
	if job.TaskID != "unknown-original" || provider.mediaPosts.Load() != 0 || provider.mediaReads.Load() != 1 || provider.issues.Load() != 0 {
		t.Fatalf("unknown retried generation job=%+v posts=%d reads=%d grants=%d", job, provider.mediaPosts.Load(), provider.mediaReads.Load(), provider.issues.Load())
	}
	if _, err := s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req); err != nil {
		t.Fatal(err)
	}
	if provider.mediaPosts.Load() != 0 {
		t.Fatal("replay resubmitted original unknown task")
	}
}

func TestStudioDramaRetryOldFailureLockedCastAndCompletedNoOp(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)
	if err := db.Model(&model.DramaProduction{}).Where("project_id = ?", "preview-project").Update("status", model.DramaStatusCompleted).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").Updates(map[string]any{"image_status": model.DramaMediaFailed, "locked": true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.DramaJob{ID: "historical-failure", ProjectID: "preview-project", EpisodeID: "preview-episode-0", ShotID: "preview-segment-0", Kind: model.DramaJobSegmentVideo, Status: model.DramaJobFailed, TaskID: "missing-obsolete"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.StudioExecution{}).Where("task_id = ?", "preview-project").Update("released", true).Error; err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"images", "videos", "all"} {
		policy := DramaDispatchSelectedOnly
		if scope == "all" {
			policy = DramaDispatchSelectedOnly
		}
		req := mustDramaRetryPreview(t, s, session, "preview-project", RetryFailedDramaCommandRequest{CommandID: "noop-" + scope, ExpectedProductionRevision: input.ExpectedProductionRevision, Scope: scope, DispatchPolicy: policy})
		receipt, err := s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req)
		if err != nil || !productionCommandResult(t, receipt).NoOp || mustDramaProduction(t, s, "preview-project").Status != model.DramaStatusCompleted {
			t.Fatalf("old failure/locked noop=%+v %v", receipt, err)
		}
	}
}

func TestStudioDramaRetryUnknownTextUsesFrozenRecovery(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	f.provider.textUnknown.Store(true)
	job := model.DramaJob{ID: "unknown-text-job", ProjectID: f.project, EpisodeID: f.episode, ShotID: f.segment.ID, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobQueued, RunWhilePaused: true, PayloadJSON: encodeDramaRevision(f.segment.Revision)}
	if err := f.db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	req, err := dramaTaskRequest(f.project, DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "candidate-text"}, "text", "text", "合成文字", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	task, err := f.run(t).submitStudioDramaJob(&job, req)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	diagnostic, _ := json.Marshal(model.TaskExecutionDiagnostic{Code: "timeout", Phase: "recovery", SubmissionOutcome: "unknown", RetryClass: "recover_original"})
	if err := f.db.Model(&model.Task{}).Where("id = ?", task.ID).Updates(map[string]any{"status": model.TaskStatusFailed, "execution_diagnostic_json": string(diagnostic), "next_poll_at": time.Now().Add(-time.Second)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaJob{}).Where("id = ?", job.ID).Update("status", model.DramaJobFailed).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).Update("prompt_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	p := mustDramaProduction(t, f.s, f.project)
	retry := mustDramaRetryPreview(t, f.s, f.session, f.project, RetryFailedDramaCommandRequest{CommandID: "recover-text-original", ExpectedProductionRevision: &p.Revision, Scope: "all", DispatchPolicy: DramaDispatchSelectedOnly})
	_, err = f.s.RetryFailedStudioDramaCommand(t.Context(), f.session, "1", f.project, retry)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	final, _ := f.s.repo.Task(task.ID)
	if final.Status != model.TaskStatusSucceeded || f.provider.textPosts.Load() != 1 || f.provider.textReads.Load() != 1 {
		t.Fatalf("text recovery duplicated: task=%+v post=%d read=%d", final, f.provider.textPosts.Load(), f.provider.textReads.Load())
	}
}

func TestStudioDramaRetryRejectsForeignOriginalTask(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Update("video_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{
		&model.Task{ID: "foreign-original", UserID: "2", ProjectID: "preview-project", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusSucceeded},
		&model.DramaJob{ID: "foreign-job", ProjectID: "preview-project", EpisodeID: "preview-episode-0", ShotID: "preview-segment-0", Kind: model.DramaJobSegmentVideo, TaskID: "foreign-original", Status: model.DramaJobFailed, PayloadJSON: `{"revision":7}`},
	} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	req := RetryFailedDramaCommandRequest{CommandID: "reject-foreign-original", ExpectedProductionRevision: input.ExpectedProductionRevision, Scope: "videos", DispatchPolicy: DramaDispatchSelectedOnly}
	_, err := s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req)
	assertSkillRuntimeStatus(t, err, 403)
	job, _ := s.repo.DramaJob("preview-project", "foreign-job")
	if job.Status != model.DramaJobFailed || job.TaskID != "foreign-original" {
		t.Fatal("foreign result was adopted")
	}
	row, err := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, "preview-project")
	if err != nil || row.State != model.DramaCommandRejected {
		t.Fatalf("foreign rejection=%+v %v", row, err)
	}
}
