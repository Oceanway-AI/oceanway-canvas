package app

import (
	"sync"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestStudioDramaRetryPreviewIgnoresSchedulerTelemetryAndUnrelatedScope(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)
	if err := db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").Update("image_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.DramaCast{ID: "unrelated", ProjectID: "preview-project", Kind: "scene", ImageStatus: model.DramaMediaRunning}).Error; err != nil {
		t.Fatal(err)
	}
	req := mustDramaRetryPreview(t, s, session, "preview-project", RetryFailedDramaCommandRequest{CommandID: "retry-after-tick", ExpectedProductionRevision: input.ExpectedProductionRevision, Scope: "images", DispatchPolicy: DramaDispatchSelectedOnly})
	now := time.Now().Add(time.Minute)
	for _, change := range []struct {
		model  any
		where  string
		id     string
		fields map[string]any
	}{
		{&model.DramaProduction{}, "project_id = ?", "preview-project", map[string]any{"last_tick_at": now, "updated_at": now}},
		{&model.DramaCast{}, "id = ?", "preview-cast", map[string]any{"updated_at": now}},
		{&model.DramaCast{}, "id = ?", "unrelated", map[string]any{"image_status": model.DramaMediaReady, "image_resource_id": "unrelated-result"}},
		{&model.DramaEpisode{}, "id = ?", "preview-episode-1", map[string]any{"stage": model.DramaEpisodeDone}},
		{&model.StudioExecution{}, "task_id = ?", "preview-project", map[string]any{"updated_at": now}},
	} {
		if err := db.Model(change.model).Where(change.where, change.id).Updates(change.fields).Error; err != nil {
			t.Fatal(err)
		}
	}
	receipt, err := s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatalf("scheduler telemetry invalidated unchanged retry: %v", err)
	}
	if got := productionCommandResult(t, receipt); len(got.JobIDs) != 1 {
		t.Fatalf("unexpected retry scope: %+v", got)
	}
}

