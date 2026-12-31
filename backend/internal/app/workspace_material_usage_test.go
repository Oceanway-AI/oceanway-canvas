package app

import (
	"testing"
	"yingce/backend/internal/model"
)

// TC-DR-LAUNCH-04 v3. Same name and same file, but only one work actually uses it.
func TestWorkspaceMaterialUsageKeepsExactInputs(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "false")
	var own model.Project
	if err := f.db.First(&own, "id=?", f.project).Error; err != nil {
		t.Fatal(err)
	}
	create := func(row any) {
		t.Helper()
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	create(&model.Project{ID: "second", Type: "short-drama", HomeSite: "drama", UserID: "1", Name: own.Name})
	create(&model.Project{ID: "foreign", Type: "short-drama", HomeSite: "drama", UserID: "2", Name: own.Name})
	create(&model.Asset{ID: "photo", UserID: "1", Kind: "image", Category: "material", Title: "咖啡馆", PayloadJSON: `{"data":{"storageKey":"resource:day"}}`})
	for _, id := range []string{f.project, "second"} {
		if _, err := f.s.LinkProjectAsset("1", id, LinkProjectAssetRequest{AssetID: "photo"}); err != nil {
			t.Fatal(err)
		}
	}
	create(&model.ProjectAssetLink{ID: "hidden", ProjectID: "foreign", AssetID: "photo"})
	create(&model.CanvasProject{ID: "other", ProjectID: "foreign", UserID: "2", Title: "private", PayloadJSON: `{"nodes":[{"id":"n","metadata":{"assetId":"photo"}}]}`})
	create(&model.CanvasProject{ID: "aux", ProjectID: f.project, UserID: "1", Title: "手工", PayloadJSON: `{"nodes":[{"id":"manual","metadata":{"assetId":"photo"}}]}`})
	casts := []model.DramaCast{
		{ID: "person", ProjectID: f.project, Kind: "character", Name: "甲", ImageResourceID: "base"},
		{ID: "look", ParentID: "person", ProjectID: f.project, Kind: "character", LookName: "日装", Name: "甲", ImageResourceID: "day"},
		{ID: "night", ParentID: "person", ProjectID: f.project, Kind: "character", LookName: "晚装", Name: "甲", ImageResourceID: "night"},
	}
	if err := f.s.repo.CreateDramaCasts(casts); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaShot{}).Where("episode_id=?", f.episode).Updates(map[string]any{"cast_ids_json": `["person"]`, "look_cast_ids_json": `["look"]`}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaSegment{}).Where("id=?", f.segment.ID).Update("reference_images_json", `[{"resourceId":"day","name":"日景"}]`).Error; err != nil {
		t.Fatal(err)
	}
	for i, raw := range []string{`{"referenceImages":[{"resourceId":"other"},{"id":"cast:look","resourceId":"day"}]}`, `{"referenceImages":[]}`, `{}`} {
		id := []string{"history", "none", "unknown"}[i]
		create(&model.Task{ID: id, UserID: "1", ProjectID: f.project, Type: "canvas_video", Status: model.TaskStatusSucceeded, InputJSON: raw})
		create(&model.DramaTake{ID: "v" + id, ProjectID: f.project, OwnerID: f.segment.ID, Kind: "video", ResourceID: "out", TaskID: id, Version: i + 1})
	}
	check := func() MaterialProjectUse {
		t.Helper()
		seen := map[string]MaterialProjectUse{}
		cursor := ""
		for i := 0; i < 2; i++ {
			page, err := f.s.WorkspaceMaterialUsage("1", "photo", cursor, 1)
			if err != nil || len(page.Items) != 1 {
				t.Fatalf("page %d: %+v %v", i, page, err)
			}
			item := page.Items[0]
			seen[item.Project.ID] = item
			cursor = page.NextCursor
			if (cursor == "") != (i == 1) {
				t.Fatal("cursor")
			}
		}
		if !seen["second"].Linked || len(seen["second"].Locations) != 0 || !seen[f.project].Linked || !seen[f.project].Incomplete {
			t.Fatalf("expected current, unknown and reference-only separately: %+v", seen)
		}
		return seen[f.project]
	}
	actual := check()
	kinds := map[string]int{}
	for _, loc := range actual.Locations {
		kinds[loc.Kind]++
		if loc.Kind == "history" && (loc.TakeID != "vhistory" || loc.Position != 2 || loc.ResourceID != "day" || loc.SegmentID != f.segment.ID || loc.EpisodeID != f.episode) {
			t.Fatalf("wrong version or position: %+v", loc)
		}
		if loc.Kind == "cast" && loc.CastID != "look" {
			t.Fatal(loc)
		}
	}
	for _, kind := range []string{"shot", "segment", "canvas", "cast", "history"} {
		if kinds[kind] != 1 {
			t.Fatalf("missing %s: %+v", kind, actual)
		}
	}
	if _, err := f.s.WorkspaceMaterialUsage("2", "photo", "", 1); !IsProjectNotFound(err) {
		t.Fatalf("foreign access %v", err)
	}
	if err := f.db.Model(&model.DramaShot{}).Where("episode_id=?", f.episode).Update("look_cast_ids_json", `["night"]`).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaSegment{}).Where("id=?", f.segment.ID).Update("reference_images_json", "[]").Error; err != nil {
		t.Fatal(err)
	}
	history := 0
	for _, loc := range check().Locations {
		if loc.Kind == "shot" || loc.Kind == "segment" {
			t.Fatal("stale usage")
		}
		if loc.Kind == "history" && loc.ResourceID == "day" {
			history++
		}
	}
	if history != 1 {
		t.Fatal("lost original video inputs")
	}
}
