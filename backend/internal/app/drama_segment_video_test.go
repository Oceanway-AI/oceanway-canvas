package app

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

// A selected manual episode must be exportable from its original receipts,
// even if no planner tick follows the last tail extraction.
func TestDramaManualEpisodeCompletesOnLastOriginalTail(t *testing.T) {
	for _, stage := range []string{model.DramaEpisodeReview, model.DramaEpisodeVideo} {
		t.Run(stage, func(t *testing.T) {
			f := newPromptCandidateFixtureForProduct(t, model.DramaStatusWaiting, "drama")
			r := f.run(t)
			episodes, err := f.s.repo.DramaEpisodes(f.project)
			if err != nil || len(episodes) != 2 || r.settings.MediaMode != DramaMediaManual {
				t.Fatalf("manual fixture: episodes=%d err=%v", len(episodes), err)
			}
			other := episodes[1]
			if err := f.db.Model(&model.DramaEpisode{}).Where("id = ?", f.episode).Update("stage", stage).Error; err != nil {
				t.Fatal(err)
			}
			last := model.DramaSegment{ID: "last", ProjectID: f.project, EpisodeID: f.episode, SegmentIndex: 1, Revision: 4, VideoStatus: model.DramaMediaRunning}
			if err := f.db.Create(&last).Error; err != nil {
				t.Fatal(err)
			}
			// The first video is already marked ready, but its missing tail must
			// still block the episode when the second video completes first.
			var jobs []*model.DramaJob
			for _, segment := range []model.DramaSegment{f.segment, last} {
				id := "video-" + segment.ID
				if segment.ID == f.segment.ID {
					id = segment.VideoResourceID
				}
				task := &model.Task{ID: "task-" + id, UserID: "1", ProjectID: f.project, PlatformProduct: "drama", Provider: "platform", Type: "canvas_video", Status: model.TaskStatusSucceeded, PlatformGenerationRequest: "paid-" + id, ResultJSON: `{"video":{"resourceId":"` + id + `"}}`}
				job := &model.DramaJob{ID: "job-" + id, ProjectID: f.project, EpisodeID: f.episode, ShotID: segment.ID, Kind: model.DramaJobSegmentVideo, Status: model.DramaJobRunning, TaskID: task.ID, PayloadJSON: encodeDramaRevision(segment.Revision), RunWhilePaused: true}
				for _, row := range []any{task, job, &model.Resource{ID: id, UserID: "1", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", DurationMs: 5000}} {
					if err := f.db.Create(row).Error; err != nil {
						t.Fatal(err)
					}
				}
				jobs = append(jobs, job)
			}
			checkStage := func(want string) *model.DramaEpisode {
				t.Helper()
				row, err := f.s.repo.DramaEpisode(f.project, f.episode)
				if err != nil || row.Stage != want {
					t.Fatalf("expected episode stage %s, got %+v, err=%v", want, row, err)
				}
				return row
			}
			var finishTail func()
			f.s.dramaBackgroundRunner = func(work func()) bool { finishTail = work; return true }
			f.s.dramaTailFrameHook = func(_, id string) (string, error) { return "tail-" + id, nil }
			var deferred *dramaSyncDeferred
			if err := r.syncRunningJob(jobs[1]); !errors.As(err, &deferred) || finishTail == nil {
				t.Fatalf("missing tail did not defer original task: %v", err)
			}
			checkStage(stage)
			finishTail()
			if err := r.syncRunningJob(jobs[1]); err != nil {
				t.Fatal(err)
			}
			checkStage(stage)

			// A superseded receipt may enter history but cannot adopt its output.
			finishTail = nil
			late := *jobs[0]
			late.PayloadJSON = encodeDramaRevision(f.segment.Revision - 1)
			if err := r.applySegmentVideo(&late, &model.Task{ID: "prior", ResultJSON: `{"video":{"resourceId":"obsolete"}}`}); err != nil {
				t.Fatal(err)
			}
			first, err := f.s.repo.DramaSegment(f.project, f.segment.ID)
			if err != nil || first.VideoResourceID != f.segment.VideoResourceID || first.TailFrameResourceID != "" || finishTail != nil {
				t.Fatalf("late receipt changed selection: %+v %v", first, err)
			}
			checkStage(stage)
			f.s.dramaBackgroundRunner = func(work func()) bool { work(); return true }
			if err := r.syncRunningJob(jobs[0]); err != nil {
				t.Fatal(err)
			}
			eligible := checkStage(model.DramaEpisodeRender)
			final := model.Resource{ID: "manual-final", UserID: "1", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", DurationMs: 10000}
			if err := f.db.Create(&final).Error; err != nil {
				t.Fatal(err)
			}
			req := DramaFinalCommandRequest{CommandID: "manual-export", SaveDramaFinalRequest: SaveDramaFinalRequest{ResourceID: final.ID, Revision: &eligible.Revision}}
			saved, err := f.s.SaveStudioDramaFinalCommand(t.Context(), f.session, "1", f.project, f.episode, req)
			if err != nil || !saved.Saved || checkStage(model.DramaEpisodeDone).FinalResourceID != final.ID {
				t.Fatalf("save final after last receipt: %+v %v", saved, err)
			}
			sibling, err := f.s.repo.DramaEpisode(f.project, other.ID)
			if err != nil || sibling.Stage != other.Stage || sibling.Revision != other.Revision || sibling.FinalResourceID != "" || mustDramaProduction(t, f.s, f.project).Status != model.DramaStatusWaiting {
				t.Fatalf("manual completion resumed another episode: %+v %v", sibling, err)
			}
			for _, row := range []any{&model.Task{}, &model.DramaJob{}} {
				var count int64
				if err := f.db.Model(row).Where("project_id = ?", f.project).Count(&count).Error; err != nil || count != 2 {
					t.Fatalf("unexpected %T count=%d err=%v", row, count, err)
				}
			}
			if f.provider.mediaPosts.Load() != 0 || f.provider.textPosts.Load() != 0 || f.provider.issues.Load() != 0 {
				t.Fatal("local completion requested a new generation or grant")
			}
		})
	}
}
