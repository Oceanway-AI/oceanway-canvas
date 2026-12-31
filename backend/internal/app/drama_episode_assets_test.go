package app

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

// Manual projects must prepare their assets before the user can start a storyboard.
// Exercise the scheduler's scoped plan even in tests with a fake upstream.
func releaseDramaStep(t *testing.T, s *Service, id string, episodes []string, opts dramaReleaseOptions) {
	t.Helper()
	p := mustDramaProduction(t, s, id)
	opts.Paused = p.Status != model.DramaStatusRunning
	plan, err := prepareDramaReleasedScope(s.repo, p, episodes, opts)
	if err != nil {
		t.Fatalf("prepare step: %v", err)
	}
	if _, _, err := applyDramaReleasedScope(s.repo, p, plan); err != nil {
		t.Fatalf("apply step: %v", err)
	}
}
func prepareManualStoryboard(t *testing.T, s *Service, fake *fakeDramaBackend, id string) {
	t.Helper()
	episodes, err := s.repo.DramaEpisodes(id)
	if err != nil || len(episodes) == 0 {
		t.Fatalf("no episodes: %v", err)
	}
	seedReadyDramaAssetImages(t, s, fake, id)
	releaseDramaStep(t, s, id, []string{episodes[0].ID}, dramaReleaseOptions{StoryboardsOnly: true})
	runDramaTicks(t, s, id, 12)
	segments, err := s.repo.DramaSegments(episodes[0].ID)
	if err != nil || len(segments) < 2 || fake.byKind["video"] != 0 {
		t.Fatalf("expected storyboard without video: segments=%d calls=%v err=%v", len(segments), fake.byKind, err)
	}
}

func dramaFixtureCast(t *testing.T, s *Service, project, name string) model.DramaCast {
	t.Helper()
	casts, err := s.repo.DramaCasts(project)
	if err != nil {
		t.Fatal(err)
	}
	for _, cast := range casts {
		if cast.Name == name && cast.ParentID == "" {
			return cast
		}
	}
	t.Fatalf("missing fixture cast %q", name)
	return model.DramaCast{}
}

