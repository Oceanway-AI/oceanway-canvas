package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func TestStudioReadoptsMaterialAfterClearedLocalReference(t *testing.T) {
	f := newStudioFixture(t)
	asset := studioMaterialFixtureAsset()
	var mu sync.Mutex
	bindings := map[string]*platformclient.Binding{}
	commands := []string{}
	loseResponse := true
	f.materials = func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		respond := func(value any) { _ = json.NewEncoder(w).Encode(value) }
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/platform/v1/materials/assets/asset_1":
			respond(asset)
		case r.Method == "GET" && r.URL.Path == "/api/platform/v1/materials/bindings":
			binding := bindings[r.URL.Query().Get("command_id")]
			if binding == nil {
				w.WriteHeader(404)
				return
			}
			respond(binding)
		case r.Method == "POST" && r.URL.Path == "/api/platform/v1/materials/assets/asset_1/bindings":
			var in platformclient.BindingRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			if bindings[in.CommandID] == nil {
				commands = append(commands, in.CommandID)
				bindings[in.CommandID] = &platformclient.Binding{BindingID: "binding_" + in.CommandID, AssetID: asset.AssetID, VersionID: asset.Version.VersionID, TargetApp: "studio", TargetType: in.TargetType, TargetID: in.TargetID, Slot: in.Slot, State: "pending"}
			}
			if loseResponse {
				loseResponse = false
				w.WriteHeader(503)
				return
			}
			respond(bindings[in.CommandID])
		case strings.HasSuffix(r.URL.Path, "/confirm"):
			for _, binding := range bindings {
				if strings.Contains(r.URL.Path, binding.BindingID) {
					binding.State = "active"
					respond(binding)
					return
				}
			}
			w.WriteHeader(404)
		default:
			w.WriteHeader(500)
		}
	}
	body := `{"assetId":"asset_1","versionId":"version_1"}`
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", `{"assetId":"asset_1","versionId":"version_1","fileId":"wrong-file","sha256":"`+strings.Repeat("a", 64)+`"}`, 409)
	if len(commands) != 0 {
		t.Fatal("mismatched file identity created a binding")
	}
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", body, 503)
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", body, 200)
	if len(commands) != 1 {
		t.Fatal("lost response created another binding")
	}
	resourceID := bindings[commands[0]].TargetID
	bindings[commands[0]].State = "released"
	for _, table := range []any{&model.StudioMaterialReference{}, &model.Resource{}} {
		if err := f.db.Where("user_id = ?", "101").Delete(table).Error; err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", body, 200) })
	}
	wg.Wait()
	if len(commands) != 2 || bindings[commands[1]].State != "active" || bindings[commands[1]].TargetID != resourceID {
		t.Fatalf("re-adoption lost stable Resource or duplicated binding: %v", commands)
	}
	// An older failed adoption can already have a pending local row with the
	// original deterministic command. Advance it only after confirmed release.
	legacy := "studio-resource-" + resourceID
	bindings[legacy] = &platformclient.Binding{BindingID: "legacy-binding", AssetID: asset.AssetID, VersionID: asset.Version.VersionID, TargetApp: "studio", TargetType: "resource", TargetID: resourceID, Slot: "original", State: "released"}
	if err := f.db.Model(&model.StudioMaterialReference{}).Where("resource_id = ?", resourceID).Updates(map[string]any{"binding_command_id": "", "binding_id": "legacy-binding"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.Resource{}).Where("id = ?", resourceID).Update("status", model.ResourceStatusPending).Error; err != nil {
		t.Fatal(err)
	}
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", body, 200)
	if len(commands) != 3 || bindings[commands[2]].State != "active" || bindings[legacy].State != "released" {
		t.Fatal("legacy released command was reused")
	}
}

func studioMaterialFixtureAsset() platformclient.Asset {
	return platformclient.Asset{AssetID: "asset_1", Owner: platformclient.MaterialOwner{Kind: "account", ID: "101"}, Kind: "image", State: "ready", CurrentVersionID: "version_1", Version: platformclient.AssetVersion{AssetID: "asset_1", VersionID: "version_1", FileID: "file_1"}, File: platformclient.AssetFile{FileID: "file_1", SHA256: strings.Repeat("a", 64), ByteLength: "8", ContentType: "image/png", State: "ready"}}
}

