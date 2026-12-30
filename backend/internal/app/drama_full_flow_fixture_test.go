package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/catalogtest"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/production"
	"yingce/backend/internal/testdb"
)

const fullDramaGrant = "exb_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type fullDramaProvider struct {
	t                                                  *testing.T
	mu                                                 sync.Mutex
	catalog                                            []byte
	objects                                            map[string][]byte
	assets                                             map[string]platformclient.Asset
	bindings                                           map[string]platformclient.Binding
	uploads                                            map[string]platformclient.UploadSession
	uploadInputs                                       map[string]platformclient.UploadCreate
	media                                              map[string]platformclient.MediaCommand
	text                                               map[string][]byte
	textKinds                                          map[string]int
	mediaKinds                                         map[string]int
	postCounts                                         map[string]int
	objectURL                                          string
	video, final, pixels                               []byte
	project, start, maxPoints                          string
	issues, materialIssues, reads, uploadPuts, unknown int
	quotes                                             int
}

type fullDramaFixture struct {
	s                             *Service
	db                            *gorm.DB
	provider                      *fullDramaProvider
	session                       platformclient.SessionContext
	project                       string
	restartedText, restartedMedia bool
}

func fullDramaCatalog(t *testing.T) []byte {
	t.Helper()
	imageModel := dramaCanvasMediaModel(t, "image")
	imageModel.ModelName = "fixture-image"
	var profile map[string]any
	if err := json.Unmarshal(imageModel.MediaGenerationProfile, &profile); err != nil {
		t.Fatal(err)
	}
	variant := profile["variants"].([]any)[0].(map[string]any)
	native := variant["native_request_variant"].(map[string]any)
	props := native["request_schema"].(map[string]any)["properties"].(map[string]any)
	props["model"] = map[string]any{"const": "fixture-image"}
	for key, schema := range map[string]any{"size": map[string]any{"type": "string", "enum": []string{"16:9"}}, "n": map[string]any{"type": "integer", "minimum": 1, "maximum": 1}} {
		props[key] = schema
		variant["specifications_schema"].(map[string]any)["properties"].(map[string]any)["/"+key] = schema
		variant["parameter_bindings"].(map[string]any)["/"+key] = "/" + key
	}
	native["defaults"].(map[string]any)["size"] = "16:9"
	variant["defaults"].(map[string]any)["/size"] = "16:9"
	imageModel.MediaGenerationProfile, _ = json.Marshal(profile)
	videoModel := dramaCanvasMediaModel(t, "video")
	videoModel.ModelName = "fixture-video"
	if err := json.Unmarshal(videoModel.MediaGenerationProfile, &profile); err != nil {
		t.Fatal(err)
	}
	variant = profile["variants"].([]any)[0].(map[string]any)
	native = variant["native_request_variant"].(map[string]any)
	native["request_schema"].(map[string]any)["properties"].(map[string]any)["model"] = map[string]any{"const": "fixture-video"}
	delete(native["request_schema"].(map[string]any), "allOf")
	native["native_reference_inputs"] = []any{map[string]any{"id": "images", "pointer": "/content", "role": "reference_image", "transport": "content-array", "min_items": 0, "max_items": 6, "mime_types": []string{"image/png"}}}
	videoModel.MediaGenerationProfile, _ = json.Marshal(profile)
	text := platformclient.Model{ModelName: "fixture-text", ModelType: "text", InvocationStatus: "published_text", SupportedProtocols: []string{"openai-chat"}, Price: json.RawMessage(`{"status":"available","version":"price-1"}`), Content: json.RawMessage(`{"text_capability":{"context_window_tokens":64000,"max_output_tokens":16000,"max_images":0,"max_image_bytes":0}}`)}
	raw, err := json.Marshal(map[string]any{"success": true, "data": map[string]any{"items": []platformclient.Model{text, imageModel, videoModel}}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func newFullDramaFixture(t *testing.T) *fullDramaFixture {
	t.Helper()
	s, db, _, _ := creationTestService(t)
	if err := db.AutoMigrate(&model.DramaCommand{}, &model.StudioExecution{}, &model.StudioMaterialAuthority{}, &model.StudioMaterialUpload{}, &model.StudioMaterialReference{}); err != nil {
		t.Fatal(err)
	}
	p := &fullDramaProvider{t: t, catalog: fullDramaCatalog(t), objects: map[string][]byte{}, assets: map[string]platformclient.Asset{}, bindings: map[string]platformclient.Binding{}, uploads: map[string]platformclient.UploadSession{}, uploadInputs: map[string]platformclient.UploadCreate{}, media: map[string]platformclient.MediaCommand{}, text: map[string][]byte{}, textKinds: map[string]int{}, mediaKinds: map[string]int{}, postCounts: map[string]int{}}
	canvas := image.NewNRGBA(image.Rect(0, 0, 1280, 720))
	for y := 0; y < 720; y++ {
		for x := 0; x < 1280; x++ {
			canvas.SetNRGBA(x, y, color.NRGBA{R: 80, G: 130, B: 160, A: 255})
		}
	}
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, canvas); err != nil {
		t.Fatal(err)
	}
	p.pixels = pixels.Bytes()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal("full drama fixture requires ffmpeg: ", err)
	}
	path := filepath.Join(t.TempDir(), "synthetic.mp4")
	cmd := exec.CommandContext(t.Context(), ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=0x5082a0:s=1280x720:r=12", "-t", "8", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-an", "-y", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synthetic MP4: %s %v", output, err)
	}
	p.video, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	finalPath := filepath.Join(filepath.Dir(path), "final.mp4")
	cmd = exec.CommandContext(t.Context(), ffmpeg, "-hide_banner", "-loglevel", "error", "-stream_loop", "1", "-i", path, "-t", "16", "-c", "copy", "-y", finalPath)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synthetic final MP4: %s %v", output, err)
	}
	p.final, err = os.ReadFile(finalPath)
	if err != nil {
		t.Fatal(err)
	}
	if duration := probeMediaDurationMs(finalPath); duration != 16000 {
		t.Fatalf("final fixture duration=%d", duration)
	}
	object := httptest.NewTLSServer(http.HandlerFunc(p.serveObject))
	p.objectURL = object.URL
	t.Cleanup(object.Close)
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	transport := OutboundHTTPClient(time.Second).Transport.(*http.Transport)
	oldTLS := transport.TLSClientConfig
	transport.TLSClientConfig = &tls.Config{RootCAs: object.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs}
	t.Cleanup(func() { transport.CloseIdleConnections(); transport.TLSClientConfig = oldTLS })
	api := httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(api.Close)
	env := map[string]string{
		"STUDIO_PLATFORM_PRODUCT":         model.ProjectHomeDrama,
		"STUDIO_PLATFORM_ORIGIN":          api.URL,
		"STUDIO_PLATFORM_PRODUCT_KEY":     "fixture-only",
		"STUDIO_PUBLIC_ORIGIN":            "https://drama.example.test",
		"STUDIO_PLATFORM_SESSION_HOSTS":   "drama.example.test",
		"STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://drama.example.test",
	}
	s.studioPlatform, err = platformintegration.NewGatewayFromEnv(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"STUDIO_NATIVE_WORKSPACE_DRAFTS", "STUDIO_NATIVE_PAID_GENERATION", "STUDIO_DRAMA_RUN_BUDGET_ENABLED"} {
		t.Setenv(name, "true")
	}
	testdb.UseRedis(t)
	s.coordinator, err = platform.NewCoordinator()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.coordinator.Redis().Close() })
	f := &fullDramaFixture{s: s, db: db, provider: p, session: platformclient.SessionContext{Host: "drama.example.test", Origin: "https://drama.example.test", Cookie: "fixture=full-drama"}}
	f.restart()
	if _, err := f.s.StudioAuthorizeMaterials(t.Context(), &model.User{ID: "1", PlatformAuthenticated: true, PlatformSessionID: "full-fixture-session"}, f.session); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fullDramaFixture) restart() {
	f.s = &Service{repo: f.s.repo, dataDir: f.s.dataDir, studioPlatform: f.s.studioPlatform, coordinator: f.s.coordinator, disablePiRuntime: true, activeCancels: map[string]context.CancelFunc{}}
	// Execute the real ffmpeg/download/upload callback synchronously; no media,
	// task, parsing, result or generation implementation is replaced.
	f.s.dramaBackgroundRunner = func(fn func()) bool { fn(); return true }
}

