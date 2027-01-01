package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/catalogtest"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

type dramaPreviewProvider struct {
	quotes          atomic.Int64
	transientQuotes atomic.Int64
	otherWrites     atomic.Int64
	changed         atomic.Bool
	unavailable     atomic.Bool
	afterBalance    atomic.Value
	onAdmission     atomic.Value
	bindingReads    atomic.Int64
}

func newDramaPreviewGateway(t *testing.T, origin, product string) *platformintegration.Gateway {
	t.Helper()
	env := map[string]string{
		"STUDIO_PLATFORM_ORIGIN": origin, "STUDIO_PLATFORM_PRODUCT": product, "STUDIO_PLATFORM_PRODUCT_KEY": "fixture-only",
		"STUDIO_PUBLIC_ORIGIN": "https://studio.example.test", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.example.test", "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.example.test",
	}
	gateway, err := platformintegration.NewGatewayFromEnv(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	return gateway
}

func newDramaPreviewFixture(t *testing.T, available ...platformclient.Model) (*Service, *gorm.DB, platformclient.SessionContext, *dramaPreviewProvider, DramaActionPreviewRequest) {
	t.Helper()
	return newDramaPreviewFixtureForProduct(t, model.ProjectHomeStudio, available...)
}

func newDramaPreviewFixtureForProduct(t *testing.T, product string, available ...platformclient.Model) (*Service, *gorm.DB, platformclient.SessionContext, *dramaPreviewProvider, DramaActionPreviewRequest) {
	t.Helper()
	s, db, _, _ := creationTestService(t)
	if err := db.AutoMigrate(&model.DramaCommand{}, &model.StudioExecution{}); err != nil {
		t.Fatal(err)
	}
	provider := &dramaPreviewProvider{}
	provider.afterBalance.Store(func() {})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if len(available) > 0 && catalogtest.Route(r.URL.Path) {
			source, _ := json.Marshal(map[string]any{"success": true, "data": map[string]any{"items": available}})
			catalogtest.Write(t, w, r, source)
			return
		}
		var data any
		switch r.URL.Path {
		case "/internal/materials/bindings":
			if provider.onAdmission.Load() == nil || r.Method != http.MethodGet || r.URL.Query().Get("command_id") == "" {
				provider.otherWrites.Add(1)
				w.WriteHeader(500)
				return
			}
			provider.bindingReads.Add(1)
			id := studioMaterialResourceID("1", platformclient.Asset{AssetID: "asset_1", Version: platformclient.AssetVersion{VersionID: "version_1"}})
			_ = json.NewEncoder(w).Encode(platformclient.Binding{BindingID: "binding_1", AssetID: "asset_1", VersionID: "version_1", TargetApp: product, TargetType: "resource", TargetID: id, Slot: "original", State: "active"})
			return
		case "/internal/products/v1/media-generations/resolve-admission", "/internal/products/v1/media-generations/studio-original-task":
			if handler, ok := provider.onAdmission.Load().(http.HandlerFunc); ok {
				handler(w, r)
				return
			}
			provider.otherWrites.Add(1)
			w.WriteHeader(500)
			return
		case "/api/platform/v1/me/workspace-selection":
			data = platformclient.WorkspaceSelection{ActorUserID: 1, State: "unset"}
		case "/api/platform/v1/me/workspaces":
			data = platformclient.WorkspacePage{PersonalWorkspaceID: "personal-1"}
		case "/api/platform/v1/workspaces/personal-1/context":
			data = platformclient.WorkspaceContext{ID: "personal-1", Kind: "personal", Status: "active", ActorUserID: 1, Actions: []string{"workspace:read"}}
		case "/internal/relay/run-budget":
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer exb_") && !strings.HasPrefix(r.Header.Get("X-Platform-Execution-Authorization"), "exb_") {
				t.Log("budget authorization uses SDK execution header")
			}
			data = platformclient.RunBudgetBalance{ID: "pool-original", ObjectID: "preview-project", StartCommandID: "start-original", MaxPoints: "1000", SpentPoints: "300", HeldPoints: "100", RemainingPoints: "600"}
			provider.afterBalance.Load().(func())()
			_ = json.NewEncoder(w).Encode(data)
			return
		case "/api/platform/v1/products/" + product + "/media/price-preview":
			if provider.quotes.Add(1) <= provider.transientQuotes.Load() {
				w.WriteHeader(503)
				_, _ = w.Write([]byte(`{"success":false,"code":"temporarily_unavailable"}`))
				return
			}
			if r.Header.Get("Cookie") != "fixture=preview" || r.Header.Get("X-Platform-Execution-Authorization") != "" {
				t.Error("quote must use ordinary session, not execution grant")
			}
			var input platformclient.MediaPriceEstimateRequest
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			if provider.changed.Load() {
				w.WriteHeader(409)
				_, _ = w.Write([]byte(`{"success":false,"message":"price changed"}`))
				return
			}
			points := "400"
			state := "available"
			if provider.unavailable.Load() {
				state = "unavailable"
			}
			data = platformclient.MediaPriceEstimate{State: state, Model: input.Model, ModelType: map[bool]string{true: "video", false: "image"}[strings.Contains(input.Model, "video")], VariantID: input.VariantID, PriceVersion: input.ExpectedPriceVersion, CapabilityRevision: input.ExpectedCapabilityRevision, ConnectionRevision: input.ExpectedConnectionRevision, Points: &points, Unit: "points"}
			if state != "available" {
				quote := data.(platformclient.MediaPriceEstimate)
				quote.Points = nil
				data = quote
			}
		default:
			t.Logf("unexpected provider path %s %s", r.Method, r.URL.Path)
			provider.otherWrites.Add(1)
			w.WriteHeader(500)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
	}))
	t.Cleanup(server.Close)
	s.studioPlatform = newDramaPreviewGateway(t, server.URL, product)
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "true")
	image := studioNativeFixtureModel(t, "openai.image.generate")
	var profile map[string]any
	_ = json.Unmarshal(image.MediaGenerationProfile, &profile)
	variant := profile["variants"].([]any)[0].(map[string]any)
	variant["media_generation_v1"] = true
	native := variant["native_request_variant"].(map[string]any)
	props := native["request_schema"].(map[string]any)["properties"].(map[string]any)
	flat := variant["specifications_schema"].(map[string]any)["properties"].(map[string]any)
	bindings := variant["parameter_bindings"].(map[string]any)
	for key, schema := range map[string]any{"size": map[string]any{"type": "string", "enum": []string{"16:9"}}, "n": map[string]any{"type": "integer", "minimum": 1, "maximum": 1}} {
		props[key] = schema
		flat["/"+key] = schema
		bindings["/"+key] = "/" + key
	}
	native["defaults"].(map[string]any)["size"] = "16:9"
	variant["defaults"].(map[string]any)["/size"] = "16:9"
	image.MediaGenerationProfile, _ = json.Marshal(profile)
	imageMedia, err := studioDramaMediaFromDetail(platformclient.ModelDetail{Model: image, CapabilityRevision: "cap-1", ConnectionRevision: 7})
	if err != nil {
		t.Fatal(err)
	}
	video := studioNativeFixtureModel(t, "modelark.video")
	video.ModelName = "video-model"
	video.MediaGenerationProfile = json.RawMessage(strings.ReplaceAll(string(video.MediaGenerationProfile), "image-model", "video-model"))
	_ = json.Unmarshal(video.MediaGenerationProfile, &profile)
	profile["variants"].([]any)[0].(map[string]any)["media_generation_v1"] = true
	video.MediaGenerationProfile, _ = json.Marshal(profile)
	videoMedia, err := studioDramaMediaFromDetail(platformclient.ModelDetail{Model: video, CapabilityRevision: "cap-1", ConnectionRevision: 7})
	if err != nil {
		t.Fatal(err)
	}
	choice := func(name string) DramaModelChoice {
		return DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: name}
	}
	settings := (DramaSettings{Models: DramaModels{Image: choice(image.ModelName), Video: choice(video.ModelName)}, ReviewMode: DramaReviewAuto, MediaMode: DramaMediaManual, VideoContinuity: DramaContinuityParallel}).normalized()
	settings.AspectRatio = "16:9"
	settings.VideoResolution = "720p"
	settings.Storyboard.SegmentMode = "fixed"
	settings.Storyboard.SegmentSeconds = 4
	project := model.Project{ID: "preview-project", UserID: "1", Name: "Synthetic preview", AspectRatio: "16:9"}
	if product == model.ProjectHomeDrama {
		project.Type, project.HomeSite = model.ProjectTypeShortDrama, product
	}
	production := model.DramaProduction{ProjectID: project.ID, UserID: "1", Status: model.DramaStatusWaiting, Revision: 3, SettingsJSON: encodeDramaSettings(settings), PlanDone: true}
	cast := model.DramaCast{ID: "preview-cast", ProjectID: project.ID, Kind: "character", Name: "甲", Appearance: "灰色外套", Revision: 2, ImageStatus: model.DramaMediaDraft}
	for _, entity := range []any{&project, &production} {
		if err := db.Create(entity).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		episode := model.DramaEpisode{ID: fmt.Sprintf("preview-episode-%d", i), ProjectID: project.ID, Number: i + 1, Stage: model.DramaEpisodeVideo, Revision: 5}
		segment := model.DramaSegment{ID: fmt.Sprintf("preview-segment-%d", i), ProjectID: project.ID, EpisodeID: episode.ID, SegmentIndex: 0, Revision: 7, PromptStatus: model.DramaMediaReady, VideoPrompt: "人物从房间走向门口", PromptSeconds: 4}
		shot := model.DramaShot{ID: fmt.Sprintf("preview-shot-%d", i), ProjectID: project.ID, EpisodeID: episode.ID, Position: 0, SegmentIndex: 0, DurationMs: 4000, Action: "走向门口", CastIDsJSON: "[]", PropIDsJSON: "[]"}
		for _, entity := range []any{&episode, &segment, &shot} {
			if err := db.Create(entity).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	authority := studioDramaAuthority{BudgetID: "pool-original", MaxPoints: "1000", StartID: "start-original", Payer: "1", Workspace: "personal-1", Product: product, Expires: time.Now().Add(time.Hour).Unix(), Media: map[string]studioDramaMediaModel{image.ModelName: imageMedia, video.ModelName: videoMedia}}
	envelope, err := s.encryptStudioValue(authority)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := s.encryptSettingSecret("exb_" + strings.Repeat("a", 48))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.StudioExecution{UserID: "1", TaskID: project.ID, CommandID: "drama:start-original", State: "drama", EnvelopeEncrypted: envelope, AuthorizationEncrypted: grant}).Error; err != nil {
		t.Fatal(err)
	}
	req := DramaActionPreviewRequest{Operation: "cast.regenerate", Target: DramaActionTarget{CastID: cast.ID}, ExpectedProductionRevision: &production.Revision, ExpectedRevision: &cast.Revision, DispatchPolicy: DramaDispatchSelectedOnly}
	return s, db, platformclient.SessionContext{Host: "studio.example.test", Origin: "https://studio.example.test", Cookie: "fixture=preview"}, provider, req
}

