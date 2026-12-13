package app

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

func TestStudioDramaTakeCommandReplaysWithoutNewTakeOrBudget(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	resource := model.Resource{ID: "history-video", UserID: "1", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", DurationMs: 5000}
	if err := f.db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	take := model.DramaTake{ID: "history-take", ProjectID: f.project, OwnerID: f.segment.ID, Kind: "video", ResourceID: resource.ID, DurationMs: 5000, ContentDurationMs: 4000}
	if err := f.s.repo.CreateDramaTake(&take); err != nil {
		t.Fatal(err)
	}
	var tails atomic.Int64
	f.s.dramaTailFrameHook = func(user, id string) (string, error) { tails.Add(1); return "tail-" + id, nil }
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	req := DramaRestoreTakeCommandRequest{CommandID: "restore-original", ExpectedEpisodeRevision: &episode.Revision, RestoreDramaSegmentTakeRequest: RestoreDramaSegmentTakeRequest{TakeID: take.ID, ExpectedSegmentID: f.segment.ID, ExpectedRevision: &f.segment.Revision}}
	result, err := f.s.RestoreStudioDramaSegmentTakeCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil || !result.Restored || result.TakeID != take.ID || result.Revision != f.segment.Revision+1 {
		t.Fatalf("restore=%+v %v", result, err)
	}
	replay, err := f.s.RestoreStudioDramaSegmentTakeCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil || !replay.Command.Replayed || replay.Revision != result.Revision || tails.Load() != 1 {
		t.Fatalf("restore replay=%+v tails=%d %v", replay, tails.Load(), err)
	}
	req.CommandID, req.ExpectedEpisodeRevision, req.ExpectedRevision = "restore-noop", &result.EpisodeRevision, &result.Revision
	noop, err := f.s.RestoreStudioDramaSegmentTakeCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil || !noop.Unchanged || noop.Revision != result.Revision {
		t.Fatalf("restore noop=%+v %v", noop, err)
	}
	var takes, jobs int64
	f.db.Model(&model.DramaTake{}).Where("owner_id = ?", f.segment.ID).Count(&takes)
	f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&jobs)
	current, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	p, _ := f.s.repo.DramaProduction(f.project)
	if takes != 1 || jobs != 0 || p.Status != model.DramaStatusWaiting || current.VideoResourceID != resource.ID || current.VideoContentDurationMs != take.ContentDurationMs || current.VideoPromptOverride != f.segment.VideoPromptOverride || f.provider.issues.Load() != 0 {
		t.Fatal("restoring a take changed history, prompt, budget, or full-run status")
	}
}

