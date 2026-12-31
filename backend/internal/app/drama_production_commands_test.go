package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/testdb"
)

func newDramaProductionCommandFixture(t *testing.T) (*Service, *gorm.DB, platformclient.SessionContext, *dramaPreviewProvider, DramaActionPreviewRequest) {
	t.Helper()
	return newDramaProductionCommandFixtureForProduct(t, model.ProjectHomeStudio)
}

func newDramaProductionCommandFixtureForProduct(t *testing.T, product string) (*Service, *gorm.DB, platformclient.SessionContext, *dramaPreviewProvider, DramaActionPreviewRequest) {
	t.Helper()
	s, db, session, provider, req := newDramaPreviewFixtureForProduct(t, product)
	testdb.UseRedis(t)
	var err error
	s.coordinator, err = platform.NewCoordinator()
	if err != nil {
		t.Fatal(err)
	}
	s.activeCancels = map[string]context.CancelFunc{}
	return s, db, session, provider, req
}

func productionCommandResult(t *testing.T, receipt DramaCommandReceipt) dramaProductionCommandResult {
	t.Helper()
	raw, err := json.Marshal(receipt.Result)
	if err != nil {
		t.Fatal(err)
	}
	var result dramaProductionCommandResult
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func prepareReleaseCommandPreview(t *testing.T, s *Service, session platformclient.SessionContext, req *ReleaseDramaMediaCommandRequest) {
	t.Helper()
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", releaseCommandPreviewRequest(*req))
	if err != nil || !preview.Allowed || preview.PreviewID == "" {
		t.Fatalf("release preview=%+v %v cause=%v", preview, err, errors.Unwrap(err))
	}
	req.PreviewID = preview.PreviewID
}

func TestStudioDramaReleaseSelectedScopeAndReplay(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)

	if err := s.repo.CreateDramaCasts([]model.DramaCast{{ID: "base", ProjectID: "preview-project", Kind: "character", Name: "甲", Appearance: "黑发", ImageStatus: model.DramaMediaDraft}, {ID: "look", ParentID: "base", ProjectID: "preview-project", Kind: "character", Name: "甲", Appearance: "蓝衣", ImageStatus: model.DramaMediaDraft}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaShot{}).Where("id = ?", "preview-shot-0").Update("look_cast_ids_json", `["look"]`).Error; err != nil {
		t.Fatal(err)
	}
	req := ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "assets", EpisodeIDs: []string{"preview-episode-0"}}, CommandID: "selected-release", ExpectedProductionRevision: input.ExpectedProductionRevision, ExpectedEpisodes: []DramaEpisodeVersion{{ID: "preview-episode-0", Revision: 5}}, DispatchPolicy: DramaDispatchSelectedOnly}
	prepareReleaseCommandPreview(t, s, session, &req)
	receipt, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	result := productionCommandResult(t, receipt)
	if result.ResumesProject || result.NoOp || result.Status != model.DramaStatusWaiting || len(result.JobIDs) != 2 {
		t.Fatalf("scope receipt = %+v", result)
	}
	queued, err := s.repo.DramaJobsByStatus("preview-project", model.DramaJobQueued)
	if err != nil || len(queued) != 2 {
		t.Fatalf("selected queue=%+v %v", queued, err)
	}
	for _, job := range queued {
		if !job.RunWhilePaused || job.EpisodeID == "preview-episode-1" || job.CastID == "preview-cast" {
			t.Fatalf("scope leaked: %+v", job)
		}
	}
	other, _ := s.repo.DramaEpisode("preview-project", "preview-episode-1")
	if other.MediaReleased || other.Revision != 5 || mustDramaProduction(t, s, "preview-project").AssetsReleased {
		t.Fatal("selected release changed unselected scope")
	}
	// Simulate reopening the process: only the persisted command is used.
	s = &Service{repo: s.repo, dataDir: s.dataDir, coordinator: s.coordinator, studioPlatform: s.studioPlatform, disablePiRuntime: true, activeCancels: map[string]context.CancelFunc{}}
	replayed, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil || !replayed.Replayed {
		t.Fatalf("replay=%+v %v", replayed, err)
	}
	after, _ := s.repo.DramaJobsByStatus("preview-project", model.DramaJobQueued)
	if len(after) != 2 {
		t.Fatal("replay duplicated jobs")
	}
	project, p, _ := s.dramaForUser("1", "preview-project")
	run := &dramaRun{s: s, project: project, production: p, settings: parseDramaSettings(p.SettingsJSON)}
	for _, job := range after {
		if job.CastID == "look" {
			_, skip, err := run.submitCastImage(&job)
			if skip || err != errDramaVideoWaiting {
				t.Fatalf("dependent look must remain queued: skip=%v err=%v", skip, err)
			}
		}
	}
}