func seedReadyDramaAssetImages(t *testing.T, service *Service, upstream *fakeDramaBackend, projectID string) {
	t.Helper()
	casts, err := service.repo.DramaCasts(projectID)
	if err != nil {
		t.Fatal(err)
	}
	for _, cast := range casts {
		resourceID := upstream.resource("usr-drama", "image", "image/png")
		if _, err := service.repo.UpdateDramaCastRevision(cast.ID, cast.Revision, map[string]any{"image_status": model.DramaMediaReady, "image_resource_id": resourceID}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDramaEpisodeAssetsReadyRequiresWholeEpisode(t *testing.T) {
	casts := map[string]model.DramaCast{
		"base":  {ID: "base", Name: "甲", Kind: "character", ImageStatus: model.DramaMediaFailed},
		"look":  {ID: "look", ParentID: "base", Name: "甲", LookName: "制服", Kind: "character", ImageStatus: model.DramaMediaReady, ImageResourceID: "look-image"},
		"prop":  {ID: "prop", Name: "书", Kind: "prop", Locked: true, ImageStatus: model.DramaMediaDraft},
		"scene": {ID: "scene", Name: "车站", Kind: "scene", ImageStatus: model.DramaMediaReady, ImageResourceID: "scene-image"},
		"other": {ID: "other", Name: "别集角色", Kind: "character", ImageStatus: model.DramaMediaFailed},
	}
	lookup := func(id string) (model.DramaCast, bool) { c, ok := casts[id]; return c, ok }
	resources := map[string]*model.Resource{"look-image": {Kind: "image", Status: model.ResourceStatusReady}, "scene-image": {Kind: "image", Status: model.ResourceStatusReady}}
	resource := func(id string) (*model.Resource, error) {
		if r := resources[id]; r != nil {
			return r, nil
		}
		return nil, gorm.ErrRecordNotFound
	}
	shots := []model.DramaShot{{SegmentIndex: 0, CastIDsJSON: `["base"]`, LookCastIDsJSON: `["look"]`}, {SegmentIndex: 1, PropIDsJSON: `["prop"]`, SceneCastID: "scene"}}
	segments := []model.DramaSegment{{SegmentIndex: 0, ReferenceCastIDsJSON: "[]"}, {SegmentIndex: 1}}
	state, err := dramaEpisodeAssets(shots, segments, lookup, resource)
	if err != nil || state.Ready || state.Total != 3 || state.ReadyCount != 2 || len(state.Missing) != 1 || state.Missing[0].CastID != "prop" {
		t.Fatalf("whole episode / selected look / locked missing image: %+v %v", state, err)
	}
	for _, status := range []string{"", model.DramaMediaDraft, model.DramaMediaQueued, model.DramaMediaRunning, model.DramaMediaFailed, model.DramaMediaStale} {
		cast := casts["prop"]
		cast.ImageStatus = status
		cast.ImageResourceID = "look-image"
		casts["prop"] = cast
		state, _ = dramaEpisodeAssets(shots, segments, lookup, resource)
		if state.Ready {
			t.Fatalf("non-ready %q was allowed", status)
		}
	}
	cast := casts["prop"]
	cast.ImageStatus = model.DramaMediaReady
	cast.ImageResourceID = "prop-image"
	casts["prop"] = cast
	state, _ = dramaEpisodeAssets(shots, segments, lookup, resource)
	if state.Ready || state.Missing[0].Status != "resource_unavailable" {
		t.Fatalf("missing resource: %+v", state)
	}
	resources["prop-image"] = &model.Resource{Kind: "image", Status: model.ResourceStatusReady}
	state, _ = dramaEpisodeAssets(shots, segments, lookup, resource)
	if !state.Ready || state.Total != 3 || state.ReadyCount != 3 {
		t.Fatalf("unrelated base/other episode blocked: %+v", state)
	}
	segments[0].ReferenceImagesJSON = `[{"resourceId":"custom-image","name":"附件"}]`
	state, _ = dramaEpisodeAssets(shots, segments, lookup, resource)
	if state.Ready || state.Missing[0].ResourceID != "custom-image" {
		t.Fatalf("custom missing image: %+v", state)
	}
}

func TestDramaEpisodeQueueKeepsReadyCastIdentities(t *testing.T) {
	cast := model.DramaCast{ID: "look", ParentID: "base", ImageStatus: model.DramaMediaReady, ImageResourceID: "image"}
	state, err := dramaEpisodeAssets(nil, nil, func(id string) (model.DramaCast, bool) {
		return cast, id == cast.ID
	}, nil, `["look","other","look"]`)
	if err != nil || state.ReadyCount != 1 || len(state.Missing) != 1 {
		t.Fatalf("unexpected asset state: %+v %v", state, err)
	}
	data, err := json.Marshal(state)
	if err != nil || !strings.Contains(string(data), `"castIds":["look","other"]`) {
		t.Fatalf("expected both ready and missing identities, once per look: %s %v", data, err)
	}
}

func TestDramaEpisodeAssetsMalformedReferencesFailClosed(t *testing.T) {
	lookup := func(string) (model.DramaCast, bool) { return model.DramaCast{}, false }
	for _, raw := range []string{`[`, `null`, `[1]`, `[""]`} {
		state, err := dramaEpisodeAssets([]model.DramaShot{{CastIDsJSON: raw}}, nil, lookup, nil)
		if err != nil || state.Ready || len(state.Missing) != 1 || state.Missing[0].Status != "invalid_references" {
			t.Fatalf("%s: %+v %v", raw, state, err)
		}
	}
	state, _ := dramaEpisodeAssets(nil, []model.DramaSegment{{ReferenceImagesJSON: `{`}}, lookup, nil)
	if state.Ready {
		t.Fatal("malformed custom images accepted")
	}
}

func seedEpisodeAssetGate(t *testing.T, s *Service, db *gorm.DB) {
	t.Helper()
	for _, value := range []any{
		&model.Resource{ID: "gate-ready", UserID: "1", Kind: "image", Status: model.ResourceStatusReady},
		&model.DramaSegment{ID: "gate-segment", ProjectID: "preview-project", EpisodeID: "preview-episode-0", SegmentIndex: 1, Revision: 1, PromptStatus: model.DramaMediaReady, VideoPrompt: "书在桌上", VideoResourceID: "retained-video"},
		&model.DramaShot{ID: "gate-shot", ProjectID: "preview-project", EpisodeID: "preview-episode-0", SegmentIndex: 1, Position: 1, DurationMs: 4000, PropIDsJSON: `["gate-missing"]`},
	} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.repo.CreateDramaCasts([]model.DramaCast{
		{ID: "gate-ready-cast", ProjectID: "preview-project", Kind: "scene", Name: "车站", ImageStatus: model.DramaMediaReady, ImageResourceID: "gate-ready"},
		{ID: "gate-missing", ProjectID: "preview-project", Kind: "prop", Name: "书", Locked: true, ImageStatus: model.DramaMediaFailed},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaShot{}).Where("id = ?", "preview-shot-0").Update("scene_cast_id", "gate-ready-cast").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Update("reference_cast_ids_json", "[]").Error; err != nil {
		t.Fatal(err)
	}
}

func TestStudioDramaEpisodeAssetsAdmissionAndProjection(t *testing.T) {
	s, db, session, provider, req := newDramaPreviewFixture(t)
	seedEpisodeAssetGate(t, s, db)
	for _, indexes := range [][]int{{0}, {0, 1}} {
		_, err := s.GenerateDramaSegments("1", "preview-project", "preview-episode-0", GenerateDramaSegmentsRequest{Segments: indexes, OnlySelected: true, DispatchPolicy: DramaDispatchSelectedOnly})
		var app *AppError
		if !errors.As(err, &app) || app.Reason != dramaEpisodeAssetsNotReady || app.Status != 409 {
			t.Fatalf("admission: %v", err)
		}
	}
	req.Operation, req.Target = "segment.generate", DramaActionTarget{EpisodeID: "preview-episode-0", Segments: []int{0}}
	req.ExpectedRevision = nil
	rev := int64(5)
	req.ExpectedEpisodeRevision = &rev
	req.ExpectedSegments = []DramaActionSegmentVersion{{ID: "preview-segment-0", Index: 0, Revision: 7}}
	req.Input.OnlySelected = true
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", req)
	if err != nil || preview.Allowed || len(preview.Dependencies) != 1 || preview.Dependencies[0].Reason != dramaEpisodeAssetsNotReady || provider.quotes.Load() != 0 {
		t.Fatalf("preview=%+v err=%v quotes=%d", preview, err, provider.quotes.Load())
	}
	summary, err := s.DramaSummary("1", "preview-project")
	if err != nil || summary.Episodes[0].AssetReadiness.Ready || !summary.Episodes[1].AssetReadiness.Ready {
		t.Fatalf("summary: %+v %v", summary.Episodes, err)
	}
	detail, err := s.DramaEpisodeDetail("1", "preview-project", "preview-episode-0")
	if err != nil || detail.AssetReadiness.Total != 2 || detail.AssetReadiness.ReadyCount != 1 || detail.AssetReadiness.Missing[0].CastID != "gate-missing" {
		t.Fatalf("detail: %+v %v", detail.AssetReadiness, err)
	}
	var jobs, tasks int64
	db.Model(&model.DramaJob{}).Count(&jobs)
	db.Model(&model.Task{}).Count(&tasks)
	if jobs != 0 || tasks != 0 || provider.otherWrites.Load() != 0 {
		t.Fatalf("blocked action mutated jobs=%d tasks=%d upstream=%d", jobs, tasks, provider.otherWrites.Load())
	}
	segment, _ := s.repo.DramaSegment("preview-project", "gate-segment")
	if segment.VideoResourceID != "retained-video" {
		t.Fatal("old result lost")
	}
}

func TestDramaPromptSlotFollowsAcceptedJob(t *testing.T) {
	s, db, _, provider, _ := newDramaPreviewFixture(t)
	const project, episode, segment = "preview-project", "preview-episode-0", "preview-segment-0"
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", segment).Updates(map[string]any{"prompt_status": "", "video_prompt": ""}).Error; err != nil {
		t.Fatal(err)
	}
	check := func(status string) DramaSegmentView {
		t.Helper()
		detail, err := s.DramaEpisodeDetail("1", project, episode)
		if err != nil || len(detail.Segments) != 1 || detail.Segments[0].PromptStatus != status {
			t.Fatalf("expected %s, got %+v (%v)", status, detail.Segments, err)
		}
		return detail.Segments[0]
	}
	check("none")
	job := model.DramaJob{ID: "prompt-slot-job", ProjectID: project, EpisodeID: episode, ShotID: segment, Kind: model.DramaJobSegmentPrompt, Status: model.DramaJobCanceled}
	if err := db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	check("none")
	if err := db.Model(&job).Update("status", model.DramaJobQueued).Error; err != nil {
		t.Fatal(err)
	}
	held := check("none")
	if held.PromptJob == nil || held.PromptJob.ID != job.ID || held.PromptJob.Wait == "" {
		t.Fatal("held job lost its queue record or waiting reason")
	}
	p := mustDramaProduction(t, s, project)
	plan, err := prepareDramaReleasedScope(s.repo, p, []string{episode}, dramaReleaseOptions{StoryboardsOnly: true, Paused: true})
	if err != nil || len(plan.Jobs) != 1 || len(plan.PermitJobIDs) != 1 || plan.PermitJobIDs[0] != job.ID {
		t.Fatalf("explicit episode release must reuse the held job: %+v %v", plan, err)
	}
	if err := db.Model(&job).Update("run_while_paused", true).Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	queued := check(model.DramaMediaQueued)
	if queued.PromptJob == nil || !strings.Contains(queued.PromptJob.Wait, "未开启模型生成") {
		t.Fatal("queued job did not explain disabled dispatch")
	}
	if err := db.Model(&job).Update("status", model.DramaJobRunning).Error; err != nil {
		t.Fatal(err)
	}
	check(model.DramaMediaRunning)
	var tasks int64
	if err := db.Model(&model.Task{}).Count(&tasks).Error; err != nil || tasks != 0 || provider.otherWrites.Load() != 0 {
		t.Fatalf("read-only verification submitted work: tasks=%d err=%v", tasks, err)
	}
}

func TestStudioDramaEpisodeAssetsLegacyQueuedAndFinalSubmission(t *testing.T) {
	s, db, _, _, _ := newDramaPreviewFixtureForProduct(t, model.ProjectHomeDrama)
	seedEpisodeAssetGate(t, s, db)
	if err := db.Model(&model.DramaProduction{}).Where("project_id = ?", "preview-project").Update("status", model.DramaStatusRunning).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", "preview-segment-0").Update("video_status", model.DramaMediaQueued).Error; err != nil {
		t.Fatal(err)
	}
	job := model.DramaJob{ID: "gate-job", RunWhilePaused: true, ProjectID: "preview-project", EpisodeID: "preview-episode-0", ShotID: "preview-segment-0", Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued}
	if err := db.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	p := mustDramaProduction(t, s, "preview-project")
	project, _ := s.repo.ProjectForUser("1", "preview-project")
	run := dramaRun{s: s, project: project, production: p, settings: parseDramaSettings(p.SettingsJSON), meta: parseDramaBibleMeta(p.BibleJSON)}
	if err := run.loadCasts(); err != nil {
		t.Fatal(err)
	}
	waits, err := run.queuedVideoWaits([]model.DramaJob{job}, nil)
	if err != nil || !strings.Contains(waits[job.ID], "书") {
		t.Fatalf("legacy blank payload escaped gate: %v %v", waits, err)
	}
	task, skip, err := run.submitSegmentVideo(&job)
	if !errors.Is(err, errDramaVideoWaiting) || task != nil || skip {
		t.Fatalf("worker did not preserve queued job: %v %v %v", task, skip, err)
	}
	// Simulate a resource becoming unavailable after the request was compiled.
	if err := s.repo.UpdateDramaCastFields("gate-missing", map[string]any{"image_status": model.DramaMediaReady, "image_resource_id": "gate-ready"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Resource{}).Where("id = ?", "gate-ready").Update("status", model.ResourceStatusPending).Error; err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(503) }))
	defer server.Close()
	s.studioPlatform = newDramaPreviewGateway(t, server.URL, model.ProjectHomeDrama)
	grant, err := s.encryptSettingSecret("exb_" + strings.Repeat("a", 48))
	if err != nil {
		t.Fatal(err)
	}
	run.platformRun = &studioDramaAuthority{Product: model.ProjectHomeDrama, BudgetID: "gate-pool", grant: grant}
	selected := platformintegration.ModelSelection{Name: "fixture-video", Kind: "video", NativeEndpoint: platformintegration.NativeEndpoint{ID: "generate"}, Price: platformintegration.PublishedPrice{Version: "p1"}}
	req := CreateTaskRequest{ProjectID: project.ID, Type: "canvas_video", Model: selected.Name, Prompt: "fixture", Input: map[string]any{"mode": "video", "config": map[string]any{"channelId": StudioPlatformChannelID, "model": selected.Name}}}
	_, err = run.persistAndSendDramaMedia(t.Context(), &job, req, selected, []byte(`{"prompt":"fixture"}`), studioDramaMediaModel{})
	if !errors.Is(err, errDramaVideoWaiting) || calls != 0 {
		t.Fatalf("last admission check: %v calls=%d", err, calls)
	}
	stored, _ := s.repo.DramaJob(project.ID, job.ID)
	if stored.Status != model.DramaJobQueued || stored.TaskID != "" {
		t.Fatalf("waiting job changed: %+v", stored)
	}
	// An existing original execution is recovered without a second provider call.
	id := studioTaskID(project.UserID, fmt.Sprintf("drama:%s:%d:%s", job.ID, job.Attempt, job.TaskID))
	cmd := platformclient.MediaCommand{ReceiptContract: platformclient.MediaTaskFundingReceiptV1, RequestID: "studio-" + id, ProductTaskID: project.ID, Model: selected.Name, VariantID: selected.ID, NativeRequest: []byte(`{"prompt":"fixture"}`), Consumption: &platformclient.MediaGenerationConstraints{ExpectedPriceVersion: "p1"}}
	wire, _ := json.Marshal(cmd)
	priorTask := &model.Task{ID: id, UserID: project.UserID, ProjectID: project.ID, PlatformProduct: model.ProjectHomeDrama, Type: "canvas_video", Status: model.TaskStatusRunning, PlatformGenerationRequest: cmd.RequestID}
	if first, err := s.repo.RegisterStudioGeneration(model.StudioExecution{UserID: project.UserID, TaskID: id, CommandID: cmd.RequestID, State: "generation_v1", IntentHash: fmt.Sprintf("%x", sha256.Sum256(wire))}, priorTask); err != nil || !first {
		t.Fatalf("seed original: %v %v", first, err)
	}
	recovered, err := run.persistAndSendDramaMedia(t.Context(), &job, req, selected, []byte(`{"prompt":"fixture"}`), studioDramaMediaModel{})
	if err != nil || recovered == nil || recovered.ID != id || calls != 0 {
		t.Fatalf("original request was gated or repeated: %+v %v calls=%d", recovered, err, calls)
	}
	stored, _ = s.repo.DramaJob(project.ID, job.ID)
	if stored.TaskID != id || stored.Status != model.DramaJobRunning {
		t.Fatalf("original identity lost: %+v", stored)
	}
}
