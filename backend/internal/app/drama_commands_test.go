package app

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	"yingce/backend/internal/platform"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/testdb"
)

type dramaCommandProvider struct {
	catalog         atomic.Value
	mediaKind       atomic.Value
	mediaPosts      atomic.Int64
	mediaReads      atomic.Int64
	mediaCommand    atomic.Value
	mediaSuccess    atomic.Bool
	bindings        atomic.Int64
	confirmBindings atomic.Int64
	bound           atomic.Value
	releases        atomic.Int64
	releaseFails    atomic.Bool
	workspace       atomic.Value
	budget          atomic.Value
	textReply       atomic.Value
	textBody        atomic.Value
	textID          atomic.Value
	textHash        atomic.Value
	textUnknown     atomic.Bool
	textPosts       atomic.Int64
	textReads       atomic.Int64
	issues          atomic.Int64
	unexpected      atomic.Int64
}

func newDramaCommandTestService(t *testing.T) (*Service, *gorm.DB, platformclient.SessionContext, *dramaCommandProvider) {
	t.Helper()
	return newDramaCommandTestServiceForProduct(t, "studio")
}

func newDramaCommandTestServiceForProduct(t *testing.T, product string) (*Service, *gorm.DB, platformclient.SessionContext, *dramaCommandProvider) {
	t.Helper()
	s, db, _, _ := creationTestService(t)
	if err := db.AutoMigrate(&model.DramaCommand{}, &model.StudioExecution{}); err != nil {
		t.Fatal(err)
	}
	provider := &dramaCommandProvider{}
	provider.workspace.Store("personal-1")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		workspace := provider.workspace.Load().(string)
		if catalogtest.Route(r.URL.Path) && provider.catalog.Load() != nil {
			catalogtest.Write(t, w, r, []byte(provider.catalog.Load().(string)))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/release") {
			provider.releases.Add(1)
			if provider.releaseFails.Load() {
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(204)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/internal/materials/") && provider.mediaSuccess.Load() {
			if r.Header.Get("X-Platform-Execution-Authorization") != "exb_"+strings.Repeat("a", 48) || r.Header.Get("Cookie") != "" {
				t.Error("material adoption escaped root EXB")
			}
			switch {
			case r.URL.Path == "/internal/materials/bindings":
				w.WriteHeader(404)
				_, _ = io.WriteString(w, `{"error":"not_found"}`)
				return
			case strings.HasSuffix(r.URL.Path, "/bindings") && r.Method == "POST":
				provider.bindings.Add(1)
				var req platformclient.BindingRequest
				_ = json.NewDecoder(r.Body).Decode(&req)
				kind := provider.mediaKind.Load().(string)
				binding := platformclient.Binding{BindingID: "binding-" + kind, AssetID: "result-" + kind, VersionID: "version-" + kind, TargetApp: product, TargetType: req.TargetType, TargetID: req.TargetID, Slot: req.Slot, State: "pending"}
				provider.bound.Store(binding)
				_ = json.NewEncoder(w).Encode(binding)
				return
			case strings.HasSuffix(r.URL.Path, "/confirm"):
				provider.confirmBindings.Add(1)
				binding := provider.bound.Load().(platformclient.Binding)
				binding.State = "active"
				_ = json.NewEncoder(w).Encode(binding)
				return
			}
		}
		if strings.HasSuffix(r.URL.Path, "/media/consumption-preview") && provider.mediaKind.Load() != nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": platformclient.ConsumptionPreview{CapabilityRevision: strings.Repeat("a", 64), ConnectionRevision: 7, Model: "image-model", ModelType: provider.mediaKind.Load().(string), PriceVersion: "price-1", CombinationSupported: true, Allowed: true, WalletPoints: "1"}})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/internal/products/v1/media-generations") && provider.mediaKind.Load() != nil {
			if r.Header.Get("X-Platform-Execution-Authorization") != "exb_"+strings.Repeat("a", 48) || r.Header.Get("Cookie") != "" {
				t.Error("managed media escaped EXB or used browser cookie")
			}
			if r.Method == "POST" {
				provider.mediaPosts.Add(1)
				var command platformclient.MediaCommand
				_ = json.NewDecoder(r.Body).Decode(&command)
				provider.mediaCommand.Store(command)
				_ = json.NewEncoder(w).Encode(platformclient.MediaGeneration{RequestID: command.RequestID, TaskID: "media-original", Revision: 1, ExecutionState: "accepted", FundsState: "reserved", Outputs: []platformclient.MediaGenerationOutput{}})
				return
			}
			provider.mediaReads.Add(1)
			command := provider.mediaCommand.Load().(platformclient.MediaCommand)
			if provider.mediaSuccess.Load() {
				kind := provider.mediaKind.Load().(string)
				mime := "image/png"
				duration := int64(0)
				if kind == "video" {
					mime = "video/mp4"
					duration = 4000
				}
				output := platformclient.MediaGenerationOutput{Index: 0, Kind: kind, ContentState: "ready", PreviewState: "unavailable", MaterialState: "saved", AssetID: "result-" + kind, VersionID: "version-" + kind, FileID: "file-" + kind, SHA256: strings.Repeat("b", 64), Owner: &platformclient.MaterialOwner{Kind: "account", ID: "1"}, MIMEType: mime, Bytes: 512, Width: 1280, Height: 720, DurationMS: duration}
				_ = json.NewEncoder(w).Encode(platformclient.MediaGeneration{RequestID: command.RequestID, TaskID: "media-original", Revision: 2, ExecutionState: "succeeded", FundsState: "settled", SettledPoints: "1", Outputs: []platformclient.MediaGenerationOutput{output}})
				return
			}
			_ = json.NewEncoder(w).Encode(platformclient.MediaGeneration{RequestID: command.RequestID, TaskID: "media-original", Revision: 2, ExecutionState: "failed", FundsState: "settled", SettledPoints: "1", Outputs: []platformclient.MediaGenerationOutput{}})
			return
		}
		var data any
		switch r.URL.Path {
		case "/api/platform/v1/account/summary":
			data = platformclient.AccountSummary{Version: platformclient.AccountSummaryVersion, Product: product, User: platformclient.User{ID: 1, Status: 1}, Workspace: platformclient.WorkspaceContext{ID: workspace, Kind: "personal", Status: "active", ActorUserID: 1, Actions: []string{"workspace:read"}}}
		case "/api/platform/v1/me/workspace-selection":
			data = platformclient.WorkspaceSelection{ActorUserID: 1, State: "unset"}
		case "/api/platform/v1/me/workspaces":
			data = platformclient.WorkspacePage{PersonalWorkspaceID: workspace}
		case "/api/platform/v1/workspaces/" + workspace + "/context":
			data = platformclient.WorkspaceContext{ID: workspace, Kind: "personal", Status: "active", ActorUserID: 1, Actions: []string{"workspace:read"}}
		case "/api/platform/v1/products/" + product + "/media/price-preview":
			var req platformclient.MediaPriceEstimateRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			points := "400"
			data = platformclient.MediaPriceEstimate{State: "available", Model: req.Model, ModelType: map[bool]string{true: "video", false: "image"}[strings.Contains(req.Model, "video")], VariantID: req.VariantID, PriceVersion: req.ExpectedPriceVersion, CapabilityRevision: req.ExpectedCapabilityRevision, ConnectionRevision: req.ExpectedConnectionRevision, Points: &points, Unit: "points"}
		case "/api/platform/v1/execution-authorizations":
			provider.issues.Add(1)
			var req struct {
				Task string `json:"task_reference"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode original admission: %v", err)
			}
			_ = json.NewEncoder(w).Encode(platformclient.ExecutionAuthorization{AuthorizationID: "exb_" + strings.Repeat("a", 48), Product: product, TaskReference: req.Task, RunBudgetID: "budget-original", ExpiresAt: time.Now().Add(time.Hour).Unix()})
			return
		case "/internal/relay/run-budget":
			value := provider.budget.Load()
			if value == nil {
				provider.unexpected.Add(1)
				http.Error(w, "budget fixture not configured", 500)
				return
			}
			_ = json.NewEncoder(w).Encode(value)
			return
		case "/internal/relay/chat/completions":
			provider.textPosts.Add(1)
			body, _ := io.ReadAll(r.Body)
			provider.textBody.Store(string(body))
			provider.textID.Store(r.Header.Get("X-Platform-Text-Request-Id"))
			provider.textHash.Store(fmt.Sprintf("%x", sha256.Sum256(append([]byte("openai-chat\x00"), body...))))
			if r.Header.Get("X-Platform-Execution-Authorization") != "exb_"+strings.Repeat("a", 48) {
				t.Error("text escaped original EXB")
			}
			if provider.textUnknown.Load() {
				w.WriteHeader(202)
				return
			}
			_, _ = io.WriteString(w, provider.textReply.Load().(string))
			return
		default:
			if strings.HasPrefix(r.URL.Path, "/internal/relay/text-requests/") && provider.textID.Load() != nil {
				provider.textReads.Add(1)
				id := strings.TrimPrefix(r.URL.Path, "/internal/relay/text-requests/")
				if id != provider.textID.Load().(string) || r.Header.Get("X-Platform-Execution-Authorization") != "exb_"+strings.Repeat("a", 48) {
					t.Error("text recovery lost original ID/EXB")
				}
				data = platformclient.TextRecovery{Version: "oceanway.text-request.v1", RequestID: id, TaskID: "text_" + id, Protocol: "openai-chat", Fingerprint: provider.textHash.Load().(string), Status: "ready", Ready: true, Response: json.RawMessage(provider.textReply.Load().(string))}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
				return
			}
			provider.unexpected.Add(1)
			t.Logf("unexpected fixture request: %s %s", r.Method, r.URL.Path)
			http.Error(w, "new catalog or execution must not be called", http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data})
	}))
	t.Cleanup(server.Close)
	env := map[string]string{"STUDIO_PLATFORM_PRODUCT": product, "STUDIO_PLATFORM_ORIGIN": server.URL, "STUDIO_PLATFORM_PRODUCT_KEY": "fixture-only", "STUDIO_PUBLIC_ORIGIN": "https://studio.example.test", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.example.test", "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.example.test"}
	gateway, err := platformintegration.NewGatewayFromEnv(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	s.studioPlatform = gateway
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	testdb.UseRedis(t)
	s.coordinator, err = platform.NewCoordinator()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.coordinator.Redis().Close() })
	return s, db, platformclient.SessionContext{Host: "studio.example.test", Origin: "https://studio.example.test", Cookie: "fixture=1"}, provider
}

func dramaCommandDraftRequest(command string) CreateDramaRequest {
	return CreateDramaRequest{CommandID: command, Name: "command draft", SourceFormat: "script", EpisodeMode: DramaEpisodeModeChapter,
		Chapters: []DramaChapterInput{{Title: "第一集", Text: "甲：合成草稿。"}, {Title: "第二集", Text: "乙：继续。"}},
		Settings: DramaSettings{Models: fakeDramaModels, MediaMode: DramaMediaManual, ReviewMode: DramaReviewEvery},
		Draft:    &DramaDraftForm{SourceText: "合成草稿", StartCommandID: "start-original"}, BudgetMicrocredits: 100000000,
	}
}

func TestStudioDramaDraftCommandReplayAndRevision(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	req := dramaCommandDraftRequest("draft-original")
	created, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", req)
	if err != nil {
		t.Fatal(err)
	}
	if created.Project.ID == "" || created.Command.Replayed || created.Command.State != model.DramaCommandApplied {
		t.Fatalf("created=%+v", created.Command)
	}
	query, err := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, "")
	if err != nil || query.ProjectID != created.Project.ID {
		t.Fatalf("first response lost query=%+v err=%v", query, err)
	}
	replayed, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", req)
	if err != nil || !replayed.Command.Replayed || replayed.Project.ID != created.Project.ID {
		t.Fatalf("replayed=%+v err=%v", replayed.Command, err)
	}
	revision := created.Production.Revision
	save := req
	save.CommandID = "save-original"
	save.Name = "saved draft"
	save.ExpectedRevision = &revision
	saved, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", created.Project.ID, save)
	if err != nil || saved.Production.Revision != revision+1 {
		t.Fatalf("saved=%+v err=%v", saved.Command, err)
	}
	// Replaying the completed save must bypass the now-stale expectedRevision.
	replayed, err = s.SaveStudioDramaDraftCommand(t.Context(), session, "1", created.Project.ID, save)
	if err != nil || !replayed.Command.Replayed || replayed.Production.Revision != revision+1 {
		t.Fatalf("save replay=%+v err=%v", replayed.Command, err)
	}
	conflict := save
	conflict.CommandID = "save-stale"
	conflict.Name = "stale overwrite"
	_, err = s.SaveStudioDramaDraftCommand(t.Context(), session, "1", created.Project.ID, conflict)
	assertDramaCommandReason(t, err, "drama_revision_conflict")
	changed := req
	changed.Name = "different"
	_, err = s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", changed)
	assertDramaCommandReason(t, err, "drama_command_intent_conflict")
	var count int64
	if err = db.Model(&model.DramaProduction{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("duplicate work count=%d err=%v", count, err)
	}
	if provider.issues.Load() != 0 || provider.unexpected.Load() != 0 {
		t.Fatalf("draft caused calls issue=%d unexpected=%d", provider.issues.Load(), provider.unexpected.Load())
	}
}

func TestStudioDramaCommandScopeIsolation(t *testing.T) {
	s, _, session, provider := newDramaCommandTestService(t)
	req := dramaCommandDraftRequest("scoped-command")
	created, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", req)
	if err != nil {
		t.Fatal(err)
	}
	provider.workspace.Store("personal-other")
	_, err = s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, "")
	assertSkillRuntimeStatus(t, err, 404)
	_, err = s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", req)
	assertDramaCommandReason(t, err, "drama_command_intent_conflict")
	for _, scope := range []dramaCommandScope{{Owner: "2", Product: "studio", Workspace: "personal-1"}, {Owner: "1", Product: "drama", Workspace: "personal-1"}} {
		_, err = s.dramaCommandReceipt(t.Context(), scope, req.CommandID, created.Project.ID)
		assertSkillRuntimeStatus(t, err, 404)
	}
}

func TestStudioDramaCreateCastCommandReplayDoesNotGenerate(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	created, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", dramaCommandDraftRequest("cast-work"))
	if err != nil {
		t.Fatal(err)
	}
	req := CreateDramaCastCommandRequest{CommandID: "cast-first", CreateDramaCastRequest: CreateDramaCastRequest{Kind: "character", Name: "合成人物", Appearance: "灰色短发"}}
	first, err := s.CreateStudioDramaCastCommand(t.Context(), session, "1", created.Project.ID, req)
	if err != nil || first.ImageStatus != model.DramaMediaDraft || first.Command.Replayed {
		t.Fatalf("first cast=%+v err=%v", first, err)
	}
	replay, err := s.CreateStudioDramaCastCommand(t.Context(), session, "1", created.Project.ID, req)
	if err != nil || !replay.Command.Replayed || replay.ID != first.ID {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	changed := req
	changed.Appearance = "different"
	_, err = s.CreateStudioDramaCastCommand(t.Context(), session, "1", created.Project.ID, changed)
	assertDramaCommandReason(t, err, "drama_command_intent_conflict")
	var casts, jobs int64
	if err = db.Model(&model.DramaCast{}).Where("project_id = ?", created.Project.ID).Count(&casts).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Model(&model.DramaJob{}).Where("project_id = ?", created.Project.ID).Count(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	if casts != 1 || jobs != 0 || provider.issues.Load() != 0 || provider.unexpected.Load() != 0 {
		t.Fatalf("create duplicated or generated: casts=%d jobs=%d issue=%d other=%d", casts, jobs, provider.issues.Load(), provider.unexpected.Load())
	}
}

func TestStudioDramaDraftValidationHasDurableRejection(t *testing.T) {
	s, _, session, _ := newDramaCommandTestService(t)
	invalid := dramaCommandDraftRequest("invalid-create")
	invalid.Name = ""
	_, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", invalid)
	assertSkillRuntimeStatus(t, err, 400)
	receipt, err := s.GetStudioDramaCommand(t.Context(), session, "1", invalid.CommandID, "")
	if err != nil || receipt.State != model.DramaCommandRejected || receipt.ProjectID != "" {
		t.Fatalf("first create rejection=%+v %v", receipt, err)
	}
	good := dramaCommandDraftRequest("valid-create")
	created, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", good)
	if err != nil {
		t.Fatal(err)
	}
	save := good
	save.CommandID = "invalid-save"
	old := int64(0)
	save.ExpectedRevision = &old
	_, err = s.SaveStudioDramaDraftCommand(t.Context(), session, "1", created.Project.ID, save)
	assertDramaCommandReason(t, err, "drama_revision_conflict")
	receipt, err = s.GetStudioDramaCommand(t.Context(), session, "1", save.CommandID, created.Project.ID)
	if err != nil || receipt.State != model.DramaCommandRejected {
		t.Fatalf("save rejection=%+v %v", receipt, err)
	}
}

func TestStudioDramaStartRejectsOnlyBeforeExternalAdmission(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	req := dramaCommandDraftRequest("start-no-budget")
	req.Start = true
	req.BudgetMicrocredits = 0
	_, err := s.StartStudioDramaCommand(t.Context(), session, "1", "", req)
	assertSkillRuntimeStatus(t, err, 400)
	receipt, err := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, "")
	if err != nil || receipt.State != model.DramaCommandRejected || provider.issues.Load() != 0 {
		t.Fatalf("preissue rejection=%+v %v", receipt, err)
	}
	// Once the original EXB intent exists, even a hard current error cannot prove
	// external non-admission. Retain original admitting state and never new pool.
	req = dramaCommandDraftRequest("external-start")
	req.Start = true
	id := studioTaskID("1", "drama:"+req.CommandID)
	raw, _ := json.Marshal(req)
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	a := studioDramaAuthority{Payer: "1", Product: "studio", Workspace: "personal-1", StartID: req.CommandID, MaxPoints: "100"}
	enc, err := s.encryptStudioValue(a)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.StudioExecution{TaskID: id, UserID: "1", CommandID: "drama:" + req.CommandID, IntentHash: hash, State: "drama_admitting", EnvelopeEncrypted: enc}).Error; err != nil {
		t.Fatal(err)
	}
	changed := req
	changed.Name = "different"
	_, err = s.StartStudioDramaCommand(t.Context(), session, "1", "", changed)
	assertSkillRuntimeStatus(t, err, 409)
	receipt, err = s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, "")
	if err != nil || receipt.State != model.DramaCommandAdmitting || provider.issues.Load() != 0 {
		t.Fatalf("unknown external admission was rejected: %+v %v", receipt, err)
	}
}

func TestStudioDramaAdmittingCommandRecoversFrozenRoot(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	req := dramaCommandDraftRequest("original-start")
	req.Start = true
	req.Draft = nil
	id := studioTaskID("1", "drama:"+req.CommandID)
	raw, _ := json.Marshal(req)
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	authority := studioDramaAuthority{Payer: "1", Product: "studio", Workspace: "personal-1", StartID: req.CommandID, MaxPoints: "100", VideoName: "original-video"}
	encrypted, err := s.encryptStudioValue(authority)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&model.StudioExecution{TaskID: id, UserID: "1", CommandID: "drama:" + req.CommandID, IntentHash: hash, State: "drama_admitting", EnvelopeEncrypted: encrypted}).Error; err != nil {
		t.Fatal(err)
	}
	// Lookup works before any Project exists and submits neither model nor EXB.
	before, err := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, "")
	if err != nil || before.State != model.DramaCommandAdmitting || before.ProjectID != id {
		t.Fatalf("admitting=%+v %v", before, err)
	}
	if provider.issues.Load() != 0 {
		t.Fatal("GET issued execution")
	}
	started, err := s.StartStudioDramaCommand(t.Context(), session, "1", "", req)
	if err != nil {
		t.Fatal(err)
	}
	if started.Project.ID != id || started.Command.State != model.DramaCommandAccepted {
		t.Fatalf("started=%+v", started.Command)
	}
	// No catalog service is available and the new-admission switches are closed.
	// Recovery still returns the original accepted work without another issuance.
	replayed, err := s.StartStudioDramaCommand(t.Context(), session, "1", "", req)
	if err != nil || !replayed.Command.Replayed || replayed.Project.ID != id {
		t.Fatalf("replayed=%+v %v", replayed.Command, err)
	}
	if provider.issues.Load() != 1 || provider.unexpected.Load() != 0 {
		t.Fatalf("original issuance=%d catalog/model=%d", provider.issues.Load(), provider.unexpected.Load())
	}
	root, err := s.repo.StudioExecution("1", id)
	if err != nil || root.State != "drama" {
		t.Fatalf("root=%+v %v", root, err)
	}
	var kept studioDramaAuthority
	if err = s.decryptStudioValue(root.EnvelopeEncrypted, &kept); err != nil || kept.VideoName != "original-video" {
		t.Fatalf("frozen choice lost: %+v %v", kept, err)
	}
}

func assertDramaCommandReason(t *testing.T, err error, reason ErrorReason) {
	t.Helper()
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Reason != reason {
		t.Fatalf("error=%v want reason=%s", err, reason)
	}
}