func TestStudioDramaReleaseWorkerReplayOneLogicalVideo(t *testing.T) {
	s, _, _, _, input := newDramaProductionCommandFixtureForProduct(t, model.ProjectHomeDrama)
	providerService, _, session, provider := newDramaCommandTestServiceForProduct(t, model.ProjectHomeDrama)
	s.studioPlatform = providerService.studioPlatform
	provider.mediaKind.Store("video")
	provider.budget.Store(platformclient.RunBudgetBalance{ID: "pool-original", ObjectID: "preview-project", StartCommandID: "start-original", MaxPoints: "1000", RemainingPoints: "1000", HeldPoints: "0", SpentPoints: "0"})
	req := ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "episodes", EpisodeIDs: []string{"preview-episode-0"}}, CommandID: "worker-release", ExpectedProductionRevision: input.ExpectedProductionRevision, ExpectedEpisodes: []DramaEpisodeVersion{{ID: "preview-episode-0", Revision: 5}}}
	prepareReleaseCommandPreview(t, s, session, &req)
	if _, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if err := s.tickDrama(mustDramaProduction(t, s, "preview-project")); err != nil {
			t.Fatal(err)
		}
	}
	if provider.mediaPosts.Load() != 1 || provider.issues.Load() != 0 || provider.releases.Load() != 0 {
		jobs, _ := s.repo.DramaJobsByStatus("preview-project", model.DramaJobQueued, model.DramaJobRunning, model.DramaJobFailed)
		t.Fatalf("native worker submissions=%d new grants=%d root releases=%d jobs=%+v", provider.mediaPosts.Load(), provider.issues.Load(), provider.releases.Load(), jobs)
	}
	if _, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.tickDrama(mustDramaProduction(t, s, "preview-project")); err != nil {
			t.Fatal(err)
		}
	}
	if provider.mediaPosts.Load() != 1 || mustDramaProduction(t, s, "preview-project").Status != model.DramaStatusWaiting {
		t.Fatal("replay generated again or resumed global production")
	}
}

func TestStudioDramaReleaseNoLegacyReviewGateAndAssetsOnly(t *testing.T) {
	for _, review := range []string{DramaReviewAuto, DramaReviewEvery, DramaReviewSample} {
		t.Run(review, func(t *testing.T) {
			s, db, session, _, input := newDramaProductionCommandFixture(t)
			p := mustDramaProduction(t, s, "preview-project")
			settings := parseDramaSettings(p.SettingsJSON)
			settings.ReviewMode = review
			if err := db.Model(&model.DramaProduction{}).Where("project_id = ?", p.ProjectID).Update("settings_json", encodeDramaSettings(settings)).Error; err != nil {
				t.Fatal(err)
			}
			req := ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "episodes", EpisodeIDs: []string{"preview-episode-1"}}, CommandID: "release-gate", ExpectedProductionRevision: input.ExpectedProductionRevision, ExpectedEpisodes: []DramaEpisodeVersion{{ID: "preview-episode-1", Revision: 5}}}
			prepareReleaseCommandPreview(t, s, session, &req)
			receipt, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", p.ProjectID, req)
			if err != nil {
				t.Fatal(err)
			}
			result := productionCommandResult(t, receipt)
			if len(result.JobIDs) != 1 || result.ResumesProject {
				t.Fatalf("legacy review gate retained: %+v", result)
			}
			p = mustDramaProduction(t, s, p.ProjectID)
			req = ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "assets"}, CommandID: "assets-only", ExpectedProductionRevision: &p.Revision}
			prepareReleaseCommandPreview(t, s, session, &req)
			receipt, err = s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", p.ProjectID, req)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range productionCommandResult(t, receipt).JobIDs {
				job, _ := s.repo.DramaJob(p.ProjectID, id)
				if job.Kind != model.DramaJobCastImage || !job.RunWhilePaused {
					t.Fatalf("assets scope leaked %+v", job)
				}
			}
		})
	}
}

