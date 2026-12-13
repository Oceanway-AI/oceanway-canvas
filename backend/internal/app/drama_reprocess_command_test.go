package app

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func reprocessCommandFixture(t *testing.T) (promptCandidateFixture, ReprocessDramaSegmentVideoCommandRequest) {
	t.Helper()
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).Updates(map[string]any{"video_status": model.DramaMediaFailed, "video_error": "tail failed"}).Error; err != nil {
		t.Fatal(err)
	}
	task := model.Task{ID: "original-video-task", UserID: "1", ProjectID: f.project, Provider: "platform", Type: "canvas_video", Status: model.TaskStatusSucceeded, PlatformGenerationRequest: "original-media-request", ResultJSON: `{"video":{"resourceId":"old-video"}}`}
	job := model.DramaJob{ID: "original-video-job", ProjectID: f.project, EpisodeID: f.episode, ShotID: f.segment.ID, Kind: model.DramaJobSegmentVideo, Status: model.DramaJobFailed, TaskID: task.ID, PayloadJSON: encodeDramaRevision(f.segment.Revision), CreatedAt: time.Now()}
	recordDramaAttempt(&job, task.ID, string(model.TaskStatusSucceeded), "tail failed")
	for _, entity := range []any{&task, &job, &model.Resource{ID: "old-video", UserID: "1", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", DurationMs: 5000}} {
		if err := f.db.Create(entity).Error; err != nil {
			t.Fatal(err)
		}
	}
	p := mustDramaProduction(t, f.s, f.project)
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	req := ReprocessDramaSegmentVideoCommandRequest{CommandID: "reprocess-original", ExpectedProductionRevision: &p.Revision, ExpectedEpisodeRevision: &episode.Revision, ExpectedSegmentID: f.segment.ID, ExpectedRevision: &f.segment.Revision, ExpectedJobID: job.ID, ExpectedTaskID: task.ID}
	return f, req
}

func TestStudioDramaReprocessCommandConcurrentOriginalRecovery(t *testing.T) {
	f, req := reprocessCommandFixture(t)
	for _, flag := range []string{"STUDIO_NATIVE_PAID_GENERATION", "STUDIO_DRAMA_RUN_BUDGET_ENABLED"} {
		t.Setenv(flag, "false")
	}
	if err := f.db.Model(&model.StudioExecution{}).Where("task_id = ?", f.project).Updates(map[string]any{"state": "completed", "released": true}).Error; err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make([]DramaCommandReceipt, 4)
	errs := make([]error, 4)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = f.s.ReprocessStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
		}()
	}
	wg.Wait()
	for i, result := range results {
		if errs[i] != nil || result.State != model.DramaCommandApplied {
			t.Fatalf("reprocess[%d]=%+v %v", i, result, errs[i])
		}
		r := productionCommandResult(t, result)
		if len(r.JobIDs) != 1 || r.JobIDs[0] != req.ExpectedJobID || len(r.TaskIDs) != 1 || r.TaskIDs[0] != req.ExpectedTaskID || r.ResumesProject {
			t.Fatalf("wrong original receipt=%+v", r)
		}
	}
	var count int64
	f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&count)
	if count != 1 {
		t.Fatal("reprocess duplicated job")
	}
	// This local result already has a recovered tail; the free recovery loop
	// must apply the original succeeded Task without reading a model or grant.
	if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).Update("tail_frame_resource_id", "preserved-tail").Error; err != nil {
		t.Fatal(err)
	}
	f.s.recoverStudioDramaVideoResults(t.Context())
	job, _ := f.s.repo.DramaJob(f.project, req.ExpectedJobID)
	segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if job.Status != model.DramaJobSucceeded || job.TaskID != req.ExpectedTaskID || segment.VideoStatus != model.DramaMediaReady || segment.VideoResourceID != "old-video" {
		t.Fatalf("original recovery job=%+v segment=%+v", job, segment)
	}
	replay, err := f.s.ReprocessStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil || !replay.Replayed {
		t.Fatalf("reprocess replay=%+v %v", replay, err)
	}
	if f.provider.issues.Load() != 0 || f.provider.textPosts.Load() != 0 || f.provider.mediaPosts.Load() != 0 || f.provider.unexpected.Load() != 0 {
		t.Fatal("free recovery crossed model/authorization boundary")
	}
}