func TestStudioDramaRetrySnapshotTracksOriginalIdentityAndTerminalState(t *testing.T) {
	for _, change := range []string{"telemetry", "task_status", "request_identity", "funds", "recovery", "saved_response"} {
		t.Run(change, func(t *testing.T) {
			s, db, _, _, _ := newDramaPreviewFixture(t)
			for _, value := range []any{
				&model.Task{ID: "snapshot-task", UserID: "1", ProjectID: "preview-project", Provider: "platform", Type: "canvas_video", Status: model.TaskStatusRunning, PlatformGenerationRequest: "original", ResultJSON: `{"executionState":"accepted","fundsState":"reserved"}`},
				&model.StudioExecution{TaskID: "snapshot-task", UserID: "1", State: "submitted"},
				&model.DramaJob{ID: "snapshot-job", ProjectID: "preview-project", EpisodeID: "preview-episode-0", ShotID: "preview-segment-0", Kind: model.DramaJobSegmentVideo, Status: model.DramaJobFailed, TaskID: "snapshot-task", PayloadJSON: `{"revision":7}`},
			} {
				if err := db.Create(value).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Update("video_status", model.DramaMediaFailed).Error; err != nil {
				t.Fatal(err)
			}
			before, err := s.dramaRetrySnapshotHash(s.repo, "1", "preview-project", "videos")
			if err != nil {
				t.Fatal(err)
			}
			fields := map[string]any{}
			switch change {
			case "telemetry":
				fields = map[string]any{"updated_at": time.Now().Add(time.Minute), "next_poll_at": time.Now().Add(time.Minute), "progress": 70, "stage": "polling", "lease_owner": "next-worker"}
			case "task_status":
				fields["status"] = model.TaskStatusFailed
			case "request_identity":
				fields["platform_generation_request"] = "different-original"
			case "funds":
				fields["result_json"] = `{"executionState":"accepted","fundsState":"released"}`
			case "recovery":
				fields["execution_diagnostic_json"] = `{"submissionOutcome":"unknown","retryClass":"recover_original","recoveryAction":"query_original","recoveryAvailability":"available"}`
			case "saved_response":
				if err := db.Model(&model.StudioExecution{}).Where("task_id = ?", "snapshot-task").Update("response_encrypted", "saved-response").Error; err != nil {
					t.Fatal(err)
				}
			}
			if len(fields) > 0 {
				if err := db.Model(&model.Task{}).Where("id = ?", "snapshot-task").Updates(fields).Error; err != nil {
					t.Fatal(err)
				}
			}
			after, err := s.dramaRetrySnapshotHash(s.repo, "1", "preview-project", "videos")
			if err != nil {
				t.Fatal(err)
			}
			if (before == after) != (change == "telemetry") {
				t.Fatalf("snapshot equality=%v for %s", before == after, change)
			}
		})
	}
}

func TestStudioDramaRetryPreviewReadOnlyClassifiesOriginals(t *testing.T) {
	s, db, session, provider, input := newDramaProductionCommandFixture(t)
	for _, value := range []any{
		&model.Task{ID: "result-task", UserID: "1", ProjectID: "preview-project", Provider: "platform", Type: "canvas_video", Status: model.TaskStatusSucceeded},
		&model.Task{ID: "unknown-task", UserID: "1", ProjectID: "preview-project", Provider: "platform", Type: "canvas_text", Status: model.TaskStatusFailed},
		&model.StudioExecution{TaskID: "unknown-task", UserID: "1", State: "submitted"},
		&model.DramaJob{ID: "result-job", ProjectID: "preview-project", EpisodeID: "preview-episode-0", ShotID: "preview-segment-0", Kind: model.DramaJobSegmentVideo, Status: model.DramaJobFailed, TaskID: "result-task", PayloadJSON: `{"revision":7}`},
		&model.DramaJob{ID: "unknown-job", ProjectID: "preview-project", EpisodeID: "preview-episode-1", ShotID: "preview-segment-1", Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobFailed, TaskID: "unknown-task", PayloadJSON: `{"revision":7}`},
		&model.DramaJob{ID: "image-job", ProjectID: "preview-project", CastID: "preview-cast", Kind: model.DramaJobCastImage, Status: model.DramaJobFailed},
	} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Update("video_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-1").Update("prompt_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").Update("image_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	req := RetryFailedDramaCommandRequest{CommandID: "all-retry", ExpectedProductionRevision: input.ExpectedProductionRevision, Scope: "all", DispatchPolicy: DramaDispatchSelectedOnly}
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", retryCommandPreviewRequest(req))
	if err != nil || !preview.Allowed || preview.Pricing.State != "partial" || preview.Pricing.QuotedPoints != nil || preview.CanAdmitAllAtOnce {
		t.Fatalf("mixed retry quote=%+v %v", preview, err)
	}
	actions := preview.Scope["actions"].([]dramaRetryAction)
	want := map[string]string{"image-job": "regenerate", "result-job": "reprocess_result", "unknown-job": "recover_original"}
	if len(actions) != 3 {
		t.Fatalf("actions=%+v", actions)
	}
	for _, action := range actions {
		if want[action.JobID] != action.Mode {
			t.Fatalf("wrong classification=%+v", action)
		}
	}
	jobs, _ := s.repo.DramaJobsByStatus("preview-project", model.DramaJobFailed)
	var commands int64
	db.Model(&model.DramaCommand{}).Count(&commands)
	if len(jobs) != 3 || commands != 0 || provider.quotes.Load() != 1 || provider.otherWrites.Load() != 0 {
		t.Fatal("preview mutated or submitted work")
	}
}

func TestStudioDramaRetryPreviewPriceAndLateInputChangesRejectDurably(t *testing.T) {
	for _, change := range []string{"price", "input", "missing"} {
		t.Run(change, func(t *testing.T) {
			s, db, session, provider, input := newDramaProductionCommandFixture(t)
			if err := db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").Update("image_status", model.DramaMediaFailed).Error; err != nil {
				t.Fatal(err)
			}
			req := RetryFailedDramaCommandRequest{CommandID: "retry-" + change, ExpectedProductionRevision: input.ExpectedProductionRevision, Scope: "images", DispatchPolicy: DramaDispatchSelectedOnly}
			preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", retryCommandPreviewRequest(req))
			if err != nil {
				t.Fatal(err)
			}
			if preview.Pricing.QuotedPoints == nil || *preview.Pricing.QuotedPoints != "400" || !preview.CanAdmitAllAtOnce {
				t.Fatalf("exact image quote=%+v", preview)
			}
			req.PreviewID = preview.PreviewID
			switch change {
			case "price":
				provider.changed.Store(true)
			case "missing":
				req.PreviewID = ""
			case "input":
				var once sync.Once
				name := "retry-preview-late-input"
				if err := db.Callback().Create().Before("gorm:create").Register(name, func(tx *gorm.DB) {
					if tx.Statement.Table == "drama_commands" {
						once.Do(func() {
							tx.AddError(db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").Update("appearance", "changed after quote").Error)
						})
					}
				}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = db.Callback().Create().Remove(name) })
			}
			_, err = s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req)
			assertDramaCommandReason(t, err, "drama_preview_stale")
			row, err := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, "preview-project")
			if err != nil || row.State != model.DramaCommandRejected {
				t.Fatalf("rejection=%+v %v", row, err)
			}
			jobs, _ := s.repo.DramaJobsByStatus("preview-project", model.DramaJobQueued)
			if len(jobs) != 0 {
				t.Fatal("stale preview queued new work")
			}
		})
	}
}

