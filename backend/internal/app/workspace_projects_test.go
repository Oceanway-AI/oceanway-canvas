package app

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/testdb"
)

// One fresh isolated schema exercises only the shared-project contract. No
// workers, providers or external Platform requests are started by this fixture.
func TestWorkspaceProjectLifecycle(t *testing.T) {
	db := newPostgresTestDB(t)
	if err := database.MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := &Service{repo: repository.NewStudio(db)}
	project, err := svc.CreateWorkspaceProject("owner", CreateWorkspaceProjectRequest{Name: "通用创作", Type: "general"})
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := svc.CreateWorkspaceProject("other", CreateWorkspaceProjectRequest{Name: "私有项目", Type: "general"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.UpsertCanvasProject(&model.CanvasProject{ID: "free-canvas", UserID: "owner", Title: "自由画布", PayloadJSON: `{"nodes":[],"connections":[]}`}); err != nil {
		t.Fatal(err)
	}
	page, err := svc.WorkspaceProjects("owner", "all", "", "", "", 30)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != project.ID || project.MainCanvasID != "" {
		t.Fatalf("real project directory: %+v, %v", page, err)
	}
	before, err := svc.WorkspaceProjectDetail("owner", project.ID)
	if err != nil || len(before.Canvases) != 0 || before.Project.MainCanvasID != "" {
		t.Fatalf("read created a canvas: %+v, %v", before, err)
	}
	if _, err := svc.WorkspaceProjectDetail("owner", foreign.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("foreign detail: %v", err)
	}
	if _, err := svc.CreateWorkspaceProjectCanvas("owner", foreign.ID, CreateWorkspaceProjectCanvasRequest{Role: "main"}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("foreign canvas creation: %v", err)
	}
	if _, err := svc.UpdateProject("owner", project.ID, UpdateProjectRequest{Type: model.ProjectTypeCommerce}); err == nil {
		t.Fatal("project settings changed the domain identity")
	}

	// Separate connection pools prove the single-main rule is transactional,
	// rather than an accidental consequence of a per-Service process mutex.
	secondDB, err := testdb.Reopen(t, db)
	if err != nil {
		t.Fatal(err)
	}
	second := &Service{repo: repository.NewStudio(secondDB)}
	results := make([]WorkspaceCanvasSummary, 2)
	errorsByWorker := make([]error, 2)
	var workers sync.WaitGroup
	start := make(chan struct{})
	for index, worker := range []*Service{svc, second} {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			results[index], errorsByWorker[index] = worker.CreateWorkspaceProjectCanvas("owner", project.ID, CreateWorkspaceProjectCanvasRequest{Role: "main"})
		}()
	}
	close(start)
	workers.Wait()
	if errorsByWorker[0] != nil || errorsByWorker[1] != nil || results[0].ID == "" || results[0].ID != results[1].ID {
		t.Fatalf("main canvas race: %+v, %v", results, errorsByWorker)
	}
	main := results[0]
	auxiliary, err := svc.CreateWorkspaceProjectCanvas("owner", project.ID, CreateWorkspaceProjectCanvasRequest{Role: "auxiliary", Title: "分镜尝试"})
	if err != nil || auxiliary.ID == main.ID || auxiliary.Role != "auxiliary" {
		t.Fatalf("auxiliary: %+v, %v", auxiliary, err)
	}
	raw, err := svc.UserCanvasProject("owner", main.ID)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	document["title"] = "已保存的主画布"
	savedJSON, _ := json.Marshal(document)
	if _, err := svc.UpsertUserCanvasProject("owner", savedJSON); err != nil {
		t.Fatal(err)
	}
	document["projectId"] = foreign.ID
	document["revision"] = main.Revision + 1
	foreignJSON, _ := json.Marshal(document)
	if _, err := svc.UpsertUserCanvasProject("owner", foreignJSON); err == nil {
		t.Fatal("canvas save reassigned to a foreign project")
	}
	reopened, err := second.WorkspaceProjectDetail("owner", project.ID)
	if err != nil || reopened.Project.MainCanvasID != main.ID || len(reopened.Canvases) != 2 {
		t.Fatalf("reopened project: %+v, %v", reopened, err)
	}
	persisted, err := second.repo.CanvasProjectForUser("owner", main.ID)
	if err != nil || persisted.Title != "已保存的主画布" || persisted.ProjectID != project.ID || persisted.Revision != main.Revision+1 {
		t.Fatalf("reopened canvas: %+v, %v", persisted, err)
	}
	if err := svc.repo.DeleteCanvasProject("owner", main.ID); !errors.Is(err, repository.ErrProjectMainCanvasProtected) {
		t.Fatalf("main deletion: %v", err)
	}
	if err := svc.UnlinkCanvasProject("owner", project.ID, main.ID); err == nil {
		t.Fatal("main canvas was detached")
	}
	if _, err := svc.UserCanvasProject("other", main.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("foreign canvas read: %v", err)
	}

	// An existing business Asset is explicitly referenced; no copied Asset or
	// Platform adoption is created by reading project materials.
	asset := model.Asset{ID: "shared-note", UserID: "owner", HomeSite: "drama", Kind: "text", Title: "参考文本", Category: model.AssetCategory("material"), Status: model.AssetVersionStatusConfirmed, PayloadJSON: `{"data":{"content":"参考文本"}}`}
	if err := svc.repo.UpsertAsset(&asset); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.LinkProjectAsset("owner", project.ID, LinkProjectAssetRequest{AssetID: asset.ID}); err != nil {
		t.Fatal(err)
	}
	linked, err := second.WorkspaceProjectDetail("owner", project.ID)
	if err != nil || len(linked.Materials) != 1 || linked.Materials[0].ID != asset.ID {
		t.Fatalf("actual project material: %+v, %v", linked.Materials, err)
	}
	currentSite, currentTotal, err := second.repo.UserAssetsPage("owner", 1, 30, repository.UserAssetPageFilter{HomeSite: "studio", Status: "active"})
	if err != nil || currentTotal != 1 || len(currentSite) != 1 || currentSite[0].ID != asset.ID || currentSite[0].HomeSite != "drama" {
		t.Fatalf("Studio project reference must expose the original Drama asset: %+v, total=%d, err=%v", currentSite, currentTotal, err)
	}
	var assetCount int64
	if err := db.Model(&model.Asset{}).Count(&assetCount).Error; err != nil || assetCount != 1 {
		t.Fatalf("material reference copied data: %d, %v", assetCount, err)
	}

	t.Run("commerce_header", func(t *testing.T) {
		commerce := model.EcommerceProject{ID: "commerce-project", UserID: "owner", Name: "商品初稿", Status: "draft", Revision: 1, DraftJSON: "{}", PlanJSON: "{}"}
		if err := svc.repo.CreateEcommerceProject(&commerce); err != nil {
			t.Fatal(err)
		}
		commerce.Name, commerce.Status = "商品已修改", "completed"
		if err := svc.repo.SaveEcommerceProject(&commerce, 1); err != nil {
			t.Fatal(err)
		}
		restored, err := second.repo.EcommerceProject("owner", commerce.ID)
		if err != nil || restored.Name != commerce.Name || restored.Status != commerce.Status || restored.Revision != 2 {
			t.Fatalf("domain reload: %+v, %v", restored, err)
		}
		page, err := svc.WorkspaceProjects("owner", "commerce", "", "已修改", "", 10)
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != commerce.ID || page.Items[0].Name != commerce.Name {
			t.Fatalf("common header: %+v, %v", page, err)
		}
		if err := svc.repo.SaveEcommerceProject(&commerce, 1); err == nil {
			t.Fatal("stale commerce save succeeded")
		}
		header, err := svc.repo.ProjectForUser("owner", commerce.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.repo.SetSuiteCommerceMainImage(&commerce, "test-adoption"); err != nil {
			t.Fatal(err)
		}
		adopted, err := svc.repo.ProjectForUser("owner", commerce.ID)
		if err != nil || adopted.Revision != header.Revision+1 {
			t.Fatalf("slot update did not advance common header: %+v, %v", adopted, err)
		}
		commerce.UserID = "other"
		if err := svc.repo.SaveEcommerceProject(&commerce, 2); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("foreign commerce save: %v", err)
		}
		if _, err := svc.CreateWorkspaceProjectCanvas("owner", commerce.ID, CreateWorkspaceProjectCanvasRequest{Role: "main"}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.repo.DeleteEcommerceProjects("owner", []string{commerce.ID}, false, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.repo.ProjectForUser("owner", commerce.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("deleted ecommerce header remained: %v", err)
		}
	})

	t.Run("drama_primary_pointer", func(t *testing.T) {
		now := time.Now().UTC()
		drama := model.Project{ID: "drama-project", UserID: "owner", Type: model.ProjectTypeShortDrama, HomeSite: model.ProjectHomeDrama, Name: "影视作品", Status: model.ProjectStatusActive, Revision: 1, CreatedAt: now, UpdatedAt: now}
		if err := svc.repo.CreateDramaProject(&drama, nil, &model.DramaProduction{ProjectID: drama.ID, UserID: "owner"}); err != nil {
			t.Fatal(err)
		}
		empty, err := svc.DramaCanvas("owner", drama.ID)
		if err != nil || empty["canvasId"] != "" {
			t.Fatalf("drama read: %+v, %v", empty, err)
		}
		main, err := svc.CreateWorkspaceProjectCanvas("owner", drama.ID, CreateWorkspaceProjectCanvasRequest{Role: "main"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateWorkspaceProjectCanvas("owner", drama.ID, CreateWorkspaceProjectCanvasRequest{Role: "auxiliary"}); err != nil {
			t.Fatal(err)
		}
		opened, err := second.DramaCanvas("owner", drama.ID)
		if err != nil || opened["canvasId"] != main.ID || opened["canvasCount"] != 2 {
			t.Fatalf("drama main changed to recent auxiliary: %+v, %v", opened, err)
		}
	})
}
