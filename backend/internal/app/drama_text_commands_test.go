package app

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/testdb"
)

func promptCommandInput(t *testing.T, f promptCandidateFixture, command string) DramaSegmentPromptsCommandRequest {
	t.Helper()
	p, err := f.s.repo.DramaProduction(f.project)
	if err != nil {
		t.Fatal(err)
	}
	e, err := f.s.repo.DramaEpisode(f.project, f.episode)
	if err != nil {
		t.Fatal(err)
	}
	req := DramaSegmentPromptsCommandRequest{CommandID: command, ExpectedProductionRevision: &p.Revision, ExpectedEpisodeRevision: &e.Revision, Segments: []int{0}, ExpectedSegments: []DramaActionSegmentVersion{{ID: f.segment.ID, Index: 0, Revision: f.segment.Revision}}, DispatchPolicy: DramaDispatchSelectedOnly}
	preview, err := f.s.PreviewStudioDramaAction(t.Context(), f.session, "1", f.project, promptCommandPreviewRequest(f.episode, req))
	if err != nil || !preview.Allowed || preview.PreviewID == "" {
		t.Fatalf("prompt preview=%+v %v", preview, err)
	}
	req.PreviewID = preview.PreviewID
	return req
}
func rewriteCommandInput(t *testing.T, f promptCandidateFixture, command, scope string) DramaEpisodeRewriteCommandRequest {
	t.Helper()
	p, err := f.s.repo.DramaProduction(f.project)
	if err != nil {
		t.Fatal(err)
	}
	e, err := f.s.repo.DramaEpisode(f.project, f.episode)
	if err != nil {
		t.Fatal(err)
	}
	req := DramaEpisodeRewriteCommandRequest{CommandID: command, ExpectedProductionRevision: &p.Revision, DispatchPolicy: DramaDispatchSelectedOnly, RewriteDramaEpisodeRequest: RewriteDramaEpisodeRequest{Revision: &e.Revision, Scope: scope, Prompt: &DramaRewriteStep{Model: DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "candidate-text"}}}}
	if scope == "storyboard_and_prompts" {
		req.Script = &DramaRewriteStep{Model: DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: "candidate-text"}}
	}
	preview, err := f.s.PreviewStudioDramaAction(t.Context(), f.session, "1", f.project, rewriteCommandPreviewRequest(f.episode, req))
	if err != nil || !preview.Allowed || preview.PreviewID == "" {
		t.Fatalf("rewrite preview=%+v %v", preview, err)
	}
	req.PreviewID = preview.PreviewID
	return req
}

func TestStudioDramaSegmentPromptCommandReplayPreservesManualAndPool(t *testing.T) {
	for _, status := range []string{model.DramaStatusWaiting, model.DramaStatusCompleted} {
		t.Run(status, func(t *testing.T) {
			f := newPromptCandidateFixture(t, status)
			req := promptCommandInput(t, f, "prompts-original")
			accepted, err := f.s.RequestStudioDramaSegmentPromptsCommand(t.Context(), f.session, "1", f.project, f.episode, req)
			if err != nil {
				t.Fatal(err)
			}
			if accepted.Queued != 1 || accepted.Command.Replayed || accepted.Command.State != model.DramaCommandAccepted {
				t.Fatalf("accepted=%+v", accepted)
			}
			segment, err := f.s.repo.DramaSegment(f.project, f.segment.ID)
			if err != nil || segment.VideoPromptOverride != f.segment.VideoPromptOverride || segment.VideoResourceID != f.segment.VideoResourceID {
				t.Fatalf("old content lost: %+v %v", segment, err)
			}
			p, err := f.s.repo.DramaProduction(f.project)
			if err != nil || p.Status != model.DramaStatusWaiting {
				t.Fatalf("must remain local: %+v %v", p, err)
			}
			job, err := f.s.repo.DramaJob(f.project, accepted.JobIDs[0])
			if err != nil || !job.RunWhilePaused {
				t.Fatalf("job=%+v %v", job, err)
			}
			var payload dramaRevisionPayload
			_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
			if payload.TextStep == nil || payload.Rewrite != nil || payload.TextStep.Model.ModelKey != "candidate-text" {
				t.Fatal("slot rewrite lost distinct frozen step")
			}
			// Completion response is discarded; repeat after versions and budget changed.
			f.provider.budget.Store(platformclient.RunBudgetBalance{ID: f.authority.BudgetID, ObjectID: f.project, StartCommandID: f.authority.StartID, MaxPoints: "100", SpentPoints: "100", RemainingPoints: "0", HeldPoints: "0"})
			replayed, err := f.s.RequestStudioDramaSegmentPromptsCommand(t.Context(), f.session, "1", f.project, f.episode, req)
			if err != nil || !replayed.Command.Replayed || !reflect.DeepEqual(replayed.JobIDs, accepted.JobIDs) {
				t.Fatalf("lost receipt replay=%+v %v", replayed, err)
			}
			changed := req
			changed.Segments = []int{1}
			_, err = f.s.RequestStudioDramaSegmentPromptsCommand(t.Context(), f.session, "1", f.project, f.episode, changed)
			assertDramaCommandReason(t, err, "drama_command_intent_conflict")
			read, err := f.s.GetStudioDramaCommand(t.Context(), f.session, "1", req.CommandID, f.project)
			if err != nil || read.State != model.DramaCommandAccepted {
				t.Fatalf("query=%+v %v", read, err)
			}
			var jobs, tasks int64
			f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&jobs)
			f.db.Model(&model.Task{}).Where("project_id = ?", f.project).Count(&tasks)
			if jobs != 1 || tasks != 0 || f.provider.unexpected.Load() != 0 {
				t.Fatalf("duplicate or premature dispatch jobs=%d tasks=%d unexpected=%d", jobs, tasks, f.provider.unexpected.Load())
			}
		})
	}
}