func TestStudioDramaRetryPreviewOriginalResultAtZeroBudgetNeverRegenerates(t *testing.T) {
	s, db, _, _, input := newDramaProductionCommandFixture(t)
	providerService, _, session, provider := newDramaCommandTestService(t)
	s.studioPlatform = providerService.studioPlatform
	provider.budget.Store(platformclient.RunBudgetBalance{ID: "pool-original", ObjectID: "preview-project", StartCommandID: "start-original", MaxPoints: "1000", RemainingPoints: "0", SpentPoints: "1000", HeldPoints: "0"})
	for _, value := range []any{
		&model.Task{ID: "saved-upstream", UserID: "1", ProjectID: "preview-project", Provider: "platform", Type: "canvas_video", Status: model.TaskStatusFailed, PlatformGenerationRequest: "original-success", ResultJSON: `{"executionState":"succeeded","fundsState":"settled"}`},
		&model.DramaJob{ID: "saved-job", ProjectID: "preview-project", EpisodeID: "preview-episode-0", ShotID: "preview-segment-0", Kind: model.DramaJobSegmentVideo, Status: model.DramaJobFailed, TaskID: "saved-upstream", PayloadJSON: `{"revision":7}`},
	} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.DramaProduction{}).Where("project_id = ?", "preview-project").Update("pause_reason", "run_budget_exhausted").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Update("video_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	req := RetryFailedDramaCommandRequest{CommandID: "recover-result-zero", ExpectedProductionRevision: input.ExpectedProductionRevision, Scope: "all", DispatchPolicy: DramaDispatchSelectedOnly}
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", retryCommandPreviewRequest(req))
	if err != nil || !preview.Allowed || preview.Pricing.State != "not_applicable" || preview.Pricing.QuotedPoints != nil || preview.Effects["submitsNewModels"] != false || preview.Effects["resumesProject"] != false {
		t.Fatalf("free result preview=%+v %v", preview, err)
	}
	req.PreviewID = preview.PreviewID
	_, err = s.RetryFailedStudioDramaCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	job, _ := s.repo.DramaJob("preview-project", "saved-job")
	task, _ := s.repo.Task("saved-upstream")
	p := mustDramaProduction(t, s, "preview-project")
	if job.Status != model.DramaJobRunning || job.TaskID != "saved-upstream" || task.Status != model.TaskStatusRunning || task.PlatformGenerationRequest != "original-success" || p.Status != model.DramaStatusWaiting || p.PauseReason != "run_budget_exhausted" {
		t.Fatalf("reprocess changed identity/state: %+v %+v", job, p)
	}
	if provider.mediaPosts.Load() != 0 || provider.textPosts.Load() != 0 || provider.issues.Load() != 0 || provider.unexpected.Load() != 0 {
		t.Fatal("result-only retry submitted new generation")
	}
}