func TestStudioDramaModePreservesAcceptedWork(t *testing.T) {
	s, db, session, provider, input := newDramaProductionCommandFixture(t)
	for _, status := range []string{model.DramaJobQueued, model.DramaJobRunning} {
		if err := s.repo.CreateDramaJobs([]model.DramaJob{{ID: status, ProjectID: "preview-project", Kind: model.DramaJobSegmentPrompt, Status: status, TaskID: "original-" + status}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&model.DramaJob{ID: "old-unselected", ProjectID: "preview-project", EpisodeID: "preview-episode-0", Kind: model.DramaJobScript, Status: model.DramaJobQueued}).Error; err != nil {
		t.Fatal(err)
	}
	step := SetDramaModeCommandRequest{CommandID: "step", ExpectedProductionRevision: input.ExpectedProductionRevision, Mode: DramaMediaManual}
	if _, err := s.SetStudioDramaModeCommand(t.Context(), session, "1", "preview-project", step); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{model.DramaJobQueued, model.DramaJobRunning} {
		job, err := s.repo.DramaJob("preview-project", status)
		if err != nil || !job.RunWhilePaused || job.TaskID != "original-"+status {
			t.Fatalf("accepted job lost: %+v %v", job, err)
		}
	}
	p := mustDramaProduction(t, s, "preview-project")
	auto := SetDramaModeCommandRequest{CommandID: "auto", ExpectedProductionRevision: &p.Revision, Mode: DramaMediaAuto, EpisodeIDs: []string{"preview-episode-1"}, ExpectedEpisodes: []DramaEpisodeVersion{{ID: "preview-episode-1", Revision: 5}}}
	if _, err := s.SetStudioDramaModeCommand(t.Context(), session, "1", p.ProjectID, auto); err != nil {
		t.Fatal(err)
	}
	p = mustDramaProduction(t, s, p.ProjectID)
	settings := parseDramaSettings(p.SettingsJSON)
	if !settings.automatesEpisode("preview-episode-1") || settings.automatesEpisode("preview-episode-0") || settings.automatesEpisode("new-episode") {
		t.Fatal("automatic scope expanded")
	}
	for _, id := range []string{model.DramaJobQueued, model.DramaJobRunning, "old-unselected"} {
		allowed, err := s.repo.RunningDramaForDispatch(p.ProjectID, id)
		if err != nil || allowed != (id != "old-unselected") {
			t.Fatalf("mode changed admitted scope for %s: %v %v", id, allowed, err)
		}
	}
	if err := db.Model(&model.StudioExecution{}).Where("task_id = ?", p.ProjectID).Update("released", true).Error; err != nil {
		t.Fatal(err)
	}
	step.CommandID, step.ExpectedProductionRevision = "step-after-budget-ended", &p.Revision
	if _, err := s.SetStudioDramaModeCommand(t.Context(), session, "1", p.ProjectID, step); err != nil {
		t.Fatal("manual requires no new budget", err)
	}
	p = mustDramaProduction(t, s, p.ProjectID)
	auto.CommandID, auto.ExpectedProductionRevision = "auto-after-budget-ended", &p.Revision
	if _, err := s.SetStudioDramaModeCommand(t.Context(), session, "1", p.ProjectID, auto); err == nil {
		t.Fatal("ended authority restarted work")
	}
	if provider.otherWrites.Load() != 0 {
		t.Fatal("mode commands submitted a model")
	}
}

func TestStudioDramaApproveReviewRoutesAndRejectedRecovery(t *testing.T) {
	for _, review := range []string{DramaReviewEvery, DramaReviewSample, DramaReviewAuto, "rewrite"} {
		t.Run(review, func(t *testing.T) {
			s, db, session, _, input := newDramaProductionCommandFixture(t)
			p := mustDramaProduction(t, s, "preview-project")
			settings := parseDramaSettings(p.SettingsJSON)
			settings.ReviewMode = review
			if review == "rewrite" {
				settings.ReviewMode = DramaReviewAuto
			}
			if err := db.Model(&model.DramaProduction{}).Where("project_id = ?", p.ProjectID).Update("settings_json", encodeDramaSettings(settings)).Error; err != nil {
				t.Fatal(err)
			}
			fields := map[string]any{"stage": model.DramaEpisodeReview}
			if review == DramaReviewSample {
				fields["stage"], fields["final_resource_id"] = model.DramaEpisodeDone, "original-final"
			}
			if review == "rewrite" {
				fields["rewrite_review_required"] = true
			}
			if err := db.Model(&model.DramaEpisode{}).Where("id = ?", "preview-episode-0").Updates(fields).Error; err != nil {
				t.Fatal(err)
			}
			rev := int64(5)
			req := ApproveDramaEpisodeCommandRequest{CommandID: "approve-" + review, ExpectedProductionRevision: input.ExpectedProductionRevision, ExpectedEpisodeRevision: &rev, DispatchPolicy: DramaDispatchResumeProject}
			receipt, err := s.ApproveStudioDramaEpisodeCommand(t.Context(), session, "1", p.ProjectID, "preview-episode-0", req)
			if review != "rewrite" {
				assertSkillRuntimeStatus(t, err, 400)
				stored, e := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, p.ProjectID)
				if e != nil || stored.State != model.DramaCommandRejected {
					t.Fatalf("missing rejection %+v %v", stored, e)
				}
				return
			}
			if err != nil || !productionCommandResult(t, receipt).ResumesProject || mustDramaProduction(t, s, p.ProjectID).Status != model.DramaStatusRunning {
				t.Fatalf("approval route %s: %+v %v", review, receipt, err)
			}
			replay, err := s.ApproveStudioDramaEpisodeCommand(t.Context(), session, "1", p.ProjectID, "preview-episode-0", req)
			if err != nil || !replay.Replayed {
				t.Fatalf("approval replay %+v %v", replay, err)
			}
		})
	}
}

func TestStudioDramaProductionRejectsScopeBudgetAndStaleVersionAtomically(t *testing.T) {
	for _, failure := range []string{"scope", "released", "budget", "revision"} {
		t.Run(failure, func(t *testing.T) {
			s, db, session, _, input := newDramaProductionCommandFixture(t)
			req := ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "episodes", EpisodeIDs: []string{"preview-episode-0"}}, ExpectedEpisodes: []DramaEpisodeVersion{{ID: "preview-episode-0", Revision: 5}}, CommandID: "reject-" + failure, ExpectedProductionRevision: input.ExpectedProductionRevision, DispatchPolicy: DramaDispatchSelectedOnly}
			prepareReleaseCommandPreview(t, s, session, &req)
			switch failure {
			case "scope":
				req.DispatchPolicy = DramaDispatchResumeProject
			case "released":
				db.Model(&model.StudioExecution{}).Where("task_id = ?", "preview-project").Update("released", true)
			case "budget":
				db.Model(&model.DramaProduction{}).Where("project_id = ?", "preview-project").Update("pause_reason", "run_budget_exhausted")
			case "revision":
				wrong := int64(0)
				req.ExpectedProductionRevision = &wrong
			}
			if _, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req); err == nil {
				t.Fatal("invalid release accepted")
			}
			for _, id := range []string{"preview-episode-0", "preview-episode-1"} {
				e, _ := s.repo.DramaEpisode("preview-project", id)
				if e.MediaReleased || e.Revision != 5 {
					t.Fatalf("rejection mutated %s", id)
				}
			}
			jobs, _ := s.repo.DramaJobsByStatus("preview-project", model.DramaJobQueued)
			if len(jobs) != 0 {
				t.Fatal("rejected release queued work")
			}
			stored, err := s.GetStudioDramaCommand(t.Context(), session, "1", fmt.Sprintf("reject-%s", failure), "preview-project")
			if err != nil || stored.State != model.DramaCommandRejected {
				t.Fatalf("durable rejection %+v %v", stored, err)
			}
		})
	}
}

