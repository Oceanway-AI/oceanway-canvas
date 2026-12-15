package app

import (
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/testdb"
)

func TestDramaSelectedSegmentDoesNotResumeOtherWork(t *testing.T) {
	for _, status := range []string{model.DramaStatusWaiting, model.DramaStatusCompleted, model.DramaStatusRunning} {
		t.Run(status, func(t *testing.T) {
			svc, fake := newDramaTestService(t)
			projectID := createTestDrama(t, svc, DramaReviewAuto).Project.ID
			runDramaTicks(t, svc, projectID, 30)
			summary, err := svc.DramaSummary("usr-drama", projectID)
			if err != nil || len(summary.Episodes) != 2 {
				t.Fatalf("two episodes: %+v %v", summary.Episodes, err)
			}
			episodeID := summary.Episodes[0].ID
			before, err := svc.repo.DramaSegments(episodeID)
			if err != nil || len(before) < 2 {
				t.Fatalf("segments: %+v %v", before, err)
			}
			if err := svc.repo.UpdateDramaProduction(projectID, map[string]any{"status": status, "pause_reason": ""}); err != nil {
				t.Fatal(err)
			}
			videoCount := fake.byKind["video"]
			result, err := svc.GenerateDramaSegments("usr-drama", projectID, episodeID, GenerateDramaSegmentsRequest{Segments: []int{0}, DispatchPolicy: DramaDispatchSelectedOnly})
			if err != nil || result["queued"] != 1 {
				t.Fatalf("queue selected: %+v %v", result, err)
			}
			p := mustDramaProduction(t, svc, projectID)
			wantStatus := status
			if status == model.DramaStatusCompleted {
				wantStatus = model.DramaStatusWaiting
				if p.PauseReason != dramaLocalEditPauseReason {
					t.Fatalf("missing local edit state: %+v", p)
				}
			}
			if p.Status != wantStatus {
				t.Fatalf("scope changed project state: %s -> %s", status, p.Status)
			}
			queued, err := svc.repo.DramaJobsByStatus(projectID, model.DramaJobQueued)
			if err != nil || len(queued) != 1 || queued[0].ShotID != before[0].ID {
				t.Fatalf("only selected job may be queued: %+v %v", queued, err)
			}
			if !queued[0].RunWhilePaused {
				t.Fatalf("incorrect scoped execution: %+v", queued[0])
			}
			runDramaTicks(t, svc, projectID, 12)
			if got := fake.byKind["video"] - videoCount; got != 1 {
				t.Fatalf("logical video executions = %d, want 1", got)
			}
			after, err := svc.repo.DramaSegments(episodeID)
			if err != nil || after[1].VideoResourceID != before[1].VideoResourceID {
				t.Fatalf("continuity invalidation must retain the unselected result: %+v %v", after, err)
			}
			if status != model.DramaStatusRunning && mustDramaProduction(t, svc, projectID).Status != model.DramaStatusWaiting {
				t.Fatal("local completion resumed the project")
			}
		})
	}
}

func TestDramaDispatchPolicyRejectsUnknownBeforeMutation(t *testing.T) {
	svc, _ := newDramaTestService(t)
	project := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	_, err := svc.GenerateDramaSegments("usr-drama", project, "not-an-episode", GenerateDramaSegmentsRequest{Segments: []int{0}, DispatchPolicy: "anything"})
	assertSkillRuntimeStatus(t, err, 400)
}

func TestDramaSelectedCastKeepsPausedWorkAndOldMedia(t *testing.T) {
	for _, status := range []string{model.DramaStatusWaiting, model.DramaStatusCompleted} {
		t.Run(status, func(t *testing.T) {
			svc, fake := newDramaTestService(t)
			testdb.UseRedis(t)
			var err error
			svc.coordinator, err = platform.NewCoordinator()
			if err != nil {
				t.Fatal(err)
			}
			projectID := createTestDrama(t, svc, DramaReviewAuto).Project.ID
			runDramaTicks(t, svc, projectID, 30)
			casts, err := svc.repo.DramaCasts(projectID)
			if err != nil || len(casts) < 2 {
				t.Fatalf("cast fixture: %+v %v", casts, err)
			}
			cast := casts[0]
			if err := svc.repo.UpdateDramaProduction(projectID, map[string]any{"status": status, "pause_reason": ""}); err != nil {
				t.Fatal(err)
			}
			beforeImages, beforeVideos := fake.byKind["image"], fake.byKind["video"]
			result, err := svc.RegenerateDramaCast("usr-drama", projectID, cast.ID, true, DramaDispatchSelectedOnly)
			if err != nil || result["queued"] != 1 {
				t.Fatalf("selected image: %+v %v", result, err)
			}
			current, err := svc.repo.DramaCast(projectID, cast.ID)
			if err != nil || current.ImageResourceID != cast.ImageResourceID {
				t.Fatalf("old image must remain while queued: %+v %v", current, err)
			}
			if p := mustDramaProduction(t, svc, projectID); p.Status != model.DramaStatusWaiting {
				t.Fatalf("image restarted project: %+v", p)
			}
			jobs, err := svc.repo.DramaJobsByStatus(projectID, model.DramaJobQueued)
			if err != nil || len(jobs) != 1 || jobs[0].CastID != cast.ID || !jobs[0].RunWhilePaused {
				t.Fatalf("wrong image jobs: %+v %v", jobs, err)
			}
			if _, err := svc.RegenerateDramaCast("usr-drama", projectID, cast.ID, false, DramaDispatchSelectedOnly); err == nil {
				t.Fatal("busy cast was queued twice")
			}
			runDramaTicks(t, svc, projectID, 8)
			if fake.byKind["image"]-beforeImages != 1 || fake.byKind["video"] != beforeVideos {
				t.Fatalf("local image expanded generation: images=%d videos=%d", fake.byKind["image"]-beforeImages, fake.byKind["video"]-beforeVideos)
			}
		})
	}
}