func TestStudioDramaActionPreviewReadOnlyQuoteAndOriginalPool(t *testing.T) {
	s, db, session, provider, req := newDramaPreviewFixture(t)
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Allowed || preview.PreviewID == "" || preview.Pricing.QuotedPoints == nil || *preview.Pricing.QuotedPoints != "400" || preview.Budget.RemainingPoints != "600" || !preview.CanAdmitAllAtOnce {
		t.Fatalf("preview=%+v", preview)
	}
	for _, entity := range []any{&model.Task{}, &model.DramaJob{}, &model.DramaCommand{}} {
		var count int64
		if err := db.Model(entity).Where("project_id = ?", "preview-project").Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("preview wrote %T count=%d %v", entity, count, err)
		}
	}
	if provider.otherWrites.Load() != 0 || provider.quotes.Load() != 1 {
		t.Fatal("preview escaped read-only SDK path")
	}
}

func TestStudioDramaPreviewedActionReplayAndPriceChange(t *testing.T) {
	s, db, session, provider, req := newDramaPreviewFixture(t)
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	input := ExecuteDramaActionRequest{DramaActionPreviewRequest: req, CommandID: "generate-original", PreviewID: preview.PreviewID}
	provider.changed.Store(true)
	if _, err = s.ExecutePreviewedDramaAction(t.Context(), session, "1", "preview-project", input); err == nil {
		t.Fatal("changed price accepted")
	}
	var count int64
	db.Model(&model.DramaJob{}).Count(&count)
	if count != 0 {
		t.Fatal("stale preview created job")
	}
	provider.changed.Store(false)
	rejected, err := s.GetStudioDramaCommand(t.Context(), session, "1", input.CommandID, "preview-project")
	if err != nil || rejected.State != model.DramaCommandRejected {
		t.Fatalf("stale preview has no definitive receipt: %+v %v", rejected, err)
	}
	input.CommandID = "generate-fresh-after-rejection"
	receipt, err := s.ExecutePreviewedDramaAction(t.Context(), session, "1", "preview-project", input)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.State != model.DramaCommandAccepted || receipt.Replayed {
		t.Fatalf("receipt=%+v", receipt)
	}
	before := provider.quotes.Load()
	provider.changed.Store(true)
	replay, err := s.ExecutePreviewedDramaAction(t.Context(), session, "1", "preview-project", input)
	if err != nil || !replay.Replayed || string(replay.Result) != string(receipt.Result) || provider.quotes.Load() != before {
		t.Fatalf("original replay=%+v %v", replay, err)
	}
	db.Model(&model.DramaJob{}).Count(&count)
	if count != 1 {
		t.Fatal("duplicate job")
	}
	var job model.DramaJob
	db.First(&job)
	var payload dramaRevisionPayload
	_ = json.Unmarshal([]byte(job.PayloadJSON), &payload)
	if payload.PreviewBinding == nil || payload.PreviewBinding.PriceVersion != "price-1" {
		t.Fatal("job lost frozen provider versions")
	}
	if provider.otherWrites.Load() != 0 {
		t.Fatal("queue submitted model")
	}
}

