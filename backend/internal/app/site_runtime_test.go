package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/testdb"
)

func TestSiteOwnerCatalogAndPersistedRecovery(t *testing.T) {
	var mu sync.Mutex
	var reads []string
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reads = append(reads, r.Method+" "+r.URL.Path+" "+r.Header.Get("X-Platform-Product-Key"))
		mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/materials/authorization") {
			_ = json.NewEncoder(w).Encode(map[string]any{"authorization": "mat1." + r.Header.Get("X-Platform-Product-Key"), "expires_at": time.Now().Add(time.Hour).Unix()})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/materials/access") {
			var request platformclient.AccessRequest
			if json.NewDecoder(r.Body).Decode(&request) != nil {
				t.Error("invalid material request")
			}
			if r.Header.Get("X-Platform-Material-Authorization") != "mat1."+r.Header.Get("X-Platform-Product-Key") || r.Header.Get("Cookie") != "" {
				t.Error("shared material used another product's grant")
			}
			results := []map[string]any{}
			for _, item := range request.Items {
				results = append(results, map[string]any{"item_id": item.ItemID, "status": "error", "error": map[string]any{"code": "materials_not_found", "request_id": "fixture"}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"protocol": "oceanway.materials.v2", "results": results})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"request_not_found","message":"fixture"}}`))
	}))
	defer platform.Close()
	env := map[string]string{}
	for _, product := range []string{"studio", "drama", "commerce"} {
		prefix := strings.ToUpper(product) + "_"
		env[prefix+"PUBLIC_ORIGIN"] = "https://test.example"
		env[prefix+"PUBLIC_BASE_PATH"] = "/" + product
		env[prefix+"PLATFORM_ORIGIN"] = platform.URL
		env[prefix+"PLATFORM_PRODUCT_KEY"] = product + "-fixture"
		env[prefix+"PLATFORM_SESSION_HOSTS"] = "test.example"
		env[prefix+"PLATFORM_ALLOWED_ORIGINS"] = "https://test.example"
	}
	sites, err := platformintegration.NewSitesFromEnv(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	db, err := testdb.Open(t)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Project{}, &model.CanvasProject{}, &model.Task{}, &model.StudioExecution{}, &model.Resource{}, &model.StudioMaterialReference{}, &model.StudioMaterialAuthority{}, &model.StudioMaterialProject{}); err != nil {
		t.Fatal(err)
	}
	project := model.Project{ID: "film", UserID: "12", HomeSite: "drama", Type: model.ProjectTypeShortDrama, Name: "film"}
	canvas := model.CanvasProject{ID: "main", UserID: "12", ProjectID: project.ID, Title: "main", PayloadJSON: `{}`}
	if err = db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&canvas).Error; err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	svc := &Service{repo: repository.NewStudio(db), sites: sites, studioPlatform: sites.Gateway("studio"), dataDir: dataDir}
	studioContext := platformintegration.WithGateway(context.Background(), sites.Gateway("studio"))
	ownerContext, err := svc.CatalogSiteContext(studioContext, "12", canvas.ID)
	if err != nil || svc.SiteProduct(ownerContext) != "drama" {
		t.Fatalf("Studio editing Drama must use stored owner: %v", err)
	}
	if _, err = svc.CatalogSiteContext(studioContext, "13", canvas.ID); err == nil {
		t.Fatal("foreign canvas selected a product context")
	}
	session := platformclient.SessionContext{Host: "test.example", Origin: "https://test.example", Cookie: "fixture-session"}
	_, _ = svc.studioGateway(ownerContext).Client.ModelSummaries(ownerContext, session, platformclient.ModelSummaryQuery{Limit: 1})
	started := time.Now()
	task := model.Task{ID: "original", UserID: "12", ProjectID: canvas.ID, PlatformProduct: "drama", Provider: "platform", Type: "canvas_video", Status: model.TaskStatusRunning, PlatformGenerationRequest: "request-original", StartedAt: &started}
	if err = db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	encrypted, err := svc.encryptStudioValue(studioExecutionEnvelope{Product: task.PlatformProduct, Task: task})
	if err != nil {
		t.Fatal(err)
	}
	execution := model.StudioExecution{TaskID: task.ID, UserID: task.UserID, CommandID: "command", EnvelopeEncrypted: encrypted, State: "prepared"}
	if err = db.Create(&execution).Error; err != nil {
		t.Fatal(err)
	}
	// A fresh service has no request context. The saved task and encrypted
	// execution must retain the original client after reopening the repository.
	reopened, err := testdb.Reopen(t, db)
	if err != nil {
		t.Fatal(err)
	}
	recovered := &Service{repo: repository.NewStudio(reopened), sites: sites, studioPlatform: sites.Gateway("studio"), dataDir: dataDir}
	stored, err := recovered.repo.TaskForUser("12", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	row, err := recovered.repo.StudioExecution("12", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	var frozen studioExecutionEnvelope
	if err = recovered.decryptStudioValue(row.EnvelopeEncrypted, &frozen); err != nil || frozen.Task.PlatformProduct != "drama" {
		t.Fatalf("requeued task lost private product: %v", err)
	}
	ctx, err := recovered.executionSiteContext(context.Background(), row)
	if err != nil || recovered.SiteProduct(ctx) != "drama" {
		t.Fatalf("encrypted recovery lost product: %v", err)
	}
	_, _ = recovered.queryStudioGenerationReceipt(context.Background(), stored, platformclient.MediaGenerationAuth{Session: &session})
	mu.Lock()
	if len(reads) != 2 || !strings.Contains(reads[0], "/products/drama/model-catalog/summaries drama-fixture") || reads[1] != "GET /internal/products/v1/media-generations/request-original drama-fixture" {
		t.Fatalf("wrong Platform product or unexpected submission: %v", reads)
	}
	mu.Unlock()
	stored.PlatformProduct = ""
	if _, err = recovered.taskSiteContext(studioContext, stored); err == nil {
		t.Fatal("missing persisted product silently became Studio")
	}
	user := &model.User{ID: "12", PlatformAuthenticated: true, PlatformSessionID: "same-session"}
	if _, err = recovered.StudioAuthorizeMaterials(studioContext, user, session); err != nil {
		t.Fatal(err)
	}
	for _, product := range []string{"studio", "drama", "commerce"} {
		grant, err := recovered.repo.LatestStudioMaterialAuthorityForProduct(user.ID, product)
		if err != nil || grant.Product != product {
			t.Fatalf("product grant was not persisted separately: %s %v", product, err)
		}
	}
	var access []ResourceAccessRequest
	for _, product := range []string{"studio", "drama"} {
		resource := model.Resource{ID: "resource-" + product, UserID: user.ID, Kind: "image", Provider: "platform", Status: model.ResourceStatusReady}
		ref := model.StudioMaterialReference{Product: product, UserID: user.ID, OwnerID: user.ID, ResourceID: resource.ID, AssetID: "asset-" + product, VersionID: "version-" + product, FileID: "file-" + product, BindingID: "binding-" + product}
		if err = db.Create(&resource).Error; err != nil {
			t.Fatal(err)
		}
		if err = db.Create(&ref).Error; err != nil {
			t.Fatal(err)
		}
		access = append(access, ResourceAccessRequest{ResourceID: resource.ID})
	}
	session.Origin = ""
	results, _, err := recovered.StudioResourceAccess(studioContext, user, session, access)
	if err != nil || len(results) != 2 {
		t.Fatalf("mixed binding access failed: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(reads) != 7 {
		t.Fatalf("expected two owner reads, three grants and two material batches: %v", reads)
	}
}