func TestStudioDramaReleaseCustomReferencesAndPendingExtractStayScoped(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)
	if err := s.repo.UpdateDramaCastFields("preview-cast", map[string]any{"appearance": ""}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Update("reference_cast_ids_json", `["preview-cast"]`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.DramaJob{ID: "extract-original", ProjectID: "preview-project", EpisodeID: "preview-episode-0", CastID: "preview-cast", Kind: model.DramaJobCastExtract, Status: model.DramaJobQueued, PayloadJSON: `{"castIds":["preview-cast"]}`}).Error; err != nil {
		t.Fatal(err)
	}
	req := ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "assets", EpisodeIDs: []string{"preview-episode-0"}}, CommandID: "custom-release", ExpectedProductionRevision: input.ExpectedProductionRevision, ExpectedEpisodes: []DramaEpisodeVersion{{ID: "preview-episode-0", Revision: 5}}}
	prepareReleaseCommandPreview(t, s, session, &req)
	receipt, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil || len(productionCommandResult(t, receipt).JobIDs) != 2 {
		t.Fatalf("release dependencies=%+v %v", receipt, err)
	}
	jobs, _ := s.repo.DramaJobsByStatus("preview-project", model.DramaJobQueued)
	project, p, _ := s.dramaForUser("1", "preview-project")
	run := &dramaRun{s: s, project: project, production: p, settings: parseDramaSettings(p.SettingsJSON)}
	waits := map[string]string{}
	if err := run.queuedCastWaits(jobs, waits); err != nil {
		t.Fatal(err)
	}
	for _, job := range jobs {
		if !job.RunWhilePaused {
			t.Fatalf("dependency not durable: %+v", job)
		}
		if job.Kind == model.DramaJobCastImage {
			_, skip, err := run.submitCastImage(&job)
			if skip || err != errDramaVideoWaiting || waits[job.ID] == "" {
				t.Fatalf("extract dependency not waiting: skip=%v err=%v waits=%+v", skip, err, waits)
			}
		}
	}
}

