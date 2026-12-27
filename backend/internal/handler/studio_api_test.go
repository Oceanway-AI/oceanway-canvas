package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
	"yingce/backend/internal/testdb"

	"github.com/gin-gonic/gin"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"yingce/backend/internal/catalogtest"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type studioFixture struct {
	router           *gin.Engine
	db               *gorm.DB
	svc              *service.Service
	dataDir          string
	admin            bool
	unavailable      bool
	revoked          bool
	rotate           bool
	mu               sync.Mutex
	requests         int
	catalog          string
	catalogCalls     int
	fullCatalogCalls int
	avatar           string
	account          http.HandlerFunc
	navigation       http.HandlerFunc
	workspace        http.HandlerFunc
	materials        http.HandlerFunc
	delivery         http.HandlerFunc
	execution        http.HandlerFunc
	picker           http.HandlerFunc
	restart          func()
}

func newStudioFixture(t *testing.T) *studioFixture {
	t.Helper()
	return newStudioFixtureWithBase(t, "")
}

func newStudioFixtureWithBase(t *testing.T, base string) *studioFixture {
	return newStudioFixtureWithProduct(t, base, "studio")
}

func newStudioFixtureWithProduct(t *testing.T, base, product string) *studioFixture {
	t.Helper()
	testdb.UseRedis(t)
	gin.SetMode(gin.TestMode)
	f := &studioFixture{}
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		f.mu.Unlock()
		if f.picker != nil && r.URL.Path == "/api/platform/v1/products/"+product+"/model-catalog/media-snapshot" {
			f.picker(w, r)
			return
		}
		if f.delivery != nil && strings.HasPrefix(r.URL.Path, "/api/platform/v1/media-previews/") {
			f.delivery(w, r)
			return
		}
		if r.URL.Path == "/api/platform/v1/account/console-navigation" && f.navigation != nil {
			f.navigation(w, r)
			return
		}
		if r.URL.Path == "/api/platform/v1/account/summary" && f.account != nil {
			f.account(w, r)
			return
		}
		if f.workspace != nil && (strings.HasPrefix(r.URL.Path, "/api/platform/v1/me/workspace") || strings.HasPrefix(r.URL.Path, "/api/platform/v1/workspaces/")) {
			f.workspace(w, r)
			return
		}
		if f.execution != nil && !catalogtest.Route(r.URL.Path) && (strings.HasPrefix(r.URL.Path, "/internal/products/v1/media-generations") || strings.HasPrefix(r.URL.Path, "/internal/relay/") || strings.HasPrefix(r.URL.Path, "/internal/materials/") || strings.HasPrefix(r.URL.Path, "/api/platform/v1/execution-authorizations") || strings.HasSuffix(r.URL.Path, "/media/consumption-preview") || strings.HasSuffix(r.URL.Path, "/media/price-preview") || r.Header.Get("X-Platform-Execution-Authorization") != "") {
			f.execution(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/platform/v1/materials/") && f.materials != nil {
			if r.Header.Get("X-Platform-Product-Key") != "fixture.secret" || r.Header.Get("Cookie") == "" || r.Header.Get("X-Oceanway-Materials-Version") != "2" {
				t.Error("material request missing account/product/version authority")
			}
			f.materials(w, r)
			return
		}
		if catalogtest.Route(r.URL.Path) {
			f.mu.Lock()
			f.catalogCalls++
			if strings.HasSuffix(r.URL.Path, "/models") {
				f.fullCatalogCalls++
			}
			f.mu.Unlock()
			worker := strings.HasPrefix(r.URL.Path, "/internal/relay/")
			if r.Header.Get("X-Platform-Product-Key") != "fixture.secret" || !worker && r.Header.Get("Cookie") == "" || worker && (r.Header.Get("Cookie") != "" || r.Header.Get("X-Platform-Execution-Authorization") == "") {
				t.Error("catalog did not carry both product and current account authority")
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Add("Set-Cookie", "catalog_nonce=next; Secure; HttpOnly")
			if f.unavailable {
				w.WriteHeader(503)
				return
			}
			catalogtest.Write(t, w, r, []byte(f.catalog))
			return
		}
		if r.Header.Get("X-Platform-Product-Key") != "" {
			t.Error("identity request received product key")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/platform/v1/auth/login-return" {
			callback := r.URL.Query().Get("return_url")
			_ = json.NewEncoder(w).Encode(gin.H{"success": true, "data": gin.H{"return_url": callback, "login_path": "/login?return=" + url.QueryEscape(callback)}})
			return
		}
		if f.unavailable {
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"success":false,"message":"private.upstream.secret"}`))
			return
		}
		if r.URL.Path == "/api/platform/v1/logout" {
			if r.Header.Get("Origin") != "https://studio.example.test" {
				t.Error("logout origin lost")
			}
			http.SetCookie(w, &http.Cookie{Name: "platform_session", Value: "", MaxAge: -1, Path: "/"})
			_, _ = w.Write([]byte(`{"success":true,"data":{"revoked_sid":"sid"}}`))
			return
		}
		id := 0
		sid := "reference-only"
		cookie, _ := r.Cookie("platform_session")
		if cookie == nil {
			cookie = &http.Cookie{}
		}
		switch cookie.Value {
		case "alice", "alice-other-session":
			id = 101
			if cookie.Value == "alice-other-session" {
				sid = "another-session"
			}
		case "bob":
			id = 202
		}
		if id == 0 || f.revoked {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"success":false}`))
			return
		}
		roles := []string{}
		if f.admin {
			roles = append(roles, "studio:admin")
		}
		if f.rotate {
			w.Header().Add("Set-Cookie", "platform_session=rotated; Secure; HttpOnly")
			w.Header().Add("Set-Cookie", "nonce=next; Secure; HttpOnly")
		}
		_ = json.NewEncoder(w).Encode(gin.H{"success": true, "data": gin.H{"user": gin.H{"id": id, "username": "same-name", "display_name": "Platform user", "avatar_url": f.avatar, "status": 1, "role": 100}, "session": gin.H{"sid": sid}, "product_roles": roles}})
	}))
	t.Cleanup(platform.Close)
	env := map[string]string{"STUDIO_PLATFORM_ORIGIN": platform.URL, "STUDIO_PLATFORM_PRODUCT_KEY": "fixture.secret", "STUDIO_PUBLIC_ORIGIN": "https://studio.example.test", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.example.test", "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.example.test"}
	env["STUDIO_PUBLIC_BASE_PATH"] = base
	env["STUDIO_PLATFORM_PRODUCT"] = product
	if base != "" {
		env["STUDIO_PLATFORM_BROWSER_ORIGIN"] = "https://console.example.test"
	}
	gateway, err := platformintegration.NewGatewayFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	db, err := testdb.Open(t, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	f.db = db
	dataDir := t.TempDir()
	f.dataDir = dataDir
	f.svc, err = service.NewStudio(repository.NewStudio(db), dataDir, gateway)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.svc.Close() })
	ConfigureRuntime(f.svc)
	f.router = gin.New()
	if err := RegisterStudioAPI(f.router.Group("/api"), f.svc); err != nil {
		t.Fatal(err)
	}
	f.router.NoRoute(StudioUnavailableRoute)
	f.restart = func() {
		t.Helper()
		if err := f.svc.Close(); err != nil {
			t.Fatal(err)
		}
		f.svc, err = service.NewStudio(repository.NewStudio(db), dataDir, gateway)
		if err != nil {
			t.Fatal(err)
		}
		ConfigureRuntime(f.svc)
	}
	return f
}

