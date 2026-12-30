package app

import (
	"testing"

	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestMaterialProjectIndependentLocations(t *testing.T) {
	db := newPostgresTestDB(t)
	if err := database.MigrateStudioSchema(db); err != nil {
		t.Fatal(err)
	}
	s := &Service{repo: repository.NewStudio(db)}
	save := func(row any) {
		t.Helper()
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	save(&model.Project{ID: "work", UserID: "12", Name: "同名", Type: "general", HomeSite: "studio", MainCanvasID: "main"})
	save(&model.Asset{ID: "file", UserID: "12", Kind: "image", PayloadJSON: `{"data":{"storageKey":"resource:image1"}}`})
	for _, c := range []model.CanvasProject{
		{ID: "main", UserID: "12", ProjectID: "work", PayloadJSON: `{"nodes":[{"id":"one","metadata":{"assetId":"file"},"storageKey":"resource:image1"}]}`},
		{ID: "aux", UserID: "12", ProjectID: "work", PayloadJSON: `{"nodes":[{"id":"two","storageKey":"resource:image1"}]}`},
		{ID: "free", UserID: "12", PayloadJSON: `{"nodes":[{"id":"three","metadata":{"assetId":"file"}}]}`},
		{ID: "private", UserID: "13", PayloadJSON: `{"nodes":[{"id":"other","metadata":{"assetId":"file"}}]}`},
		{ID: "team", UserID: "12", PlatformWorkspaceID: "elsewhere", PayloadJSON: `{"nodes":[{"id":"team","metadata":{"assetId":"file"}}]}`},
	} {
		c.Title = "同名"
		save(&c)
	}
	p, err := s.WorkspaceMaterialUsage("12", "file", "", 1)
	if err != nil || len(p.Items) != 1 || p.Items[0].Project.ID != "work" || len(p.Items[0].Locations) != 2 || p.NextCursor == "" || p.Items[0].MaterialSync != "pending" {
		t.Fatalf("locations %+v %v", p, err)
	}
	positions := map[string]string{}
	for _, loc := range p.Items[0].Locations {
		positions[loc.CanvasID] = loc.NodeID
	}
	if positions["main"] != "one" || positions["aux"] != "two" {
		t.Fatal(positions)
	}
	p, err = s.WorkspaceMaterialUsage("12", "file", p.NextCursor, 1)
	if err != nil || len(p.Items) != 0 || p.NextCursor != "" || len(p.FreeCanvases) != 1 || p.FreeCanvases[0].ID != "free" || p.FreeCanvases[0].Nodes[0] != "three" {
		t.Fatalf("free %+v %v", p, err)
	}
}