func TestStudioDramaPreviewUnavailableAndRevisionRemainProtected(t *testing.T) {
	s, _, session, provider, req := newDramaPreviewFixture(t)
	provider.unavailable.Store(true)
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Allowed || preview.PreviewID != "" || preview.Pricing.QuotedPoints != nil || preview.Pricing.State != "unavailable" {
		t.Fatalf("unknown price became zero: %+v", preview)
	}
	provider.unavailable.Store(false)
	preview, err = s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	category := "改动"
	if _, err = s.UpdateDramaCast("1", "preview-project", "preview-cast", UpdateDramaCastRequest{Category: &category, ExpectedRevision: req.ExpectedRevision}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ExecutePreviewedDramaAction(t.Context(), session, "1", "preview-project", ExecuteDramaActionRequest{DramaActionPreviewRequest: req, CommandID: "stale-cast", PreviewID: preview.PreviewID}); err == nil {
		t.Fatal("stale cast applied")
	}
	req.Operation = "episode.rewrite"
	if _, err = s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", req); err == nil {
		t.Fatal("unsupported operation silently accepted")
	}
}

func TestStudioDramaSegmentPreviewUsesExecutionCompiler(t *testing.T) {
	s, db, session, provider, _ := newDramaPreviewFixture(t)
	p := int64(3)
	e := int64(5)
	req := DramaActionPreviewRequest{Operation: "segment.generate", Target: DramaActionTarget{EpisodeID: "preview-episode-0", Segments: []int{0}}, Input: DramaActionPreviewInput{OnlySelected: true}, ExpectedProductionRevision: &p, ExpectedEpisodeRevision: &e, ExpectedSegments: []DramaActionSegmentVersion{{ID: "preview-segment-0", Index: 0, Revision: 7}}, DispatchPolicy: DramaDispatchSelectedOnly}
	preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Allowed {
		t.Fatalf("not allowed: %+v", preview)
	}
	_, err = s.ExecutePreviewedDramaAction(t.Context(), session, "1", "preview-project", ExecuteDramaActionRequest{DramaActionPreviewRequest: req, CommandID: "segment-original", PreviewID: preview.PreviewID})
	if err != nil {
		t.Fatal(err)
	}
	var jobs []model.DramaJob
	db.Find(&jobs)
	if len(jobs) != 1 || jobs[0].ShotID != "preview-segment-0" || !jobs[0].RunWhilePaused {
		t.Fatalf("scope: %+v", jobs)
	}
	var other model.DramaSegment
	db.First(&other, "id = ?", "preview-segment-1")
	if other.VideoStatus != "" {
		t.Fatal("unselected episode released")
	}
	if provider.otherWrites.Load() != 0 {
		t.Fatal("preview/queue generated upstream")
	}
}