func (p *fullDramaProvider) serveObject(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r.Header.Get("Cookie") != "" || r.Header.Get("X-Platform-Material-Authorization") != "" || r.Header.Get("X-Platform-Execution-Authorization") != "" {
		p.t.Error("credential leaked to object fixture")
	}
	id := strings.TrimPrefix(r.URL.Path, "/")
	if r.Method == http.MethodPut {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			p.t.Error(err)
			w.WriteHeader(500)
			return
		}
		p.objects[id] = body
		p.uploadPuts++
		w.Header().Set("ETag", "fixture-etag")
		return
	}
	body, ok := p.objects[id]
	if !ok {
		p.t.Errorf("missing object %s", id)
		w.WriteHeader(404)
		return
	}
	w.Write(body)
}

func (p *fullDramaProvider) serve(w http.ResponseWriter, r *http.Request) {
	if catalogtest.Route(r.URL.Path) {
		catalogtest.Write(p.t, w, r, p.catalog)
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	reply := func(value any) {
		if err := json.NewEncoder(w).Encode(value); err != nil {
			p.t.Error(err)
		}
	}
	wrapped := func(value any) { reply(map[string]any{"success": true, "data": value}) }
	path := r.URL.Path
	switch path {
	case "/api/platform/v1/me/workspace-selection":
		wrapped(platformclient.WorkspaceSelection{ActorUserID: 1, State: "unset"})
		return
	case "/api/platform/v1/me/workspaces":
		wrapped(platformclient.WorkspacePage{PersonalWorkspaceID: "personal-1"})
		return
	case "/api/platform/v1/workspaces/personal-1/context":
		wrapped(platformclient.WorkspaceContext{ID: "personal-1", Kind: "personal", Status: "active", ActorUserID: 1, Actions: []string{"workspace:read"}})
		return
	case "/api/platform/v1/materials/authorization":
		p.materialIssues++
		reply(platformclient.MaterialAuthorization{Authorization: "mat1.full.fixture", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)})
		return
	case "/api/platform/v1/execution-authorizations":
		var request struct {
			Task   string                   `json:"task_reference"`
			Budget platformclient.RunBudget `json:"run_budget"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			p.t.Error(err)
		}
		p.issues++
		p.project, p.start, p.maxPoints = request.Task, request.Budget.StartCommandID, request.Budget.MaxPoints
		if request.Budget.ObjectID != request.Task || p.start == "" || p.maxPoints == "" {
			p.t.Errorf("invalid root budget intent: %+v", request)
		}
		reply(platformclient.ExecutionAuthorization{AuthorizationID: fullDramaGrant, Product: model.ProjectHomeDrama, TaskReference: request.Task, RunBudgetID: "full-budget", ExpiresAt: time.Now().Add(time.Hour).Unix()})
		return
	case "/internal/relay/run-budget":
		reply(platformclient.RunBudgetBalance{ID: "full-budget", ObjectID: p.project, StartCommandID: p.start, MaxPoints: p.maxPoints, SpentPoints: "0", HeldPoints: "0", RemainingPoints: p.maxPoints})
		return
	case "/api/platform/v1/products/drama/media/price-preview":
		if r.Header.Get("Cookie") != "fixture=full-drama" || r.Header.Get("X-Platform-Execution-Authorization") != "" {
			p.t.Error("price preview requires original session, not a model grant")
		}
		var input platformclient.MediaPriceEstimateRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			p.t.Error(err)
		}
		kind := "image"
		if input.Model == "fixture-video" {
			kind = "video"
		}
		if input.Model != "fixture-image" && input.Model != "fixture-video" || input.VariantID != "choice" || input.ExpectedPriceVersion != "price-1" || input.ExpectedCapabilityRevision != strings.Repeat("a", 64) || input.ExpectedConnectionRevision != 7 || len(input.NativeRequest) == 0 {
			p.t.Errorf("invalid price request model=%s variant=%s", input.Model, input.VariantID)
			w.WriteHeader(409)
			return
		}
		points := "1"
		p.quotes++
		wrapped(platformclient.MediaPriceEstimate{State: "available", Model: input.Model, ModelType: kind, VariantID: input.VariantID, PriceVersion: input.ExpectedPriceVersion, CapabilityRevision: input.ExpectedCapabilityRevision, ConnectionRevision: input.ExpectedConnectionRevision, Points: &points, Unit: "points"})
		return
	case "/internal/relay/chat/completions":
		p.assertExecution(r)
		id := r.Header.Get("X-Platform-Text-Request-Id")
		body, _ := io.ReadAll(r.Body)
		p.postCounts[id]++
		if id == "" {
			p.t.Error("text missing original request ID")
		}
		if _, exists := p.text[id]; !exists {
			var input struct {
				Messages []struct {
					Role    string
					Content string
				}
				Stream bool
				Max    int `json:"max_tokens"`
			}
			if err := json.Unmarshal(body, &input); err != nil {
				p.t.Error(err)
			}
			if input.Stream || input.Max != 16000 {
				p.t.Errorf("text contract deviated stream=%v max=%d", input.Stream, input.Max)
			}
			system := ""
			for _, message := range input.Messages {
				if message.Role == "system" {
					system += message.Content
				}
			}
			kind, text := fullDramaTextReply(system)
			if kind == "unknown" {
				p.t.Errorf("unrecognized native text stage: %.120s", system)
			}
			p.textKinds[kind]++
			p.text[id], _ = json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}, "finish_reason": "stop"}}, "usage": map[string]any{"prompt_tokens": 50, "completion_tokens": 100}})
		}
		w.Write(p.text[id])
		return
	}
	if strings.HasSuffix(path, "/release") {
		reply(map[string]bool{"released": true})
		return
	}
	if path == "/internal/products/v1/media-generations" && r.Method == http.MethodPost {
		p.assertExecution(r)
		var command platformclient.MediaCommand
		if err := json.NewDecoder(r.Body).Decode(&command); err != nil {
			p.t.Error(err)
		}
		p.postCounts[command.RequestID]++
		if command.ProjectID != p.project || command.ProductTaskID != p.project || command.RequestID == "" || command.Consumption == nil || command.Consumption.WalletMaxPoints != "" {
			p.t.Errorf("media left original budget: %+v", command)
		}
		if prior, ok := p.media[command.RequestID]; ok {
			if !bytes.Equal(prior.NativeRequest, command.NativeRequest) {
				p.t.Error("request ID reused with different native body")
			}
		} else {
			kind := "image"
			data := p.pixels
			mime := "image/png"
			duration := int64(0)
			if command.Model == "fixture-video" {
				kind, data, mime, duration = "video", p.video, "video/mp4", 8000
				if strings.Count(string(command.NativeRequest), "material://") != 3 {
					p.t.Errorf("segment video did not carry its three original asset references: %s", command.NativeRequest)
				}
			}
			p.mediaKinds[kind]++
			p.media[command.RequestID] = command
			id := "asset-" + command.RequestID
			p.objects[id] = data
			p.assets[id] = p.asset(id, kind, mime, data, duration)
		}
		reply(platformclient.MediaGeneration{RequestID: command.RequestID, TaskID: "provider-" + command.RequestID, Revision: 1, ExecutionState: "accepted", FundsState: "not_applicable", Outputs: []platformclient.MediaGenerationOutput{}})
		return
	}
	if strings.HasPrefix(path, "/internal/products/v1/media-generations/") && r.Method == http.MethodGet {
		p.assertExecution(r)
		id := strings.TrimPrefix(path, "/internal/products/v1/media-generations/")
		command, ok := p.media[id]
		if !ok {
			p.t.Errorf("read lost original request %s", id)
			w.WriteHeader(404)
			return
		}
		p.reads++
		a := p.assets["asset-"+command.RequestID]
		size, _ := strconv.ParseInt(a.File.ByteLength, 10, 64)
		reply(platformclient.MediaGeneration{RequestID: id, TaskID: "provider-" + id, Revision: 2, ExecutionState: "succeeded", FundsState: "not_applicable", SettledPoints: "0", Outputs: []platformclient.MediaGenerationOutput{{Index: 0, Kind: a.Kind, ContentState: "ready", PreviewState: "unavailable", MaterialState: "saved", AssetID: a.AssetID, VersionID: a.Version.VersionID, FileID: a.File.FileID, SHA256: a.File.SHA256, Owner: &a.Owner, MIMEType: a.File.ContentType, Bytes: size, Width: 1280, Height: 720, DurationMS: a.File.DurationMs}}})
		return
	}
	browserMaterial := strings.HasPrefix(path, "/api/platform/v1/materials/")
	if browserMaterial {
		path = strings.Replace(path, "/api/platform/v1/materials/", "/internal/materials/", 1)
	}
	if strings.HasPrefix(path, "/internal/materials/") {
		if browserMaterial {
			if r.Header.Get("Cookie") != "fixture=full-drama" || r.Header.Get("X-Platform-Execution-Authorization") != "" {
				p.t.Error("browser upload has wrong identity")
			}
		} else if r.Header.Get("Cookie") != "" || r.Header.Get("X-Platform-Material-Authorization") != "mat1.full.fixture" && r.Header.Get("X-Platform-Execution-Authorization") != fullDramaGrant {
			p.t.Error("wrong material authority")
		}
		switch {
		case path == "/internal/materials/bindings":
			w.WriteHeader(404)
			return
		case strings.HasPrefix(path, "/internal/materials/assets/") && strings.HasSuffix(path, "/bindings"):
			assetID := strings.TrimSuffix(strings.TrimPrefix(path, "/internal/materials/assets/"), "/bindings")
			a, ok := p.assets[assetID]
			if !ok {
				p.t.Errorf("bind unknown asset %s", assetID)
				w.WriteHeader(404)
				return
			}
			var input platformclient.BindingRequest
			_ = json.NewDecoder(r.Body).Decode(&input)
			id := "binding-" + input.TargetID
			binding := platformclient.Binding{BindingID: id, AssetID: assetID, VersionID: a.Version.VersionID, TargetApp: model.ProjectHomeDrama, TargetType: input.TargetType, TargetID: input.TargetID, Slot: input.Slot, State: "pending"}
			p.bindings[id] = binding
			reply(binding)
			return
		case strings.HasPrefix(path, "/internal/materials/bindings/") && strings.HasSuffix(path, "/confirm"):
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/internal/materials/bindings/"), "/confirm")
			binding := p.bindings[id]
			binding.State = "active"
			p.bindings[id] = binding
			reply(binding)
			return
		case path == "/internal/materials/access":
			var input platformclient.AccessRequest
			_ = json.NewDecoder(r.Body).Decode(&input)
			results := []platformclient.AccessResult{}
			for _, item := range input.Items {
				a, ok := p.assets[item.AssetID]
				if !ok {
					p.t.Error("access unknown asset")
				}
				results = append(results, platformclient.AccessResult{ItemID: item.ItemID, Status: "ready", AssetID: a.AssetID, VersionID: a.Version.VersionID, FileID: a.File.FileID, RequestedVariant: "original", ActualVariant: "original", Revision: "file-1", URL: p.objectURL + "/" + a.AssetID, ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339), RefreshAt: time.Now().Add(time.Minute * 30).Format(time.RFC3339)})
			}
			reply(platformclient.AccessResponse{Protocol: platformclient.MaterialsProtocol, Results: results})
			return
		case path == "/internal/materials/upload-sessions" && r.Method == http.MethodPost:
			var input platformclient.UploadCreate
			_ = json.NewDecoder(r.Body).Decode(&input)
			id := "upload-" + input.CommandID
			upload, ok := p.uploads[id]
			if !ok {
				upload = platformclient.UploadSession{Protocol: platformclient.MaterialsProtocol, UploadID: id, CommandID: input.CommandID, State: "awaiting_upload", ByteLength: input.ByteLength, PartSize: input.ByteLength, Tickets: []platformclient.UploadTicket{{PartNumber: 1, Method: "PUT", URL: p.objectURL + "/" + id, ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)}}}
				p.uploads[id] = upload
				p.uploadInputs[id] = input
			}
			reply(upload)
			return
		case strings.HasPrefix(path, "/internal/materials/upload-sessions/"):
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/internal/materials/upload-sessions/"), "/complete")
			upload, ok := p.uploads[id]
			if !ok {
				p.t.Error("unknown upload")
				w.WriteHeader(404)
				return
			}
			if strings.HasSuffix(path, "/complete") {
				data := p.objects[id]
				if len(data) == 0 {
					p.t.Error("tail upload missing bytes")
				}
				kind, mime, duration := "image", p.uploadInputs[id].ContentType, int64(0)
				if mime == "video/mp4" {
					kind, duration = "video", 16000
				}
				a := p.asset("asset-"+id, kind, mime, data, duration)
				p.assets[a.AssetID] = a
				p.objects[a.AssetID] = data
				upload.State, upload.Asset = "ready", &a
				p.uploads[id] = upload
			}
			reply(upload)
			return
		}
	}
	p.unknown++
	p.t.Errorf("unexpected full-flow HTTP %s %s", r.Method, path)
	w.WriteHeader(500)
}

func (p *fullDramaProvider) asset(id, kind, mime string, data []byte, duration int64) platformclient.Asset {
	return platformclient.Asset{AssetID: id, Owner: platformclient.MaterialOwner{Kind: "account", ID: "1"}, Kind: kind, State: "ready", CurrentVersionID: "version-" + id, Version: platformclient.AssetVersion{AssetID: id, VersionID: "version-" + id, FileID: "file-" + id}, File: platformclient.AssetFile{FileID: "file-" + id, State: "ready", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), ByteLength: strconv.Itoa(len(data)), ContentType: mime, Width: 1280, Height: 720, DurationMs: duration}}
}

func (p *fullDramaProvider) assertExecution(r *http.Request) {
	if r.Header.Get("X-Platform-Execution-Authorization") != fullDramaGrant || r.Header.Get("Cookie") != "" {
		p.t.Error("generation escaped original EXB or used session")
	}
}

func fullDramaTextReply(system string) (string, string) {
	switch {
	case strings.Contains(system, "本集资产清单"):
		return "episode_assets", `{"characters":[{"name":"甲","appearance":"黑发青年，灰色外套"}],"props":[{"name":"信封","appearance":"白色纸信封"}],"scenes":[{"name":"车站","appearance":"明亮开阔的候车大厅"}]}`
	case strings.Contains(system, "作品圣经"):
		return "bible", `{"logline":"合成车站交接","visualRules":"日光清晰","characters":[{"name":"甲","appearance":"黑发青年，灰色外套"}],"props":[{"name":"信封","appearance":"白色纸信封"}],"scenes":[{"name":"车站","appearance":"明亮开阔的候车大厅"}]}`
	case strings.Contains(system, "尚未写清外貌的新角色"):
		return "cast_extract", `{"characters":[],"props":[],"scenes":[]}`
	case strings.Contains(system, "整段视频提示词"):
		return "prompt", "第1段视频《合成车站》\n8秒｜16:9｜写实电影感｜中文对白｜无字幕｜3个主镜头\n【视觉与首帧】\n明亮的车站大厅，甲穿灰色外套，手拿白色信封站在门前。\n【00.00—02.00秒｜镜头一】\n近景，甲低声说：“出发。”\n【02.00—05.00秒｜镜头二】\n特写，甲缓缓抬起白色信封。\n【05.00—08.00秒｜镜头三】\n中景，镜头跟随甲走向车站大门，保留脚步声与环境声。"
	case strings.Contains(system, "短剧导演兼分镜师"):
		shots := make([]production.ScriptShot, 0, 6)
		for range 2 {
			for i, duration := range []float64{2, 3, 3} {
				shot := production.ScriptShot{Scene: "车站", Characters: []string{"甲"}, Props: []string{"信封"}, Action: []string{"甲准备出发", "甲举起信封", "甲走向大门"}[i], ShotSize: "近景", ImagePrompt: "甲在车站拿着信封", DurationSeconds: duration}
				if i == 0 {
					shot.Speaker, shot.Dialogue = "甲", "出发。"
				}
				shots = append(shots, shot)
			}
		}
		raw, _ := json.Marshal(map[string]any{"shots": shots})
		return "script", string(raw)
	}
	return "unknown", ""
}

func (p *fullDramaProvider) modelCount(kind string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.mediaKinds[kind] + p.textKinds[kind]
}

func (p *fullDramaProvider) admissionCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.issues
}

func (p *fullDramaProvider) modelTotal() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.media) + len(p.text)
}

func (f *fullDramaFixture) draft(t *testing.T, media, review string) CreateDramaRequest {
	t.Helper()
	choice := func(name string) DramaModelChoice {
		return DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: name}
	}
	req := CreateDramaRequest{CommandID: "full-save", Name: "Synthetic " + media + " " + review, SourceFormat: "script", EpisodeMode: DramaEpisodeModeChapter, Chapters: []DramaChapterInput{{Title: "第一集", Text: "车站，日。甲拿起信封。甲：出发。"}, {Title: "第二集", Text: "车站，日。甲举起信封。甲：出发。"}}, BudgetMicrocredits: 1000 * 1000000, Draft: &DramaDraftForm{SourceText: "合成两集剧本", StartCommandID: "full-start"}, Settings: DramaSettings{Models: DramaModels{Text: choice("fixture-text"), Image: choice("fixture-image"), Video: choice("fixture-video")}, MediaMode: media, ReviewMode: review, VideoContinuity: DramaContinuityParallel, VideoResolution: "720p"}}
	req.Settings.AspectRatio = "16:9"
	req.Settings.Storyboard = production.StoryboardSettings{SegmentMode: production.SegmentFixed, SegmentSeconds: 8, Pacing: production.PacingFast}
	return req
}
