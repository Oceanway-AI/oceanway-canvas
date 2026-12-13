package handler

import (
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestStudioOriginalProjectReadsStayOwnedAndDoNotOpenWrites(t *testing.T) {
	f := newStudioFixture(t)
	if err := f.db.Create(&model.Project{ID: "native-project", UserID: "101", Name: "Original project", Type: model.ProjectTypeShortDrama}).Error; err != nil {
		t.Fatal(err)
	}
	f.request(t, "GET", "/api/projects", "", "", 401)
	list := f.request(t, "GET", "/api/projects", "platform_session=alice", "", 200)
	if !strings.Contains(list.Body.String(), "Original project") {
		t.Fatal("original project missing")
	}
	other := f.request(t, "GET", "/api/projects", "platform_session=bob", "", 200)
	if strings.Contains(other.Body.String(), "Original project") {
		t.Fatal("foreign list leaked")
	}
	f.request(t, "GET", "/api/projects/native-project", "platform_session=bob", "", 404)
	f.request(t, "GET", "/api/projects/native-project", "platform_session=alice", "", 200)
	f.request(t, "POST", "/api/projects", "platform_session=alice", `{"name":"unexpected"}`, 501)
}

func TestStudioProjectLibraryReferenceUsesOriginalOwnedLink(t *testing.T) {
	f := newStudioFixture(t)
	for _, row := range []any{
		&model.Project{ID: "film", UserID: "101", Name: "Film", Type: model.ProjectTypeShortDrama},
		&model.Asset{ID: "reference", UserID: "101", Kind: "text", Category: "material", Title: "Reference", PayloadJSON: `{"data":{"content":"Free reference"}}`},
		&model.Asset{ID: "foreign", UserID: "202", Kind: "text", Category: "material", PayloadJSON: `{}`},
	} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	body := `{"assetId":"reference","source":"uploaded","category":"material"}`
	f.request(t, "POST", "/api/projects/film/assets", "", body, 401)
	f.request(t, "POST", "/api/projects/film/assets", "platform_session=bob", body, 404)
	f.request(t, "POST", "/api/projects/film/assets", "platform_session=alice", `{"assetId":"foreign"}`, 404)
	f.request(t, "POST", "/api/projects/film/assets", "platform_session=alice", body, 200)
	f.request(t, "POST", "/api/projects/film/assets", "platform_session=alice", body, 200)
	var count int64
	if err := f.db.Model(&model.ProjectAssetLink{}).Where("project_id = ?", "film").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("reference links = %d, error = %v", count, err)
	}
	detail := f.request(t, "GET", "/api/projects/film", "platform_session=alice", "", 200)
	if !strings.Contains(detail.Body.String(), "Free reference") {
		t.Fatal("project read did not retain linked asset")
	}
}
