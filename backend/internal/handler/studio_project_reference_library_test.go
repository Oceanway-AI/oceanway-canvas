package handler

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

func TestStudioProjectReferenceLibrary(t *testing.T) {
	f := newStudioFixture(t)
	add := func(row any) {
		t.Helper()
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	add(&model.Project{ID: "film", UserID: "101", Type: "short-drama", HomeSite: "drama"})
	add(&model.Project{ID: "team", UserID: "101", Type: "short-drama", HomeSite: "drama", PlatformWorkspaceID: "other"})
	for _, id := range []string{"image", "video", "text", "audio", "formal", "personal", "foreign"} {
		kind := id
		if id == "personal" || id == "foreign" || id == "formal" {
			kind = "image"
		}
		user := "101"
		if id == "foreign" {
			user = "202"
		}
		add(&model.Asset{ID: id, UserID: user, Kind: kind, Category: "material", HomeSite: "studio", Title: id, PayloadJSON: `{"id":"` + id + `","kind":"` + kind + `","title":"` + id + `","data":{"storageKey":"resource:abc"}}`})
		if id != "personal" {
			add(&model.ProjectAssetLink{ID: "link-" + id, ProjectID: "film", AssetID: id})
		}
	}
	add(&model.DramaCast{ID: "cast", Kind: "scene", AssetID: "formal", ProjectID: "film", Name: "咖啡馆"})
	const path = "/api/assets?referenceProjectId="
	const actor = "platform_session=alice"
	f.request(t, "GET", path+"film", "platform_session=bob", "", 404)
	f.request(t, "GET", path+"team", actor, "", 404)
	f.request(t, "GET", path, actor, "", 400)
	seen := map[string]bool{}
	for _, page := range []string{"1", "2"} {
		response := f.request(t, "GET", path+"film&page="+page+"&pageSize=2&status=active", actor, "", 200)
		var env struct {
			Data struct {
				Total          int
				Assets         []model.Asset
				KindCounts     map[string]int
				CategoryCounts map[string]int
			}
		}
		if err := json.Unmarshal(response.Body.Bytes(), &env); err != nil || env.Data.Total != 4 || len(env.Data.Assets) != 2 || env.Data.KindCounts["image"] != 1 || env.Data.CategoryCounts["material"] != 4 {
			t.Fatal(response.Body.String())
		}
		for _, a := range env.Data.Assets {
			seen[a.ID] = true
		}
	}
	for _, kind := range []string{"image", "video", "audio", "text"} {
		if !seen[kind] {
			t.Fatal(seen)
		}
	}
}