func TestStudioPlaybackAccessDistinguishesPreparingFromFailure(t *testing.T) {
	f := newStudioFixture(t)
	studioLibraryResource(t, f, "video-preview")
	if err := f.db.Model(&model.Resource{}).Where("id = ?", "video-preview").Update("kind", "video").Error; err != nil {
		t.Fatal(err)
	}
	body := `[{"resourceId":"video-preview","purpose":"display"}]`
	for _, tc := range []struct {
		reason string
		code   int
	}{
		{"materials_variant_not_ready", 503},
		{"materials_variant_invalid", 422},
		{"materials_forbidden", 403},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			f.materials = func(w http.ResponseWriter, r *http.Request) {
				var req platformclient.AccessRequest
				if r.URL.Path != "/api/platform/v1/materials/access" || json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Items) != 1 || req.Items[0].Variant != "playback" {
					t.Error("expected a playback lookup")
					w.WriteHeader(400)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(platformclient.AccessResponse{Protocol: platformclient.MaterialsProtocol, Results: []platformclient.AccessResult{{ItemID: req.Items[0].ItemID, Status: "error", Error: &platformclient.MaterialError{Code: tc.reason, Retryable: tc.code == 503, RequestID: "lookup"}}}})
			}
			w := f.request(t, "POST", "/api/resources/access", "platform_session=alice", body, 200)
			var reply struct {
				Data struct {
					Items []struct {
						Error struct {
							Reason string
							Code   int
						}
					}
				}
			}
			if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || len(reply.Data.Items) != 1 || reply.Data.Items[0].Error.Reason != tc.reason || reply.Data.Items[0].Error.Code != tc.code {
				t.Fatalf("wrong playback state: %s", w.Body.String())
			}
			file := f.request(t, "GET", "/api/resources/video-preview/file", "platform_session=alice", "", tc.code)
			var failure struct{ Reason string }
			if err := json.Unmarshal(file.Body.Bytes(), &failure); err != nil || failure.Reason != tc.reason || file.Header().Get("Location") != "" {
				t.Fatalf("file endpoint lost playback state: %s", file.Body.String())
			}
		})
	}
}

func TestStudioRetainedBindingReadsRecycledFile(t *testing.T) {
	f := newStudioFixture(t)
	studioLibraryResource(t, f, "retained-recycled")
	accesses, lookups, writes := 0, 0, 0
	asset := studioMaterialFixtureAsset()
	asset.State = "trashed"
	f.materials = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/platform/v1/materials/assets/asset_1":
			lookups++
			_ = json.NewEncoder(w).Encode(asset)
		case "POST /api/platform/v1/materials/access":
			accesses++
			var req platformclient.AccessRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if len(req.Items) != 1 || req.Items[0].BindingID != "binding_1" || req.Items[0].VersionID != "version_1" || r.Header.Get("Cookie") != "platform_session=alice" {
				t.Fatal("recycled read lost the owned active binding")
			}
			item := req.Items[0]
			_ = json.NewEncoder(w).Encode(platformclient.AccessResponse{Protocol: platformclient.MaterialsProtocol, Results: []platformclient.AccessResult{{ItemID: item.ItemID, Status: "ready", AssetID: item.AssetID, VersionID: item.VersionID, FileID: "file_1", RequestedVariant: item.Variant, ActualVariant: item.Variant, URL: "https://cdn.test/retained", ExpiresAt: "2099-01-01T01:00:00Z", RefreshAt: "2099-01-01T00:30:00Z", Revision: "recycled-active-binding"}}})
		default:
			writes++
			w.WriteHeader(500)
		}
	}
	body := `[{"resourceId":"retained-recycled","purpose":"display","variant":"preview"}]`
	for i := 0; i < 2; i++ {
		w := f.request(t, "POST", "/api/resources/access", "platform_session=alice", body, 200)
		if !strings.Contains(w.Body.String(), "https://cdn.test/retained") {
			t.Fatal(w.Body.String())
		}
	}
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", `{"assetId":"asset_1","versionId":"version_1"}`, 409)
	w := f.request(t, "POST", "/api/resources/access", "platform_session=bob", body, 200)
	if strings.Contains(w.Body.String(), "https://") {
		t.Fatal("recycled binding leaked across accounts")
	}
	f.revoked = true
	f.request(t, "POST", "/api/resources/access", "platform_session=alice", body, 401)
	if accesses != 2 || lookups != 1 || writes != 0 {
		t.Fatalf("unexpected lifecycle access=%d lookup=%d write=%d", accesses, lookups, writes)
	}
}

