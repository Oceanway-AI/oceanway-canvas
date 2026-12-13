package app

import (
	"testing"

	"yingce/backend/internal/model"
)

// Releasing media with automatic review must wait for new reference assets
// before binding an exact video quote; those assets change the native body.
func TestStudioDramaReleaseReferenceDependenciesPreserveQuote(t *testing.T) {
	f := newFullDramaFixture(t)
	f.start(t, DramaMediaManual, DramaReviewAuto)
	f.until(t, "manual auto-review text", func(episodes []model.DramaEpisode) bool {
		return len(episodes) == 2 && episodes[0].Stage == model.DramaEpisodeReview && episodes[1].Stage == model.DramaEpisodeReview
	})
	f.releaseEpisode(t, f.episodes(t)[0])
	f.until(t, "released episode video", func(episodes []model.DramaEpisode) bool { return episodes[0].Stage == model.DramaEpisodeRender })
	if f.provider.modelCount("video") != 2 {
		t.Fatal("released episode must generate exactly its two segments")
	}
}

func TestStudioDramaRetryReferenceDependenciesPreserveQuote(t *testing.T) {
	f := newFullDramaFixture(t)
	f.start(t, DramaMediaAuto, DramaReviewAuto)
	f.until(t, "baseline generated videos", func(episodes []model.DramaEpisode) bool {
		return len(episodes) == 2 && episodes[0].Stage == model.DramaEpisodeRender && episodes[1].Stage == model.DramaEpisodeRender
	})
	casts, err := f.s.repo.DramaCasts(f.project)
	if err != nil {
		t.Fatal(err)
	}
	segments, err := f.s.repo.DramaSegments(f.episodes(t)[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	cast, segment := casts[0], segments[0]
	// A failed receipt alone does not permit regeneration. These originals are
	// explicitly released and nonrecoverable, including the legacy retry label.
	terminalDiagnostic := `{"phase":"generation","submissionOutcome":"submitted","retryClass":"recover_original","recoveryAction":"none","recoveryAvailability":"unavailable"}`
	for _, entity := range []any{
		&model.Task{ID: "failed-image-attempt", UserID: "1", ProjectID: f.project, Type: "canvas_image", Provider: "platform", Status: model.TaskStatusFailed, PlatformGenerationRequest: "failed-image-request", ResultJSON: `{"executionState":"failed","fundsState":"released"}`, ExecutionDiagnosticJSON: terminalDiagnostic},
		&model.Task{ID: "failed-video-attempt", UserID: "1", ProjectID: f.project, Type: "canvas_video", Provider: "platform", Status: model.TaskStatusFailed, PlatformGenerationRequest: "failed-video-request", ResultJSON: `{"executionState":"failed","fundsState":"released"}`, ExecutionDiagnosticJSON: terminalDiagnostic},
		&model.DramaJob{ID: "failed-image-job", ProjectID: f.project, Kind: model.DramaJobCastImage, CastID: cast.ID, Status: model.DramaJobFailed, TaskID: "failed-image-attempt"},
		&model.DramaJob{ID: "failed-video-job", ProjectID: f.project, EpisodeID: segment.EpisodeID, Kind: model.DramaJobSegmentVideo, ShotID: segment.ID, Status: model.DramaJobFailed, TaskID: "failed-video-attempt", PayloadJSON: encodeDramaRevision(segment.Revision)},
	} {
		if err := f.db.Create(entity).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.Model(&model.DramaCast{}).Where("id = ?", cast.ID).Update("image_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", segment.ID).Update("video_status", model.DramaMediaFailed).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaEpisode{}).Where("id = ?", segment.EpisodeID).Update("stage", model.DramaEpisodeVideo).Error; err != nil {
		t.Fatal(err)
	}
	p := mustDramaProduction(t, f.s, f.project)
	req := RetryFailedDramaCommandRequest{CommandID: "retry-dependencies", ExpectedProductionRevision: &p.Revision, Scope: "all", DispatchPolicy: DramaDispatchResumeProject}
	preview, err := f.s.PreviewStudioDramaAction(t.Context(), f.session, "1", f.project, retryCommandPreviewRequest(req))
	if err != nil || !preview.Allowed {
		t.Fatalf("retry preview=%+v %v", preview, err)
	}
	req.PreviewID = preview.PreviewID
	accepted, err := f.s.RetryFailedStudioDramaCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil {
		t.Fatal(err)
	}
	jobIDs := productionCommandResult(t, accepted).JobIDs
	for range 12 {
		f.tick(t)
		done := true
		for _, id := range jobIDs {
			job, err := f.s.repo.DramaJob(f.project, id)
			if err != nil {
				t.Fatal(err)
			}
			if job.Status == model.DramaJobFailed {
				t.Fatalf("retry dependency job failed kind=%s task=%s error=%s", job.Kind, job.TaskID, job.Error)
			}
			done = done && job.Status == model.DramaJobSucceeded
		}
		if done {
			if f.provider.modelCount("image") != 4 || f.provider.modelCount("video") != 5 {
				t.Fatal("retry made unexpected logical requests")
			}
			return
		}
	}
	for _, id := range jobIDs {
		job, _ := f.s.repo.DramaJob(f.project, id)
		t.Logf("pending retry=%+v", job)
	}
	t.Fatalf("retry dependencies did not finish images=%d videos=%d", f.provider.modelCount("image"), f.provider.modelCount("video"))
}
