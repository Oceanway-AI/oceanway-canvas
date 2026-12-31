package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
)

func materialProjectTestSites(t *testing.T, origin string) *platformintegration.Sites {
	t.Helper()
	env := map[string]string{}
	for _, product := range []string{"studio", "drama", "commerce"} {
		prefix := strings.ToUpper(product) + "_"
		env[prefix+"PUBLIC_ORIGIN"] = "https://test.example"
		env[prefix+"PUBLIC_BASE_PATH"] = "/" + product
		env[prefix+"PLATFORM_ORIGIN"] = origin
		env[prefix+"PLATFORM_PRODUCT_KEY"] = product + "-fixture"
		env[prefix+"PLATFORM_SESSION_HOSTS"] = "test.example"
		env[prefix+"PLATFORM_ALLOWED_ORIGINS"] = "https://test.example"
	}
	sites, err := platformintegration.NewSitesFromEnv(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	return sites
}

// Only the real SDK catalog PUT is allowed. No scheduler, task execution,
// subscription, model request or production endpoint participates.
func TestMaterialProjectDelivery(t *testing.T) {
	db := newPostgresTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(database.MigrateStudioSchema(db))
	save := func(row any) { t.Helper(); must(db.Create(row).Error) }
	var mu sync.Mutex
	var calls []platformclient.ProjectSnapshot
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		id := strings.TrimPrefix(r.URL.Path, "/internal/materials/projects/")
		product := "drama"
		if id == "free" {
			product = "studio"
		}
		if (id != "work" && id != "free") || r.Method != "PUT" || r.Header.Get("X-Platform-Product-Key") != product+"-fixture" || r.Header.Get("X-Platform-Material-Authorization") != "mat1."+product || r.Header.Get("X-Platform-Material-Account") != "12" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(403)
			return
		}
		var doc platformclient.ProjectSnapshot
		if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		calls = append(calls, doc)
		if id == "work" && len(calls) == 1 {
			w.WriteHeader(503)
			return
		}
		if doc.Title == "change-in-flight" {
			if err := db.Model(&model.Project{}).Where("id=?", "work").Update("name", "latest").Error; err != nil {
				t.Error(err)
			}
		}
		if doc.Title == "conflicting" {
			doc.Revision = "999"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(platformclient.Project{App: product, ProjectID: id, Title: doc.Title, Path: doc.Path, Revision: doc.Revision, Deleted: doc.Deleted, AssetCount: strconv.Itoa(len(doc.Members))})
	}))
	defer server.Close()
	sites := materialProjectTestSites(t, server.URL)
	dir := t.TempDir()
	open := func() *Service {
		return &Service{repo: repository.NewStudio(db), sites: sites, studioPlatform: sites.Gateway("studio"), dataDir: dir}
	}
	svc := open()
	now := time.Now().Add(time.Second)
	tick := func(expect bool) {
		t.Helper()
		more, e := svc.syncOneMaterialProject(t.Context(), now)
		must(e)
		if more != expect {
			t.Fatalf("work available=%v, want %v", more, expect)
		}
	}
	status := func(id, state string, revision, delivered int64) model.StudioMaterialProject {
		t.Helper()
		var row model.StudioMaterialProject
		must(db.Where("project_id=?", id).Take(&row).Error)
		if row.State != state || row.Revision != revision || row.Delivered != delivered {
			t.Fatalf("want %s %d/%d, got %+v", state, revision, delivered, row)
		}
		return row
	}
	grant := func(app string) {
		enc, e := svc.encryptSettingSecret("mat1." + app)
		must(e)
		save(&model.StudioMaterialAuthority{Product: app, SessionHash: "fixture-" + app, UserID: "12", AuthorizationEncrypted: enc, ExpiresAt: now.Add(time.Hour)})
	}
	work := model.Project{ID: "work", Name: "First", UserID: "12", HomeSite: "drama", Type: "short-drama", MainCanvasID: "main"}
	save(&work)
	grant("studio")
	tick(false)
	grant("drama")
	tick(true)
	status("work", "failed", 1, 0)
	svc = open()
	tick(false)
	now = now.Add(6 * time.Second)
	tick(true)
	status("work", "synced", 1, 1)
	if len(calls) != 2 || calls[0].Revision != calls[1].Revision {
		t.Fatal("lost response changed the revision")
	}
	for _, version := range []string{"member-v1", "member-v2", "both-v1"} {
		id := "res-" + version
		asset := strings.Split(version, "-")[0]
		save(&model.Resource{ID: id, UserID: "12", Kind: "image", Provider: "platform", Status: model.ResourceStatusReady})
		save(&model.StudioMaterialReference{Product: "studio", ResourceID: id, UserID: "12", OwnerID: "12", AssetID: asset, VersionID: version, FileID: id, BindingID: "b-" + id})
	}
	save(&model.Asset{UserID: "12", ID: "item", PayloadJSON: `{"data":{"storageKey":"resource:res-member-v1"}}`})
	save(&model.ProjectAssetLink{ID: "link", ProjectID: "work", AssetID: "item"})
	save(&model.CanvasProject{ID: "main", UserID: "12", Title: "Same", ProjectID: "work", PayloadJSON: `{"nodes":[{"id":"manual","metadata":{"assetId":"item"}}]}`})
	save(&model.CanvasProject{ID: "aux", UserID: "12", Title: "Same", ProjectID: "work", PayloadJSON: `{"nodes":[{"id":"manual2","storageKey":"resource:res-member-v2"}]}`})
	save(&model.DramaSegment{ID: "seg", ProjectID: "work", ReferenceImagesJSON: `[{"resourceId":"res-both-v1"}]`})
	save(&model.Task{ID: "original", UserID: "12", ProjectID: "work", Status: model.TaskStatusQueued, InputJSON: `{"referenceResourceIds":["res-both-v1"]}`})
	tick(true)
	row := status("work", "synced", 2, 2)
	const wire = `{"title":"First","path":"/projects/work","revision":"2","deleted":false,"members":[{"asset_id":"both","version_id":"both-v1"},{"asset_id":"member","version_id":"member-v1"},{"asset_id":"member","version_id":"member-v2"}]}`
	if row.Snapshot != wire {
		t.Fatal(row.Snapshot)
	}
	t.Log("T08-WIRE", row.Snapshot)
	must(db.Model(&model.CanvasProject{}).Where("id=?", "aux").Update("title", "independent").Error)
	tick(true)
	if len(calls) != 3 {
		t.Fatal("duplicate snapshot")
	}
	must(db.Model(&model.Project{}).Where("id=?", "work").Update("name", "change-in-flight").Error)
	tick(true)
	status("work", "pending", 3, 2)
	tick(true)
	status("work", "synced", 4, 4)
	must(db.Model(&model.CanvasProject{}).Where("id=?", "aux").Update("payload_json", `{"resourceId":"missing"}`).Error)
	tick(true)
	status("work", "failed", 4, 4)
	if len(calls) != 5 {
		t.Fatal("incomplete input replaced prior snapshot")
	}
	must(db.Model(&model.CanvasProject{}).Where("id=?", "aux").Update("payload_json", `{}`).Error)
	tick(true)
	status("work", "synced", 5, 5)
	if len(calls[5].Members) != 2 {
		t.Fatal("stale member", calls[5])
	}
	save(&model.CanvasProject{ID: "free", Title: "First", UserID: "12", PayloadJSON: `{"storageKey":"resource:res-member-v1"}`})
	tick(true)
	status("free", "synced", 1, 1)
	if calls[6].Path != "/canvas/free" || len(calls[6].Members) != 1 {
		t.Fatal(calls[6])
	}
	must(db.Delete(&model.CanvasProject{}, "id=?", "free").Error)
	tick(true)
	status("free", "synced", 2, 2)
	if !calls[7].Deleted || len(calls[7].Members) > 0 {
		t.Fatal("missing tombstone")
	}
	save(&model.CanvasProject{ID: "free", Title: "restored", UserID: "12", PayloadJSON: `{}`})
	tick(true)
	status("free", "synced", 3, 3)
	must(db.Model(&model.Project{}).Where("id=?", "work").Update("name", "conflicting").Error)
	tick(true)
	status("work", "conflict", 6, 5)
	must(db.Model(&model.Project{}).Where("id=?", "work").Update("name", "still conflicting").Error)
	tick(false)
	var task model.Task
	must(db.Take(&task, "id=?", "original").Error)
	if task.Status != model.TaskStatusQueued || task.ProjectID != "work" {
		t.Fatal("original task changed")
	}
	t.Logf("catalog PUTs %d", len(calls))
}