func TestStudioDramaEpisodeRewriteCommandReplayRetainsReview(t *testing.T) {
	for _, scope := range []string{"prompts", "storyboard_and_prompts"} {
		t.Run(scope, func(t *testing.T) {
			f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
			req := rewriteCommandInput(t, f, "rewrite-original", scope)
			before, err := f.s.repo.DramaEpisodes(f.project)
			if err != nil {
				t.Fatal(err)
			}
			accepted, err := f.s.RewriteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, f.episode, req)
			if err != nil {
				t.Fatal(err)
			}
			current, err := f.s.repo.DramaEpisode(f.project, f.episode)
			if err != nil || !current.RewriteReviewRequired || current.Approved {
				t.Fatalf("review lost: %+v %v", current, err)
			}
			p, _ := f.s.repo.DramaProduction(f.project)
			if p.Status != model.DramaStatusWaiting || p.PauseReason != dramaLocalEditPauseReason {
				t.Fatalf("resumed completed work: %+v", p)
			}
			segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
			if segment.VideoPromptOverride != f.segment.VideoPromptOverride || segment.VideoResourceID != f.segment.VideoResourceID {
				t.Fatal("old outputs overwritten before new result")
			}
			replayed, err := f.s.RewriteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, f.episode, req)
			if err != nil || !replayed.Command.Replayed || !reflect.DeepEqual(accepted.JobIDs, replayed.JobIDs) || replayed.EpisodeRevision != accepted.EpisodeRevision {
				t.Fatalf("replay=%+v %v", replayed, err)
			}
			after, _ := f.s.repo.DramaEpisodes(f.project)
			for _, old := range before {
				if old.ID == f.episode {
					continue
				}
				for _, now := range after {
					if now.ID == old.ID && !reflect.DeepEqual(now, old) {
						t.Fatal("other episode changed")
					}
				}
			}
			for _, id := range accepted.JobIDs {
				job, _ := f.s.repo.DramaJob(f.project, id)
				if !job.RunWhilePaused {
					t.Fatal("scoped text cannot run while paused")
				}
			}
		})
	}
}

func TestStudioDramaTextCommandsConcurrentConnectionsOnlyOneJob(t *testing.T) {
	for _, operation := range []string{"segment.prompts", "episode.rewrite"} {
		t.Run(operation, func(t *testing.T) {
			f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
			otherDB, err := testdb.Reopen(t, f.db, &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			other := &Service{repo: repository.New(otherDB), dataDir: f.s.dataDir, studioPlatform: f.s.studioPlatform}
			prompt := promptCommandInput(t, f, "concurrent-original")
			rewrite := rewriteCommandInput(t, f, "concurrent-original", "prompts")
			start := make(chan struct{})
			results := make(chan DramaTextCommandAccepted, 2)
			failures := make(chan error, 2)
			var group sync.WaitGroup
			for _, svc := range []*Service{f.s, other} {
				group.Add(1)
				go func(s *Service) {
					defer group.Done()
					<-start
					var result DramaTextCommandAccepted
					var err error
					if operation == "segment.prompts" {
						result, err = s.RequestStudioDramaSegmentPromptsCommand(context.Background(), f.session, "1", f.project, f.episode, prompt)
					} else {
						result, err = s.RewriteStudioDramaEpisodeCommand(context.Background(), f.session, "1", f.project, f.episode, rewrite)
					}
					results <- result
					failures <- err
				}(svc)
			}
			close(start)
			group.Wait()
			close(results)
			close(failures)
			for err := range failures {
				if err != nil {
					t.Fatal(err)
				}
			}
			var original []string
			replayed := 0
			for result := range results {
				if original == nil {
					original = result.JobIDs
				} else if !reflect.DeepEqual(original, result.JobIDs) {
					t.Fatal("same command produced distinct jobs")
				}
				if result.Command.Replayed {
					replayed++
				}
			}
			var jobs int64
			f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&jobs)
			if jobs != 1 || replayed != 1 {
				t.Fatalf("jobs=%d replayed=%d", jobs, replayed)
			}
		})
	}
}