func TestStudioDramaReleaseAllExplicitResumeAndCompletedNoOp(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)
	req := ReleaseDramaMediaCommandRequest{ReleaseDramaMediaRequest: ReleaseDramaMediaRequest{Target: "all"}, CommandID: "all-release", ExpectedProductionRevision: input.ExpectedProductionRevision, DispatchPolicy: DramaDispatchResumeProject}
	_, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", releaseCommandPreviewRequest(req))
	assertSkillRuntimeStatus(t, err, 400)
	if mustDramaProduction(t, s, "preview-project").Status != model.DramaStatusWaiting {
		t.Fatal("legacy all release resumed production")
	}
	if err := db.Model(&model.DramaProduction{}).Where("project_id = ?", "preview-project").Updates(map[string]any{"status": model.DramaStatusCompleted, "stage": model.DramaStageDone}).Error; err != nil {
		t.Fatal(err)
	}
	for _, update := range []struct {
		entity any
		fields map[string]any
	}{
		{&model.DramaEpisode{}, map[string]any{"stage": model.DramaEpisodeDone}},
		{&model.DramaCast{}, map[string]any{"image_status": model.DramaMediaReady}},
		{&model.DramaJob{}, map[string]any{"status": model.DramaJobSucceeded}},
	} {
		if err := db.Model(update.entity).Where("project_id = ?", "preview-project").Updates(update.fields).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&model.StudioExecution{}).Where("task_id = ?", "preview-project").Update("released", true).Error; err != nil {
		t.Fatal(err)
	}
	p := mustDramaProduction(t, s, "preview-project")
	req.CommandID, req.ExpectedProductionRevision = "completed-release", &p.Revision
	req.Target, req.EpisodeIDs, req.ExpectedEpisodes, req.DispatchPolicy = "episodes", []string{"preview-episode-0"}, []DramaEpisodeVersion{{ID: "preview-episode-0", Revision: 5}}, DramaDispatchSelectedOnly
	prepareReleaseCommandPreview(t, s, session, &req)
	receipt, err := s.ReleaseStudioDramaMediaCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil || !productionCommandResult(t, receipt).NoOp || mustDramaProduction(t, s, "preview-project").Revision != p.Revision {
		t.Fatalf("completed release mutated: %+v %v", receipt, err)
	}
}