func TestStudioDramaReprocessCommandRejectsChangedSegmentOrTask(t *testing.T) {
	for _, change := range []string{"resplit", "version", "job", "task", "result"} {
		t.Run(change, func(t *testing.T) {
			f, req := reprocessCommandFixture(t)
			switch change {
			case "resplit":
				if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).Update("id", "replacement-segment").Error; err != nil {
					t.Fatal(err)
				}
			case "version":
				bad := f.segment.Revision - 1
				req.ExpectedRevision = &bad
			case "job":
				req.ExpectedJobID = "other-job"
			case "task":
				req.ExpectedTaskID = "other-task"
			case "result":
				if err := f.db.Model(&model.Task{}).Where("id = ?", req.ExpectedTaskID).Update("result_json", `{"video":{"resourceId":"different-video"}}`).Error; err != nil {
					t.Fatal(err)
				}
			}
			_, err := f.s.ReprocessStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
			if err == nil {
				t.Fatal("stale reprocess accepted")
			}
			row, err := f.s.GetStudioDramaCommand(t.Context(), f.session, "1", req.CommandID, f.project)
			if err != nil || row.State != model.DramaCommandRejected {
				t.Fatalf("rejection=%+v %v", row, err)
			}
			job, _ := f.s.repo.DramaJob(f.project, "original-video-job")
			if job.Status != model.DramaJobFailed {
				t.Fatal("rejection mutated original job")
			}
			if f.provider.mediaPosts.Load() != 0 || f.provider.issues.Load() != 0 {
				t.Fatal("rejected recovery generated")
			}
		})
	}
}

func TestStudioDramaReprocessCommandEndedRootRunsOriginalFFmpeg(t *testing.T) {
	f := newFullDramaFixture(t)
	f.start(t, DramaMediaAuto, DramaReviewAuto)
	f.until(t, "generated videos", func(episodes []model.DramaEpisode) bool {
		return len(episodes) == 2 && episodes[0].Stage == model.DramaEpisodeRender && episodes[1].Stage == model.DramaEpisodeRender
	})
	episode := f.episodes(t)[0]
	segments, err := f.s.repo.DramaSegments(episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	segment := segments[0]
	jobs, err := f.s.repo.RecentDramaSegmentJobs(f.project, episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	var job model.DramaJob
	for _, j := range jobs {
		if j.ShotID == segment.ID && j.Kind == model.DramaJobSegmentVideo {
			job = j
			break
		}
	}
	if job.ID == "" {
		t.Fatal("missing original generated video")
	}
	if err := f.db.Model(&model.DramaJob{}).Where("id = ?", job.ID).Updates(map[string]any{"status": model.DramaJobFailed, "error": "local tail failed"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", segment.ID).Updates(map[string]any{"video_status": model.DramaMediaFailed, "tail_frame_resource_id": ""}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.StudioExecution{}).Where("task_id = ?", f.project).Updates(map[string]any{"state": "completed", "released": true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaProduction{}).Where("project_id = ?", f.project).Update("status", model.DramaStatusWaiting).Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "false")
	p := mustDramaProduction(t, f.s, f.project)
	req := ReprocessDramaSegmentVideoCommandRequest{CommandID: "recover-final-tail", ExpectedProductionRevision: &p.Revision, ExpectedEpisodeRevision: &episode.Revision, ExpectedSegmentID: segment.ID, ExpectedRevision: &segment.Revision, ExpectedJobID: job.ID, ExpectedTaskID: job.TaskID}
	before := f.provider.modelTotal()
	if _, err := f.s.ReprocessStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", f.project, episode.ID, segment.SegmentIndex, req); err != nil {
		t.Fatal(err)
	}
	f.restart()
	f.s.recoverStudioDramaVideoResults(t.Context())
	final, err := f.s.repo.DramaSegment(f.project, segment.ID)
	if err != nil || final.VideoStatus != model.DramaMediaReady || final.TailFrameResourceID == "" || final.VideoResourceID != segment.VideoResourceID {
		t.Fatalf("ffmpeg original reprocess=%+v %v", final, err)
	}
	if f.provider.modelTotal() != before || f.provider.admissionCount() != 1 {
		t.Fatal("reprocessing created a new logical model request or root")
	}
	var payload dramaRevisionPayload
	stored, _ := f.s.repo.DramaJob(f.project, job.ID)
	if json.Unmarshal([]byte(stored.PayloadJSON), &payload) != nil || !payload.ReprocessOnly || stored.TaskID != job.TaskID {
		t.Fatal("reprocess checkpoint lost original identity")
	}
}