func TestStudioDramaTextCommandStaleAndBusyFailuresAreAtomic(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	req := promptCommandInput(t, f, "stale-original")
	old := *req.ExpectedEpisodeRevision - 1
	req.ExpectedEpisodeRevision = &old
	_, err := f.s.RequestStudioDramaSegmentPromptsCommand(t.Context(), f.session, "1", f.project, f.episode, req)
	assertDramaCommandReason(t, err, "drama_revision_conflict")
	var jobs int64
	f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&jobs)
	if jobs != 0 {
		t.Fatal("stale command queued")
	}
	valid := promptCommandInput(t, f, "busy-original")
	if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).UpdateColumn("prompt_status", model.DramaMediaRunning).Error; err != nil {
		t.Fatal(err)
	}
	_, err = f.s.RequestStudioDramaSegmentPromptsCommand(t.Context(), f.session, "1", f.project, f.episode, valid)
	assertDramaCommandReason(t, err, "drama_episode_busy")
	current, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if current.Revision != f.segment.Revision || current.VideoPromptOverride != f.segment.VideoPromptOverride {
		t.Fatal("failed command modified live slot")
	}
	read, err := f.s.GetStudioDramaCommand(t.Context(), f.session, "1", valid.CommandID, f.project)
	if err != nil || read.State != model.DramaCommandRejected {
		t.Fatalf("unknown command cannot be recovered: %+v %v", read, err)
	}
}

func TestStudioDramaTextCommandWorkerUsesOriginalJobAndEXB(t *testing.T) {
	for _, operation := range []string{"segment.prompts", "episode.rewrite"} {
		t.Run(operation, func(t *testing.T) {
			f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
			var accepted DramaTextCommandAccepted
			var err error
			prompt := promptCommandInput(t, f, "one-logical-text")
			rewrite := rewriteCommandInput(t, f, "one-logical-text", "prompts")
			if operation == "segment.prompts" {
				accepted, err = f.s.RequestStudioDramaSegmentPromptsCommand(t.Context(), f.session, "1", f.project, f.episode, prompt)
			} else {
				accepted, err = f.s.RewriteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, f.episode, rewrite)
			}
			if err != nil {
				t.Fatal(err)
			}
			run := f.run(t)
			if err = run.loadCasts(); err != nil {
				t.Fatal(err)
			}
			if err = run.dispatch(false); err != nil {
				t.Fatal(err)
			}
			job, err := f.s.repo.DramaJob(f.project, accepted.JobIDs[0])
			if err != nil || job.TaskID == "" {
				t.Fatalf("job not dispatched: %+v %v", job, err)
			}
			if err = f.s.ProcessNextTask(); err != nil {
				t.Fatal(err)
			}
			if err = run.syncRunningJob(job); err != nil {
				t.Fatal(err)
			}
			current, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
			if current.VideoPromptOverride != f.segment.VideoPromptOverride || current.VideoResourceID != f.segment.VideoResourceID || current.PromptStatus != model.DramaMediaReady || current.VideoPrompt == "" || current.VideoPrompt == f.segment.VideoPrompt {
				t.Fatalf("manual override or generated alternative lost: %+v", current)
			}
			var replay DramaTextCommandAccepted
			if operation == "segment.prompts" {
				replay, err = f.s.RequestStudioDramaSegmentPromptsCommand(t.Context(), f.session, "1", f.project, f.episode, prompt)
			} else {
				replay, err = f.s.RewriteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, f.episode, rewrite)
			}
			if err != nil || !replay.Command.Replayed || !reflect.DeepEqual(replay.JobIDs, accepted.JobIDs) {
				t.Fatalf("replay=%+v %v", replay, err)
			}
			if f.provider.textPosts.Load() != 1 || f.provider.issues.Load() != 0 || f.provider.unexpected.Load() != 0 {
				t.Fatalf("must one original EXB text execution posts=%d issues=%d unexpected=%d", f.provider.textPosts.Load(), f.provider.issues.Load(), f.provider.unexpected.Load())
			}
		})
	}
}