func TestStudioCatalogUsesPlatformAndNeverLocalChannels(t *testing.T) {
	f := newStudioFixture(t)
	f.catalog = `{"success":true,"data":{"items":[{"id":41,"model_name":"exact-text-model","model_type":"text","invocation_status":"published_text","supported_protocols":["openai-chat"],"price":{"status":"available","mode":"ratio","version":"price-1","rate_unit":"million_tokens","rates":{"input":"1.23456789","output":"0"}},"content":{"display_name":"模型显示名称"}},{"id":42,"model_name":"draft-image","model_type":"image","invocation_status":"price_only","price":{"status":"available","version":"price-2"}}]}}`
	w := f.request(t, "GET", "/api/model-catalog", "platform_session=alice", "", 200)
	var result struct {
		Data struct {
			Source   string `json:"source"`
			Channels []struct {
				Models []struct {
					ModelKey  string          `json:"modelKey"`
					Available bool            `json:"available"`
					Platform  json.RawMessage `json:"platform"`
				} `json:"models"`
			} `json:"channels"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Data.Source != "platform" || len(result.Data.Channels) != 1 || len(result.Data.Channels[0].Models) != 2 {
		t.Fatalf("catalog: %s", w.Body.String())
	}
	models := result.Data.Channels[0].Models
	if models[0].ModelKey != "exact-text-model" || !models[0].Available || models[1].Available {
		t.Fatal("platform availability/model identity lost")
	}
	if !strings.Contains(string(models[0].Platform), `"1.23456789"`) {
		t.Fatal("exact published price lost")
	}
	if len(w.Header().Values("Set-Cookie")) != 1 {
		t.Fatal("catalog cookie update lost")
	}
	if f.catalogCalls != 1 {
		t.Fatal("catalog bypassed SDK")
	}
	f.request(t, "GET", "/api/model-catalog", "", "", 401)
	if f.catalogCalls != 1 {
		t.Fatal("anonymous catalog reached product API")
	}
	f.unavailable = true
	f.request(t, "GET", "/api/model-catalog", "platform_session=alice", "", 503)
}

func (f *studioFixture) request(t *testing.T, method, path, cookie, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	return f.requestWithHeaders(t, method, path, cookie, body, status, nil)
}

func (f *studioFixture) requestWithHeaders(t *testing.T, method, path, cookie, body string, status int, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "https://studio.example.test"+path, strings.NewReader(body))
	r.Header.Set("Cookie", cookie)
	r.Header.Set("Origin", "https://studio.example.test")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Studio-Identity-Version", "platform-id-v1")
	actor := "101"
	if strings.Contains(cookie, "bob") {
		actor = "202"
	}
	r.Header.Set("X-Studio-Actor-ID", actor)
	for key, value := range headers {
		r.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s status=%d want=%d body=%s", method, path, w.Code, status, w.Body.String())
	}
	return w
}

func TestStudioReleaseSurfaceRejectsUnconnectedCapabilities(t *testing.T) {
	f := newStudioFixture(t)
	f.admin = true
	if err := f.db.Save(&model.SystemSetting{Key: "feature_availability", ValueJSON: `{"shortDramaEnabled":true,"ecommerceEnabled":true,"ecommerceVideoEnabled":true,"imageWorkbenchEnabled":true,"videoWorkbenchEnabled":true,"pluginCenterEnabled":true,"systemPluginsVisibleToUsers":true,"inspirationSourcesVisible":true,"timelineTranscriptionEnabled":true,"creditsEnabled":true,"customChannelsEnabled":true}`}).Error; err != nil {
		t.Fatal(err)
	}
	w := f.request(t, "GET", "/api/features", "platform_session=alice", "", 200)
	var envelope struct {
		Data struct {
			Features map[string]json.RawMessage `json:"features"`
		} `json:"data"`
	}
	if json.Unmarshal(w.Body.Bytes(), &envelope) != nil {
		t.Fatal("invalid features response")
	}
	features := envelope.Data.Features
	if _, exists := features["creditsEnabled"]; exists {
		t.Fatal("retired local credits feature exposed")
	}
	for _, name := range []string{"shortDramaEnabled", "ecommerceEnabled", "ecommerceVideoEnabled", "imageWorkbenchEnabled", "videoWorkbenchEnabled", "pluginCenterEnabled", "systemPluginsVisibleToUsers", "inspirationSourcesVisible", "timelineTranscriptionEnabled", "customChannelsEnabled"} {
		if string(features[name]) != "false" {
			t.Errorf("unconnected feature advertised: %s=%s", name, features[name])
		}
	}
	for _, endpoint := range []struct{ method, path string }{{"POST", "/api/canvas-projects/canvas-1/share"}, {"GET", "/api/canvas-projects/canvas-1/share"}, {"GET", "/api/public/canvas-shares/unknown"}, {"GET", "/api/public/canvas-shares/unknown/resources/resource-1/file"}} {
		f.request(t, endpoint.method, endpoint.path, "platform_session=alice", "{}", 501)
	}
	f.request(t, "GET", "/api/public/canvas-shares/unknown/resources/resource-1/file", "", "", 501)
	var count int64
	if err := f.db.Model(&model.CanvasShare{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("unexpected share writes: count=%d err=%v", count, err)
	}
}

func TestStudioPersonalMemoryPersistsForPlatformUser(t *testing.T) {
	f := newStudioFixture(t)
	const path = "/api/agent/memory"
	const owner = "platform_session=alice"
	const body = `{"revision":1,"entries":[{"section":"user","text":"分镜说明使用短句"}]}`
	f.request(t, "GET", path, "", "", 401)
	f.request(t, "PUT", path, "", body, 401)
	f.request(t, "PUT", path, owner, body, 200)
	read := f.request(t, "GET", path, owner, "", 200)
	if !strings.Contains(read.Body.String(), "分镜说明使用短句") {
		t.Fatal("saved memory missing on subsequent request")
	}
	f.request(t, "PUT", path, owner, body, 409)
	for _, route := range []string{path, path + "/revisions"} {
		other := f.request(t, "GET", route, "platform_session=bob", "", 200)
		if strings.Contains(other.Body.String(), "分镜说明使用短句") {
			t.Fatal("another user could read the saved memory")
		}
	}
}

func TestStudioPoseLibraryCatalogUsesPlatformIdentity(t *testing.T) {
	f := newStudioFixture(t)
	if err := f.db.Create(&model.PoseLibraryItem{ID: "standing", ExternalKey: "standing", GroupKey: "standing", Name: "自然站立", Status: model.PoseLibraryStatusReady, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	f.request(t, "GET", "/api/pose-library/poses", "", "", 401)
	f.request(t, "GET", "/api/pose-library/items/standing/image", "", "", 401)
	list := f.request(t, "GET", "/api/pose-library/poses", "platform_session=alice", "", 200)
	if !strings.Contains(list.Body.String(), "自然站立") {
		t.Fatal("published pose missing from catalog")
	}
	f.request(t, "GET", "/api/admin/pose-library/items", "platform_session=alice", "", 501)
}

func TestStudioPlatformLoginCanvasPersistenceAndIsolation(t *testing.T) {
	f := newStudioFixture(t)
	f.rotate = true
	w := f.request(t, "GET", "/api/auth/session", "platform_session=alice", "", 200)
	if len(w.Header().Values("Set-Cookie")) != 2 {
		t.Fatal("lost rotated cookies")
	}
	if strings.Contains(w.Body.String(), `"role":`) || strings.Contains(w.Body.String(), `"content:manage"`) {
		t.Fatal("numeric Platform role exposed local role or granted product authority")
	}
	f.rotate = false
	for i := 0; i < 2; i++ {
		f.request(t, "GET", "/api/auth/session", "platform_session=alice", "", 200)
	}
	if f.db.Migrator().HasTable(&model.User{}) {
		t.Fatal("Studio initialized a local account table")
	}
	body := `{"mutationId":"create-1","operations":[{"type":"create_canvas","id":"canvas-1","patch":{"title":"平台画布"}}]}`
	f.request(t, "PATCH", "/api/canvas-projects/canvas-1/operations", "platform_session=alice", body, 200)
	read := f.request(t, "GET", "/api/canvas-projects/canvas-1", "platform_session=alice", "", 200)
	if !strings.Contains(read.Body.String(), "平台画布") {
		t.Fatal("canvas not persisted")
	}
	f.request(t, "GET", "/api/canvas-projects/canvas-1", "platform_session=bob", "", 404)
	f.request(t, "GET", "/api/canvas-projects/canvas-1", "", "", 401)
	f.request(t, "POST", "/api/canvas-projects/canvas-1/share", "platform_session=alice", `{"expiresDays":1}`, 501)
	for _, table := range []any{"user_identities", "auth_sessions", "billing_orders"} {
		if f.db.Migrator().HasTable(table) {
			t.Fatalf("unexpected retired table %T", table)
		}
	}
	f.request(t, "POST", "/api/auth/logout", "platform_session=alice", "{}", 200)
}

func TestStudioCanvasSaveLargeBeforeValueKeepsConflictAndSizeLimits(t *testing.T) {
	f := newStudioFixture(t)
	route := "/api/canvas-projects/large-before/operations"
	cookie := "platform_session=alice"
	f.request(t, "PATCH", route, cookie, `{"mutationId":"create","operations":[{"type":"create_canvas","id":"large-before","patch":{"title":"手工作品"}},{"type":"create_node","node":{"id":"manual","type":"text","metadata":{"content":"保留原文"}}}]}`, 200)
	body := func(id, before string) string {
		raw, err := json.Marshal(map[string]any{"mutationId": id, "operations": []any{map[string]any{"type": "patch_node", "id": "manual", "before": map[string]any{"metadata.content": before}, "patch": map[string]any{"metadata.content": "保存后的原文"}}}})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	// A large stale baseline must reach conflict validation, never be mistaken
	// for malformed JSON, and cannot overwrite the existing manual content.
	f.request(t, "PATCH", route, cookie, body("stale", strings.Repeat("x", 9<<20)), 409)
	read := f.request(t, "GET", "/api/canvas-projects/large-before", cookie, "", 200)
	if !strings.Contains(read.Body.String(), "保留原文") {
		t.Fatal("manual content changed")
	}
	out := f.request(t, "PATCH", route, cookie, body("oversize", strings.Repeat("x", 17<<20)), 413)
	if !strings.Contains(out.Body.String(), "16 MiB") {
		t.Fatal("missing actionable size error")
	}
	f.request(t, "PATCH", route, cookie, body("save", "保留原文"), 200)
	var tasks int64
	if err := f.db.Model(&model.Task{}).Count(&tasks).Error; err != nil || tasks != 0 {
		t.Fatalf("save dispatched tasks: %d %v", tasks, err)
	}
}

func TestStudioPlatformFailureAndLegacyRoutesStayClosed(t *testing.T) {
	f := newStudioFixture(t)
	f.unavailable = true
	w := f.request(t, "GET", "/api/auth/session", "platform_session=alice", "", 503)
	if strings.Contains(w.Body.String(), "private.upstream") {
		t.Fatal("upstream details leaked")
	}
	f.unavailable = false
	for _, path := range []string{"/api/auth/register", "/api/auth/login", "/api/auth/password-reset", "/api/ai/custom", "/api/tasks/legacy/retry", "/api/payments", "/v1/chat/completions"} {
		f.request(t, "POST", path, "platform_session=alice", "{}", 501)
	}
	request := httptest.NewRequest("PATCH", "https://studio.example.test/api/canvas-projects/c/operations", strings.NewReader(`{}`))
	request.Header.Set("Cookie", "platform_session=alice")
	before := f.requests
	w = httptest.NewRecorder()
	f.router.ServeHTTP(w, request)
	if w.Code != 403 || f.requests != before {
		t.Fatal("missing Origin reached Platform")
	}
	f.request(t, "GET", "/api/auth/login-url", "", "", 200)
}

func TestStudioRoleRevocationAndRealtimeRevalidation(t *testing.T) {
	f := newStudioFixture(t)
	req := httptest.NewRequest("GET", "https://studio.example.test/api/canvas-projects/c/realtime", nil)
	req.Header.Set("Cookie", "platform_session=alice")
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = req
	f.admin = true
	user, err := currentUser(ctx, f.svc)
	if err != nil {
		t.Fatal(err)
	}
	if !user.CanStudio(model.StudioDeleteBuiltinSkill) || f.svc.RequireAdmin(user) != nil {
		t.Fatal("product role must grant only its creative actions")
	}
	var stored model.User
	if err := json.Unmarshal([]byte(`{"id":"101","role":"admin","status":"active"}`), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.CanStudio(model.StudioDeleteBuiltinSkill) || f.svc.RequireAdmin(&stored) == nil {
		t.Fatal("local role granted Platform authority")
	}
	f.admin = false
	current, err := currentUser(ctx, f.svc)
	if err != nil {
		t.Fatal(err)
	}
	if current.CanStudio(model.StudioDeleteBuiltinSkill) || f.svc.RequireAdmin(current) == nil {
		t.Fatal("role revocation ignored")
	}
	if err := revalidateCanvasSession(context.Background(), ctx, f.svc, user.ID); err != nil {
		t.Fatal(err)
	}
	f.rotate = true
	if err := revalidateCanvasSession(context.Background(), ctx, f.svc, user.ID); err == nil {
		t.Fatal("rotated session did not require HTTP refresh")
	}
	f.rotate = false
	ctx.Request.Header.Set("Cookie", "platform_session=bob")
	if err := revalidateCanvasSession(context.Background(), ctx, f.svc, user.ID); err == nil {
		t.Fatal("changed account kept realtime access")
	}
	ctx.Request.Header.Set("Cookie", "platform_session=alice")
	f.revoked = true
	if err := revalidateCanvasSession(context.Background(), ctx, f.svc, user.ID); err == nil {
		t.Fatal("revoked session kept realtime access")
	}
}

func TestStudioIdentityPreservesCancellation(t *testing.T) {
	f := newStudioFixture(t)
	request := httptest.NewRequest("GET", "https://studio.example.test/api/auth/session", nil)
	request.Header.Set("Cookie", "platform_session=alice")
	for _, deadline := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		want := context.Canceled
		if deadline {
			cancel()
			ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			want = context.DeadlineExceeded
		} else {
			cancel()
		}
		_, _, err := f.svc.StudioCurrentUser(ctx, platformintegration.Session(request))
		if !errors.Is(err, want) {
			t.Fatalf("identity cancellation lost: %v", err)
		}
		if _, err := f.svc.StudioLoginURL(ctx); !errors.Is(err, want) {
			t.Fatalf("login cancellation lost: %v", err)
		}
		cancel()
	}
	if f.requests != 0 {
		t.Fatal("cancelled request reached Platform")
	}
}