func TestDramaLocalEditNextActionIsNotFailedRetry(t *testing.T) {
	summary := DramaSummary{Production: DramaProductionView{Status: model.DramaStatusWaiting, PauseReason: dramaLocalEditPauseReason}}
	action := dramaNextAction(summary)
	if action.Action != DramaNextActionWait || action.RequiresConfirmation || action.RecoverableCount != 0 {
		t.Fatalf("manual editing must not require project resume, confirmation or retry: %+v", action)
	}
	summary.JobCounts = map[string]int64{model.DramaJobQueued: 1}
	if action := dramaNextAction(summary); action.Action != DramaNextActionWait {
		t.Fatalf("scoped work still queued: %+v", action)
	}
	summary.InboxFailureCount = 1
	if action := dramaNextAction(summary); action.Action != DramaNextActionRetryFailed {
		t.Fatalf("real failures remain visible: %+v", action)
	}
}

func TestDramaCompletedEditWaitsForNewFinalWithoutResuming(t *testing.T) {
	svc, fake := newDramaTestService(t)
	projectID := createTestDrama(t, svc, DramaReviewAuto).Project.ID
	runDramaTicks(t, svc, projectID, 30)
	summary, err := svc.DramaSummary("usr-drama", projectID)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Episodes) < 2 || summary.Production.Status != model.DramaStatusWaiting {
		t.Fatalf("expected automatic production to wait for local finals, got %d episodes in %s", len(summary.Episodes), summary.Production.Status)
	}
	before := len(fake.requests)
	for i, episode := range summary.Episodes {
		saveTestDramaFinal(t, svc, fake, projectID, episode)
		if i < len(summary.Episodes)-1 && mustDramaProduction(t, svc, projectID).Status != model.DramaStatusWaiting {
			t.Fatal("saving a partial set of finals must not complete or resume production")
		}
	}
	p := mustDramaProduction(t, svc, projectID)
	if p.Status != model.DramaStatusCompleted || p.Stage != model.DramaStageDone || len(fake.requests) != before {
		t.Fatalf("final save must complete without dispatch: status=%s stage=%s", p.Status, p.Stage)
	}
	runDramaTicks(t, svc, projectID, 2)
	if err := svc.reopenDrama(p); err != nil {
		t.Fatal(err)
	}
	if got := mustDramaProduction(t, svc, projectID); got.Status != model.DramaStatusWaiting || got.PauseReason != dramaLocalEditPauseReason {
		t.Fatalf("edit resumed completed project: %+v", got)
	}
	current, err := svc.DramaSummary("usr-drama", projectID)
	if err != nil {
		t.Fatal(err)
	}
	saveTestDramaFinal(t, svc, fake, projectID, current.Episodes[0])
	if got := mustDramaProduction(t, svc, projectID); got.Status != model.DramaStatusCompleted {
		t.Fatalf("all valid finals should finish local edit without dispatch: %+v", got)
	}
	if len(fake.requests) != before {
		t.Fatal("saving final submitted a model")
	}
}

func TestDramaBudgetProjectCannotUseLegacyPerCallTask(t *testing.T) {
	f := prepareDramaCanvas(t)
	req := dramaCanvasTextRequest("legacy-drama-call")
	req.ProjectID = f.project
	req.Input["metadata"] = map[string]any{"source": "studio-native-drama"}
	if err := f.s.nativePaidAdmission("1", req, false); err == nil {
		t.Fatal("root budget project escaped through legacy per-call task preview")
	}
	if err := f.s.nativePaidAdmission("1", req, true); err == nil {
		t.Fatal("root budget project escaped through legacy per-call task submission")
	}
}