func TestStudioDramaPreviewBindingUsesPinnedResourceNotTemporaryURL(t *testing.T) {
	s, db, _, _, _ := newDramaPreviewFixture(t)
	if err := db.AutoMigrate(&model.StudioMaterialReference{}); err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{ID: "stable-ref", UserID: "1", Provider: "platform", Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png", Size: 12, Width: 16, Height: 16, PublicURL: "https://cdn.example.test/file?token=first"}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.StudioMaterialReference{ResourceID: resource.ID, UserID: "1", AssetID: "asset", VersionID: "version-1", FileID: "file"}).Error; err != nil {
		t.Fatal(err)
	}
	selected, err := platformintegration.SelectModel(studioNativeFixtureModel(t, "modelark.video"), "choice")
	if err != nil {
		t.Fatal(err)
	}
	selected.GenerationV1 = true
	one := int64(1)
	selected.NativeRequest.References = []platformintegration.NativeReferenceSlot{{ID: "first", Pointer: "/content", Role: "first_frame", Transport: "content-array", MinItems: &one, MaxItems: &one, MIMETypes: []string{"image/png"}}}
	media := studioDramaMediaModel{Variants: []platformintegration.ModelSelection{selected}, CapRevision: "cap-1", Connection: 7}
	req := CreateTaskRequest{Type: "canvas_video", Model: selected.Name, Prompt: "连续片段", Input: map[string]any{"config": map[string]any{"channelId": StudioPlatformChannelID, "videoSeconds": "4", "size": "16:9", "vquality": "720p", "videoGenerateAudio": "false"}, "referenceImages": []any{map[string]any{"storageKey": "resource:stable-ref", "role": "first_frame"}}}}
	original := dramaPreviewHash(req.Input)
	_, first, err := s.compileStudioDramaMedia(t.Context(), "1", req, media)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&resource).Update("public_url", "https://cdn.example.test/file?token=second").Error; err != nil {
		t.Fatal(err)
	}
	_, second, err := s.compileStudioDramaMedia(t.Context(), "1", req, media)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) || strings.Contains(string(first), "token=") || original != dramaPreviewHash(req.Input) {
		t.Fatal("temporary access or compilation mutated stable request")
	}
	if err := db.Model(&model.StudioMaterialReference{}).Where("resource_id = ?", resource.ID).Update("version_id", "version-2").Error; err != nil {
		t.Fatal(err)
	}
	_, third, err := s.compileStudioDramaMedia(t.Context(), "1", req, media)
	if err != nil {
		t.Fatal(err)
	}
	if string(third) == string(first) {
		t.Fatal("fixed resource version change did not invalidate body")
	}
}

