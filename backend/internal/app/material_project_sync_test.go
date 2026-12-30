package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
)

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
	env := map[string]string{}
	for _, product := range []string{"studio", "drama", "commerce"} {
		prefix := strings.ToUpper(product) + "_"
		env[prefix+"PUBLIC_ORIGIN"] = "https://test.example"
		env[prefix+"PUBLIC_BASE_PATH"] = "/" + product
		env[prefix+"PLATFORM_ORIGIN"] = server.URL
		env[prefix+"PLATFORM_PRODUCT_KEY"] = product + "-fixture"
		env[prefix+"PLATFORM_SESSION_HOSTS"] = "test.example"
		env[prefix+"PLATFORM_ALLOWED_ORIGINS"] = "https://test.example"
	}
	sites, err := platformintegration.NewSitesFromEnv(func(key string) string { return env[key] })
	must(err)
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
