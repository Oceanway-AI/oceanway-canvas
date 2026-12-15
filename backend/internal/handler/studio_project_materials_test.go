package handler

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

// TC-CORE-MAT-02 uses the production Studio registration, not the upstream workbench.
func TestStudioProjectMaterialRemove(t *testing.T) {
	f := newStudioFixture(t)
	for _, row := range []any{
		&model.Project{ID: "own", UserID: "101", Name: "Own", HomeSite: model.ProjectHomeStudio, Type: model.ProjectTypeGeneral, Status: model.ProjectStatusActive},
		&model.Project{ID: "film", UserID: "101", Name: "Film", HomeSite: model.ProjectHomeDrama, Type: model.ProjectTypeShortDrama},
		&model.Asset{ID: "ref", UserID: "101", Kind: "text", Category: "material", Title: "keep this", PayloadJSON: `{"data":{"content":"hello"}}`},
		&model.Asset{ID: "theirs", UserID: "202", Kind: "text", Category: "material", PayloadJSON: "{}"},
	} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	const actor = "platform_session=alice"
	const path = "/api/projects/own/assets"
	const body = `{"assetId":"ref","source":"uploaded","category":"material"}`
	f.request(t, "POST", path, actor, body, 200)
	f.request(t, "POST", path, actor, body, 200)
	f.request(t, "POST", "/api/projects/film/assets", actor, body, 200)
	f.request(t, "DELETE", path+"/ref", actor, "", 200)
	f.request(t, "DELETE", path+"/ref", actor, "", 200)
	f.request(t, "DELETE", path+"/ref", "", "", 401)
	f.request(t, "DELETE", path+"/theirs", actor, "", 404)
	f.request(t, "DELETE", path+"/ref", "platform_session=bob", "", 404)
	f.request(t, "DELETE", "/api/projects/film/assets/ref", actor, "", 400)
	f.request(t, "PATCH", path+"/ref", actor, "{}", 501)
	var project model.Project
	if err := f.db.First(&project, "id = ?", "own").Error; err != nil || project.Revision != 2 {
		t.Fatalf("project revision %d: %v", project.Revision, err)
	}
	for _, id := range []string{"own", "film"} {
		got := f.request(t, "GET", "/api/workspace/projects/"+id, actor, "", 200)
		if strings.Contains(got.Body.String(), "keep this") != (id == "film") {
			t.Fatalf("unexpected references for %s: %s", id, got.Body.String())
		}
	}
	var versions int64
	if err := f.db.Model(&model.AssetVersion{}).Where("asset_id = ?", "ref").Count(&versions).Error; err != nil || versions != 1 {
		t.Fatalf("original versions %d: %v", versions, err)
	}
	f.request(t, "POST", path, actor, body, 200)
	if err := f.db.Create(&model.CanvasProject{ID: "aux", Title: "辅助画布", ProjectID: "own", UserID: "101", PayloadJSON: `{"nodes":[{"id":"manual","metadata":{"assetId":"ref"}}]}`}).Error; err != nil {
		t.Fatal(err)
	}
	const usage = "/api/workspace/assets/ref/usage"
	f.request(t, "GET", usage, "", "", 401)
	f.request(t, "GET", usage, "platform_session=bob", "", 404)
	f.request(t, "GET", usage+"?limit=30", actor, "", 400)
	f.request(t, "GET", usage+"?limit=bad", actor, "", 400)
	response := f.request(t, "GET", usage, actor, "", 200)
	var data struct {
		Data struct {
			Items []struct {
				Project   struct{ ID string }
				Linked    bool
				Locations []struct{ Kind, CanvasID, NodeID string }
			}
		}
	}
	if err := json.Unmarshal(response.Body.Bytes(), &data); err != nil || len(data.Data.Items) != 2 {
		t.Fatal(response.Body.String())
	}
	film, general := data.Data.Items[0], data.Data.Items[1]
	if film.Project.ID != "film" || !film.Linked || len(film.Locations) != 0 || !general.Linked || len(general.Locations) != 1 || general.Locations[0].Kind != "canvas" || general.Locations[0].CanvasID != "aux" || general.Locations[0].NodeID != "manual" || strings.Contains(response.Body.String(), "hello") {
		t.Fatal(response.Body.String())
	}
	got := f.request(t, "DELETE", path+"/ref", actor, "", 400)
	if !strings.Contains(got.Body.String(), "辅助画布") {
		t.Fatal("missing blocking location")
	}
	if err := f.db.First(&model.ProjectAssetLink{}, "project_id = ? AND asset_id = ?", "own", "ref").Error; err != nil {
		t.Fatal(err)
	}
}