func TestStudioDramaPreviewWorkerRejectsChangedCompiledContract(t *testing.T) {
	s, _, session, _, req := newDramaPreviewFixture(t)
	scope, err := s.studioDramaCommandScope(t.Context(), session, "1")
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := s.prepareStudioDramaAction(t.Context(), session, scope, "preview-project", req)
	if err != nil {
		t.Fatal(err)
	}
	input, _, err := prepared.Run.castImageTask(&model.DramaJob{ProjectID: "preview-project", CastID: "preview-cast"}, prepared.Cast)
	if err != nil {
		t.Fatal(err)
	}
	media := prepared.Run.platformRun.Media[input.Model]
	selected, body, err := s.compileStudioDramaMedia(t.Context(), "1", input, media)
	if err != nil {
		t.Fatal(err)
	}
	binding := prepared.Bindings[prepared.Cast.ID]
	payload, _ := json.Marshal(dramaRevisionPayload{PreviewBinding: &binding})
	job := model.DramaJob{PayloadJSON: string(payload)}
	if err := validateDramaPreviewDispatch(&job, selected, body, media); err != nil {
		t.Fatal(err)
	}
	if err := validateDramaPreviewDispatch(&job, selected, append(body, ' '), media); err == nil {
		t.Fatal("changed native input accepted")
	}
	selected.Price.Version = "price-2"
	if err := validateDramaPreviewDispatch(&job, selected, body, media); err == nil {
		t.Fatal("changed price accepted")
	}
}