func TestMaterialProjectAuthorityRecovery(t *testing.T) {
	db := newPostgresTestDB(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(database.MigrateStudioSchema(db))
	var mu sync.Mutex
	var puts, issues int
	// Replace this authorization between the request and its rejection.
	var replace func() error
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("X-Platform-Product-Key") != "drama-fixture" {
			t.Error("wrong product")
			w.WriteHeader(400)
			return
		}
		if r.Method == "POST" && r.URL.Path == "/api/platform/v1/materials/authorization" && r.Header.Get("Origin") == "https://test.example" && r.Header.Get("Cookie") != "" {
			issues++
			_ = json.NewEncoder(w).Encode(map[string]any{"authorization": "mat1.fresh", "expires_at": time.Now().Add(time.Hour).Unix()})
			return
		}
		if r.Method != "PUT" || r.URL.Path != "/internal/materials/projects/work" || r.Header.Get("X-Platform-Material-Account") != "12" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected call or account")
			w.WriteHeader(400)
			return
		}
		var doc platformclient.ProjectSnapshot
		if err := json.NewDecoder(r.Body).Decode(&doc); err != nil || len(doc.Members) != 1 || doc.Members[0].VersionID != "pin" {
			t.Error("lost pinned material")
			w.WriteHeader(400)
			return
		}
		puts++
		switch r.Header.Get("X-Platform-Material-Authorization") {
		case "mat1.revoked":
			if replace != nil {
				if err := replace(); err != nil {
					t.Error(err)
				}
			}
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"success":false,"code":"PLATFORM_MATERIAL_AUTHORIZATION_DENIED","message":"Forbidden"}`))
		case "mat1.product":
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"success":false,"code":"PLATFORM_PRODUCT_FORBIDDEN"}`))
		case "mat1.valid", "mat1.fresh":
			_ = json.NewEncoder(w).Encode(platformclient.Project{App: "drama", ProjectID: "work", Title: doc.Title, Path: doc.Path, Revision: doc.Revision, AssetCount: "1"})
		default:
			t.Error("unrelated authorization used")
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	sites := materialProjectTestSites(t, server.URL)
	svc := &Service{repo: repository.NewStudio(db), sites: sites, studioPlatform: sites.Gateway("studio"), dataDir: t.TempDir()}
	ctx, err := svc.siteContext(t.Context(), "drama")
	must(err)
	user := &model.User{ID: "12", PlatformAuthenticated: true, PlatformSessionID: "fixture"}
	session := platformclient.SessionContext{Host: "test.example", Origin: "https://test.example", Cookie: "platform_session=fixture"}
	key := svc.materialSessionHash(ctx, user, session)
	now := time.Now().Add(time.Second)
	grant := func(uid, product, sid, token string, updated time.Time) model.StudioMaterialAuthority {
		t.Helper()
		enc, err := svc.encryptSettingSecret("mat1." + token)
		must(err)
		return model.StudioMaterialAuthority{UserID: uid, Product: product, SessionHash: sid, AuthorizationEncrypted: enc, ExpiresAt: now.Add(time.Hour), UpdatedAt: updated}
	}
	must(db.Create(&model.Project{ID: "work", Name: "Original", UserID: "12", HomeSite: "drama", Type: "short-drama"}).Error)
	must(db.Create(&model.Resource{ID: "file", UserID: "12", Kind: "image", Provider: "platform", Status: model.ResourceStatusReady}).Error)
	must(db.Create(&model.StudioMaterialReference{Product: "drama", ResourceID: "file", UserID: "12", OwnerID: "12", AssetID: "asset", VersionID: "pin", FileID: "file", BindingID: "binding"}).Error)
	must(db.Create(&model.DramaSegment{ID: "segment", ProjectID: "work", ReferenceImagesJSON: `[{"resourceId":"file"}]`}).Error)
	for _, a := range []model.StudioMaterialAuthority{
		grant("12", "studio", "studio", "foreign", now),
		grant("13", "drama", "other", "foreign", now),
		grant("12", "drama", key, "valid", now.Add(-time.Minute)),
		grant("12", "drama", "revoked", "revoked", now),
	} {
		must(db.Create(&a).Error)
	}
	tick := func(want bool, rev, delivered int64) model.StudioMaterialProject {
		t.Helper()
		more, err := svc.syncOneMaterialProject(ctx, now)
		must(err)
		var row model.StudioMaterialProject
		must(db.Where("project_id=?", "work").Take(&row).Error)
		if more != want || row.Revision != rev || row.Delivered != delivered {
			t.Fatalf("claimed=%v state=%s revision=%d delivered=%d, want %v %d/%d", more, row.State, row.Revision, row.Delivered, want, rev, delivered)
		}
		return row
	}
	first := tick(true, 1, 0)
	if _, e := svc.repo.StudioMaterialAuthority("12", "revoked"); !errors.Is(e, gorm.ErrRecordNotFound) {
		t.Fatal("logged-out grant still eligible for material reads")
	}
	if row := tick(true, 1, 1); row.Snapshot != first.Snapshot || row.State != "synced" {
		t.Fatal("another valid session did not deliver the same revision")
	}
	// Upgrade from the old worker: a newer, revoked login has left this
	// exact document in backoff. The other browser already has a valid grant.
	legacyFailure := func(delivered int64) {
		t.Helper()
		must(db.Model(&model.StudioMaterialProject{}).Where("project_id=?", "work").Updates(map[string]any{
			"state": "failed", "delivered": delivered, "attempts": 8, "next_at": now.Add(640 * time.Second),
		}).Error)
	}
	must(svc.repo.SaveStudioMaterialAuthority(grant("12", "drama", "legacy", "revoked", now)))
	legacyFailure(0)
	for _, unrelated := range []model.StudioMaterialProject{
		{UserID: "12", Product: "studio", ProjectID: "studio-work", State: "failed", Revision: 2},
		{UserID: "13", Product: "drama", ProjectID: "foreign-work", State: "failed", Revision: 2},
		{UserID: "12", Product: "drama", ProjectID: "conflict", State: "conflict", Revision: 2},
		{UserID: "12", Product: "drama", ProjectID: "complete", State: "synced", Revision: 2, Delivered: 2},
	} {
		unrelated.NextAt = now.Add(time.Hour)
		must(db.Create(&unrelated).Error)
	}
	_, err = svc.authorizeSiteMaterials(ctx, user, session)
	must(err)
	tick(true, 1, 0)
	tick(true, 1, 1)
	// No eligible session remains. Do not keep issuing rejected requests, even
	// after reopening the worker. The authenticated POST can renew the same SID.
	must(svc.repo.SaveStudioMaterialAuthority(grant("12", "drama", key, "revoked", now)))
	must(db.Model(&model.Project{}).Where("id=?", "work").Update("name", "Renamed").Error)
	second := tick(true, 2, 1)
	svc.repo = repository.NewStudio(db)
	now = now.Add(15 * time.Minute)
	tick(false, 2, 1)
	legacyFailure(1)
	_, err = svc.authorizeSiteMaterials(ctx, user, session)
	must(err)
	if row := tick(true, 2, 2); row.Snapshot != second.Snapshot {
		t.Fatal("authorization refresh changed the original snapshot")
	}
	// A late rejection of the previous value must not disable its replacement.
	must(svc.repo.SaveStudioMaterialAuthority(grant("12", "drama", key, "revoked", now)))
	replacement := grant("12", "drama", key, "valid", now)
	mu.Lock()
	replace = func() error { return svc.repo.SaveStudioMaterialAuthority(replacement) }
	mu.Unlock()
	must(db.Model(&model.Project{}).Where("id=?", "work").Update("name", "Concurrent").Error)
	tick(true, 3, 2)
	tick(true, 3, 3)
	// Product-level errors must not evict session grants.
	must(svc.repo.SaveStudioMaterialAuthority(grant("12", "drama", key, "product", now)))
	must(db.Model(&model.Project{}).Where("id=?", "work").Update("name", "Restricted").Error)
	if row := tick(true, 4, 3); row.State != "failed" || !row.NextAt.After(now) {
		t.Fatal("product failure did not retain backoff")
	}
	_, err = svc.authorizeSiteMaterials(ctx, user, session)
	must(err)
	tick(false, 4, 3)
	var unrelated int64
	must(db.Model(&model.StudioMaterialProject{}).Where("project_id<>? AND wake=1", "work").Count(&unrelated).Error)
	if unrelated != 4 {
		t.Fatal("authorization refresh touched unrelated or terminal catalog entries")
	}
	mu.Lock()
	defer mu.Unlock()
	if issues != 1 || puts != 9 {
		t.Fatalf("unexpected requests: issued=%d PUT=%d", issues, puts)
	}
}