func TestStudioProjectReferenceDirectory(t *testing.T) {
	f := newStudioFixture(t)
	for _, row := range []model.Project{
		{ID: "b", Name: "同名", Type: "short-drama", HomeSite: "drama", UserID: "101"},
		{ID: "a", Name: "同名", Type: "short-drama", HomeSite: "drama", UserID: "101"},
		{ID: "c", Name: "同名其他", Type: "short-drama", HomeSite: "drama", UserID: "202"},
		{ID: "d", Name: "同名空间", Type: "short-drama", HomeSite: "drama", UserID: "101", PlatformWorkspaceID: "team"},
		{ID: "e", Name: "同名商品", Type: "commerce", HomeSite: "commerce", UserID: "101"},
	} {
		if err := f.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	const actor = "platform_session=alice"
	const base = "/api/workspace/projects?type=short-drama&query=同名&limit=1"
	cursor := ""
	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		got := f.request(t, "GET", base+"&cursor="+cursor, actor, "", 200)
		var envelope struct {
			Data struct {
				Items      []model.Project
				NextCursor string
			}
		}
		if err := json.Unmarshal(got.Body.Bytes(), &envelope); err != nil || len(envelope.Data.Items) != 1 {
			t.Fatal(got.Body.String())
		}
		id := envelope.Data.Items[0].ID
		if (id != "a" && id != "b") || seen[id] {
			t.Fatalf("unexpected project %s", id)
		}
		seen[id] = true
		cursor = envelope.Data.NextCursor
		if (cursor == "") != (i == 1) {
			t.Fatal("unexpected cursor")
		}
	}
	f.request(t, "GET", "/api/workspace/projects/d", actor, "", 404)
	f.request(t, "GET", "/api/projects/d", actor, "", 404)
	f.request(t, "GET", "/api/workspace/projects?type=bad", actor, "", 400)
}

func TestStudioProjectReferenceConcurrent(t *testing.T) {
	f := newStudioFixture(t)
	for _, row := range []any{
		&model.Project{ID: "p", UserID: "101", Type: "general", Name: "A", HomeSite: "studio", Status: model.ProjectStatusActive},
		&model.Project{ID: "q", UserID: "101", Type: "general", Name: "B", HomeSite: "studio", Status: model.ProjectStatusActive},
		&model.Asset{ID: "asset", UserID: "101", Kind: "text", Title: "ref", PayloadJSON: "{}", Category: "material"},
	} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	results := make(chan error, 8)
	for _, remove := range []bool{false, true} {
		for i := 0; i < 8; i++ {
			go func(id string) {
				if remove {
					results <- f.svc.RemoveWorkspaceReference("101", id, "asset")
					return
				}
				_, err := f.svc.LinkProjectAsset("101", id, service.LinkProjectAssetRequest{AssetID: "asset"})
				results <- err
			}([]string{"p", "q"}[i%2])
		}
		for i := 0; i < 8; i++ {
			if err := <-results; err != nil {
				t.Error(err)
			}
		}
	}
	var count int64
	if err := f.db.Model(&model.AssetVersion{}).Where("asset_id = ?", "asset").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("versions %d, err %v", count, err)
	}
	if err := f.db.Model(&model.Project{}).Where("id IN ? AND revision = ?", []string{"p", "q"}, 2).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("unexpected writes: %v %v", count, err)
	}
}