func TestStudioDramaAdoptCommandRollsBackTakeAndReusesOriginalID(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	resource := model.Resource{ID: "canvas-video", UserID: "1", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", DurationMs: 5000}
	if err := f.db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	f.s.dramaTailFrameHook = func(string, string) (string, error) { return "fixture-tail", nil }
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	req := DramaAdoptVideoCommandRequest{CommandID: "adopt-original", ExpectedEpisodeRevision: &episode.Revision, DispatchPolicy: DramaDispatchSelectedOnly, AdoptDramaSegmentVideoRequest: AdoptDramaSegmentVideoRequest{ResourceID: resource.ID, ExpectedRevision: &f.segment.Revision, ExpectedSegmentID: f.segment.ID}}
	callback := "dwp02:fail_adoption_update"
	if err := f.db.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "drama_segments" {
			tx.AddError(errors.New("fixture rejects adoption update"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.AdoptStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req); err == nil {
		t.Fatal("expected adoption failure")
	}
	if err := f.db.Callback().Update().Remove(callback); err != nil {
		t.Fatal(err)
	}
	var count int64
	f.db.Model(&model.DramaTake{}).Where("owner_id = ?", f.segment.ID).Count(&count)
	current, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if count != 0 || current.Revision != f.segment.Revision || current.VideoResourceID != f.segment.VideoResourceID {
		t.Fatal("failed adoption retained orphan take or overwrote current")
	}
	result, err := f.s.AdoptStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil || !result.Adopted || result.ResourceID != resource.ID {
		t.Fatalf("adopt recovery=%+v %v", result, err)
	}
	replay, err := f.s.AdoptStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	if err != nil || !replay.Command.Replayed || replay.Revision != result.Revision {
		t.Fatalf("adopt replay=%+v %v", replay, err)
	}
	f.db.Model(&model.DramaTake{}).Where("owner_id = ?", f.segment.ID).Count(&count)
	if count != 1 {
		t.Fatalf("adoption created %d takes", count)
	}
}

type adoptionCascadeFixture struct {
	s        *Service
	db       *gorm.DB
	session  platformclient.SessionContext
	provider *dramaPreviewProvider
	req      DramaAdoptVideoCommandRequest
}

func newAdoptionCascadeFixture(t *testing.T) adoptionCascadeFixture {
	t.Helper()
	s, db, session, provider, _ := newDramaPreviewFixture(t)
	p, _ := s.repo.DramaProduction("preview-project")
	settings := parseDramaSettings(p.SettingsJSON)
	settings.VideoContinuity = DramaContinuityTailFrame
	if err := db.Model(&model.DramaProduction{}).Where("project_id = ?", p.ProjectID).UpdateColumn("settings_json", encodeDramaSettings(settings)).Error; err != nil {
		t.Fatal(err)
	}
	root, _ := s.repo.StudioExecution("1", p.ProjectID)
	var authority studioDramaAuthority
	if err := s.decryptStudioValue(root.EnvelopeEncrypted, &authority); err != nil {
		t.Fatal(err)
	}
	media := authority.Media["video-model"]
	capability := dramaVideoFixture()
	capability.Duration.Values, capability.Duration.Default = []int{4, 8}, 4
	capability.Resolutions, capability.DefaultResolution = []string{"720p", "1080p"}, "720p"
	media.Caps.Video = &capability
	maxRefs := int64(1)
	for i := range media.Variants {
		media.Variants[i].NativeRequest.References = []platformintegration.NativeReferenceSlot{{ID: "frame", Pointer: "/content", Role: "first_frame", Transport: "asset_uri", MaxItems: &maxRefs, MIMETypes: []string{"image/png"}}}
	}
	authority.Media["video-model"] = media
	encrypted, err := s.encryptStudioValue(authority)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.StudioExecution{}).Where("task_id = ?", p.ProjectID).UpdateColumn("envelope_encrypted", encrypted).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Updates(map[string]any{"video_status": model.DramaMediaReady, "video_resource_id": "old-0"}).Error; err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{ID: "adopted-video", UserID: "1", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", DurationMs: 4000}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	versions := []DramaActionSegmentVersion{}
	for i := 1; i <= 2; i++ {
		segment := model.DramaSegment{ID: fmt.Sprintf("cascade-%d", i), ProjectID: p.ProjectID, EpisodeID: "preview-episode-0", SegmentIndex: i, Revision: int64(4 + i), PromptStatus: model.DramaMediaReady, PromptSeconds: 4, VideoPrompt: "人物继续走向门口", VideoStatus: model.DramaMediaReady, VideoResourceID: fmt.Sprintf("old-%d", i)}
		shot := model.DramaShot{ID: fmt.Sprintf("cascade-shot-%d", i), ProjectID: p.ProjectID, EpisodeID: segment.EpisodeID, Position: i, SegmentIndex: i, DurationMs: 4000, Action: "继续走向门口", CastIDsJSON: "[]", PropIDsJSON: "[]"}
		for _, row := range []any{&segment, &shot} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		versions = append(versions, DramaActionSegmentVersion{ID: segment.ID, Index: i, Revision: segment.Revision})
	}
	episode, _ := s.repo.DramaEpisode(p.ProjectID, "preview-episode-0")
	segment, _ := s.repo.DramaSegment(p.ProjectID, "preview-segment-0")
	s.dramaTailFrameHook = func(string, string) (string, error) { return "fixture-tail", nil }
	req := DramaAdoptVideoCommandRequest{CommandID: "cascade-original", ExpectedEpisodeRevision: &episode.Revision, ExpectedProductionRevision: &p.Revision, ExpectedSegments: versions, DispatchPolicy: DramaDispatchSelectedOnly, AdoptDramaSegmentVideoRequest: AdoptDramaSegmentVideoRequest{ResourceID: resource.ID, Cascade: true, ExpectedRevision: &segment.Revision, ExpectedSegmentID: segment.ID}}
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", p.ProjectID, adoptionCommandPreviewRequest(episode.ID, 0, req))
	if err != nil || !preview.Allowed || preview.PreviewID == "" {
		t.Fatalf("cascade preview=%+v %v", preview, err)
	}
	req.PreviewID = preview.PreviewID
	return adoptionCascadeFixture{s: s, db: db, session: session, provider: provider, req: req}
}

func TestStudioDramaAdoptionCascadeOnlyQueuesNamedSegmentsOnce(t *testing.T) {
	f := newAdoptionCascadeFixture(t)
	var group sync.WaitGroup
	results := make([]DramaAdoptionCommandAccepted, 3)
	errs := make([]error, len(results))
	start := make(chan struct{})
	for i := range results {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			results[i], errs[i] = f.s.AdoptStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", "preview-project", "preview-episode-0", 0, f.req)
		}()
	}
	close(start)
	group.Wait()
	for i, result := range results {
		if errs[i] != nil || result.Requeued != 2 || len(result.JobIDs) != 2 || result.JobIDs[0] != results[0].JobIDs[0] || len(result.AffectedSegments) != 2 {
			t.Fatalf("cascade request %d=%+v %v", i, result, errs[i])
		}
	}
	jobs, err := f.s.repo.DramaJobsByStatus("preview-project", model.DramaJobQueued, model.DramaJobRunning)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("jobs=%+v %v", jobs, err)
	}
	for _, job := range jobs {
		if !job.RunWhilePaused || job.Kind != model.DramaJobSegmentVideo || job.EpisodeID != "preview-episode-0" || job.ShotID != "cascade-1" && job.ShotID != "cascade-2" {
			t.Fatalf("escaped cascade scope: %+v", job)
		}
	}
	untouched, _ := f.s.repo.DramaSegment("preview-project", "preview-segment-1")
	p, _ := f.s.repo.DramaProduction("preview-project")
	if untouched.Revision != 7 || p.Status != model.DramaStatusWaiting || f.provider.quotes.Load() != 0 || f.provider.otherWrites.Load() != 0 {
		t.Fatal("cascade resumed full run, quoted, or dispatched a model")
	}
}

func TestStudioDramaAdoptionCascadeRejectsStaleScopeAndUnmanagedSupply(t *testing.T) {
	for _, mode := range []string{"stale", "unmanaged", "busy", "review", "closed-root"} {
		t.Run(mode, func(t *testing.T) {
			f := newAdoptionCascadeFixture(t)
			switch mode {
			case "stale":
				f.req.ExpectedSegments[0].Revision--
			case "busy":
				f.db.Model(&model.DramaSegment{}).Where("id = ?", "cascade-1").UpdateColumn("video_status", model.DramaMediaRunning)
			case "review":
				f.db.Model(&model.DramaEpisode{}).Where("id = ?", "preview-episode-0").UpdateColumn("rewrite_review_required", true)
			case "closed-root":
				f.provider.afterBalance.Store(func() {
					if err := f.db.Model(&model.StudioExecution{}).Where("task_id = ?", "preview-project").UpdateColumn("state", "complete").Error; err != nil {
						t.Error(err)
					}
				})
			case "unmanaged":
				root, _ := f.s.repo.StudioExecution("1", "preview-project")
				var a studioDramaAuthority
				_ = f.s.decryptStudioValue(root.EnvelopeEncrypted, &a)
				m := a.Media["video-model"]
				m.Variants = nil
				a.Media["video-model"] = m
				encrypted, _ := f.s.encryptStudioValue(a)
				f.db.Model(&model.StudioExecution{}).Where("task_id = ?", "preview-project").UpdateColumn("envelope_encrypted", encrypted)
			}
			_, err := f.s.AdoptStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", "preview-project", "preview-episode-0", 0, f.req)
			if err == nil || err.(*AppError).Details["admitted"] != false {
				t.Fatalf("cascade not durably rejected: %v", err)
			}
			var takes, jobs int64
			f.db.Model(&model.DramaTake{}).Count(&takes)
			f.db.Model(&model.DramaJob{}).Count(&jobs)
			segment, _ := f.s.repo.DramaSegment("preview-project", "preview-segment-0")
			if takes != 0 || jobs != 0 || segment.VideoResourceID != "old-0" || f.provider.otherWrites.Load() != 0 {
				t.Fatal("rejected cascade mutated or dispatched")
			}
		})
	}
}