func TestStudioDramaPreviewRechecksBudgetAndRuntimeStateInTransaction(t *testing.T) {
	for _, mutation := range []string{"released", "cast_busy", "continue"} {
		t.Run(mutation, func(t *testing.T) {
			s, db, session, provider, req := newDramaPreviewFixture(t)
			if mutation == "continue" {
				if err := db.Model(&model.DramaProduction{}).Where("project_id = ?", "preview-project").UpdateColumn("status", model.DramaStatusCompleted).Error; err != nil {
					t.Fatal(err)
				}
			}
			preview, err := s.PreviewStudioDramaAction(t.Context(), session, "1", "preview-project", req)
			if err != nil {
				t.Fatal(err)
			}
			provider.afterBalance.Store(func() {
				switch mutation {
				case "released":
					db.Model(&model.StudioExecution{}).Where("task_id = ?", "preview-project").UpdateColumn("released", true)
				case "cast_busy":
					db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").UpdateColumn("image_status", model.DramaMediaRunning)
				case "continue":
					db.Model(&model.DramaProduction{}).Where("project_id = ?", "preview-project").UpdateColumn("status", model.DramaStatusRunning)
				}
			})
			_, err = s.ExecutePreviewedDramaAction(t.Context(), session, "1", "preview-project", ExecuteDramaActionRequest{DramaActionPreviewRequest: req, CommandID: "runtime-change", PreviewID: preview.PreviewID})
			var count int64
			db.Model(&model.DramaJob{}).Count(&count)
			if mutation == "continue" {
				if err != nil {
					t.Fatal(err)
				}
				var job model.DramaJob
				db.First(&job)
				var current model.DramaProduction
				db.First(&current, "project_id = ?", "preview-project")
				// selected_only stays scoped to the confirmed job even when the
				// production changes to running during admission.
				if count != 1 || !job.RunWhilePaused || job.CastID != "preview-cast" || current.Status != model.DramaStatusRunning {
					t.Fatalf("continued project overwritten: count=%d job=%+v current=%+v", count, job, current)
				}
			} else if err == nil || count != 0 {
				t.Fatalf("late state must refuse: count=%d err=%v", count, err)
			} else {
				receipt, e := s.GetStudioDramaCommand(t.Context(), session, "1", "runtime-change", "preview-project")
				if e != nil || receipt.State != model.DramaCommandRejected {
					t.Fatalf("transaction callback refusal not queryable: %+v %v", receipt, e)
				}
			}
		})
	}
}