func TestStudioMaterialsUploadAdoptRecoverAndAccess(t *testing.T) {
	f := newStudioFixture(t)
	asset := studioMaterialFixtureAsset()
	asset.File.Width, asset.File.Height = 320, 640

	var creates, completes, bindCreates, confirms, accesses int
	var command string
	var binding *platformclient.Binding
	ready := false
	f.materials = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Add("Set-Cookie", "materials_nonce=next; Secure; HttpOnly")
		respond := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		upload := func() platformclient.UploadSession {
			u := platformclient.UploadSession{Protocol: platformclient.MaterialsProtocol, UploadID: "upload_1", CommandID: command, State: "awaiting_upload", ByteLength: "8", PartSize: "8", Tickets: []platformclient.UploadTicket{{PartNumber: 1, Method: "PUT", URL: "https://objects.example.test/upload?signature=private", Headers: map[string]string{"Content-Type": "image/png"}}}}
			if ready {
				u.State = "ready"
				u.Asset = &asset
				u.Tickets = nil
			}
			return u
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /api/platform/v1/materials/upload-sessions":
			creates++
			var in platformclient.UploadCreate
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.ByteLength != "8" || in.SHA256 != asset.File.SHA256 {
				t.Error("upload intent changed")
			}
			command = in.CommandID
			respond(upload())
		case "GET /api/platform/v1/materials/upload-sessions/upload_1":
			respond(upload())
		case "POST /api/platform/v1/materials/upload-sessions/upload_1/complete":
			completes++
			ready = true
			// Simulate a committed completion with the response lost. Recovery is GET.
			w.WriteHeader(503)
		case "GET /api/platform/v1/materials/assets/asset_1":
			if r.URL.Query().Get("version_id") != "version_1" {
				t.Error("adoption did not pin version")
			}
			respond(asset)
		case "GET /api/platform/v1/materials/bindings":
			if binding == nil {
				w.WriteHeader(404)
				return
			}
			respond(binding)
		case "POST /api/platform/v1/materials/assets/asset_1/bindings":
			bindCreates++
			var in platformclient.BindingRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			binding = &platformclient.Binding{BindingID: "binding_1", AssetID: "asset_1", VersionID: "version_1", TargetApp: "studio", TargetType: in.TargetType, TargetID: in.TargetID, Slot: in.Slot, State: "pending"}
			respond(binding)
		case "POST /api/platform/v1/materials/bindings/binding_1/confirm":
			confirms++
			binding.State = "active"
			respond(binding)
		case "POST /api/platform/v1/materials/access":
			accesses++
			var in platformclient.AccessRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			results := []platformclient.AccessResult{}
			for _, item := range in.Items {
				if item.AssetID != asset.AssetID || item.VersionID != "version_1" || item.BindingID != "binding_1" || item.Purpose != "display" || item.Variant != "preview" {
					t.Error("wrong material access identity/purpose")
				}
				results = append(results, platformclient.AccessResult{ItemID: item.ItemID, Status: "ready", AssetID: item.AssetID, VersionID: item.VersionID, FileID: "file_1", RequestedVariant: item.Variant, ActualVariant: item.Variant, URL: "https://cdn.example.test/preview?signature=private", ExpiresAt: "2099-01-01T01:00:00Z", RefreshAt: "2099-01-01T00:30:00Z", Revision: "2"})
			}
			respond(platformclient.AccessResponse{Protocol: platformclient.MaterialsProtocol, Results: results})
		default:
			t.Errorf("unexpected material request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
		}
	}
	body := `{"commandId":"upload-intent-1","filename":"image.png","contentType":"image/png","byteLength":"8","sha256":"` + asset.File.SHA256 + `"}`
	w := f.request(t, "POST", "/api/resources/platform-uploads", "platform_session=alice", body, 200)
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &created)
	if created.Data.ID == "" || len(w.Header().Values("Set-Cookie")) == 0 {
		t.Fatal("missing upload identity/cookie update")
	}
	f.request(t, "POST", "/api/resources/platform-uploads", "platform_session=alice", strings.Replace(body, `"8"`, `"9"`, 1), 409)
	path := "/api/resources/platform-uploads/" + created.Data.ID
	f.request(t, "GET", path, "platform_session=bob", "", 404)
	f.request(t, "POST", path+"/complete", "platform_session=bob", `{"parts":[]}`, 404)
	f.request(t, "POST", path+"/complete", "platform_session=alice", `{"parts":[{"part_number":1,"etag":"opaque"}]}`, 503)
	w = f.request(t, "GET", path, "platform_session=alice", "", 200)
	if bindCreates != 0 || confirms != 0 || !strings.Contains(w.Body.String(), `"asset_id":"asset_1"`) {
		t.Fatal("status polling must return the sealed asset without creating a binding")
	}
	w = f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", `{"assetId":"asset_1","versionId":"version_1","durationMs":999}`, 200)
	var done struct {
		Data struct {
			Resource model.Resource `json:"resource"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &done)
	res := done.Data.Resource
	if res.Width != 320 || res.Height != 640 || res.DurationMs != 0 {
		t.Fatal("sealed upload lost original dimensions")
	}
	if err := f.db.Model(&model.Resource{}).Where("id = ?", res.ID).Updates(map[string]any{"width": 0, "height": 0}).Error; err != nil {
		t.Fatal(err)
	}
	w = f.request(t, "GET", path, "platform_session=alice", "", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &done); err != nil || done.Data.Resource.Width != 320 || done.Data.Resource.Height != 640 {
		t.Fatal("original GET upload status did not refresh its owned binding")
	}
	if res.ID == "" || res.Status != model.ResourceStatusReady || res.Provider != "platform" || res.PublicURL != "" || res.ObjectKey != "" {
		t.Fatalf("invalid adopted resource: %+v", res)
	}
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", `{"assetId":"asset_1","versionId":"version_1"}`, 200)
	f.request(t, "POST", "/api/resources/adopt", "platform_session=bob", `{"assetId":"asset_1","versionId":"version_1"}`, 404)
	f.request(t, "GET", "/api/resources/"+res.ID, "platform_session=bob", "", 404)
	w = f.request(t, "POST", "/api/resources/access", "platform_session=alice", `[{"resourceId":"`+res.ID+`","purpose":"display","variant":"original"}]`, 200)
	if !strings.Contains(w.Body.String(), `"actualVariant":"preview"`) {
		t.Fatal("display access silently used original")
	}
	f.request(t, "POST", "/api/resources/access", "platform_session=bob", `[{"resourceId":"`+res.ID+`","purpose":"display","variant":"original"}]`, 200)
	f.request(t, "POST", "/api/resources/access", "platform_session=alice", `[{"resourceId":"`+res.ID+`","purpose":"provider-input","variant":"original"}]`, 200)
	if creates != 1 || completes != 1 || bindCreates != 1 || confirms != 1 || accesses != 1 {
		t.Fatalf("unexpected repeated operations: %d %d %d %d %d", creates, completes, bindCreates, confirms, accesses)
	}
	var count int64
	f.db.Model(&model.Resource{}).Count(&count)
	if count != 1 {
		t.Fatal("duplicate adopted resources")
	}
	var stored model.Resource
	f.db.First(&stored, "id = ?", res.ID)
	if stored.PublicURL != "" || stored.ObjectKey != "" {
		t.Fatal("signed address stored as identity")
	}
}

func TestStudioMaterialFileWithoutOriginUsesSessionBoundWorkerGrant(t *testing.T) {
	f := newStudioFixture(t)
	issues, accesses := 0, 0
	f.materials = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/platform/v1/materials/authorization" || r.Method != "POST" || r.Header.Get("Origin") != "https://studio.example.test" {
			t.Errorf("unexpected material authorization: %s", r.URL.Path)
			w.WriteHeader(500)
			return
		}
		issues++
		w.Header().Set("Content-Type", "application/json")
		// The published producer sends unix seconds, while rc.5 types this field
		// as a string. The narrow SDK response adapter must preserve this value.
		_ = json.NewEncoder(w).Encode(map[string]any{"authorization": "mat1.fixture.signature", "expires_at": time.Now().Add(time.Hour).Unix()})
	}
	f.execution = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/materials/access" || r.Method != "POST" || r.Header.Get("Origin") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Platform-Material-Authorization") != "mat1.fixture.signature" {
			t.Errorf("file read fabricated/mixed session authority: %s", r.URL.Path)
			w.WriteHeader(500)
			return
		}
		accesses++
		var in platformclient.AccessRequest
		_ = json.NewDecoder(r.Body).Decode(&in)
		if len(in.Items) != 1 || in.Items[0].BindingID != "binding_retained" || in.Items[0].AssetID != "asset_1" || in.Items[0].VersionID != "version_1" {
			t.Error("fixed binding lost")
		}
		item := in.Items[0]
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(platformclient.AccessResponse{Protocol: platformclient.MaterialsProtocol, Results: []platformclient.AccessResult{{ItemID: item.ItemID, Status: "ready", AssetID: item.AssetID, VersionID: item.VersionID, FileID: "file_1", RequestedVariant: item.Variant, ActualVariant: item.Variant, URL: "https://cdn.example.test/video?signature=private", ExpiresAt: "2099-01-01T01:00:00Z", RefreshAt: "2099-01-01T00:30:00Z", Revision: "fixed-binding"}}})
	}
	// A session established before the materials bootstrap still has a valid
	// identity, but GET must not silently mint a delegated credential.
	f.request(t, "GET", "/api/auth/session", "platform_session=alice", "", 200)
	if issues != 0 {
		t.Fatal("identity read issued a material grant")
	}
	user := f.user(t, "alice")
	if err := f.db.Create(&model.Resource{ID: "resource_file", UserID: user.ID, Kind: "video", Provider: "platform", Status: model.ResourceStatusReady}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.StudioMaterialReference{ResourceID: "resource_file", UserID: user.ID, AssetID: "asset_1", VersionID: "version_1", FileID: "file_1", OwnerID: "101", BindingID: "binding_retained"}).Error; err != nil {
		t.Fatal(err)
	}
	read := func(cookie, origin string, status int) {
		r := httptest.NewRequest("GET", "https://studio.example.test/api/resources/resource_file/file", nil)
		r.Header.Set("Cookie", cookie)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("file status=%d body=%s", w.Code, w.Body.String())
		}
		if status == 307 && !strings.HasPrefix(w.Header().Get("Location"), "https://cdn.example.test/") {
			t.Fatal("missing signed redirect")
		}
	}
	read("platform_session=alice", "", 409)
	f.request(t, "POST", "/api/auth/session", "platform_session=alice", `{}`, 200)
	var stored model.StudioMaterialAuthority
	if err := f.db.First(&stored).Error; err != nil || len(stored.SessionHash) != 64 || stored.AuthorizationEncrypted == "" || strings.Contains(stored.AuthorizationEncrypted, "mat1.") {
		t.Fatal("material authority must be encrypted and indexed by a session digest")
	}
	read("platform_session=alice", "", 307)
	f.request(t, "POST", "/api/auth/session", "platform_session=alice; nonce=next", `{}`, 200)
	read("platform_session=alice; nonce=next", "", 307)
	if issues != 1 {
		t.Fatal("reopening an initialized session reissued a valid grant")
	}
	if err := f.db.Model(&stored).Update("expires_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	read("platform_session=alice", "", 409)
	f.request(t, "POST", "/api/auth/session", "platform_session=alice", `{}`, 200)
	read("platform_session=alice", "", 307)
	read("platform_session=alice-other-session", "", 409)
	read("platform_session=alice", "https://evil.test", 403)
	read("platform_session=bob", "", 404)
	f.revoked = true
	read("platform_session=alice", "", 401)
	if issues != 2 || accesses != 3 {
		t.Fatalf("grant/access crossed account or repeated: %d %d", issues, accesses)
	}
}

func TestStudioCanvasAcceptsOnlyOwnedBoundPlatformResources(t *testing.T) {
	f := newStudioFixture(t)
	user := f.user(t, "alice")
	if err := f.db.Create(&model.Resource{ID: "bound-resource", UserID: user.ID, Provider: "platform", Status: model.ResourceStatusReady, Kind: "video"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&model.StudioMaterialReference{ResourceID: "bound-resource", UserID: user.ID, AssetID: "asset_1", VersionID: "version_1", FileID: "file_1", OwnerID: "101", BindingID: "binding_1"}).Error; err != nil {
		t.Fatal(err)
	}
	body := `{"mutationId":"with-platform-video","operations":[{"type":"create_canvas","id":"material-canvas","patch":{"title":"素材画布"}},{"type":"create_node","node":{"id":"video-node","type":"video","metadata":{"storageKey":"resource:bound-resource","content":"/api/resources/bound-resource/file"}}}]}`
	f.request(t, "PATCH", "/api/canvas-projects/material-canvas/operations", "platform_session=alice", body, 200)
	read := f.request(t, "GET", "/api/canvas-projects/material-canvas", "platform_session=alice", "", 200)
	if !strings.Contains(read.Body.String(), "bound-resource") {
		t.Fatal("material reference not persisted")
	}
	f.request(t, "PATCH", "/api/canvas-projects/material-canvas/operations", "platform_session=bob", body, 409)
	f.db.Model(&model.StudioMaterialReference{}).Where("resource_id = ?", "bound-resource").Update("binding_id", "")
	missing := strings.ReplaceAll(strings.ReplaceAll(body, "material-canvas", "missing-binding-canvas"), "with-platform-video", "missing-binding")
	f.request(t, "PATCH", "/api/canvas-projects/missing-binding-canvas/operations", "platform_session=alice", missing, 409)
}

func TestStudioMaterialBindingRecoveryAndImmutableVersion(t *testing.T) {
	f := newStudioFixture(t)
	a := studioMaterialFixtureAsset()
	var b *platformclient.Binding
	var command string
	var creates, confirms int
	f.materials = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		respond := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch r.Method + " " + r.URL.Path {
		case "GET /api/platform/v1/materials/assets/asset_1":
			respond(a)
		case "GET /api/platform/v1/materials/bindings":
			if b == nil {
				w.WriteHeader(404)
				return
			}
			if r.URL.Query().Get("command_id") != command {
				t.Error("binding recovery changed command")
			}
			respond(b)
		case "POST /api/platform/v1/materials/assets/asset_1/bindings":
			creates++
			var in platformclient.BindingRequest
			_ = json.NewDecoder(r.Body).Decode(&in)
			command = in.CommandID
			b = &platformclient.Binding{BindingID: "binding_1", AssetID: a.AssetID, VersionID: a.Version.VersionID, TargetApp: "studio", TargetType: in.TargetType, TargetID: in.TargetID, Slot: in.Slot, State: "pending"}
			w.WriteHeader(503)
		case "POST /api/platform/v1/materials/bindings/binding_1/confirm":
			confirms++
			b.State = "active"
			respond(b)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
		}
	}
	body := `{"assetId":"asset_1","versionId":"version_1"}`
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", body, 503)
	var pending model.Resource
	f.db.First(&pending)
	if pending.Status != model.ResourceStatusPending {
		t.Fatal("ambiguous binding became ready")
	}
	f.request(t, "GET", "/api/resources/"+pending.ID, "platform_session=alice", "", 409)
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", body, 200)
	if creates != 1 || confirms != 1 {
		t.Fatal("binding was recreated instead of recovered")
	}
	a.Version.FileID = "other_file"
	a.File.FileID = "other_file"
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", body, 500)
	a = studioMaterialFixtureAsset()
	a.Version.VersionID = "version_2"
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", body, 502)
	a = studioMaterialFixtureAsset()
	a.Owner.Kind = "workspace"
	f.request(t, "POST", "/api/resources/adopt", "platform_session=alice", body, 404)
	var count int64
	f.db.Model(&model.Resource{}).Count(&count)
	if count != 1 {
		t.Fatal("failed identity created another resource")
	}
}

func TestStudioMaterialLibraryScope(t *testing.T) {
	f := newStudioFixture(t)
	f.materials = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query()
		switch r.Method + " " + r.URL.Path {
		case "GET /api/platform/v1/materials/projects":
			if q.Get("app") != "drama" || q.Get("q") != "work" || q.Get("page") != "2" {
				t.Error("lost project filters")
			}
			_ = json.NewEncoder(w).Encode(platformclient.Page[platformclient.Project]{Items: []platformclient.Project{{App: "drama", ProjectID: "a", Title: "work"}}, Total: "2", Page: 2, Limit: 1})
		case "GET /api/platform/v1/materials/assets":
			if q.Get("usage") != "origin" || q.Get("source_type") != "generation" || q.Get("origin_app") != "drama" || q.Get("project_app") != "drama" || q.Get("project_id") != "a" || q.Get("sort") != "recent" || q.Get("starred") != "true" {
				t.Error("lost file filters")
			}
			_ = json.NewEncoder(w).Encode(platformclient.Page[platformclient.Asset]{Items: []platformclient.Asset{}, Total: "0", Page: 1, Limit: 40})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}
	const cookie = "platform_session=alice"
	const list = "/api/materials/assets?"
	f.request(t, "GET", "/api/materials/projects?app=drama&q=work&page=2&limit=1", cookie, "", 200)
	f.request(t, "GET", list+"origin_app=drama&project_app=drama&project_id=a&sort=recent&starred=true&source_type=generation&usage=origin", cookie, "", 200)
	for _, invalid := range []string{"project_id=a", "project_app=studio", "starred=yes", "usage=origin"} {
		f.request(t, "GET", list+invalid, cookie, "", 400)
	}
}

func TestStudioAccountLibraryBrowseAndEdit(t *testing.T) {
	f := newStudioFixture(t)
	asset := studioMaterialFixtureAsset()
	asset.Tags = []string{"角色"}
	asset.Title = "角色草图"
	var reads, writes int
	f.materials = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/platform/v1/materials/assets":
			if r.URL.Query().Get("q") != "角色" || r.URL.Query().Get("source_type") != "upload" {
				t.Error("asset filters were lost")
			}
			_ = json.NewEncoder(w).Encode(platformclient.Page[platformclient.Asset]{Items: []platformclient.Asset{asset}, Total: "1", Page: 1, Limit: 40})
		case "PATCH /api/platform/v1/materials/assets/asset_1":
			var patch platformclient.AssetPatch
			if err := json.NewDecoder(r.Body).Decode(&patch); err != nil || patch.Tags == nil || patch.Title != nil {
				t.Fatal("tag edit must only change tags")
			}
			asset.Tags = *patch.Tags
			writes++
			_ = json.NewEncoder(w).Encode(asset)
		case "POST /api/platform/v1/materials/access":
			var in platformclient.AccessRequest
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Items) != 1 {
				t.Fatal("expected one read")
			}
			i := in.Items[0]
			if i.Purpose != "display" || i.Variant != "thumbnail" || i.BindingID != "" || i.VersionID != asset.Version.VersionID || i.AssetID != asset.AssetID {
				t.Fatal("library thumbnail must read the selected version without binding")
			}
			reads++
			_ = json.NewEncoder(w).Encode(platformclient.AccessResponse{Protocol: platformclient.MaterialsProtocol, Results: []platformclient.AccessResult{{ItemID: i.ItemID, Status: "ready", AssetID: i.AssetID, VersionID: i.VersionID, FileID: asset.File.FileID, RequestedVariant: i.Variant, ActualVariant: i.Variant, URL: "https://cdn.example.test/image", ExpiresAt: time.Now().Add(time.Minute).Format(time.RFC3339), Revision: "1"}}})
		default:
			t.Errorf("unexpected library call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}
	const cookie = "platform_session=alice"
	const list = "/api/materials/assets?source_type=upload&q=%E8%A7%92%E8%89%B2"
	const file = "/api/materials/assets/asset_1/versions/version_1/file"
	check := f.request(t, "GET", list, cookie, "", 200)
	if !strings.Contains(check.Body.String(), asset.Title) {
		t.Fatal("list dropped the Platform asset")
	}
	f.request(t, "GET", file+"?variant=thumbnail", cookie, "", 307)
	f.request(t, "GET", file+"?variant=provider-input", cookie, "", 400)
	f.request(t, "PATCH", "/api/materials/assets/asset_1", cookie, `{"tags":["远景"]}`, 200)
	if got := f.request(t, "GET", list, cookie, "", 200); !strings.Contains(got.Body.String(), "远景") {
		t.Fatal("saved tags did not survive reopen")
	}
	if reads != 1 || writes != 1 {
		t.Fatal("unexpected media reads or metadata writes")
	}
}
